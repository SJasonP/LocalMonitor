package clash

import (
	"database/sql"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// ExtractRootDomain uses Mozilla's Public Suffix List to extract eTLD+1, preserving IPs and special labels.
func ExtractRootDomain(host string) string {
	raw := strings.TrimRight(strings.ToLower(strings.TrimSpace(host)), ".")
	if raw == "" || strings.HasPrefix(raw, "(") || raw == OverflowHostLabel {
		if raw == "" {
			return "(unknown)"
		}
		return raw
	}
	candidate := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		candidate = h
	} else if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		candidate = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	}
	if ip := net.ParseIP(candidate); ip != nil {
		return ip.String()
	}
	parts := strings.Split(candidate, ".")
	if len(parts) <= 2 {
		return candidate
	}
	icannLen := 1
	for i := len(parts) - 1; i >= 1; i-- {
		sub := strings.Join(parts[i:], ".")
		if suffix, icann := publicsuffix.PublicSuffix(sub); icann && suffix == sub {
			icannLen = len(parts) - i
		}
	}
	if len(parts) > icannLen {
		return strings.Join(parts[len(parts)-icannLen-1:], ".")
	}
	return candidate
}

func buildScopeClause(scope, tableAlias string) (string, []any) {
	prefix := ""
	if tableAlias != "" {
		prefix = tableAlias + "."
	}
	raw := strings.TrimSpace(scope)
	if raw == "" || raw == "target" {
		return prefix + "is_target = 1", nil
	}
	if raw == "all" {
		return fmt.Sprintf("NOT (%srule = '' AND %sprocess = '' AND %sprocess_path = '')", prefix, prefix, prefix), nil
	}
	if strings.HasPrefix(raw, "group:") {
		if g := strings.TrimSpace(raw[6:]); g != "" {
			return prefix + "proxy_group = ?", []any{g}
		}
	}
	return prefix + "is_target = 1", nil
}

