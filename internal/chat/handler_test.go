package chat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PithomLabs/corpus-chat/internal/subq"
)

func newHandler(resp *subq.Response, err error) *Handler {
	return &Handler{
		Service:      &Service{Corpus: testCorpus(), Model: &fakeReasoner{resp: resp, err: err}},
		CorpusDigest: "sha256:pack", SourceCommit: "abc123",
	}
}

func post(h *Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.Chat(rec, req)
	return rec
}

func TestChatEndpointHappyPath(t *testing.T) {
	h := newHandler(&subq.Response{
		Content: "hello", FinishReason: "stop",
		Usage: subq.Usage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12},
	}, nil)
	rec := post(h, `{"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	var body struct {
		Reply   string
		Model   string
		Usage   *subq.Usage
		CostUSD float64 `json:"cost_usd"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Reply != "hello" || body.Model != subq.Model || body.Usage == nil || body.Usage.PromptTokens != 10 {
		t.Fatalf("body = %+v", body)
	}
	if want := CostUSD(body.Usage); body.CostUSD != want || body.CostUSD <= 0 {
		t.Fatalf("cost_usd = %v, want %v", body.CostUSD, want)
	}
}

func TestChatEndpointRejects(t *testing.T) {
	h := newHandler(&subq.Response{Content: "x", FinishReason: "stop"}, nil)
	cases := []struct {
		name string
		body string
		want int
	}{
		{"malformed", `{`, http.StatusBadRequest},
		{"unknown field", `{"messages":[{"role":"user","content":"hi"}],"extra":1}`, http.StatusBadRequest},
		{"empty messages", `{"messages":[]}`, http.StatusBadRequest},
		{"wrong role", `{"messages":[{"role":"assistant","content":"hi"}]}`, http.StatusBadRequest},
		{"trailing value", `{"messages":[{"role":"user","content":"hi"}]} {}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec := post(h, tc.body); rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.want, rec.Body)
			}
		})
	}
	big := `{"messages":[{"role":"user","content":"` + strings.Repeat("x", MaxBodyBytes) + `"}]}`
	if rec := post(h, big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d", rec.Code)
	}
}

func TestChatEndpointNotConfigured(t *testing.T) {
	h := &Handler{Service: &Service{Corpus: testCorpus()}}
	rec := post(h, `{"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestChatEndpointErrorMapping(t *testing.T) {
	h := newHandler(nil, subq.ErrOutcomeUnknown)
	if rec := post(h, `{"messages":[{"role":"user","content":"hi"}]}`); rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("ambiguous status = %d", rec.Code)
	}
	h = newHandler(nil, errors.New("boom"))
	if rec := post(h, `{"messages":[{"role":"user","content":"hi"}]}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("upstream status = %d", rec.Code)
	}
}

func TestChatEndpointRateLimited(t *testing.T) {
	h := newHandler(&subq.Response{Content: "x", FinishReason: "stop"}, nil)
	h.Limiter = NewLimiter(1, 1)
	body := `{"messages":[{"role":"user","content":"hi"}]}`
	if rec := post(h, body); rec.Code != http.StatusOK {
		t.Fatalf("first status = %d", rec.Code)
	}
	if rec := post(h, body); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", rec.Code)
	}
}

func TestHealthz(t *testing.T) {
	h := newHandler(&subq.Response{Content: "x", FinishReason: "stop"}, nil)
	rec := httptest.NewRecorder()
	h.Health(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" || body["model_configured"] != true || body["source_commit"] != "abc123" {
		t.Fatalf("body = %+v", body)
	}
}
