package clash

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

type ResolvedRange struct {
	Key       string             `json:"key"`
	Label     string             `json:"label"`
	StartDate string             `json:"start_date"`
	EndDate   string             `json:"end_date"`
	TotalDays int                `json:"total_days"`
	Cycle     *core.BillingCycle `json:"-"`
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	return t, err == nil
}

func ResolveRange(rangeKey string, resetDay int, startParam, endParam string, now time.Time) ResolvedRange {
	if now.IsZero() {
		now = time.Now()
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	key := strings.ToLower(strings.TrimSpace(rangeKey))
	if key == "" {
		key = "cycle"
	}

	switch key {
	case "prev_cycle":
		c := core.ComputeBillingCycle(now, resetDay, -1)
		return ResolvedRange{Key: "prev_cycle", Label: "上一周期", StartDate: c.StartDate, EndDate: c.EndDate, TotalDays: c.TotalDays, Cycle: &c}
	case "today":
		s := today.Format("2006-01-02")
		return ResolvedRange{Key: "today", Label: "今天", StartDate: s, EndDate: s, TotalDays: 1}
	case "7d":
		start := today.AddDate(0, 0, -6)
		return ResolvedRange{Key: "7d", Label: "近 7 天", StartDate: start.Format("2006-01-02"), EndDate: today.Format("2006-01-02"), TotalDays: 7}
	case "30d":
		start := today.AddDate(0, 0, -29)
		return ResolvedRange{Key: "30d", Label: "近 30 天", StartDate: start.Format("2006-01-02"), EndDate: today.Format("2006-01-02"), TotalDays: 30}
	case "custom":
		sDate, ok1 := parseDate(startParam)
		eDate, ok2 := parseDate(endParam)
		if ok1 && ok2 {
			if sDate.After(eDate) {
				sDate, eDate = eDate, sDate
			}
			days := int(eDate.Sub(sDate).Hours()/24) + 1
			return ResolvedRange{
				Key:       "custom",
				Label:     sDate.Format("2006-01-02") + " ~ " + eDate.Format("2006-01-02"),
				StartDate: sDate.Format("2006-01-02"),
				EndDate:   eDate.Format("2006-01-02"),
				TotalDays: days,
			}
		}
	}

	c := core.ComputeBillingCycle(now, resetDay, 0)
	return ResolvedRange{
		Key:       "cycle",
		Label:     fmt.Sprintf("本周期（每月 %d 日重置）", resetDay),
		StartDate: c.StartDate,
		EndDate:   c.EndDate,
		TotalDays: c.TotalDays,
		Cycle:     &c,
	}
}

func pct(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round((float64(part)/float64(total))*10000) / 100
}

type Analytics struct {
	db        *core.DB
	store     *Store
	cfg       *core.ConfigStore
	collector *Collector
}

func NewAnalytics(db *core.DB, store *Store, cfg *core.ConfigStore, collector *Collector) *Analytics {
	return &Analytics{db: db, store: store, cfg: cfg, collector: collector}
}

func (a *Analytics) GetHealth() map[string]any {
	cfg := a.cfg.Load()
	hb, _ := a.store.GetHeartbeat()
	if a.collector != nil {
		live := a.collector.LiveStatus()
		if live.LastPollAt != "" {
			hb = live
		}
	}
	return map[string]any{
		"status":              "ok",
		"connected":           hb.Connected,
		"mihomo_version":      hb.MihomoVersion,
		"endpoint":            hb.Endpoint,
		"last_poll_at":        hb.LastPollAt,
		"active_conns":        hb.ActiveConns,
		"active_target_conns": hb.ActiveTargetConns,
		"error_msg":           hb.ErrorMsg,
		"db_size_bytes":       a.db.SizeBytes(),
		"config": map[string]any{
			"target_chain":      cfg.TargetChain,
			"monthly_cap_gb":    cfg.MonthlyCapGB,
			"monthly_target_gb": cfg.MonthlyTargetGB,
			"billing_reset_day": cfg.BillingResetDay,
		},
	}
}

func (a *Analytics) GetAvailableGroups() []string {
	rows, err := a.db.SQL.Query(`
		SELECT proxy_group, SUM(upload_bytes + download_bytes) AS total_bytes
		FROM traffic_buckets WHERE proxy_group != ''
		GROUP BY proxy_group ORDER BY total_bytes DESC LIMIT 25`)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var g string
		var tot int64
		if err := rows.Scan(&g, &tot); err == nil {
			out = append(out, g)
		}
	}
	return out
}