func (a *Analytics) scopeTotal(scope, startDate, endDate string) int64 {
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	args := append(append([]any{}, scopeParams...), startDate, endDate)
	var total int64
	_ = a.db.SQL.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(upload_bytes + download_bytes), 0)
		FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ?`, scopeSQL), args...).Scan(&total)
	return total
}

type AppRankItem struct {
	AppName         string   `json:"app_name"`
	UploadBytes     int64    `json:"upload_bytes"`
	DownloadBytes   int64    `json:"download_bytes"`
	TotalBytes      int64    `json:"total_bytes"`
	ConnCount       int64    `json:"conn_count"`
	SharePct        float64  `json:"share_pct"`
	SampleProcesses []string `json:"sample_processes"`
	TopDomain       string   `json:"top_domain"`
}

type TopAppsResp struct {
	GrandTotalBytes int64         `json:"grand_total_bytes"`
	Items           []AppRankItem `json:"items"`
}

func (a *Analytics) GetTopApps(rangeKey, scope string, limit int, startParam, endParam string) TopAppsResp {
	cfg := a.cfg.Load()
	resolved := ResolveRange(rangeKey, cfg.BillingResetDay, startParam, endParam, time.Now())
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	grand := a.scopeTotal(scope, resolved.StartDate, resolved.EndDate)
	lim := clamp(limit, 1, 200)
	args := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate, lim)

	items := []AppRankItem{}
	rows, err := a.db.SQL.Query(fmt.Sprintf(`
		SELECT app_name, SUM(upload_bytes), SUM(download_bytes),
		       SUM(upload_bytes + download_bytes) AS total_bytes, SUM(conn_count),
		       COALESCE(GROUP_CONCAT(DISTINCT NULLIF(process, '')), '')
		FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ?
		GROUP BY app_name ORDER BY total_bytes DESC LIMIT ?`, scopeSQL), args...)
	if err != nil {
		return TopAppsResp{GrandTotalBytes: grand, Items: items}
	}
	defer rows.Close()

	for rows.Next() {
		var it AppRankItem
		var procsRaw string
		if err := rows.Scan(&it.AppName, &it.UploadBytes, &it.DownloadBytes, &it.TotalBytes, &it.ConnCount, &procsRaw); err == nil {
			it.SharePct = pct(it.TotalBytes, grand)
			for _, p := range strings.Split(procsRaw, ",") {
				if p != "" && len(it.SampleProcesses) < 4 {
					it.SampleProcesses = append(it.SampleProcesses, p)
				}
			}
			if it.SampleProcesses == nil {
				it.SampleProcesses = []string{}
			}
			items = append(items, it)
		}
	}
	for i := range items {
		dArgs := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate, items[i].AppName)
		_ = a.db.SQL.QueryRow(fmt.Sprintf(`
			SELECT effective_host FROM traffic_buckets
			WHERE %s AND bucket_date >= ? AND bucket_date <= ? AND app_name = ?
			GROUP BY effective_host ORDER BY SUM(upload_bytes + download_bytes) DESC LIMIT 1`, scopeSQL),
			dArgs...,
		).Scan(&items[i].TopDomain)
	}
	return TopAppsResp{GrandTotalBytes: grand, Items: items}
}

type DomainRankItem struct {
	Host           string  `json:"host"`
	UploadBytes    int64   `json:"upload_bytes"`
	DownloadBytes  int64   `json:"download_bytes"`
	TotalBytes     int64   `json:"total_bytes"`
	ConnCount      int64   `json:"conn_count"`
	SharePct       float64 `json:"share_pct"`
	TopApp         string  `json:"top_app"`
	TopRule        string  `json:"top_rule"`
	TopRulePayload string  `json:"top_rule_payload"`
	SubdomainCount int     `json:"subdomain_count"`
	GroupedRoot    bool    `json:"grouped_root"`
}

type TopDomainsResp struct {
	GrandTotalBytes int64            `json:"grand_total_bytes"`
	GroupRoot       bool             `json:"group_root"`
	Items           []DomainRankItem `json:"items"`
}

func (a *Analytics) GetTopDomains(rangeKey, scope string, limit int, groupRoot bool, startParam, endParam string) TopDomainsResp {
	cfg := a.cfg.Load()
	resolved := ResolveRange(rangeKey, cfg.BillingResetDay, startParam, endParam, time.Now())
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	grand := a.scopeTotal(scope, resolved.StartDate, resolved.EndDate)
	lim := clamp(limit, 1, 300)

	if groupRoot {
		return a.queryGroupedRootDomains(scopeSQL, scopeParams, resolved.StartDate, resolved.EndDate, grand, lim)
	}

	args := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate, lim)
	items := []DomainRankItem{}
	rows, err := a.db.SQL.Query(fmt.Sprintf(`
		SELECT effective_host, SUM(upload_bytes), SUM(download_bytes),
		       SUM(upload_bytes + download_bytes) AS total_bytes, SUM(conn_count)
		FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ?
		GROUP BY effective_host ORDER BY total_bytes DESC LIMIT ?`, scopeSQL), args...)
	if err != nil {
		return TopDomainsResp{GrandTotalBytes: grand, GroupRoot: false, Items: items}
	}
	defer rows.Close()

	for rows.Next() {
		var it DomainRankItem
		if err := rows.Scan(&it.Host, &it.UploadBytes, &it.DownloadBytes, &it.TotalBytes, &it.ConnCount); err == nil {
			it.SharePct = pct(it.TotalBytes, grand)
			it.SubdomainCount = 1
			items = append(items, it)
		}
	}
	for i := range items {
		mArgs := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate, items[i].Host)
		_ = a.db.SQL.QueryRow(fmt.Sprintf(`
			SELECT app_name, rule, rule_payload FROM traffic_buckets
			WHERE %s AND bucket_date >= ? AND bucket_date <= ? AND effective_host = ?
			GROUP BY app_name, rule, rule_payload
			ORDER BY SUM(upload_bytes + download_bytes) DESC LIMIT 1`, scopeSQL),
			mArgs...,
		).Scan(&items[i].TopApp, &items[i].TopRule, &items[i].TopRulePayload)
	}
	return TopDomainsResp{GrandTotalBytes: grand, GroupRoot: false, Items: items}
}

func (a *Analytics) queryGroupedRootDomains(scopeSQL string, scopeParams []any, sDate, eDate string, grand int64, lim int) TopDomainsResp {
	type metaKey struct{ app, rule, payload string }
	type rootAgg struct {
		host       string
		up, down   int64
		total      int64
		conns      int64
		subdomains map[string]struct{}
		metaTotals map[metaKey]int64
	}

	args := append(append([]any{}, scopeParams...), sDate, eDate)
	rows, err := a.db.SQL.Query(fmt.Sprintf(`
		SELECT effective_host, app_name, rule, rule_payload,
		       SUM(upload_bytes), SUM(download_bytes), SUM(conn_count)
		FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ?
		GROUP BY effective_host, app_name, rule, rule_payload`, scopeSQL), args...)
	if err != nil {
		return TopDomainsResp{GrandTotalBytes: grand, GroupRoot: true, Items: []DomainRankItem{}}
	}
	defer rows.Close()

	grouped := map[string]*rootAgg{}
	for rows.Next() {
		var host, app, rule, payload string
		var up, down, conns int64
		if err := rows.Scan(&host, &app, &rule, &payload, &up, &down, &conns); err != nil {
			continue
		}
		root := ExtractRootDomain(host)
		agg, ok := grouped[root]
		if !ok {
			agg = &rootAgg{
				host:       root,
				subdomains: make(map[string]struct{}),
				metaTotals: make(map[metaKey]int64),
			}
			grouped[root] = agg
		}
		tot := up + down
		agg.up += up
		agg.down += down
		agg.total += tot
		agg.conns += conns
		agg.subdomains[host] = struct{}{}
		agg.metaTotals[metaKey{app, rule, payload}] += tot
	}

	list := make([]*rootAgg, 0, len(grouped))
	for _, agg := range grouped {
		list = append(list, agg)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].total > list[j].total })
	if len(list) > lim {
		list = list[:lim]
	}

	items := make([]DomainRankItem, 0, len(list))
	for _, agg := range list {
		var bestKey metaKey
		var bestVal int64 = -1
		for k, v := range agg.metaTotals {
			if v > bestVal {
				bestVal = v
				bestKey = k
			}
		}
		items = append(items, DomainRankItem{
			Host:           agg.host,
			UploadBytes:    agg.up,
			DownloadBytes:  agg.down,
			TotalBytes:     agg.total,
			ConnCount:      agg.conns,
			SharePct:       pct(agg.total, grand),
			TopApp:         bestKey.app,
			TopRule:        bestKey.rule,
			TopRulePayload: bestKey.payload,
			SubdomainCount: len(agg.subdomains),
			GroupedRoot:    true,
		})
	}
	return TopDomainsResp{GrandTotalBytes: grand, GroupRoot: true, Items: items}
}

type RuleRankItem struct {
	Rule          string  `json:"rule"`
	RawRule       string  `json:"raw_rule"`
	RulePayload   string  `json:"rule_payload"`
	UploadBytes   int64   `json:"upload_bytes"`
	DownloadBytes int64   `json:"download_bytes"`
	TotalBytes    int64   `json:"total_bytes"`
	ConnCount     int64   `json:"conn_count"`
	SharePct      float64 `json:"share_pct"`
	TopApp        string  `json:"top_app"`
	TopDomain     string  `json:"top_domain"`
}

type TopRulesResp struct {
	GrandTotalBytes int64          `json:"grand_total_bytes"`
	Items           []RuleRankItem `json:"items"`
}

func (a *Analytics) GetTopRules(rangeKey, scope string, limit int, startParam, endParam string) TopRulesResp {
	cfg := a.cfg.Load()
	resolved := ResolveRange(rangeKey, cfg.BillingResetDay, startParam, endParam, time.Now())
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	grand := a.scopeTotal(scope, resolved.StartDate, resolved.EndDate)
	lim := clamp(limit, 1, 200)
	args := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate, lim)

	items := []RuleRankItem{}
	rows, err := a.db.SQL.Query(fmt.Sprintf(`
		SELECT rule, rule_payload, SUM(upload_bytes), SUM(download_bytes),
		       SUM(upload_bytes + download_bytes) AS total_bytes, SUM(conn_count)
		FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ?
		GROUP BY rule, rule_payload ORDER BY total_bytes DESC LIMIT ?`, scopeSQL), args...)
	if err != nil {
		return TopRulesResp{GrandTotalBytes: grand, Items: items}
	}
	defer rows.Close()

	for rows.Next() {
		var it RuleRankItem
		if err := rows.Scan(&it.RawRule, &it.RulePayload, &it.UploadBytes, &it.DownloadBytes, &it.TotalBytes, &it.ConnCount); err == nil {
			it.Rule = it.RawRule
			if it.Rule == "" {
				it.Rule = "(no rule)"
			}
			it.SharePct = pct(it.TotalBytes, grand)
			items = append(items, it)
		}
	}
	for i := range items {
		mArgs := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate, items[i].RawRule, items[i].RulePayload)
		_ = a.db.SQL.QueryRow(fmt.Sprintf(`
			SELECT app_name, effective_host FROM traffic_buckets
			WHERE %s AND bucket_date >= ? AND bucket_date <= ? AND rule = ? AND rule_payload = ?
			GROUP BY app_name, effective_host
			ORDER BY SUM(upload_bytes + download_bytes) DESC LIMIT 1`, scopeSQL),
			mArgs...,
		).Scan(&items[i].TopApp, &items[i].TopDomain)
	}
	return TopRulesResp{GrandTotalBytes: grand, Items: items}
}

type DrilldownRow struct {
	Label         string  `json:"label,omitempty"`
	Rule          string  `json:"rule,omitempty"`
	RulePayload   string  `json:"rule_payload,omitempty"`
	UploadBytes   int64   `json:"upload_bytes"`
	DownloadBytes int64   `json:"download_bytes"`
	TotalBytes    int64   `json:"total_bytes"`
	ConnCount     int64   `json:"conn_count"`
	SharePct      float64 `json:"share_pct"`
}

type ProcessRow struct {
	Process     string `json:"process"`
	ProcessPath string `json:"process_path"`
	TotalBytes  int64  `json:"total_bytes"`
	ConnCount   int64  `json:"conn_count"`
}

type DrilldownResp struct {
	Kind          string         `json:"kind"`
	Value         string         `json:"value"`
	Payload       string         `json:"payload"`
	Range         string         `json:"range"`
	UploadBytes   int64          `json:"upload_bytes"`
	DownloadBytes int64          `json:"download_bytes"`
	TotalBytes    int64          `json:"total_bytes"`
	ConnCount     int64          `json:"conn_count"`
	ByApp         []DrilldownRow `json:"by_app"`
	ByDomain      []DrilldownRow `json:"by_domain"`
	ByRule        []DrilldownRow `json:"by_rule"`
	Processes     []ProcessRow   `json:"processes"`
}

func (a *Analytics) GetDrilldown(kind, value, payload, rangeKey, scope, startParam, endParam string) (DrilldownResp, error) {
	cfg := a.cfg.Load()
	resolved := ResolveRange(rangeKey, cfg.BillingResetDay, startParam, endParam, time.Now())
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	baseParams := append(append([]any{}, scopeParams...), resolved.StartDate, resolved.EndDate)

	out := DrilldownResp{
		Kind:      kind,
		Value:     value,
		Payload:   payload,
		Range:     resolved.Label,
		ByApp:     []DrilldownRow{},
		ByDomain:  []DrilldownRow{},
		ByRule:    []DrilldownRow{},
		Processes: []ProcessRow{},
	}

	var filterSQL string
	var filterParams []any
	switch kind {
	case "app":
		filterSQL = "AND app_name = ?"
		filterParams = []any{value}
	case "domain":
		filterSQL = "AND effective_host = ?"
		filterParams = []any{value}
	case "root_domain":
		targetRoot := ExtractRootDomain(value)
		out.Value = targetRoot
		rows, err := a.db.SQL.Query(fmt.Sprintf(`
			SELECT DISTINCT effective_host FROM traffic_buckets
			WHERE %s AND bucket_date >= ? AND bucket_date <= ?`, scopeSQL), baseParams...)
		if err != nil {
			return out, nil
		}
		var matched []any
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err == nil && ExtractRootDomain(h) == targetRoot {
				matched = append(matched, h)
			}
		}
		_ = rows.Close()
		if len(matched) == 0 {
			return out, nil
		}
		ph := strings.TrimRight(strings.Repeat("?,", len(matched)), ",")
		filterSQL = fmt.Sprintf("AND effective_host IN (%s)", ph)
		filterParams = matched
	case "rule":
		rawRule := value
		if rawRule == "(no rule)" {
			rawRule = ""
		}
		filterSQL = "AND rule = ? AND rule_payload = ?"
		filterParams = []any{rawRule, payload}
	default:
		return out, fmt.Errorf("不支持的下钻维度: %s", kind)
	}

	qArgs := append(append([]any{}, baseParams...), filterParams...)
	_ = a.db.SQL.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(upload_bytes), 0), COALESCE(SUM(download_bytes), 0), COALESCE(SUM(conn_count), 0)
		FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ? %s`, scopeSQL, filterSQL),
		qArgs...,
	).Scan(&out.UploadBytes, &out.DownloadBytes, &out.ConnCount)
	out.TotalBytes = out.UploadBytes + out.DownloadBytes

	if kind == "domain" || kind == "root_domain" || kind == "rule" {
		if rows, err := a.db.SQL.Query(fmt.Sprintf(`
			SELECT app_name, SUM(upload_bytes), SUM(download_bytes),
			       SUM(upload_bytes + download_bytes) AS tot, SUM(conn_count)
			FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ? %s
			GROUP BY app_name ORDER BY tot DESC LIMIT 25`, scopeSQL, filterSQL), qArgs...); err == nil {
			defer rows.Close()
			for rows.Next() {
				var r DrilldownRow
				if err := rows.Scan(&r.Label, &r.UploadBytes, &r.DownloadBytes, &r.TotalBytes, &r.ConnCount); err == nil {
					r.SharePct = pct(r.TotalBytes, out.TotalBytes)
					out.ByApp = append(out.ByApp, r)
				}
			}
		}
	}

	if kind == "app" || kind == "root_domain" || kind == "rule" {
		if rows, err := a.db.SQL.Query(fmt.Sprintf(`
			SELECT effective_host, SUM(upload_bytes), SUM(download_bytes),
			       SUM(upload_bytes + download_bytes) AS tot, SUM(conn_count)
			FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ? %s
			GROUP BY effective_host ORDER BY tot DESC LIMIT 30`, scopeSQL, filterSQL), qArgs...); err == nil {
			defer rows.Close()
			for rows.Next() {
				var r DrilldownRow
				if err := rows.Scan(&r.Label, &r.UploadBytes, &r.DownloadBytes, &r.TotalBytes, &r.ConnCount); err == nil {
					r.SharePct = pct(r.TotalBytes, out.TotalBytes)
					out.ByDomain = append(out.ByDomain, r)
				}
			}
		}
	}

	if kind == "app" || kind == "domain" || kind == "root_domain" {
		if rows, err := a.db.SQL.Query(fmt.Sprintf(`
			SELECT rule, rule_payload, SUM(upload_bytes), SUM(download_bytes),
			       SUM(upload_bytes + download_bytes) AS tot, SUM(conn_count)
			FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ? %s
			GROUP BY rule, rule_payload ORDER BY tot DESC LIMIT 20`, scopeSQL, filterSQL), qArgs...); err == nil {
			defer rows.Close()
			for rows.Next() {
				var r DrilldownRow
				if err := rows.Scan(&r.Rule, &r.RulePayload, &r.UploadBytes, &r.DownloadBytes, &r.TotalBytes, &r.ConnCount); err == nil {
					r.SharePct = pct(r.TotalBytes, out.TotalBytes)
					out.ByRule = append(out.ByRule, r)
				}
			}
		}
	}

	if kind == "app" {
		if rows, err := a.db.SQL.Query(fmt.Sprintf(`
			SELECT process, process_path, SUM(upload_bytes + download_bytes) AS tot, SUM(conn_count)
			FROM traffic_buckets WHERE %s AND bucket_date >= ? AND bucket_date <= ? %s
			GROUP BY process, process_path ORDER BY tot DESC LIMIT 20`, scopeSQL, filterSQL), qArgs...); err == nil {
			defer rows.Close()
			for rows.Next() {
				var p ProcessRow
				if err := rows.Scan(&p.Process, &p.ProcessPath, &p.TotalBytes, &p.ConnCount); err == nil {
					out.Processes = append(out.Processes, p)
				}
			}
		}
	}
	return out, nil
}

