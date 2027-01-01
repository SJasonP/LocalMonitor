package aiusage

import "strings"

// ModelRate holds public API reference pricing in USD per 1,000,000 tokens.
type ModelRate struct {
	InputPer1M      float64
	CachedPer1M     float64
	CacheWritePer1M float64
	OutputPer1M     float64
}

// LookupRate maps a model identifier to an estimated public API rate card.
func LookupRate(model string) ModelRate {
	m := strings.ToLower(strings.TrimSpace(model))

	switch {
	// Claude family
	case strings.Contains(m, "opus"):
		return ModelRate{InputPer1M: 15.00, CachedPer1M: 1.50, CacheWritePer1M: 18.75, OutputPer1M: 75.00}
	case strings.Contains(m, "haiku"):
		return ModelRate{InputPer1M: 0.80, CachedPer1M: 0.08, CacheWritePer1M: 1.00, OutputPer1M: 4.00}
	case strings.Contains(m, "sonnet"), strings.Contains(m, "claude"):
		return ModelRate{InputPer1M: 3.00, CachedPer1M: 0.30, CacheWritePer1M: 3.75, OutputPer1M: 15.00}

	// OpenAI / Codex family
	case strings.Contains(m, "o4-mini"), strings.Contains(m, "mini"):
		return ModelRate{InputPer1M: 0.40, CachedPer1M: 0.10, CacheWritePer1M: 0.40, OutputPer1M: 1.60}
	case strings.Contains(m, "o3"):
		return ModelRate{InputPer1M: 2.00, CachedPer1M: 0.50, CacheWritePer1M: 2.00, OutputPer1M: 8.00}
	case strings.Contains(m, "gpt-6"), strings.Contains(m, "gpt-5"), strings.Contains(m, "codex"), strings.Contains(m, "gpt-4"):
		return ModelRate{InputPer1M: 1.25, CachedPer1M: 0.125, CacheWritePer1M: 1.25, OutputPer1M: 10.00}

	// Gemini / Antigravity family
	case strings.Contains(m, "flash-lite"), strings.Contains(m, "helium"):
		return ModelRate{InputPer1M: 0.10, CachedPer1M: 0.025, CacheWritePer1M: 0.10, OutputPer1M: 0.40}
	case strings.Contains(m, "flash"), strings.Contains(m, "carbon"):
		return ModelRate{InputPer1M: 0.30, CachedPer1M: 0.075, CacheWritePer1M: 0.30, OutputPer1M: 2.50}
	case strings.Contains(m, "neon"), strings.Contains(m, "pro"), strings.Contains(m, "gemini"):
		return ModelRate{InputPer1M: 1.25, CachedPer1M: 0.3125, CacheWritePer1M: 1.25, OutputPer1M: 10.00}

	default:
		return ModelRate{InputPer1M: 1.25, CachedPer1M: 0.125, CacheWritePer1M: 1.25, OutputPer1M: 10.00}
	}
}

// EstimateCostUSD calculates equivalent public API cost for one step's token counts.
func EstimateCostUSD(model string, uncachedIn, cachedIn, cacheWrite, out int64) float64 {
	if uncachedIn < 0 {
		uncachedIn = 0
	}
	if cachedIn < 0 {
		cachedIn = 0
	}
	if cacheWrite < 0 {
		cacheWrite = 0
	}
	if out < 0 {
		out = 0
	}
	r := LookupRate(model)
	return (float64(uncachedIn)*r.InputPer1M +
		float64(cachedIn)*r.CachedPer1M +
		float64(cacheWrite)*r.CacheWritePer1M +
		float64(out)*r.OutputPer1M) / 1_000_000.0
}