type AuditSummary struct {
	KernelUploadBytes     int64      `json:"kernel_upload_bytes"`
	KernelDownloadBytes   int64      `json:"kernel_download_bytes"`
	KernelTotalBytes      int64      `json:"kernel_total_bytes"`
	ObservedUploadBytes   int64      `json:"observed_upload_bytes"`
	ObservedDownloadBytes int64      `json:"observed_download_bytes"`
	ObservedTotalBytes    int64      `json:"observed_total_bytes"`
	UnattributedBytes     int64      `json:"unattributed_bytes"`
	CoveragePct           float64    `json:"coverage_pct"`
	CoreResets            int64      `json:"core_resets"`
	SamplingGaps          int64      `json:"sampling_gaps"`
	RecentGaps            []GapEvent `json:"recent_gaps"`
}

func (a *Analytics) GetAuditSummary(startDate, endDate string) AuditSummary {
	var out AuditSummary
	_ = a.db.SQL.QueryRow(`
		SELECT COALESCE(SUM(kernel_upload_bytes), 0),
		       COALESCE(SUM(kernel_download_bytes), 0),
		       COALESCE(SUM(observed_upload_bytes), 0),
		       COALESCE(SUM(observed_download_bytes), 0),
		       COALESCE(SUM(core_resets), 0),
		       COALESCE(SUM(sampling_gaps), 0)
		FROM traffic_audit_buckets
		WHERE bucket_date >= ? AND bucket_date <= ?`,
		startDate, endDate,
	).Scan(
		&out.KernelUploadBytes, &out.KernelDownloadBytes,
		&out.ObservedUploadBytes, &out.ObservedDownloadBytes,
		&out.CoreResets, &out.SamplingGaps,
	)
	out.KernelTotalBytes = out.KernelUploadBytes + out.KernelDownloadBytes
	out.ObservedTotalBytes = out.ObservedUploadBytes + out.ObservedDownloadBytes
	if diff := out.KernelTotalBytes - out.ObservedTotalBytes; diff > 0 {
		out.UnattributedBytes = diff
	}
	if out.KernelTotalBytes > 0 {
		cov := pct(out.ObservedTotalBytes, out.KernelTotalBytes)
		if cov > 100 {
			cov = 100
		}
		out.CoveragePct = cov
	} else {
		out.CoveragePct = 100.0
	}
	out.RecentGaps = []GapEvent{}
	if st, ok := a.store.GetAuditState(); ok && len(st.RecentGaps) > 0 {
		gaps := st.RecentGaps
		if len(gaps) > 5 {
			gaps = gaps[len(gaps)-5:]
		}
		out.RecentGaps = gaps
	}
	return out
}

