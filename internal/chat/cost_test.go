package chat

import (
	"math"
	"testing"

	"github.com/PithomLabs/corpus-chat/internal/subq"
)

func TestCostUSD(t *testing.T) {
	cases := []struct {
		name string
		u    *subq.Usage
		want float64
	}{
		{"nil", nil, 0},
		{"uncached input", &subq.Usage{PromptTokens: 1_000_000}, 0.10},
		{"cached input", &subq.Usage{PromptTokens: 1_000_000, CachedTokens: 1_000_000}, 0.01},
		{"output", &subq.Usage{CompletionTokens: 1_000_000}, 0.50},
		{"seed measurement", &subq.Usage{PromptTokens: 2_156_350, CompletionTokens: 528}, 0.215899},
		{"seed cached", &subq.Usage{PromptTokens: 2_156_350, CachedTokens: 2_156_350, CompletionTokens: 528}, 0.0218275},
		{"cached exceeds prompt", &subq.Usage{PromptTokens: 10, CachedTokens: 20}, 1e-7},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CostUSD(tc.u); math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("CostUSD = %v, want %v", got, tc.want)
			}
		})
	}
}
