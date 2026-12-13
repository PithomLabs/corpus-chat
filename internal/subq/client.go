// Package subq is the SubQ Savant Chat Completions adapter: fixed origin,
// pinned model, environment-only key, SSE assembly, bounded timeouts and
// honest usage. It never retries an ambiguous outcome.
package subq

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// APIBase is the fixed production origin.
const APIBase = "https://api.subq.ai/v1"

// Model is the pinned Savant model.
const Model = "subq-savant-1.4"

// DefaultTimeout bounds one call end to end.
const DefaultTimeout = 300 * time.Second

// DefaultIdleTimeout bounds waiting for headers or the next stream chunk.
const DefaultIdleTimeout = 10 * time.Minute

// ErrNoKey marks a missing SUBQ_API_KEY.
var ErrNoKey = errors.New("subq: SUBQ_API_KEY is required in the process environment")

// ErrOutcomeUnknown marks an ambiguous transport failure: the request may have
// completed upstream, so it is never retried automatically.
var ErrOutcomeUnknown = errors.New("subq: upstream outcome unknown (not retried)")

// Message is one Chat Completions message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request is one stateless Chat Completions request.
type Request struct {
	Messages        []Message
	ReasoningEffort string // "high" (default) or "max"
	MaxTokens       int
	PromptCacheKey  string
}

// Usage is the authoritative token accounting. The API nests some details;
// UnmarshalJSON normalizes them.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	CachedTokens     int `json:"cached_tokens,omitempty"`
	ReasoningTokens  int `json:"reasoning_tokens,omitempty"`
}

// UnmarshalJSON normalizes nested detail objects into the flat fields.
func (u *Usage) UnmarshalJSON(b []byte) error {
	var raw struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
		CachedTokens     int `json:"cached_tokens"`
		ReasoningTokens  int `json:"reasoning_tokens"`
		PromptDetails    *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*u = Usage{
		PromptTokens: raw.PromptTokens, CompletionTokens: raw.CompletionTokens,
		TotalTokens: raw.TotalTokens, CachedTokens: raw.CachedTokens,
		ReasoningTokens: raw.ReasoningTokens,
	}
	if raw.PromptDetails != nil {
		u.CachedTokens = raw.PromptDetails.CachedTokens
	}
	if raw.CompletionDetails != nil {
		u.ReasoningTokens = raw.CompletionDetails.ReasoningTokens
	}
	return nil
}

// Response is the assembled completion.
type Response struct {
	ID           string
	Model        string
	Content      string
	FinishReason string
	Usage        Usage
}

// APIError is a typed HTTP-level failure.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("subq: api error status=%d code=%s: %s", e.Status, e.Code, e.Message)
}

// Retryable reports whether a bounded retry is safe (429 only).
func (e *APIError) Retryable() bool { return e.Status == http.StatusTooManyRequests }

// Client is the SubQ HTTP client.
type Client struct {
	http        *http.Client
	apiKey      string
	baseURL     string
	maxTries    int
	backoff     time.Duration
	timeout     time.Duration
	idleTimeout time.Duration
}

// NewFromEnv builds the production client from SUBQ_API_KEY.
func NewFromEnv() (*Client, error) {
	key := strings.TrimSpace(os.Getenv("SUBQ_API_KEY"))
	if key == "" {
		return nil, ErrNoKey
	}
	timeout := durationEnv("SUBQ_TIMEOUT", DefaultTimeout)
	idle := durationEnv("SUBQ_IDLE_TIMEOUT", DefaultIdleTimeout)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = idle
	return &Client{
		http: &http.Client{Transport: transport}, apiKey: key, baseURL: APIBase,
		maxTries: 3, backoff: time.Second, timeout: timeout, idleTimeout: idle,
	}, nil
}

// durationEnv parses a positive duration override, falling back on invalid.
func durationEnv(name string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return def
	}
	return d
}

// NewWithHTTP builds a client for tests (fake transport/base URL).
func NewWithHTTP(h *http.Client, apiKey, baseURL string) *Client {
	if h == nil {
		h = &http.Client{}
	}
	if baseURL == "" {
		baseURL = APIBase
	}
	return &Client{
		http: h, apiKey: apiKey, baseURL: strings.TrimSuffix(baseURL, "/"),
		maxTries: 3, backoff: time.Millisecond,
		timeout: DefaultTimeout, idleTimeout: DefaultIdleTimeout,
	}
}

