// Command app serves Corpus Chat locally: one Go process, one loopback HTTP
// listener, a complete text corpus and a server-side SubQ key.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/PithomLabs/corpus-chat/internal/chat"
	"github.com/PithomLabs/corpus-chat/internal/knowledge"
	"github.com/PithomLabs/corpus-chat/internal/subq"
	"github.com/PithomLabs/corpus-chat/web"
)

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	addr := flag.String("addr", envOr("CORPUS_CHAT_ADDR", "127.0.0.1:8088"), "listen address (loopback only in v1)")
	input := flag.String("input", envOr("CORPUS_CHAT_INPUT", ""), "corpus input: artifact dir or source folder (auto-detected; defaults to the current directory)")
	sourceDir := flag.String("source-dir", envOr("CORPUS_CHAT_SOURCE_DIR", ""), "explicit source folder override")
	corpusDir := flag.String("corpus-dir", envOr("CORPUS_CHAT_CORPUS_DIR", ""), "explicit corpus path override: artifact dir or source folder (auto-detected)")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))

	// V1 is local-only: never expose the owner's SubQ quota on a public bind.
	if err := validateListenAddr(*addr); err != nil {
		slog.Error("invalid listen address", "addr", *addr, "error", err)
		os.Exit(1)
	}
	path, forceFolder := resolveInput(*sourceDir, *corpusDir, *input)
	var corpus *knowledge.Corpus
	var mode string
	var err error
	if forceFolder {
		mode = knowledge.ModeFolder
		corpus, err = knowledge.Build(path, 0)
	} else {
		corpus, mode, err = knowledge.Open(path, 0)
	}
	if err != nil {
		slog.Error("open corpus", "input", path, "error", err)
		os.Exit(1)
	}
	if eerr := corpus.EmptyError(); eerr != nil {
		fmt.Fprintf(os.Stderr, "corpus-chat: refusing to start: no files were ingested from %s.\n\n%s\nPoint --input at a folder containing text files, or split large files so each one fits the per-file cap.\n", corpus.Dir, eerr)
		os.Exit(2)
	}
	if berr := corpus.BudgetError(); berr != nil {
		fmt.Fprintf(os.Stderr, "corpus-chat: refusing to start: the corpus at %s does not fit the SubQ context window.\n\n%s\n", corpus.Dir, berr)
		fmt.Fprintln(os.Stderr, "Nothing was truncated. Point --input at a smaller folder (for example one subdirectory),")
		fmt.Fprintln(os.Stderr, "remove generated or archived material, or use a prebuilt artifact directory.")
		os.Exit(2)
	}
	slog.Info("corpus ready", "mode", mode, "dir", corpus.Dir,
		"files", corpus.Report.Files, "bytes", corpus.Report.Bytes,
		"estimate_tokens", corpus.Report.Estimate.Tokens, "excluded", len(corpus.Records.Excluded),
		"corpus_digest", corpus.Manifest.CorpusDigest,
		"source_commit", corpus.Manifest.FrameworkCommit)
	if len(corpus.Records.Excluded) > 0 {
		slog.Warn("corpus exclusions", "summary", knowledge.ExclusionSummary(corpus.Records.Excluded))
	}
	svc := &chat.Service{
		Corpus:             corpus,
		MaxPromptTokens:    corpus.Report.Budget.MaxPromptTokens,
		ReservedCompletion: corpus.Report.Budget.ReservedCompletionTokens,
	}
	if client, kerr := subq.NewFromEnv(); kerr != nil {
		slog.Warn("SubQ not configured; chat will return 503", "error", kerr)
	} else {
		svc.Model = client
	}
	h := &chat.Handler{
		Service: svc, CorpusDigest: corpus.Manifest.CorpusDigest,
		SourceCommit: corpus.Manifest.FrameworkCommit, Limiter: chat.NewLimiter(6, 3),
	}

	root := http.NewServeMux()
	root.HandleFunc("POST /api/chat", h.Chat)
	root.HandleFunc("GET /healthz", h.Health)
	root.Handle("/", http.FileServer(http.FS(web.FS)))

	srv := &http.Server{
		Addr: *addr, Handler: secureHeaders(root),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		// A consultation can take minutes; the SubQ client enforces its own
		// timeout and idle bound, so no server write deadline is imposed.
		WriteTimeout: 0,
		IdleTimeout:  2 * time.Minute,
	}
	go func() {
		slog.Info("corpus-chat listening", "addr", *addr,
			"source_commit", corpus.Manifest.FrameworkCommit,
			"corpus_digest", corpus.Manifest.CorpusDigest,
			"model_configured", svc.Model != nil)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("serve", "error", err)
			os.Exit(1)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
}

// secureHeaders sets a same-origin CSP and safe defaults.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// validateListenAddr enforces the loopback-only rule.
func validateListenAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("refusing non-loopback bind: v1 is local-only")
	}
	return nil
}

// resolveInput applies the documented precedence: SOURCE_DIR > CORPUS_DIR >
// INPUT > current directory. forceFolder is true only for SOURCE_DIR.
func resolveInput(sourceDir, corpusDir, input string) (path string, forceFolder bool) {
	switch {
	case sourceDir != "":
		return sourceDir, true
	case corpusDir != "":
		return corpusDir, false
	case input != "":
		return input, false
	default:
		return ".", false
	}
}
