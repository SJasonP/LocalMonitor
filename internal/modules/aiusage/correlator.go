package aiusage

import (
	"strings"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

// ClassifyHost maps a Clash effective_host to an AI provider ID, excluding telemetry (e.g. play.googleapis.com).
func ClassifyHost(effectiveHost string) string {
	h := strings.ToLower(strings.TrimSpace(effectiveHost))
	if h == "" {
		return ""
	}
	if idx := strings.IndexByte(h, ':'); idx > 0 {
		h = h[:idx]
	}

	// Antigravity / Cloud Code inference & agent channels (exclude play.googleapis.com telemetry).
	switch h {
	case "daily-cloudcode-pa.googleapis.com",
		"cloudcode-pa.googleapis.com",
		"aicode.googleapis.com",
		"jetski-webchannel.googleapis.com":
		return "antigravity"
	}

	// Claude Code / Anthropic API.
	switch h {
	case "api.anthropic.com", "claude.ai":
		return "claude"
	}
	if strings.HasSuffix(h, ".anthropic.com") {
		return "claude"
	}

	// OpenAI / Codex / ChatGPT.
	switch h {
	case "chatgpt.com",
		"api.openai.com",
		"chat.openai.com",
		"ws.chatgpt.com",
		"codex-cloud-environments.chatgpt.com":
		return "codex"
	}
	if strings.HasSuffix(h, ".openai.com") || h == "ab.chatgpt.com" {
		return "codex"
	}
	return ""
}

type netPair struct {
	up   int64
	down int64
}

type providerWindow struct {
	provider string
	window   string
}

type activeWeight struct {
	idx    int
	tokens int64
}

// CorrelateNetwork attributes Clash network traffic to sessions using exact minute buckets first,
// and falls back to hourly buckets for historical hours that lack minute-level data.
func CorrelateNetwork(db *core.DB, sessions []SessionUsage, startDate, endDate string) {
	if db == nil || len(sessions) == 0 {
		return
	}

	minTraffic := make(map[providerWindow]*netPair)
	coveredHours := make(map[providerWindow]struct{})

	minuteActive := make(map[providerWindow][]activeWeight)
	hourlyActive := make(map[providerWindow][]activeWeight)
	for i := range sessions {
		s := &sessions[i]
		hourAgg := make(map[string]int64)
		for minKey, ma := range s.Minutes {
			pk := providerWindow{provider: s.Provider, window: minKey}
			minuteActive[pk] = append(minuteActive[pk], activeWeight{idx: i, tokens: ma.TotalTokens})
			if len(minKey) >= 13 {
				hourAgg[minKey[:13]] += ma.TotalTokens
			}
		}
		for hrKey, tok := range hourAgg {
			hk := providerWindow{provider: s.Provider, window: hrKey}
			hourlyActive[hk] = append(hourlyActive[hk], activeWeight{idx: i, tokens: tok})
		}
	}

	hasExact := make([]bool, len(sessions))
	hasShared := make([]bool, len(sessions))
	hasHourly := make([]bool, len(sessions))

	// 1. Query minute-level buckets if table exists.
	queryMin := `SELECT bucket_minute, effective_host, upload_bytes, download_bytes FROM traffic_minute_buckets`
	var minArgs []any
	if startDate != "" && endDate != "" {
		queryMin += ` WHERE bucket_date >= ? AND bucket_date <= ?`
		minArgs = append(minArgs, startDate, endDate)
	}
	if rows, err := db.SQL.Query(queryMin, minArgs...); err == nil {
		for rows.Next() {
			var minKey, host string
			var up, down int64
			if err := rows.Scan(&minKey, &host, &up, &down); err != nil {
				continue
			}
			prov := ClassifyHost(host)
			if prov == "" || (up == 0 && down == 0) {
				continue
			}
			pk := providerWindow{provider: prov, window: minKey}
			p, ok := minTraffic[pk]
			if !ok {
				p = &netPair{}
				minTraffic[pk] = p
			}
			p.up += up
			p.down += down
			if len(minKey) >= 13 {
				coveredHours[providerWindow{provider: prov, window: minKey[:13]}] = struct{}{}
			}
		}
		_ = rows.Close()
	}

	for pk, traffic := range minTraffic {
		actives := minuteActive[pk]
		if len(actives) == 0 {
			continue
		}
		if len(actives) == 1 {
			idx := actives[0].idx
			sessions[idx].NetUploadBytes += traffic.up
			sessions[idx].NetDownloadBytes += traffic.down
			hasExact[idx] = true
			continue
		}
		distributeByWeight(sessions, actives, traffic.up, traffic.down, hasShared)
	}

	// 2. Fallback to hourly traffic_buckets for hours without minute-level coverage.
	hourTraffic := make(map[providerWindow]*netPair)
	queryHr := `
		SELECT SUBSTR(bucket_hour, 1, 13), effective_host, SUM(upload_bytes), SUM(download_bytes)
		FROM traffic_buckets
		WHERE NOT (rule = '' AND process = '' AND process_path = '')`
	var hrArgs []any
	if startDate != "" && endDate != "" {
		queryHr += ` AND bucket_date >= ? AND bucket_date <= ?`
		hrArgs = append(hrArgs, startDate, endDate)
	}
	queryHr += ` GROUP BY SUBSTR(bucket_hour, 1, 13), effective_host`

	if rows, err := db.SQL.Query(queryHr, hrArgs...); err == nil {
		for rows.Next() {
			var hrKey, host string
			var up, down int64
			if err := rows.Scan(&hrKey, &host, &up, &down); err != nil {
				continue
			}
			prov := ClassifyHost(host)
			if prov == "" || (up == 0 && down == 0) {
				continue
			}
			hk := providerWindow{provider: prov, window: hrKey}
			if _, covered := coveredHours[hk]; covered {
				continue
			}
			p, ok := hourTraffic[hk]
			if !ok {
				p = &netPair{}
				hourTraffic[hk] = p
			}
			p.up += up
			p.down += down
		}
		_ = rows.Close()
	}

	for hk, traffic := range hourTraffic {
		actives := hourlyActive[hk]
		if len(actives) == 0 {
			continue
		}
		distributeByWeight(sessions, actives, traffic.up, traffic.down, hasHourly)
	}

	for i := range sessions {
		sessions[i].NetTotalBytes = sessions[i].NetUploadBytes + sessions[i].NetDownloadBytes
		switch {
		case hasShared[i]:
			sessions[i].NetAttribution = "shared"
		case hasExact[i]:
			sessions[i].NetAttribution = "exact"
		case hasHourly[i]:
			sessions[i].NetAttribution = "hourly"
		default:
			sessions[i].NetAttribution = "none"
		}
	}
}

func distributeByWeight(sessions []SessionUsage, actives []activeWeight, up, down int64, flags []bool) {
	var totalWeight int64
	for _, a := range actives {
		totalWeight += a.tokens
	}
	for _, a := range actives {
		var ratio float64
		if totalWeight > 0 {
			ratio = float64(a.tokens) / float64(totalWeight)
		} else {
			ratio = 1.0 / float64(len(actives))
		}
		sessions[a.idx].NetUploadBytes += int64(float64(up)*ratio + 0.5)
		sessions[a.idx].NetDownloadBytes += int64(float64(down)*ratio + 0.5)
		flags[a.idx] = true
	}
}