func (a *Analytics) GetOverview(rangeKey, scope, startParam, endParam string) map[string]any {
	cfg := a.cfg.Load()
	now := time.Now()
	cycle := core.ComputeBillingCycle(now, cfg.BillingResetDay, 0)
	resolved := ResolveRange(rangeKey, cfg.BillingResetDay, startParam, endParam, now)

	var cycleUp, cycleDown int64
	_ = a.db.SQL.QueryRow(`
		SELECT COALESCE(SUM(upload_bytes), 0), COALESCE(SUM(download_bytes), 0)
		FROM traffic_buckets WHERE is_target = 1 AND bucket_date >= ? AND bucket_date <= ?`,
		cycle.StartDate, cycle.EndDate,
	).Scan(&cycleUp, &cycleDown)

	trackedBytes := cycleUp + cycleDown
	offsetInfo := a.store.GetCycleOffset(cycle.CycleID)
	totalUsed := trackedBytes + offsetInfo.OffsetBytes

	capBytes := int64(math.Round(cfg.MonthlyCapGB * core.BytesPerGB))
	targetBytes := int64(math.Round(cfg.MonthlyTargetGB * core.BytesPerGB))
	remTarget := maxInt64(0, targetBytes-totalUsed)
	remCap := maxInt64(0, capBytes-totalUsed)

	elapsed := maxInt(1, cycle.ElapsedDays)
	totalDays := maxInt(1, cycle.TotalDays)
	daysRem := cycle.DaysRemaining

	dailyAvg := int64(math.Round(float64(totalUsed) / float64(elapsed)))
	safeDaily := int64(math.Round(float64(targetBytes) / float64(totalDays)))
	remDaily := int64(math.Round(float64(remTarget) / float64(maxInt(1, daysRem))))
	projected := dailyAvg * int64(totalDays)

	paceStatus := "safe"
	switch {
	case totalUsed >= capBytes:
		paceStatus = "over_cap"
	case totalUsed >= targetBytes:
		paceStatus = "over_target"
	case projected > capBytes:
		paceStatus = "danger"
	case projected > targetBytes:
		paceStatus = "warning"
	}

	scopeSQL, scopeParams := buildScopeClause(scope, "")
	var rangeUp, rangeDown, rangeConns, uniqueApps, uniqueDomains int64
	rangeArgs := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate)
	_ = a.db.SQL.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(upload_bytes), 0),
		       COALESCE(SUM(download_bytes), 0),
		       COALESCE(SUM(conn_count), 0),
		       COUNT(DISTINCT app_name),
		       COUNT(DISTINCT effective_host)
		FROM traffic_buckets
		WHERE %s AND bucket_date >= ? AND bucket_date <= ?`, scopeSQL),
		rangeArgs...,
	).Scan(&rangeUp, &rangeDown, &rangeConns, &uniqueApps, &uniqueDomains)

	todayStr := now.Format("2006-01-02")
	var todayUp, todayDown, todayConns int64
	todayArgs := append(append([]any{}, scopeParams...), todayStr)
	_ = a.db.SQL.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(upload_bytes), 0), COALESCE(SUM(download_bytes), 0), COALESCE(SUM(conn_count), 0)
		FROM traffic_buckets WHERE %s AND bucket_date = ?`, scopeSQL),
		todayArgs...,
	).Scan(&todayUp, &todayDown, &todayConns)

	var topApp any
	var appName string
	var appTotal int64
	if err := a.db.SQL.QueryRow(fmt.Sprintf(`
		SELECT app_name, SUM(upload_bytes + download_bytes) AS tot
		FROM traffic_buckets WHERE %s AND bucket_date = ?
		GROUP BY app_name ORDER BY tot DESC LIMIT 1`, scopeSQL), todayArgs...).Scan(&appName, &appTotal); err == nil {
		topApp = map[string]any{"app_name": appName, "total_bytes": appTotal}
	}

	var topDomain any
	var domHost string
	var domTotal int64
	if err := a.db.SQL.QueryRow(fmt.Sprintf(`
		SELECT effective_host, SUM(upload_bytes + download_bytes) AS tot
		FROM traffic_buckets WHERE %s AND bucket_date = ?
		GROUP BY effective_host ORDER BY tot DESC LIMIT 1`, scopeSQL), todayArgs...).Scan(&domHost, &domTotal); err == nil {
		topDomain = map[string]any{"host": domHost, "total_bytes": domTotal}
	}

	health := a.GetHealth()
	return map[string]any{
		"cycle": cycle,
		"range": resolved,
		"scope": scope,
		"quota": map[string]any{
			"target_chain":               cfg.TargetChain,
			"cap_gb":                     cfg.MonthlyCapGB,
			"target_gb":                  cfg.MonthlyTargetGB,
			"cap_bytes":                  capBytes,
			"target_bytes":               targetBytes,
			"buffer_bytes":               maxInt64(0, capBytes-targetBytes),
			"tracked_bytes":              trackedBytes,
			"tracked_upload_bytes":       cycleUp,
			"tracked_download_bytes":     cycleDown,
			"offset_bytes":               offsetInfo.OffsetBytes,
			"offset_note":                offsetInfo.Note,
			"total_used_bytes":           totalUsed,
			"remaining_target_bytes":     remTarget,
			"remaining_cap_bytes":        remCap,
			"pct_of_target":              pct(totalUsed, targetBytes),
			"pct_of_cap":                 pct(totalUsed, capBytes),
			"daily_avg_bytes":            dailyAvg,
			"safe_daily_budget_bytes":    safeDaily,
			"remaining_daily_budget_bytes": remDaily,
			"projected_cycle_bytes":      projected,
			"pace_status":                paceStatus,
		},
		"range_summary": map[string]any{
			"upload_bytes":   rangeUp,
			"download_bytes": rangeDown,
			"total_bytes":    rangeUp + rangeDown,
			"conn_count":     rangeConns,
			"unique_apps":    uniqueApps,
			"unique_domains": uniqueDomains,
		},
		"today": map[string]any{
			"date":           todayStr,
			"upload_bytes":   todayUp,
			"download_bytes": todayDown,
			"total_bytes":    todayUp + todayDown,
			"conn_count":     todayConns,
			"top_app":        topApp,
			"top_domain":     topDomain,
		},
		"live": map[string]any{
			"connected":           health["connected"],
			"mihomo_version":      health["mihomo_version"],
			"active_conns":        health["active_conns"],
			"active_target_conns": health["active_target_conns"],
			"last_poll_at":        health["last_poll_at"],
			"error_msg":           health["error_msg"],
		},
		"audit":  a.GetAuditSummary(resolved.StartDate, resolved.EndDate),
		"groups": a.GetAvailableGroups(),
	}
}

