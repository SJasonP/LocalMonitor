package aiusage

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ai/overview", m.handleOverview)
	mux.HandleFunc("GET /api/ai/sessions", m.handleSessions)
	mux.HandleFunc("GET /api/ai/sessions/{provider}/{id}", m.handleSessionDetail)
	mux.HandleFunc("POST /api/ai/sync", m.handleSyncLogs)
	mux.HandleFunc("POST /api/ai/pricing/sync", m.handleSyncPricing)
	mux.HandleFunc("GET /api/ai/export.csv", m.handleExportCSV)
}

func resolveRangeBounds(rangeKey string, now time.Time) (key string, since time.Time, startDate, endDate string) {
	if now.IsZero() {
		now = time.Now().In(time.Local)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	k := strings.ToLower(strings.TrimSpace(rangeKey))
	switch k {
	case "today":
		d := today.Format("2006-01-02")
		return "today", today, d, d
	case "7d":
		s := today.AddDate(0, 0, -6)
		return "7d", s, s.Format("2006-01-02"), today.Format("2006-01-02")
	case "all":
		return "all", time.Time{}, "", ""
	default:
		s := today.AddDate(0, 0, -29)
		return "30d", s, s.Format("2006-01-02"), today.Format("2006-01-02")
	}
}

type providerSummary struct {
	Provider         string  `json:"provider"`
	ProviderName     string  `json:"provider_name"`
	SessionCount     int     `json:"session_count"`
	Turns            int     `json:"turns"`
	TotalTokens      int64   `json:"total_tokens"`
	InputTokens      int64   `json:"input_tokens"`
	CachedTokens     int64   `json:"cached_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
	CacheSavedUSD    float64 `json:"cache_saved_usd"`
	NetUploadBytes   int64   `json:"net_upload_bytes"`
	NetDownloadBytes int64   `json:"net_download_bytes"`
	NetTotalBytes    int64   `json:"net_total_bytes"`
}

type modelSummary struct {
	Model            string  `json:"model"`
	Provider         string  `json:"provider"`
	TotalTokens      int64   `json:"total_tokens"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
}

type dailyUsage struct {
	Date        string  `json:"date"`
	Turns       int     `json:"turns"`
	TotalTokens int64   `json:"total_tokens"`
	CostUSD     float64 `json:"cost_usd"`
	NetBytes    int64   `json:"net_bytes"`
}

func (m *Module) handleOverview(w http.ResponseWriter, r *http.Request) {
	provFilter := r.URL.Query().Get("provider")
	rangeKey, startDate, endDate, sessions := QuerySessions(
		m.store, m.db, m.priceBook,
		r.URL.Query().Get("range"), provFilter,
	)

	var totalTurns int
	var totalIn, totalCached, totalWrite, totalOut, totalReas, totalTok int64
	var totalCost, totalSaved float64
	var netUp, netDown int64

	byProvMap := make(map[string]*providerSummary)
	for _, p := range m.providers {
		byProvMap[p.ID()] = &providerSummary{
			Provider:     p.ID(),
			ProviderName: p.Name(),
		}
	}

	type modelKey struct{ provider, model string }
	byModelMap := make(map[modelKey]*modelSummary)
	byDateMap := make(map[string]*dailyUsage)

	for i := range sessions {
		s := &sessions[i]
		totalTurns += s.Turns
		totalIn += s.InputTokens
		totalCached += s.CachedTokens
		totalWrite += s.CacheWriteTokens
		totalOut += s.OutputTokens
		totalReas += s.ReasoningTokens
		totalTok += s.TotalTokens
		totalCost += s.EstimatedCostUSD
		totalSaved += s.CacheSavedUSD
		netUp += s.NetUploadBytes
		netDown += s.NetDownloadBytes

		ps, ok := byProvMap[s.Provider]
		if !ok {
			ps = &providerSummary{Provider: s.Provider, ProviderName: s.ProviderName}
			byProvMap[s.Provider] = ps
		}
		ps.SessionCount++
		ps.Turns += s.Turns
		ps.TotalTokens += s.TotalTokens
		ps.InputTokens += s.InputTokens
		ps.CachedTokens += s.CachedTokens
		ps.CacheWriteTokens += s.CacheWriteTokens
		ps.OutputTokens += s.OutputTokens
		ps.EstimatedCostUSD += s.EstimatedCostUSD
		ps.CacheSavedUSD += s.CacheSavedUSD
		ps.NetUploadBytes += s.NetUploadBytes
		ps.NetDownloadBytes += s.NetDownloadBytes
		ps.NetTotalBytes += s.NetTotalBytes

		for mod, tok := range s.ModelTokens {
			mk := modelKey{s.Provider, mod}
			ms, ok := byModelMap[mk]
			if !ok {
				ms = &modelSummary{Model: mod, Provider: s.Provider}
				byModelMap[mk] = ms
			}
			ms.TotalTokens += tok
			ms.EstimatedCostUSD += s.ModelCosts[mod]
		}

		dateTok := make(map[string]int64)
		for _, ma := range s.Minutes {
			d, ok := byDateMap[ma.Date]
			if !ok {
				d = &dailyUsage{Date: ma.Date}
				byDateMap[ma.Date] = d
			}
			d.Turns += ma.Turns
			d.TotalTokens += ma.TotalTokens
			d.CostUSD += ma.CostUSD
			dateTok[ma.Date] += ma.TotalTokens
		}
		if s.NetTotalBytes > 0 && s.TotalTokens > 0 {
			for dateKey, dt := range dateTok {
				ratio := float64(dt) / float64(s.TotalTokens)
				byDateMap[dateKey].NetBytes += int64(float64(s.NetTotalBytes)*ratio + 0.5)
			}
		}
	}

	byProvider := make([]providerSummary, 0, len(byProvMap))
	for _, ps := range byProvMap {
		ps.EstimatedCostUSD = round4(ps.EstimatedCostUSD)
		ps.CacheSavedUSD = round4(ps.CacheSavedUSD)
		byProvider = append(byProvider, *ps)
	}
	sort.Slice(byProvider, func(i, j int) bool {
		if byProvider[i].EstimatedCostUSD == byProvider[j].EstimatedCostUSD {
			return byProvider[i].Provider < byProvider[j].Provider
		}
		return byProvider[i].EstimatedCostUSD > byProvider[j].EstimatedCostUSD
	})

	byModel := make([]modelSummary, 0, len(byModelMap))
	for _, ms := range byModelMap {
		ms.EstimatedCostUSD = round4(ms.EstimatedCostUSD)
		byModel = append(byModel, *ms)
	}
	sort.Slice(byModel, func(i, j int) bool {
		if byModel[i].EstimatedCostUSD == byModel[j].EstimatedCostUSD {
			return byModel[i].TotalTokens > byModel[j].TotalTokens
		}
		return byModel[i].EstimatedCostUSD > byModel[j].EstimatedCostUSD
	})
	if len(byModel) > 12 {
		byModel = byModel[:12]
	}

	daily := buildDailySeries(byDateMap, startDate, endDate)
	heatmap := QueryHeatmap(m.store, m.priceBook, provFilter, 365)

	promptTotal := totalIn + totalCached + totalWrite
	var cacheHitPct float64
	if promptTotal > 0 {
		cacheHitPct = round2(float64(totalCached) / float64(promptTotal) * 100)
	}

	core.WriteJSON(w, http.StatusOK, map[string]any{
		"range":              rangeKey,
		"start_date":         startDate,
		"end_date":           endDate,
		"session_count":      len(sessions),
		"turns":              totalTurns,
		"input_tokens":       totalIn,
		"cached_tokens":      totalCached,
		"cache_write_tokens": totalWrite,
		"output_tokens":      totalOut,
		"reasoning_tokens":   totalReas,
		"total_tokens":       totalTok,
		"cache_hit_pct":      cacheHitPct,
		"estimated_cost_usd": round4(totalCost),
		"cache_saved_usd":    round4(totalSaved),
		"net_upload_bytes":   netUp,
		"net_download_bytes": netDown,
		"net_total_bytes":    netUp + netDown,
		"by_provider":        byProvider,
		"by_model":           byModel,
		"daily":              daily,
		"heatmap":            heatmap,
		"pricing_meta":       m.store.GetPricingMeta(),
		"pricing_note":       "费用按公开 API 单价折算（仅供参考，订阅制不产生额外扣费）；单活分钟直接归属流量，并发分钟按 Token 占比估算。",
	})
}

func buildDailySeries(byDateMap map[string]*dailyUsage, startDate, endDate string) []dailyUsage {
	if startDate != "" && endDate != "" {
		s, err1 := time.Parse("2006-01-02", startDate)
		e, err2 := time.Parse("2006-01-02", endDate)
		if err1 == nil && err2 == nil {
			out := make([]dailyUsage, 0)
			for cur := s; !cur.After(e); cur = cur.AddDate(0, 0, 1) {
				k := cur.Format("2006-01-02")
				if d, ok := byDateMap[k]; ok {
					out = append(out, dailyUsage{
						Date:        k,
						Turns:       d.Turns,
						TotalTokens: d.TotalTokens,
						CostUSD:     round4(d.CostUSD),
						NetBytes:    d.NetBytes,
					})
				} else {
					out = append(out, dailyUsage{Date: k})
				}
			}
			return out
		}
	}
	out := make([]dailyUsage, 0, len(byDateMap))
	for _, d := range byDateMap {
		out = append(out, dailyUsage{
			Date:        d.Date,
			Turns:       d.Turns,
			TotalTokens: d.TotalTokens,
			CostUSD:     round4(d.CostUSD),
			NetBytes:    d.NetBytes,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

func (m *Module) handleSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	_, _, _, sessions := QuerySessions(m.store, m.db, m.priceBook, q.Get("range"), q.Get("provider"))

	search := strings.ToLower(strings.TrimSpace(q.Get("search")))
	if search != "" {
		filtered := make([]SessionUsage, 0, len(sessions))
		for _, s := range sessions {
			if strings.Contains(strings.ToLower(s.Title), search) ||
				strings.Contains(strings.ToLower(s.SessionID), search) ||
				strings.Contains(strings.ToLower(s.Cwd), search) ||
				strings.Contains(strings.ToLower(s.PrimaryModel), search) ||
				strings.Contains(strings.ToLower(s.ProviderName), search) {
				filtered = append(filtered, s)
			}
		}
		sessions = filtered
	}

	sortBy := strings.ToLower(strings.TrimSpace(q.Get("sort")))
	sort.Slice(sessions, func(i, j int) bool {
		switch sortBy {
		case "tokens":
			return sessions[i].TotalTokens > sessions[j].TotalTokens
		case "network":
			return sessions[i].NetTotalBytes > sessions[j].NetTotalBytes
		case "recent":
			return sessions[i].UpdatedAt > sessions[j].UpdatedAt
		default:
			if sessions[i].EstimatedCostUSD == sessions[j].EstimatedCostUSD {
				return sessions[i].TotalTokens > sessions[j].TotalTokens
			}
			return sessions[i].EstimatedCostUSD > sessions[j].EstimatedCostUSD
		}
	})

	total := len(sessions)
	limit := 50
	if l := q.Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	if len(sessions) > limit {
		sessions = sessions[:limit]
	}
	core.WriteJSON(w, http.StatusOK, map[string]any{
		"total": total,
		"items": sessions,
	})
}

func (m *Module) handleSessionDetail(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	sessionID := r.PathValue("id")
	rangeKey := r.URL.Query().Get("range")
	detail, err := QuerySessionDetail(m.store, m.db, m.priceBook, provider, sessionID, rangeKey)
	if err != nil {
		core.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, detail)
}

func (m *Module) handleSyncLogs(w http.ResponseWriter, r *http.Request) {
	res, err := m.scanner.SyncLogs(r.Context())
	if err != nil {
		core.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, res)
}

func (m *Module) handleSyncPricing(w http.ResponseWriter, r *http.Request) {
	meta, err := m.priceBook.SyncFromURL(r.Context(), m.store, ModelsDevURL)
	if err != nil {
		core.WriteError(w, http.StatusBadGateway, fmt.Sprintf("同步公开价格失败: %v", err))
		return
	}
	core.WriteJSON(w, http.StatusOK, meta)
}

func (m *Module) handleExportCSV(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rangeKey, _, _, sessions := QuerySessions(m.store, m.db, m.priceBook, q.Get("range"), q.Get("provider"))
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].EstimatedCostUSD > sessions[j].EstimatedCostUSD
	})

	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel / Numbers
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{
		"provider", "session_id", "title", "cwd", "primary_model",
		"turns", "input_tokens", "cached_tokens", "cache_write_tokens", "output_tokens",
		"total_tokens", "cache_hit_pct", "estimated_cost_usd", "cache_saved_usd",
		"net_upload_bytes", "net_download_bytes", "net_total_bytes", "net_attribution",
		"updated_at",
	})
	for _, s := range sessions {
		_ = cw.Write([]string{
			s.Provider,
			s.SessionID,
			s.Title,
			s.Cwd,
			s.PrimaryModel,
			strconv.Itoa(s.Turns),
			strconv.FormatInt(s.InputTokens, 10),
			strconv.FormatInt(s.CachedTokens, 10),
			strconv.FormatInt(s.CacheWriteTokens, 10),
			strconv.FormatInt(s.OutputTokens, 10),
			strconv.FormatInt(s.TotalTokens, 10),
			strconv.FormatFloat(s.CacheHitPct, 'f', 2, 64),
			strconv.FormatFloat(s.EstimatedCostUSD, 'f', 4, 64),
			strconv.FormatFloat(s.CacheSavedUSD, 'f', 4, 64),
			strconv.FormatInt(s.NetUploadBytes, 10),
			strconv.FormatInt(s.NetDownloadBytes, 10),
			strconv.FormatInt(s.NetTotalBytes, 10),
			s.NetAttribution,
			s.UpdatedAt,
		})
	}
	cw.Flush()

	filename := fmt.Sprintf("localmonitor-ai-sessions-%s.csv", rangeKey)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
