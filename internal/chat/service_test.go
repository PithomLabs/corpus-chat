package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/PithomLabs/corpus-chat/internal/knowledge"
	"github.com/PithomLabs/corpus-chat/internal/subq"
)

func testCorpus() *knowledge.Corpus {
	return &knowledge.Corpus{
		Pack: []byte("PACK-CONTENT\n"),
		Manifest: knowledge.Manifest{
			FrameworkCommit: "abc123", CorpusDigest: "sha256:pack", FrameworkContract: "none",
		},
		Report: knowledge.Report{
			Budget: knowledge.Budget{MaxPromptTokens: 3_800_000, ReservedCompletionTokens: 64_000},
		},
	}
}

type fakeReasoner struct {
	req  subq.Request
	resp *subq.Response
	err  error
}

func (f *fakeReasoner) Chat(_ context.Context, req subq.Request) (*subq.Response, error) {
	f.req = req
	return f.resp, f.err
}

func TestValidate(t *testing.T) {
	ok := [][]Message{
		{{Role: "user", Content: "hi"}},
		{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}, {Role: "user", Content: "more"}},
	}
	for i, msgs := range ok {
		if err := Validate(msgs); err != nil {
			t.Errorf("case %d rejected: %v", i, err)
		}
	}
	bad := [][]Message{
		nil,
		{{Role: "assistant", Content: "hi"}},
		{{Role: "user", Content: "hi"}, {Role: "user", Content: "again"}},
		{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}},
		{{Role: "user", Content: "   "}},
		{{Role: "user", Content: strings.Repeat("x", MaxMessageBytes+1)}},
	}
	var many []Message
	for i := 0; i <= MaxMessages; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		many = append(many, Message{Role: role, Content: "x"})
	}
	bad = append(bad, many)
	for i, msgs := range bad {
		if err := Validate(msgs); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestReplyBuildsCompleteCorpusRequest(t *testing.T) {
	model := &fakeReasoner{resp: &subq.Response{
		Content: "answer", FinishReason: "stop",
		Usage: subq.Usage{PromptTokens: 100, CompletionTokens: 5, TotalTokens: 105},
	}}
	svc := &Service{Corpus: testCorpus(), Model: model}
	msgs := []Message{
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: "reply"},
		{Role: "user", Content: "second"},
	}
	reply, usage, err := svc.Reply(context.Background(), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if reply != "answer" || usage == nil || usage.PromptTokens != 100 {
		t.Fatalf("reply=%q usage=%+v", reply, usage)
	}
	req := model.req
	if len(req.Messages) != 4 || req.Messages[0].Role != "system" {
		t.Fatalf("messages = %d", len(req.Messages))
	}
	system := req.Messages[0].Content
	for _, want := range []string{"PACK-CONTENT", "abc123", "sha256:pack", "advisory", "<<<SOURCE>>>", "pack header is not a source"} {
		if !strings.Contains(system, want) {
			t.Fatalf("system prompt missing %q", want)
		}
	}
	if req.Messages[3].Role != "user" || req.Messages[3].Content != "second" {
		t.Fatalf("last message = %+v", req.Messages[3])
	}
	if req.MaxTokens != DefaultMaxCompletionTokens || req.ReasoningEffort != "high" {
		t.Fatalf("request = %+v", req)
	}
	if !strings.Contains(req.PromptCacheKey, "sha256:pack") {
		t.Fatalf("cache key = %q", req.PromptCacheKey)
	}
}

func TestReplyBudgetFailsClosed(t *testing.T) {
	model := &fakeReasoner{resp: &subq.Response{Content: "answer", FinishReason: "stop"}}
	svc := &Service{Corpus: testCorpus(), Model: model, MaxPromptTokens: 10, ReservedCompletion: 0}
	if _, _, err := svc.Reply(context.Background(), []Message{{Role: "user", Content: "hi"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if model.req.Messages != nil {
		t.Fatal("model called despite the budget refusal")
	}
}

func TestReplyBudgetCountsAssembledMessagesOnce(t *testing.T) {
	// The corpus is embedded in the system message; it must be counted once.
	pack := strings.Repeat("x", 3_000_000)
	corpus := testCorpus()
	corpus.Pack = []byte(pack)
	model := &fakeReasoner{resp: &subq.Response{Content: "answer", FinishReason: "stop"}}
	svc := &Service{Corpus: corpus, Model: model, MaxPromptTokens: 1_100_000, ReservedCompletion: 64_000}
	if _, _, err := svc.Reply(context.Background(), []Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatalf("assembled context should fit: %v", err)
	}
	if model.req.Messages == nil {
		t.Fatal("model not called")
	}
}

func TestReplyNotConfigured(t *testing.T) {
	svc := &Service{Corpus: testCorpus()}
	if _, _, err := svc.Reply(context.Background(), []Message{{Role: "user", Content: "hi"}}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

func TestReplyErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		resp *subq.Response
		err  error
		want error
	}{
		{"ambiguous", nil, subq.ErrOutcomeUnknown, ErrOutcomeUnknown},
		{"no key", nil, subq.ErrNoKey, ErrNotConfigured},
		{"upstream", nil, errors.New("boom"), ErrUpstream},
		{"truncated", &subq.Response{Content: "x", FinishReason: "length"}, nil, ErrUpstream},
		{"empty", &subq.Response{Content: "  ", FinishReason: "stop"}, nil, ErrUpstream},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service{Corpus: testCorpus(), Model: &fakeReasoner{resp: tc.resp, err: tc.err}}
			if _, _, err := svc.Reply(context.Background(), []Message{{Role: "user", Content: "hi"}}); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
