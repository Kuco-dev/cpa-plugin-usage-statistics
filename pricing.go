package main

import "math"

// nanoUSD-based integer cost computation to bound floating point error.
// Prices are configured as USD per 1,000,000 tokens.
//
// costNanoUSD = tokens * pricePerMillionUSD * 1e9 / 1e6
//             = tokens * pricePerMillionNano / 1e6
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
