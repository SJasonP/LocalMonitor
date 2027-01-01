package aiusage

import (
	"os"
	"sort"
	"sync"
	"time"
)

// MinuteActivity captures token & cost deltas for one session inside a single local minute ("YYYY-MM-DD HH:MM").
type MinuteActivity struct {
	Minute           string           `json:"minute"`
	Date             string           `json:"date"`
	InputTokens      int64            `json:"input_tokens"`
	CachedTokens     int64            `json:"cached_tokens"`
	CacheWriteTokens int64            `json:"cache_write_tokens"`
	OutputTokens     int64            `json:"output_tokens"`
	ReasoningTokens  int64            `json:"reasoning_tokens"`
	TotalTokens      int64            `json:"total_tokens"`
	CostUSD          float64          `json:"cost_usd"`
	Turns            int              `json:"turns"`
	ModelTokens      map[string]int64 `json:"-"`
	ModelCosts       map[string]float64 `json:"-"`
}

func newMinuteActivity(minute, date string) *MinuteActivity {
	return &MinuteActivity{
		Minute:      minute,
		Date:        date,
		ModelTokens: make(map[string]int64),
		ModelCosts:  make(map[string]float64),
	}
}

func (m *MinuteActivity) add(model string, uncachedIn, cachedIn, cacheWrite, out, reasoning int64, cost float64) {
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
	if reasoning < 0 {
		reasoning = 0
	}
	stepTotal := uncachedIn + cachedIn + cacheWrite + out
	m.InputTokens += uncachedIn
	m.CachedTokens += cachedIn
	m.CacheWriteTokens += cacheWrite
	m.OutputTokens += out
	m.ReasoningTokens += reasoning
	m.TotalTokens += stepTotal
	m.CostUSD += cost
	m.Turns++
	if model == "" {
		model = "unknown"
	}
	m.ModelTokens[model] += stepTotal
	m.ModelCosts[model] += cost
}

// SessionUsage represents one conversation/task session from Codex, Antigravity, or Claude Code.
type SessionUsage struct {
	Provider         string                     `json:"provider"`
	ProviderName     string                     `json:"provider_name"`
	SessionID        string                     `json:"session_id"`
	Title            string                     `json:"title"`
	Cwd              string                     `json:"cwd"`
	PrimaryModel     string                     `json:"primary_model"`
	Models           []string                   `json:"models"`
	StartedAt        string                     `json:"started_at"`
	UpdatedAt        string                     `json:"updated_at"`
	Turns            int                        `json:"turns"`
	InputTokens      int64                      `json:"input_tokens"`
	CachedTokens     int64                      `json:"cached_tokens"`
	CacheWriteTokens int64                      `json:"cache_write_tokens"`
	OutputTokens     int64                      `json:"output_tokens"`
	ReasoningTokens  int64                      `json:"reasoning_tokens"`
	TotalTokens      int64                      `json:"total_tokens"`
	CacheHitPct      float64                    `json:"cache_hit_pct"`
	EstimatedCostUSD float64                    `json:"estimated_cost_usd"`
	NetUploadBytes   int64                      `json:"net_upload_bytes"`
	NetDownloadBytes int64                      `json:"net_download_bytes"`
	NetTotalBytes    int64                      `json:"net_total_bytes"`
	NetAttribution   string                     `json:"net_attribution"` // "exact", "shared", "hourly", "none"
	ActiveMinutes    int                        `json:"active_minutes"`
	Minutes          map[string]*MinuteActivity `json:"-"`
	ModelTokens      map[string]int64           `json:"-"`
	ModelCosts       map[string]float64         `json:"-"`
}

// Provider scans local session logs for a single AI coding tool.
type Provider interface {
	ID() string
	Name() string
	Scan(since time.Time) ([]SessionUsage, error)
}

type parsedFile struct {
	Title     string
	Cwd       string
	StartedAt time.Time
	UpdatedAt time.Time
	Minutes   map[string]*MinuteActivity
}

type cacheEntry struct {
	size    int64
	modNano int64
	data    *parsedFile
}

type fileParseCache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
}

func newFileParseCache() *fileParseCache {
	return &fileParseCache{entries: make(map[string]cacheEntry)}
}

func (c *fileParseCache) getOrParse(path string, parseFn func(path string) (*parsedFile, error)) (*parsedFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	size := info.Size()
	modNano := info.ModTime().UnixNano()

	c.mu.RLock()
	entry, ok := c.entries[path]
	c.mu.RUnlock()
	if ok && entry.size == size && entry.modNano == modNano && entry.data != nil {
		return entry.data, nil
	}

	parsed, err := parseFn(path)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.entries[path] = cacheEntry{size: size, modNano: modNano, data: parsed}
	c.mu.Unlock()
	return parsed, nil
}

