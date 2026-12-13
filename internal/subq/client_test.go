package subq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sse(w io.Writer, payload string) {
	fmt.Fprintf(w, "data: %s\n\n", payload)
}

func chunkJSON(content, finish string) string {
	delta := map[string]any{"content": content}
	if content == "" {
		delta = map[string]any{}
	}
	b, _ := json.Marshal(map[string]any{
		"id": "req-1", "model": Model,
		"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}},
	})
	return string(b)
}

func TestChatContract(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody wireRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, chunkJSON("hel", ""))
		sse(w, chunkJSON("lo", ""))
		sse(w, chunkJSON("", "stop"))
		sse(w, `{"id":"req-1","model":"subq-savant-1.4","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":2},"completion_tokens_details":{"reasoning_tokens":1}}}`)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := NewWithHTTP(srv.Client(), "secret-key", srv.URL)
	resp, err := c.Chat(context.Background(), Request{
		Messages: []Message{{Role: "user", Content: "hi"}}, MaxTokens: 8192, PromptCacheKey: "k1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer secret-key" || gotPath != "/chat/completions" {
		t.Fatalf("auth=%q path=%q", gotAuth, gotPath)
	}
	if gotBody.Model != Model || gotBody.ReasoningEffort != "high" || gotBody.MaxTokens != 8192 || gotBody.PromptCacheKey != "k1" {
		t.Fatalf("request body = %+v", gotBody)
	}
	if !gotBody.Stream || gotBody.StreamOptions == nil || !gotBody.StreamOptions.IncludeUsage {
		t.Fatalf("stream not requested: %+v", gotBody)
	}
	if resp.Content != "hello" || resp.ID != "req-1" || resp.FinishReason != "stop" ||
		resp.Usage.PromptTokens != 10 || resp.Usage.CachedTokens != 2 || resp.Usage.ReasoningTokens != 1 {
		t.Fatalf("response = %+v", resp)
	}
}

func TestChatAPIErrorNonRetryable(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"context_length_exceeded","message":"too long"}}`)
	}))
	defer srv.Close()
	c := NewWithHTTP(srv.Client(), "k", srv.URL)
	_, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 400 || apiErr.Code != "context_length_exceeded" || apiErr.Retryable() {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestChat429Retries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, chunkJSON("ok", "stop"))
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := NewWithHTTP(srv.Client(), "k", srv.URL)
	resp, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}})
	if err != nil || resp.Content != "ok" {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestChatAmbiguousTransportNotRetried(t *testing.T) {
	var calls atomic.Int32
	c := NewWithHTTP(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("connection reset")
	})}, "k", "https://api.subq.ai/v1")
	_, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}})
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want ErrOutcomeUnknown", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestChatStreamEndsBeforeDone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, chunkJSON("partial", ""))
	}))
	defer srv.Close()
	c := NewWithHTTP(srv.Client(), "k", srv.URL)
	if _, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}}); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want ErrOutcomeUnknown", err)
	}
}

func TestChatIdleTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, chunkJSON("par", ""))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := NewWithHTTP(srv.Client(), "k", srv.URL)
	c.idleTimeout = 100 * time.Millisecond
	start := time.Now()
	if _, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}}); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want ErrOutcomeUnknown", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("idle watchdog did not bound the read: %s", elapsed)
	}
}

func TestChatMalformedChunk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, `{not json`)
	}))
	defer srv.Close()
	c := NewWithHTTP(srv.Client(), "k", srv.URL)
	if _, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}}); err == nil {
		t.Fatal("malformed chunk accepted")
	}
}

func TestChatMultiLineSSEEvent(t *testing.T) {
	full := chunkJSON("hello", "stop")
	cut := strings.Index(full, ",") + 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\ndata: %s\n\n", full[:cut], full[cut:])
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := NewWithHTTP(srv.Client(), "k", srv.URL)
	resp, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}})
	if err != nil || resp.Content != "hello" || resp.FinishReason != "stop" {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
}

func TestNoKey(t *testing.T) {
	t.Setenv("SUBQ_API_KEY", "   ")
	if _, err := NewFromEnv(); !errors.Is(err, ErrNoKey) {
		t.Fatalf("err = %v, want ErrNoKey", err)
	}
	t.Setenv("SUBQ_API_KEY", "value")
	if c, err := NewFromEnv(); err != nil || c == nil {
		t.Fatalf("c=%v err=%v", c, err)
	}
	if red := (&Client{apiKey: "value"}).Redact("value leaked"); strings.Contains(red, "value") {
		t.Fatalf("redaction failed: %q", red)
	}
}