type DailyPoint struct {
	Date          string `json:"date"`
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
	ConnCount     int64  `json:"conn_count"`
	IsFuture      bool   `json:"is_future"`
	IsToday       bool   `json:"is_today"`
}

func (a *Analytics) GetDailySeries(rangeKey, scope, startParam, endParam string) map[string]any {
	cfg := a.cfg.Load()
	now := time.Now()
	resolved := ResolveRange(rangeKey, cfg.BillingResetDay, startParam, endParam, now)
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	args := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate)

	byDate := map[string]DailyPoint{}
	if rows, err := a.db.SQL.Query(fmt.Sprintf(`
		SELECT bucket_date, SUM(upload_bytes), SUM(download_bytes), SUM(conn_count)
		FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ?
		GROUP BY bucket_date ORDER BY bucket_date ASC`, scopeSQL), args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var p DailyPoint
			if err := rows.Scan(&p.Date, &p.UploadBytes, &p.DownloadBytes, &p.ConnCount); err == nil {
				p.TotalBytes = p.UploadBytes + p.DownloadBytes
				byDate[p.Date] = p
			}
		}
	}

	cur, _ := parseDate(resolved.StartDate)
	end, _ := parseDate(resolved.EndDate)
	todayStr := now.Format("2006-01-02")
	series := make([]DailyPoint, 0, resolved.TotalDays)
	for !cur.After(end) {
		k := cur.Format("2006-01-02")
		p := byDate[k]
		p.Date = k
		p.IsToday = k == todayStr
		p.IsFuture = k > todayStr
		series = append(series, p)
		cur = cur.AddDate(0, 0, 1)
	}

	cycle := core.ComputeBillingCycle(now, cfg.BillingResetDay, 0)
	targetBytes := int64(math.Round(cfg.MonthlyTargetGB * core.BytesPerGB))
	safeDaily := int64(math.Round(float64(targetBytes) / float64(maxInt(1, cycle.TotalDays))))
	return map[string]any{
		"range":                   resolved.Key,
		"start_date":              resolved.StartDate,
		"end_date":                resolved.EndDate,
		"safe_daily_budget_bytes": safeDaily,
		"days":                    series,
	}
}

type HourlyPoint struct {
	Hour          string `json:"hour"`
	HourNum       int    `json:"hour_num"`
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
	ConnCount     int64  `json:"conn_count"`
}

