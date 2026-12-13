package knowledge

// Startup refusals: a corpus that cannot fit the shared context window is
// refused before startup, as is a corpus with no ingested files.
// Nothing is ever truncated to make it fit.

import (
	"fmt"
	"sort"
	"strings"
)

// SharedWindow is the documented Savant context window (input+output).
const SharedWindow = 4_000_000

// SourceSize is one source path with its byte count.
type SourceSize struct {
	Path  string
	Bytes int64
}

// BudgetExceeded describes an over-budget corpus.
type BudgetExceeded struct {
	Estimate  int
	MaxPrompt int
	Reserve   int
	Files     int
	Bytes     int64
	Largest   []SourceSize
	Excluded  []Exclusion
}

// Error renders a user-facing summary.
func (e *BudgetExceeded) Error() string {
	var b []byte
	b = append(b, []byte(fmt.Sprintf("  conservative estimate : %d tokens\n", e.Estimate))...)
	b = append(b, []byte(fmt.Sprintf("  prompt budget         : %d tokens (+%d reserved completion)\n", e.MaxPrompt, e.Reserve))...)
	b = append(b, []byte(fmt.Sprintf("  included              : %d files, %d bytes\n", e.Files, e.Bytes))...)
	if len(e.Excluded) > 0 {
		b = append(b, []byte(fmt.Sprintf("  excluded              : %s\n", ExclusionSummary(e.Excluded)))...)
	}
	if len(e.Largest) > 0 {
		b = append(b, []byte("  largest sources:\n")...)
		for _, s := range e.Largest {
			b = append(b, []byte(fmt.Sprintf("    %-40s %.1f MB\n", s.Path, float64(s.Bytes)/(1<<20)))...)
		}
	}
	return string(b)
}

// EmptyCorpus describes a corpus where every path was excluded, so the
// pack holds only its header. Serving it would let the model answer from
// no evidence at all, so startup refuses instead.
type EmptyCorpus struct {
	Dir      string
	Excluded []Exclusion
}

// Error renders the excluded paths and reasons, capped at ten lines.
func (e *EmptyCorpus) Error() string {
	var b []byte
	b = append(b, []byte("  ingested              : 0 files\n")...)
	b = append(b, []byte(fmt.Sprintf("  excluded              : %d path(s)\n", len(e.Excluded)))...)
	const shown = 10
	for i, ex := range e.Excluded {
		if i >= shown {
			b = append(b, []byte(fmt.Sprintf("    ... and %d more\n", len(e.Excluded)-shown))...)
			break
		}
		b = append(b, []byte(fmt.Sprintf("    - %s: %s\n", ex.Path, ex.Reason))...)
	}
	return string(b)
}

// ExclusionSummary renders a one-line count total with per-reason counts,
// reasons sorted for determinism.
func ExclusionSummary(excluded []Exclusion) string {
	counts := map[string]int{}
	for _, ex := range excluded {
		counts[ex.Reason]++
	}
	reasons := make([]string, 0, len(counts))
	for r := range counts {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	parts := make([]string, 0, len(reasons))
	for _, r := range reasons {
		parts = append(parts, fmt.Sprintf("%d %s", counts[r], r))
	}
	return fmt.Sprintf("%d excluded (%s)", len(excluded), strings.Join(parts, "; "))
}

// EmptyError returns nil when the corpus holds at least one ingested file,
// otherwise the reason it must not be served.
func (c *Corpus) EmptyError() error {
	if c == nil {
		return fmt.Errorf("no corpus")
	}
	if c.Report.Files > 0 {
		return nil
	}
	return &EmptyCorpus{Dir: c.Dir, Excluded: c.Records.Excluded}
}

// LargestSources returns the n largest included sources.
func (c *Corpus) LargestSources(n int) []SourceSize {
	out := make([]SourceSize, 0, len(c.Records.Records))
	for _, r := range c.Records.Records {
		out = append(out, SourceSize{Path: r.Path, Bytes: r.Bytes})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Path < out[j].Path
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// BudgetError returns nil when the corpus fits the shared window, otherwise
// the reason it cannot be consulted. It never alters the corpus.
func (c *Corpus) BudgetError() error {
	if c == nil {
		return fmt.Errorf("no corpus")
	}
	b := c.Report.Budget
	if b.MaxPromptTokens <= 0 {
		b = DefaultBudget()
	}
	if b.MaxPromptTokens+b.ReservedCompletionTokens > SharedWindow {
		return fmt.Errorf("invalid budget: prompt %d + completion reserve %d exceeds the %d shared window",
			b.MaxPromptTokens, b.ReservedCompletionTokens, SharedWindow)
	}
	if c.Report.Estimate.Tokens <= b.MaxPromptTokens {
		return nil
	}
	return &BudgetExceeded{
		Estimate: c.Report.Estimate.Tokens, MaxPrompt: b.MaxPromptTokens,
		Reserve: b.ReservedCompletionTokens, Files: c.Report.Files, Bytes: c.Report.Bytes,
		Largest: c.LargestSources(5), Excluded: c.Records.Excluded,
	}
}
