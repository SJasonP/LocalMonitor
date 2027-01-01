package aiusage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const ModelsDevURL = "https://models.dev/api.json"

// ModelRate holds public API reference pricing in USD per 1,000,000 tokens.
type ModelRate struct {
	InputPer1M      float64 `json:"input_per_1m"`
	CachedPer1M     float64 `json:"cached_per_1m"`
	CacheWritePer1M float64 `json:"cache_write_per_1m"`
	OutputPer1M     float64 `json:"output_per_1m"`
}

type SyncedPrice struct {
	Rate           ModelRate
	SourceProvider string
}

type PricingMeta struct {
	SourceURL    string `json:"source_url"`
	ModelCount   int    `json:"model_count"`
	LastSyncedAt string `json:"last_synced_at"`
	LastError    string `json:"last_error"`
}

// LookupRate maps a model identifier to an estimated built-in fallback rate card.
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
	case strings.Contains(m, "gpt-5"), strings.Contains(m, "codex"), strings.Contains(m, "gpt-4"), strings.Contains(m, "gpt-"):
		return ModelRate{InputPer1M: 1.25, CachedPer1M: 0.125, CacheWritePer1M: 1.25, OutputPer1M: 10.00}

	// Gemini family
	case strings.Contains(m, "flash-lite"):
		return ModelRate{InputPer1M: 0.10, CachedPer1M: 0.025, CacheWritePer1M: 0.10, OutputPer1M: 0.40}
	case strings.Contains(m, "flash"):
		return ModelRate{InputPer1M: 0.30, CachedPer1M: 0.075, CacheWritePer1M: 0.30, OutputPer1M: 2.50}
	case strings.Contains(m, "pro"), strings.Contains(m, "gemini"):
		return ModelRate{InputPer1M: 1.25, CachedPer1M: 0.3125, CacheWritePer1M: 1.25, OutputPer1M: 10.00}

	default:
		return ModelRate{InputPer1M: 1.25, CachedPer1M: 0.125, CacheWritePer1M: 1.25, OutputPer1M: 10.00}
	}
}

// EstimateCostUSD calculates equivalent public API cost for one step's token counts using fallback rates.
func EstimateCostUSD(model string, uncachedIn, cachedIn, cacheWrite, out int64) float64 {
	return calcCost(LookupRate(model), uncachedIn, cachedIn, cacheWrite, out)
}

func calcCost(r ModelRate, uncachedIn, cachedIn, cacheWrite, out int64) float64 {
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
	return (float64(uncachedIn)*r.InputPer1M +
		float64(cachedIn)*r.CachedPer1M +
		float64(cacheWrite)*r.CacheWritePer1M +
		float64(out)*r.OutputPer1M) / 1_000_000.0
}

func calcCacheSaved(r ModelRate, cachedIn int64) float64 {
	if cachedIn <= 0 {
		return 0
	}
	diff := r.InputPer1M - r.CachedPer1M
	if diff <= 0 {
		return 0
	}
	return float64(cachedIn) * diff / 1_000_000.0
}

var (
	dateSuffixDashRe = regexp.MustCompile(`-\d{4}-\d{2}-\d{2}$`)
	dateSuffixRawRe  = regexp.MustCompile(`-\d{8}$`)
	modelPrefixes    = []string{"openai/", "anthropic/", "google/", "models/"}
	canonicalProvs   = map[string]int{"openai": 3, "anthropic": 3, "google": 3, "deepseek": 2, "xai": 2}
)

func normalizeModelID(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, p := range modelPrefixes {
		m = strings.TrimPrefix(m, p)
	}
	m = dateSuffixDashRe.ReplaceAllString(m, "")
	m = dateSuffixRawRe.ReplaceAllString(m, "")
	return m
}

// PriceBook caches synced public model pricing in memory and falls back to built-in estimates.
type PriceBook struct {
	mu    sync.RWMutex
	rates map[string]ModelRate
}

func NewPriceBook(store *Store) *PriceBook {
	pb := &PriceBook{rates: make(map[string]ModelRate)}
	if store != nil {
		if loaded, err := store.LoadModelPrices(); err == nil && len(loaded) > 0 {
			pb.rates = loaded
		}
	}
	return pb
}

func (pb *PriceBook) SetRates(prices map[string]SyncedPrice) {
	next := make(map[string]ModelRate, len(prices))
	for k, sp := range prices {
		next[k] = sp.Rate
	}
	pb.mu.Lock()
	pb.rates = next
	pb.mu.Unlock()
}