// Redact removes the key from surfaced text.
func (c *Client) Redact(s string) string {
	if c == nil || c.apiKey == "" {
		return s
	}
	return strings.ReplaceAll(s, c.apiKey, "<redacted>")
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type wireRequest struct {
	Model           string         `json:"model"`
	Messages        []Message      `json:"messages"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	MaxTokens       int            `json:"max_tokens,omitempty"`
	PromptCacheKey  string         `json:"prompt_cache_key,omitempty"`
	Stream          bool           `json:"stream"`
	StreamOptions   *streamOptions `json:"stream_options,omitempty"`
}

type wireResponse struct {
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type wireChunk struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage `json:"usage"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Chat performs one request with bounded 429-only retries.
func (c *Client) Chat(ctx context.Context, req Request) (*Response, error) {
	if c == nil {
		return nil, fmt.Errorf("subq: nil client")
	}
	if c.apiKey == "" {
		return nil, ErrNoKey
	}
	if len(req.Messages) == 0 {
		return nil, fmt.Errorf("subq: messages required")
	}
	effort := req.ReasoningEffort
	if effort == "" {
		effort = "high"
	}
	if effort != "high" && effort != "max" {
		return nil, fmt.Errorf("subq: reasoning effort %q invalid (high|max)", effort)
	}
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	body := wireRequest{
		Model: Model, Messages: req.Messages, ReasoningEffort: effort,
		MaxTokens: req.MaxTokens, PromptCacheKey: req.PromptCacheKey,
		Stream: true, StreamOptions: &streamOptions{IncludeUsage: true},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for try := 0; try < c.maxTries; try++ {
		resp, retryAfter, err := c.once(ctx, raw)
		if err == nil {
			return resp, nil
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Retryable() {
			lastErr = err
			wait := c.backoff * time.Duration(try+1)
			if retryAfter > 0 {
				wait = retryAfter
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return nil, err
	}
	return nil, lastErr
}

func (c *Client) once(ctx context.Context, body []byte) (*Response, time.Duration, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %s", ErrOutcomeUnknown, c.Redact(err.Error()))
	}
	defer resp.Body.Close()

	var retryAfter time.Duration
	if s := resp.Header.Get("Retry-After"); s != "" {
		if secs, perr := strconv.Atoi(strings.TrimSpace(s)); perr == nil && secs >= 0 {
			retryAfter = time.Duration(secs) * time.Second
		} else if when, terr := http.ParseTime(s); terr == nil {
			if d := time.Until(when); d > 0 {
				retryAfter = d
			}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var wr wireResponse
		_ = json.Unmarshal(payload, &wr)
		code := ""
		msg := strings.TrimSpace(string(payload))
		if wr.Error != nil {
			code = wr.Error.Code
			msg = wr.Error.Message
		}
		return nil, retryAfter, &APIError{Status: resp.StatusCode, Code: code, Message: c.Redact(msg)}
	}

	var timedOut atomic.Bool
	stream := io.Reader(resp.Body)
	if c.idleTimeout > 0 {
		timer := time.AfterFunc(c.idleTimeout, func() {
			timedOut.Store(true)
			cancel()
		})
		defer timer.Stop()
		stream = &idleReader{r: stream, timer: timer, d: c.idleTimeout}
	}
	out, err := c.readStream(stream, &timedOut)
	return out, 0, err
}

// readStream assembles one SSE completion. Events follow the SSE spec: one
// or more data: lines joined by newlines, dispatched on a blank line. Any
// failure once the stream has started is ambiguous (ErrOutcomeUnknown).
// Usage is expected before [DONE], as in the OpenAI-compatible stream.
func (c *Client) readStream(r io.Reader, timedOut *atomic.Bool) (*Response, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	var (
		out     Response
		content strings.Builder
		event   strings.Builder
		done    bool
	)
	dispatch := func(payload string) error {
		payload = strings.TrimSpace(payload)
		if payload == "" {
			return nil
		}
		if payload == "[DONE]" {
			done = true
			return nil
		}
		var chunk wireChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return fmt.Errorf("%w: malformed stream chunk: %v", ErrOutcomeUnknown, c.Redact(err.Error()))
		}
		if chunk.Error != nil {
			return &APIError{Code: chunk.Error.Code, Message: c.Redact(chunk.Error.Message)}
		}
		if chunk.ID != "" && out.ID == "" {
			out.ID = chunk.ID
		}
		if chunk.Model != "" {
			out.Model = chunk.Model
		}
		for _, ch := range chunk.Choices {
			content.WriteString(ch.Delta.Content)
			if ch.FinishReason != "" {
				out.FinishReason = ch.FinishReason
			}
		}
		if chunk.Usage != nil {
			out.Usage = *chunk.Usage
		}
		return nil
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			if event.Len() > 0 {
				if err := dispatch(event.String()); err != nil {
					return nil, err
				}
				event.Reset()
			}
			if done {
				break
			}
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue // comment, event: or id: field
		}
		if event.Len() > 0 {
			event.WriteString("\n")
		}
		event.WriteString(strings.TrimPrefix(line, "data:"))
	}
	// Be lenient about a final event without its terminating blank line.
	if !done && event.Len() > 0 {
		if err := dispatch(event.String()); err != nil {
			return nil, err
		}
	}
	if done {
		out.Content = content.String()
		return &out, nil
	}
	if err := sc.Err(); err != nil {
		if timedOut != nil && timedOut.Load() {
			return nil, fmt.Errorf("%w: no data for %s", ErrOutcomeUnknown, c.idleTimeout)
		}
		return nil, fmt.Errorf("%w: %s", ErrOutcomeUnknown, c.Redact(err.Error()))
	}
	return nil, fmt.Errorf("%w: stream ended before [DONE]", ErrOutcomeUnknown)
}

// idleReader resets the no-progress watchdog on every successful read.
type idleReader struct {
	r     io.Reader
	timer *time.Timer
	d     time.Duration
}

func (ir *idleReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.timer.Reset(ir.d)
	}
	return n, err
}
