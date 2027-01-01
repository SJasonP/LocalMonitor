package aiusage

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

type HeatmapDay struct {
	Date        string  `json:"date"`
	TotalTokens int64   `json:"total_tokens"`
	Turns       int     `json:"turns"`
	CostUSD     float64 `json:"cost_usd"`
}

type SessionModelBreakdown struct {
	Model            string  `json:"model"`
	Turns            int     `json:"turns"`
	InputTokens      int64   `json:"input_tokens"`
	CachedTokens     int64   `json:"cached_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheSavedUSD    float64 `json:"cache_saved_usd"`
	SharePct         float64 `json:"share_pct"`
}

type SessionTimelineBucket struct {
	Label       string  `json:"label"`
	Turns       int     `json:"turns"`
	TotalTokens int64   `json:"total_tokens"`
	CostUSD     float64 `json:"cost_usd"`
}

type SessionDetail struct {
	Session  SessionUsage            `json:"session"`
	ByModel  []SessionModelBreakdown `json:"by_model"`
	Timeline []SessionTimelineBucket `json:"timeline"`
}

func QuerySessions(store *Store, db *core.DB, pb *PriceBook, rangeKey, providerFilter string) (string, string, string, []SessionUsage) {
	key, _, startDate, endDate := resolveRangeBounds(rangeKey, time.Now())
	prov := strings.ToLower(strings.TrimSpace(providerFilter))
	if prov == "" {
		prov = "all"
	}

	var clauses []string
	var args []any
	if startDate != "" && endDate != "" {
		clauses = append(clauses, "m.bucket_date >= ? AND m.bucket_date <= ?")
		args = append(args, startDate, endDate)
	}
	if prov != "all" {
		clauses = append(clauses, "m.provider = ?")
		args = append(args, prov)
	}
	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = "WHERE " + strings.Join(clauses, " AND ")
	}

	query := fmt.Sprintf(`
		SELECT m.provider, m.session_id,
		       COALESCE(s.provider_name, m.provider), COALESCE(s.title, m.session_id),
		       COALESCE(s.cwd, ''), COALESCE(s.started_at, ''), COALESCE(s.updated_at, ''),
		       m.bucket_minute, m.bucket_date, m.model,
		       m.turns, m.input_tokens, m.cached_tokens, m.cache_write_tokens, m.output_tokens, m.reasoning_tokens
		FROM ai_session_minutes m
		LEFT JOIN ai_sessions s ON s.provider = m.provider AND s.session_id = m.session_id
		%s`, whereSQL)

	rows, err := store.db.SQL.Query(query, args...)
	if err != nil {
		return key, startDate, endDate, []SessionUsage{}
	}
	defer rows.Close()

	type sessKey struct{ provider, sessionID string }
	aggMap := make(map[sessKey]*SessionUsage)
	minBounds := make(map[sessKey][2]string)

	for rows.Next() {
		var provID, sessID, provName, title, cwd, startedAt, updatedAt string
		var minKey, dateKey, model string
		var turns int
		var inTok, cachedTok, writeTok, outTok, reasTok int64
		if err := rows.Scan(
			&provID, &sessID, &provName, &title, &cwd, &startedAt, &updatedAt,
			&minKey, &dateKey, &model,
			&turns, &inTok, &cachedTok, &writeTok, &outTok, &reasTok,
		); err != nil {
			continue
		}

		sk := sessKey{provID, sessID}
		su, ok := aggMap[sk]
		if !ok {
			su = &SessionUsage{
				Provider:       provID,
				ProviderName:   provName,
				SessionID:      sessID,
				Title:          title,
				Cwd:            cwd,
				StartedAt:      startedAt,
				UpdatedAt:      updatedAt,
				NetAttribution: "none",
				Minutes:        make(map[string]*MinuteActivity),
				ModelTokens:    make(map[string]int64),
				ModelCosts:     make(map[string]float64),
			}
			aggMap[sk] = su
		}

		cost := pb.EstimateCost(model, inTok, cachedTok, writeTok, outTok)
		saved := pb.EstimateCacheSaved(model, cachedTok)
		stepTotal := inTok + cachedTok + writeTok + outTok

		su.Turns += turns
		su.InputTokens += inTok
		su.CachedTokens += cachedTok
		su.CacheWriteTokens += writeTok
		su.OutputTokens += outTok
		su.ReasoningTokens += reasTok
		su.TotalTokens += stepTotal
		su.EstimatedCostUSD += cost
		su.CacheSavedUSD += saved
		su.ModelTokens[model] += stepTotal
		su.ModelCosts[model] += cost

		ma, ok := su.Minutes[minKey]
		if !ok {
			ma = newMinuteActivity(minKey, dateKey)
			su.Minutes[minKey] = ma
		}
		ma.Turns += turns
		ma.InputTokens += inTok
		ma.CachedTokens += cachedTok
		ma.CacheWriteTokens += writeTok
		ma.OutputTokens += outTok
		ma.ReasoningTokens += reasTok
		ma.TotalTokens += stepTotal
		ma.CostUSD += cost
		ma.ModelTokens[model] += stepTotal
		ma.ModelCosts[model] += cost

		b := minBounds[sk]
		if b[0] == "" || minKey < b[0] {
			b[0] = minKey
		}
		if b[1] == "" || minKey > b[1] {
			b[1] = minKey
		}
		minBounds[sk] = b
	}

	sessions := make([]SessionUsage, 0, len(aggMap))
	for sk, su := range aggMap {
		su.ActiveMinutes = len(su.Minutes)
		su.EstimatedCostUSD = round4(su.EstimatedCostUSD)
		su.CacheSavedUSD = round4(su.CacheSavedUSD)
		promptTotal := su.InputTokens + su.CachedTokens + su.CacheWriteTokens
		if promptTotal > 0 {
			su.CacheHitPct = round2(float64(su.CachedTokens) / float64(promptTotal) * 100)
		}
		finalizeModels(su)
		b := minBounds[sk]
		if su.StartedAt == "" && b[0] != "" {
			if t, err := time.ParseInLocation("2006-01-02 15:04", b[0], time.Local); err == nil {
				su.StartedAt = t.Format(time.RFC3339)
			}
		}
		if su.UpdatedAt == "" && b[1] != "" {
			if t, err := time.ParseInLocation("2006-01-02 15:04", b[1], time.Local); err == nil {
				su.UpdatedAt = t.Format(time.RFC3339)
			}
		}
		sessions = append(sessions, *su)
	}

	CorrelateNetwork(db, sessions, startDate, endDate)
	return key, startDate, endDate, sessions
}

func finalizeModels(su *SessionUsage) {
	if len(su.ModelTokens) == 0 {
		su.PrimaryModel = "unknown"
		su.Models = []string{}
		return
	}
	type kv struct {
		k string
		v int64
	}
	list := make([]kv, 0, len(su.ModelTokens))
	for k, v := range su.ModelTokens {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v == list[j].v {
			return list[i].k < list[j].k
		}
		return list[i].v > list[j].v
	})
	su.PrimaryModel = list[0].k
	su.Models = make([]string, 0, len(list))
	for _, it := range list {
		su.Models = append(su.Models, it.k)
	}
}

func QueryHeatmap(store *Store, pb *PriceBook, providerFilter string, days int) []HeatmapDay {
	if days <= 0 || days > 371 {
		days = 365
	}
	now := time.Now().In(time.Local)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := today.AddDate(0, 0, -(days - 1))
	startStr := start.Format("2006-01-02")
	endStr := today.Format("2006-01-02")

	prov := strings.ToLower(strings.TrimSpace(providerFilter))
	if prov == "" {
		prov = "all"
	}

	query := `
		SELECT bucket_date, model, SUM(turns), SUM(input_tokens), SUM(cached_tokens), SUM(cache_write_tokens), SUM(output_tokens)
		FROM ai_session_minutes
		WHERE bucket_date >= ? AND bucket_date <= ?`
	args := []any{startStr, endStr}
	if prov != "all" {
		query += ` AND provider = ?`
		args = append(args, prov)
	}
	query += ` GROUP BY bucket_date, model`

	byDate := make(map[string]*HeatmapDay)
	if rows, err := store.db.SQL.Query(query, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var d, model string
			var turns int
			var inTok, cachedTok, writeTok, outTok int64
			if err := rows.Scan(&d, &model, &turns, &inTok, &cachedTok, &writeTok, &outTok); err != nil {
				continue
			}
			hd, ok := byDate[d]
			if !ok {
				hd = &HeatmapDay{Date: d}
				byDate[d] = hd
			}
			hd.Turns += turns
			hd.TotalTokens += inTok + cachedTok + writeTok + outTok
			hd.CostUSD += pb.EstimateCost(model, inTok, cachedTok, writeTok, outTok)
		}
	}

	out := make([]HeatmapDay, 0, days)
	for cur := start; !cur.After(today); cur = cur.AddDate(0, 0, 1) {
		k := cur.Format("2006-01-02")
		if hd, ok := byDate[k]; ok {
			out = append(out, HeatmapDay{
				Date:        k,
				TotalTokens: hd.TotalTokens,
				Turns:       hd.Turns,
				CostUSD:     round4(hd.CostUSD),
			})
		} else {
			out = append(out, HeatmapDay{Date: k})
		}
	}
	return out
}

func QuerySessionDetail(store *Store, db *core.DB, pb *PriceBook, provider, sessionID, rangeKey string) (*SessionDetail, error) {
	_, _, _, all := QuerySessions(store, db, pb, rangeKey, provider)
	var target *SessionUsage
	for i := range all {
		if all[i].Provider == provider && all[i].SessionID == sessionID {
			target = &all[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("未找到会话: %s/%s", provider, sessionID)
	}

	_, _, startDate, endDate := resolveRangeBounds(rangeKey, time.Now())
	query := `
		SELECT bucket_minute, bucket_date, model, turns, input_tokens, cached_tokens, cache_write_tokens, output_tokens
		FROM ai_session_minutes
		WHERE provider = ? AND session_id = ?`
	args := []any{provider, sessionID}
	if startDate != "" && endDate != "" {
		query += ` AND bucket_date >= ? AND bucket_date <= ?`
		args = append(args, startDate, endDate)
	}

	rows, err := store.db.SQL.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byModelMap := make(map[string]*SessionModelBreakdown)
	dateSet := make(map[string]struct{})
	type rawRow struct {
		min, date, model string
		turns            int
		totalTok         int64
		cost             float64
	}
	var rawRows []rawRow

	for rows.Next() {
		var minKey, dateKey, model string
		var turns int
		var inTok, cachedTok, writeTok, outTok int64
		if err := rows.Scan(&minKey, &dateKey, &model, &turns, &inTok, &cachedTok, &writeTok, &outTok); err != nil {
			continue
		}
		cost := pb.EstimateCost(model, inTok, cachedTok, writeTok, outTok)
		saved := pb.EstimateCacheSaved(model, cachedTok)
		tot := inTok + cachedTok + writeTok + outTok

		mb, ok := byModelMap[model]
		if !ok {
			mb = &SessionModelBreakdown{Model: model}
			byModelMap[model] = mb
		}
		mb.Turns += turns
		mb.InputTokens += inTok
		mb.CachedTokens += cachedTok
		mb.CacheWriteTokens += writeTok
		mb.OutputTokens += outTok
		mb.TotalTokens += tot
		mb.CostUSD += cost
		mb.CacheSavedUSD += saved

		dateSet[dateKey] = struct{}{}
		rawRows = append(rawRows, rawRow{min: minKey, date: dateKey, model: model, turns: turns, totalTok: tot, cost: cost})
	}

	byModel := make([]SessionModelBreakdown, 0, len(byModelMap))
	for _, mb := range byModelMap {
		mb.CostUSD = round4(mb.CostUSD)
		mb.CacheSavedUSD = round4(mb.CacheSavedUSD)
		if target.TotalTokens > 0 {
			mb.SharePct = round2(float64(mb.TotalTokens) / float64(target.TotalTokens) * 100)
		}
		byModel = append(byModel, *mb)
	}
	sort.Slice(byModel, func(i, j int) bool {
		if byModel[i].CostUSD == byModel[j].CostUSD {
			return byModel[i].TotalTokens > byModel[j].TotalTokens
		}
		return byModel[i].CostUSD > byModel[j].CostUSD
	})

	useHourly := len(dateSet) <= 2
	tlMap := make(map[string]*SessionTimelineBucket)
	for _, r := range rawRows {
		lbl := r.date
		if useHourly && len(r.min) >= 13 {
			lbl = r.min[:13] + ":00"
		}
		tb, ok := tlMap[lbl]
		if !ok {
			tb = &SessionTimelineBucket{Label: lbl}
			tlMap[lbl] = tb
		}
		tb.Turns += r.turns
		tb.TotalTokens += r.totalTok
		tb.CostUSD += r.cost
	}
	timeline := make([]SessionTimelineBucket, 0, len(tlMap))
	for _, tb := range tlMap {
		tb.CostUSD = round4(tb.CostUSD)
		timeline = append(timeline, *tb)
	}
	sort.Slice(timeline, func(i, j int) bool { return timeline[i].Label < timeline[j].Label })

	return &SessionDetail{
		Session:  *target,
		ByModel:  byModel,
		Timeline: timeline,
	}, nil
}