func (pb *PriceBook) Lookup(model string) ModelRate {
	if pb == nil {
		return LookupRate(model)
	}
	raw := strings.ToLower(strings.TrimSpace(model))
	norm := normalizeModelID(raw)

	pb.mu.RLock()
	defer pb.mu.RUnlock()

	if len(pb.rates) == 0 {
		return LookupRate(model)
	}
	if r, ok := pb.rates[raw]; ok {
		return r
	}
	if norm != raw {
		if r, ok := pb.rates[norm]; ok {
			return r
		}
	}
	// Longest prefix match (e.g., "gpt-5.4-pro" matches "gpt-5.4-pro-2026").
	var bestLen int
	var bestRate ModelRate
	for id, r := range pb.rates {
		if len(id) >= 5 && strings.HasPrefix(norm, id) && len(id) > bestLen {
			bestLen = len(id)
			bestRate = r
		}
	}
	if bestLen > 0 {
		return bestRate
	}
	return LookupRate(model)
}

func (pb *PriceBook) EstimateCost(model string, uncachedIn, cachedIn, cacheWrite, out int64) float64 {
	return calcCost(pb.Lookup(model), uncachedIn, cachedIn, cacheWrite, out)
}

func (pb *PriceBook) EstimateCacheSaved(model string, cachedIn int64) float64 {
	return calcCacheSaved(pb.Lookup(model), cachedIn)
}

type modelsDevProvider struct {
	Models map[string]struct {
		Cost *struct {
			Input      float64 `json:"input"`
			Output     float64 `json:"output"`
			CacheRead  float64 `json:"cache_read"`
			CacheWrite float64 `json:"cache_write"`
		} `json:"cost"`
	} `json:"models"`
}

func ParseModelsDevJSON(raw []byte) (map[string]SyncedPrice, error) {
	var catalog map[string]modelsDevProvider
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, err
	}
	out := make(map[string]SyncedPrice)
	priorities := make(map[string]int)

	for provID, prov := range catalog {
		pKey := strings.ToLower(strings.TrimSpace(provID))
		prio := canonicalProvs[pKey]
		for modelID, entry := range prov.Models {
			if entry.Cost == nil {
				continue
			}
			in := entry.Cost.Input
			outRate := entry.Cost.Output
			if in <= 0 && outRate <= 0 {
				continue
			}
			cached := entry.Cost.CacheRead
			if cached <= 0 && in > 0 {
				cached = in * 0.25
			}
			cacheWrite := entry.Cost.CacheWrite
			if cacheWrite <= 0 {
				cacheWrite = in
			}
			rate := ModelRate{
				InputPer1M:      in,
				CachedPer1M:     cached,
				CacheWritePer1M: cacheWrite,
				OutputPer1M:     outRate,
			}

			key := strings.ToLower(strings.TrimSpace(modelID))
			if key == "" {
				continue
			}
			if prevPrio, exists := priorities[key]; !exists || prio > prevPrio {
				out[key] = SyncedPrice{Rate: rate, SourceProvider: pKey}
				priorities[key] = prio
			}
			norm := normalizeModelID(key)
			if norm != "" && norm != key {
				if prevPrio, exists := priorities[norm]; !exists || prio > prevPrio {
					out[norm] = SyncedPrice{Rate: rate, SourceProvider: pKey}
					priorities[norm] = prio
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未从价格源解析到有效模型单价")
	}
	return out, nil
}

func (pb *PriceBook) SyncFromURL(ctx context.Context, store *Store, url string) (PricingMeta, error) {
	if strings.TrimSpace(url) == "" {
		url = ModelsDevURL
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		if store != nil {
			store.RecordPricingError(url, err.Error())
		}
		return PricingMeta{SourceURL: url, LastError: err.Error()}, err
	}
	req.Header.Set("User-Agent", "LocalMonitor/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if store != nil {
			store.RecordPricingError(url, err.Error())
		}
		return PricingMeta{SourceURL: url, LastError: err.Error()}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		err = fmt.Errorf("HTTP %d", resp.StatusCode)
		if store != nil {
			store.RecordPricingError(url, err.Error())
		}
		return PricingMeta{SourceURL: url, LastError: err.Error()}, err
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 24*1024*1024))
	if err != nil {
		if store != nil {
			store.RecordPricingError(url, err.Error())
		}
		return PricingMeta{SourceURL: url, LastError: err.Error()}, err
	}

	prices, err := ParseModelsDevJSON(raw)
	if err != nil {
		if store != nil {
			store.RecordPricingError(url, err.Error())
		}
		return PricingMeta{SourceURL: url, LastError: err.Error()}, err
	}

	pb.SetRates(prices)
	if store != nil {
		if err := store.SaveModelPrices(url, prices); err != nil {
			return PricingMeta{SourceURL: url, ModelCount: len(prices), LastError: err.Error()}, err
		}
		return store.GetPricingMeta(), nil
	}
	return PricingMeta{
		SourceURL:    url,
		ModelCount:   len(prices),
		LastSyncedAt: time.Now().Format(time.RFC3339),
	}, nil
}
