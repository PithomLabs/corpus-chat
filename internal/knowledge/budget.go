package knowledge

// Budget refusal: a corpus that cannot fit the shared context window is
// refused before startup. Nothing is ever truncated to make it fit.

import (
	"fmt"
	"sort"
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
}

// Error renders a user-facing summary.
func (e *BudgetExceeded) Error() string {
	var b []byte
	b = append(b, []byte(fmt.Sprintf("  conservative estimate : %d tokens\n", e.Estimate))...)
	b = append(b, []byte(fmt.Sprintf("  prompt budget         : %d tokens (+%d reserved completion)\n", e.MaxPrompt, e.Reserve))...)
	b = append(b, []byte(fmt.Sprintf("  included              : %d files, %d bytes\n", e.Files, e.Bytes))...)
	if len(e.Largest) > 0 {
		b = append(b, []byte("  largest sources:\n")...)
		for _, s := range e.Largest {
			b = append(b, []byte(fmt.Sprintf("    %-40s %.1f MB\n", s.Path, float64(s.Bytes)/(1<<20)))...)
		}
	}
	return string(b)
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
		Largest: c.LargestSources(5),
	}
}
