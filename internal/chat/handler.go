package chat

// HTTP contract: one synchronous JSON chat endpoint plus health. The browser
// is unprivileged; every limit is enforced here.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/PithomLabs/corpus-chat/internal/subq"
)

// MaxBodyBytes bounds one API request body.
const MaxBodyBytes = 256 << 10

// Handler serves the chat API.
type Handler struct {
	Service      *Service
	CorpusDigest string
	SourceCommit string
	Limiter      *Limiter
}

// Routes returns the API mux (the UI is served separately).
func (h *Handler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/chat", h.Chat)
	mux.HandleFunc("GET /healthz", h.Health)
	return mux
}

type chatRequest struct {
	Messages []Message `json:"messages"`
}

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, msg, requestID string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{Error: errorDetail{Code: code, Message: msg, RequestID: requestID}})
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req-fallback"
	}
	return "req-" + hex.EncodeToString(b[:])
}

// Chat handles POST /api/chat.
func (h *Handler) Chat(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	requestID := newRequestID()
	if h.Limiter != nil && !h.Limiter.Allow() {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests; try again shortly", requestID)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req chatRequest
	if err := dec.Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "request body is too large", requestID)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "malformed JSON request", requestID)
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request", "exactly one JSON value is required", requestID)
		return
	}
	reply, usage, err := h.Service.Reply(r.Context(), req.Messages)
	if err != nil {
		status, code, msg := 502, "upstream_error", "the model provider failed; see the server log with request id"
		switch {
		case errors.Is(err, ErrInvalid):
			status, code, msg = http.StatusBadRequest, "invalid_request", err.Error()
		case errors.Is(err, ErrNotConfigured):
			status, code, msg = http.StatusServiceUnavailable, "not_configured", "SUBQ_API_KEY is not configured on the server"
		case errors.Is(err, ErrOutcomeUnknown):
			status, code, msg = http.StatusGatewayTimeout, "outcome_unknown", "the provider outcome is unknown; it was not retried"
		}
		slog.Warn("chat request failed", "request_id", requestID, "status", status, "code", code,
			"duration_ms", time.Since(started).Milliseconds())
		writeError(w, status, code, msg, requestID)
		return
	}
	cost := CostUSD(usage)
	slog.Info("chat request", "request_id", requestID, "status", http.StatusOK,
		"duration_ms", time.Since(started).Milliseconds(),
		"prompt_tokens", usage.PromptTokens, "cached_tokens", usage.CachedTokens,
		"completion_tokens", usage.CompletionTokens, "cost_usd", cost)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"reply": reply, "model": subq.Model, "usage": usage, "cost_usd": cost,
	})
}

// Health reports configuration identity without secrets.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	configured := h.Service != nil && h.Service.Model != nil
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": "ok", "model_configured": configured,
		"source_commit": h.SourceCommit, "corpus_digest": h.CorpusDigest,
	})
}

// Limiter is a token bucket protecting the owner's SubQ quota.
type Limiter struct {
	mu     sync.Mutex
	tokens float64
	burst  float64
	rate   float64 // tokens per second
	last   time.Time
}

// NewLimiter allows perMinute sustained requests with the given burst.
func NewLimiter(perMinute, burst int) *Limiter {
	if perMinute <= 0 {
		perMinute = 6
	}
	if burst <= 0 {
		burst = 3
	}
	return &Limiter{tokens: float64(burst), burst: float64(burst), rate: float64(perMinute) / 60, last: time.Now()}
}

// Allow consumes one token when available.
func (l *Limiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.tokens += now.Sub(l.last).Seconds() * l.rate
	if l.tokens > l.burst {
		l.tokens = l.burst
	}
	l.last = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}