func (a *Analytics) GetHourlySeries(dateStr, scope string) map[string]any {
	targetDate, ok := parseDate(dateStr)
	if !ok {
		targetDate = time.Now()
	}
	dayISO := targetDate.Format("2006-01-02")
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	args := append(append([]any{}, scopeParams...), dayISO)

	byHour := map[string]HourlyPoint{}
	if rows, err := a.db.SQL.Query(fmt.Sprintf(`
		SELECT SUBSTR(bucket_hour, 12, 2) AS hr, SUM(upload_bytes), SUM(download_bytes), SUM(conn_count)
		FROM traffic_buckets WHERE %s AND bucket_date = ?
		GROUP BY hr ORDER BY hr ASC`, scopeSQL), args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var hr string
			var p HourlyPoint
			if err := rows.Scan(&hr, &p.UploadBytes, &p.DownloadBytes, &p.ConnCount); err == nil {
				p.TotalBytes = p.UploadBytes + p.DownloadBytes
				byHour[hr] = p
			}
		}
	}

	hours := make([]HourlyPoint, 24)
	for h := 0; h < 24; h++ {
		k := fmt.Sprintf("%02d", h)
		p := byHour[k]
		p.Hour = k + ":00"
		p.HourNum = h
		hours[h] = p
	}
	return map[string]any{"date": dayISO, "scope": scope, "hours": hours}
}

func (a *Analytics) ExportCSV(kind, rangeKey, scope string, groupRoot bool, startParam, endParam string) (string, []byte, error) {
	norm := strings.ToLower(strings.TrimSpace(kind))
	if norm == "" {
		norm = "domains"
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel / Numbers
	w := csv.NewWriter(&buf)

	switch norm {
	case "apps":
		res := a.GetTopApps(rangeKey, scope, 200, startParam, endParam)
		_ = w.Write([]string{"app_name", "upload_bytes", "download_bytes", "total_bytes", "share_pct", "conn_count", "top_domain"})
		for _, x := range res.Items {
			_ = w.Write([]string{x.AppName, i64(x.UploadBytes), i64(x.DownloadBytes), i64(x.TotalBytes), f64(x.SharePct), i64(x.ConnCount), x.TopDomain})
		}
	case "rules":
		res := a.GetTopRules(rangeKey, scope, 200, startParam, endParam)
		_ = w.Write([]string{"rule", "rule_payload", "upload_bytes", "download_bytes", "total_bytes", "share_pct", "conn_count", "top_app", "top_domain"})
		for _, x := range res.Items {
			_ = w.Write([]string{x.Rule, x.RulePayload, i64(x.UploadBytes), i64(x.DownloadBytes), i64(x.TotalBytes), f64(x.SharePct), i64(x.ConnCount), x.TopApp, x.TopDomain})
		}
	case "daily":
		res := a.GetDailySeries(rangeKey, scope, startParam, endParam)
		_ = w.Write([]string{"date", "upload_bytes", "download_bytes", "total_bytes", "conn_count"})
		for _, x := range res["days"].([]DailyPoint) {
			_ = w.Write([]string{x.Date, i64(x.UploadBytes), i64(x.DownloadBytes), i64(x.TotalBytes), i64(x.ConnCount)})
		}
	case "domains":
		res := a.GetTopDomains(rangeKey, scope, 300, groupRoot, startParam, endParam)
		_ = w.Write([]string{"host", "grouped_root", "subdomain_count", "upload_bytes", "download_bytes", "total_bytes", "share_pct", "conn_count", "top_app", "top_rule"})
		for _, x := range res.Items {
			gr := "0"
			if x.GroupedRoot {
				gr = "1"
			}
			_ = w.Write([]string{x.Host, gr, strconv.Itoa(x.SubdomainCount), i64(x.UploadBytes), i64(x.DownloadBytes), i64(x.TotalBytes), f64(x.SharePct), i64(x.ConnCount), x.TopApp, x.TopRule})
		}
	default:
		return "", nil, fmt.Errorf("不支持的导出类型: %s", kind)
	}

	w.Flush()
	var safe strings.Builder
	for _, r := range rangeKey {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			safe.WriteRune(r)
		}
	}
	rk := safe.String()
	if rk == "" {
		rk = "cycle"
	}
	return fmt.Sprintf("localmonitor-%s-%s.csv", norm, rk), buf.Bytes(), nil
}

func i64(v int64) string   { return strconv.FormatInt(v, 10) }
func f64(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