type ConnectionsListResp struct {
	Total  int          `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
	Items  []ConnRecord `json:"items"`
}

func (a *Analytics) GetConnections(scope, search string, activeOnly bool, sortBy string, limit, offset int) ConnectionsListResp {
	scopeSQL, scopeParams := buildScopeClause(scope, "")
	clauses := []string{scopeSQL}
	params := append([]any{}, scopeParams...)

	if activeOnly {
		clauses = append(clauses, "closed_at IS NULL")
	}
	if term := strings.TrimSpace(search); term != "" {
		like := "%" + term + "%"
		clauses = append(clauses, "(app_name LIKE ? OR process LIKE ? OR process_path LIKE ? OR effective_host LIKE ? OR destination_ip LIKE ? OR rule LIKE ? OR rule_payload LIKE ? OR proxy_node LIKE ?)")
		for i := 0; i < 8; i++ {
			params = append(params, like)
		}
	}

	whereSQL := strings.Join(clauses, " AND ")
	orderSQL := "total_bytes DESC, last_seen DESC"
	if sortBy == "recent" {
		orderSQL = "last_seen DESC, total_bytes DESC"
	}

	var total int
	_ = a.db.SQL.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM connections WHERE %s", whereSQL), params...).Scan(&total)
	lim := clamp(limit, 1, 200)
	if offset < 0 {
		offset = 0
	}

	qArgs := append(append([]any{}, params...), lim, offset)
	items := []ConnRecord{}
	rows, err := a.db.SQL.Query(fmt.Sprintf(`
		SELECT id, first_seen, last_seen, closed_at, start_time,
		       app_name, process, process_path,
		       host, sniff_host, effective_host,
		       destination_ip, destination_port,
		       network, conn_type,
		       proxy_group, proxy_node, is_target,
		       rule, rule_payload,
		       upload_bytes, download_bytes, total_bytes
		FROM connections WHERE %s ORDER BY %s LIMIT ? OFFSET ?`, whereSQL, orderSQL), qArgs...)
	if err != nil {
		return ConnectionsListResp{Total: total, Limit: lim, Offset: offset, Items: items}
	}
	defer rows.Close()

	for rows.Next() {
		var r ConnRecord
		var closedAt, startTime sql.NullString
		if err := rows.Scan(
			&r.ID, &r.FirstSeen, &r.LastSeen, &closedAt, &startTime,
			&r.AppName, &r.Process, &r.ProcessPath,
			&r.Host, &r.SniffHost, &r.EffectiveHost,
			&r.DestinationIP, &r.DestinationPort,
			&r.Network, &r.ConnType,
			&r.ProxyGroup, &r.ProxyNode, &r.IsTarget,
			&r.Rule, &r.RulePayload,
			&r.UploadBytes, &r.DownloadBytes, &r.TotalBytes,
		); err == nil {
			if closedAt.Valid {
				v := closedAt.String
				r.ClosedAt = &v
			}
			r.StartTime = startTime.String
			items = append(items, r)
		}
	}
	return ConnectionsListResp{Total: total, Limit: lim, Offset: offset, Items: items}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