func parseTimestamp(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.In(time.Local), true
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.In(time.Local), true
	}
	return time.Time{}, false
}

// buildSessionFromMinutes aggregates minute activities at or after `since` into a SessionUsage.
// Returns (session, true) if there is any activity matching `since`.
func buildSessionFromMinutes(
	providerID, providerName, sessionID, title, cwd, fallbackModel string,
	pf *parsedFile,
	since time.Time,
) (SessionUsage, bool) {
	if pf == nil {
		return SessionUsage{}, false
	}
	var sinceMin string
	if !since.IsZero() {
		sinceMin = since.In(time.Local).Format("2006-01-02 15:04")
	}

	s := SessionUsage{
		Provider:       providerID,
		ProviderName:   providerName,
		SessionID:      sessionID,
		Title:          title,
		Cwd:            cwd,
		NetAttribution: "none",
		Minutes:        make(map[string]*MinuteActivity),
		ModelTokens:    make(map[string]int64),
		ModelCosts:     make(map[string]float64),
	}
	if s.Title == "" {
		s.Title = pf.Title
	}
	if s.Cwd == "" {
		s.Cwd = pf.Cwd
	}

	var firstMin, lastMin string
	for minKey, ma := range pf.Minutes {
		if sinceMin != "" && minKey < sinceMin {
			continue
		}
		if ma.TotalTokens == 0 && ma.Turns == 0 {
			continue
		}
		s.Minutes[minKey] = ma
		s.InputTokens += ma.InputTokens
		s.CachedTokens += ma.CachedTokens
		s.CacheWriteTokens += ma.CacheWriteTokens
		s.OutputTokens += ma.OutputTokens
		s.ReasoningTokens += ma.ReasoningTokens
		s.TotalTokens += ma.TotalTokens
		s.EstimatedCostUSD += ma.CostUSD
		s.Turns += ma.Turns
		s.ActiveMinutes++
		for m, tok := range ma.ModelTokens {
			s.ModelTokens[m] += tok
		}
		for m, cost := range ma.ModelCosts {
			s.ModelCosts[m] += cost
		}
		if firstMin == "" || minKey < firstMin {
			firstMin = minKey
		}
		if lastMin == "" || minKey > lastMin {
			lastMin = minKey
		}
	}

	if s.ActiveMinutes == 0 {
		return SessionUsage{}, false
	}

	promptTotal := s.InputTokens + s.CachedTokens + s.CacheWriteTokens
	if promptTotal > 0 {
		s.CacheHitPct = round2(float64(s.CachedTokens) / float64(promptTotal) * 100)
	}
	s.EstimatedCostUSD = round4(s.EstimatedCostUSD)

	if len(s.ModelTokens) > 0 {
		type kv struct {
			k string
			v int64
		}
		list := make([]kv, 0, len(s.ModelTokens))
		for k, v := range s.ModelTokens {
			list = append(list, kv{k, v})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].v == list[j].v {
				return list[i].k < list[j].k
			}
			return list[i].v > list[j].v
		})
		s.PrimaryModel = list[0].k
		for _, item := range list {
			s.Models = append(s.Models, item.k)
		}
	} else if fallbackModel != "" {
		s.PrimaryModel = fallbackModel
		s.Models = []string{fallbackModel}
	} else {
		s.PrimaryModel = "unknown"
		s.Models = []string{}
	}

	if !pf.StartedAt.IsZero() && since.IsZero() {
		s.StartedAt = pf.StartedAt.Format(time.RFC3339)
	} else if t, err := time.ParseInLocation("2006-01-02 15:04", firstMin, time.Local); err == nil {
		s.StartedAt = t.Format(time.RFC3339)
	}
	if !pf.UpdatedAt.IsZero() && (since.IsZero() || pf.UpdatedAt.Format("2006-01-02 15:04") >= lastMin) {
		s.UpdatedAt = pf.UpdatedAt.Format(time.RFC3339)
	} else if t, err := time.ParseInLocation("2006-01-02 15:04", lastMin, time.Local); err == nil {
		s.UpdatedAt = t.Format(time.RFC3339)
	}

	return s, true
}

func round2(v float64) float64 {
	if v == 0 {
		return 0
	}
	return float64(int64(v*100+0.5)) / 100
}

func round4(v float64) float64 {
	if v == 0 {
		return 0
	}
	return float64(int64(v*10000+0.5)) / 10000
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
