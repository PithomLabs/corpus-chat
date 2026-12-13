package chat

// Cost estimates from authoritative provider usage and SubQ Savant list
// pricing (subq.ai, 2026-12-13). Estimates only: the provider's invoice is
// the authority.

import "github.com/PithomLabs/corpus-chat/internal/subq"

// USD per million tokens.
const (
	PriceInputPerMTokUSD  = 0.10
	PriceCachedPerMTokUSD = 0.01
	PriceOutputPerMTokUSD = 0.50
)

// CostUSD estimates one request's cost from measured usage. Cached prompt
// tokens are billed at the cached rate; reasoning tokens count as output.
func CostUSD(u *subq.Usage) float64 {
	if u == nil {
		return 0
	}
	cached := u.CachedTokens
	if cached < 0 {
		cached = 0
	}
	if cached > u.PromptTokens {
		cached = u.PromptTokens
	}
	uncached := u.PromptTokens - cached
	return (float64(uncached)*PriceInputPerMTokUSD +
		float64(cached)*PriceCachedPerMTokUSD +
		float64(u.CompletionTokens)*PriceOutputPerMTokUSD) / 1_000_000
}
