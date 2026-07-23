package main

import (
	"math"
	"strings"
)

// nanoUSD-based integer cost computation to bound floating point error.
// Prices are configured as USD per 1,000,000 tokens.
//
// costNanoUSD = tokens * pricePerMillionUSD * 1e9 / 1e6
//
//	= tokens * pricePerMillionNano / 1e6
const nanoPerUSD = 1_000_000_000

// computeCostUSD returns the estimated USD cost for one event using integer
// nano-USD arithmetic internally, then converts once to float64 for storage.
func computeCostUSD(inputTokens, outputTokens int64, rule pricingRule) float64 {
	inputNano := tokensCostNano(inputTokens, rule.InputPricePerMillion)
	outputNano := tokensCostNano(outputTokens, rule.OutputPricePerMillion)
	return float64(inputNano+outputNano) / nanoPerUSD
}

// tokensCostNano converts a token count and a USD-per-million price into
// nano-USD. The price is converted to integer nano-USD-per-million first so
// repeated accumulation does not compound float error.
func tokensCostNano(tokens int64, pricePerMillionUSD float64) int64 {
	if tokens <= 0 || pricePerMillionUSD <= 0 || math.IsNaN(pricePerMillionUSD) || math.IsInf(pricePerMillionUSD, 0) {
		return 0
	}
	pricePerMillionNano := int64(math.Round(pricePerMillionUSD * nanoPerUSD))
	// tokens * pricePerMillionNano may overflow for absurd values; clamp.
	if pricePerMillionNano > 0 && tokens > math.MaxInt64/pricePerMillionNano {
		return math.MaxInt64 / 1_000_000
	}
	return tokens * pricePerMillionNano / 1_000_000
}

// ---- built-in default pricing ----

// builtinPrice holds default USD-per-1M-token prices for well-known models.
// These seed pricing_rules automatically the first time a matching model is
// observed, so administrators do not have to enter prices by hand. A manually
// saved rule always takes precedence (auto-registration only happens when the
// model has no rule at all).
type builtinPrice struct {
	Input  float64
	Output float64
}

// builtinPricingTable maps normalized model-name prefixes to default prices.
// Longest prefix wins. Prices are published list prices (USD per 1M tokens).
var builtinPricingTable = map[string]builtinPrice{
	// Anthropic Claude
	"claude-opus-4":     {15, 75},
	"claude-4-opus":     {15, 75},
	"claude-3-opus":     {15, 75},
	"claude-sonnet-4":   {3, 15},
	"claude-4-sonnet":   {3, 15},
	"claude-3-7-sonnet": {3, 15},
	"claude-3-5-sonnet": {3, 15},
	"claude-3-sonnet":   {3, 15},
	"claude-haiku-4":    {1, 5},
	"claude-3-5-haiku":  {0.8, 4},
	"claude-3-haiku":    {0.25, 1.25},
	// OpenAI GPT / o-series
	"gpt-5.1-codex": {1.25, 10},
	"gpt-5.1":       {1.25, 10},
	"gpt-5-codex":   {1.25, 10},
	"gpt-5-mini":    {0.25, 2},
	"gpt-5-nano":    {0.05, 0.4},
	"gpt-5":         {1.25, 10},
	"gpt-4.1-mini":  {0.4, 1.6},
	"gpt-4.1-nano":  {0.1, 0.4},
	"gpt-4.1":       {2, 8},
	"gpt-4o-mini":   {0.15, 0.6},
	"gpt-4o":        {2.5, 10},
	"o3-mini":       {1.1, 4.4},
	"o3-pro":        {20, 80},
	"o3":            {2, 8},
	"o4-mini":       {1.1, 4.4},
	"codex-mini":    {1.5, 6},
	// Google Gemini
	"gemini-3-pro":          {2, 12},
	"gemini-3-flash":        {0.3, 2.5},
	"gemini-2.5-pro":        {1.25, 10},
	"gemini-2.5-flash-lite": {0.1, 0.4},
	"gemini-2.5-flash":      {0.3, 2.5},
	"gemini-2.0-flash-lite": {0.075, 0.3},
	"gemini-2.0-flash":      {0.1, 0.4},
	// xAI Grok
	"grok-code-fast": {0.2, 1.5},
	"grok-4-fast":    {0.2, 0.5},
	"grok-4":         {3, 15},
	"grok-3-mini":    {0.3, 0.5},
	"grok-3":         {3, 15},
	// Moonshot Kimi
	"kimi-k2":     {0.6, 2.5},
	"kimi-latest": {0.6, 2.5},
	// DeepSeek
	"deepseek-chat":     {0.27, 1.1},
	"deepseek-reasoner": {0.55, 2.19},
	// Alibaba Qwen
	"qwen3-coder": {0.3, 1.5},
	"qwen-max":    {1.6, 6.4},
	"qwen-plus":   {0.4, 1.2},
}

// lookupBuiltinPricing resolves a default price for a raw model name using
// longest-prefix matching on the normalized name. Returns false when no
// builtin entry applies.
func lookupBuiltinPricing(model string) (builtinPrice, bool) {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if normalized == "" {
		return builtinPrice{}, false
	}
	// Strip a provider prefix like "openai/" or "anthropic/".
	if idx := strings.LastIndex(normalized, "/"); idx >= 0 {
		normalized = normalized[idx+1:]
	}
	bestLen := 0
	var best builtinPrice
	for prefix, price := range builtinPricingTable {
		if strings.HasPrefix(normalized, prefix) && len(prefix) > bestLen {
			bestLen = len(prefix)
			best = price
		}
	}
	return best, bestLen > 0
}
