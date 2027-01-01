package clash

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS connections (
    id TEXT PRIMARY KEY,
    first_seen TEXT NOT NULL,
    last_seen TEXT NOT NULL,
    closed_at TEXT,
    start_time TEXT,
    app_name TEXT NOT NULL,
    process TEXT NOT NULL,
    process_path TEXT NOT NULL,
    host TEXT NOT NULL,
    sniff_host TEXT NOT NULL,
    effective_host TEXT NOT NULL,
    destination_ip TEXT NOT NULL,
    destination_port TEXT NOT NULL,
    network TEXT NOT NULL,
    conn_type TEXT NOT NULL,
    chains_json TEXT NOT NULL,
    proxy_group TEXT NOT NULL,
    proxy_node TEXT NOT NULL,
    is_target INTEGER NOT NULL,
    rule TEXT NOT NULL,
    rule_payload TEXT NOT NULL,
    upload_bytes INTEGER NOT NULL DEFAULT 0,
    download_bytes INTEGER NOT NULL DEFAULT 0,
    total_bytes INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_connections_target_last_seen ON connections (is_target, last_seen);
CREATE INDEX IF NOT EXISTS idx_connections_closed_at ON connections (closed_at);
CREATE INDEX IF NOT EXISTS idx_connections_app_name ON connections (app_name);
CREATE INDEX IF NOT EXISTS idx_connections_effective_host ON connections (effective_host);

CREATE TABLE IF NOT EXISTS traffic_buckets (
    bucket_hour TEXT NOT NULL,
    bucket_date TEXT NOT NULL,
    app_name TEXT NOT NULL,
    process TEXT NOT NULL,
    process_path TEXT NOT NULL,
    effective_host TEXT NOT NULL,
    proxy_group TEXT NOT NULL,
    proxy_node TEXT NOT NULL,
    is_target INTEGER NOT NULL,
    rule TEXT NOT NULL,
    rule_payload TEXT NOT NULL,
    upload_bytes INTEGER NOT NULL DEFAULT 0,
    download_bytes INTEGER NOT NULL DEFAULT 0,
    conn_count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (
        bucket_hour, app_name, process, effective_host,
        proxy_group, proxy_node, is_target, rule, rule_payload
    )
);
CREATE INDEX IF NOT EXISTS idx_buckets_date_target ON traffic_buckets (bucket_date, is_target);
CREATE INDEX IF NOT EXISTS idx_buckets_target_date_app ON traffic_buckets (is_target, bucket_date, app_name);
CREATE INDEX IF NOT EXISTS idx_buckets_target_date_host ON traffic_buckets (is_target, bucket_date, effective_host);

CREATE TABLE IF NOT EXISTS cycle_offsets (
    cycle_id TEXT PRIMARY KEY,
    offset_bytes INTEGER NOT NULL DEFAULT 0,
    note TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS collector_heartbeat (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    connected INTEGER NOT NULL,
    mihomo_version TEXT,
    endpoint TEXT,
    last_poll_at TEXT,
    active_conns INTEGER NOT NULL DEFAULT 0,
    active_target_conns INTEGER NOT NULL DEFAULT 0,
    error_msg TEXT
);

CREATE TABLE IF NOT EXISTS traffic_audit_buckets (
    bucket_hour TEXT PRIMARY KEY,
    bucket_date TEXT NOT NULL,
    kernel_upload_bytes INTEGER NOT NULL DEFAULT 0,
    kernel_download_bytes INTEGER NOT NULL DEFAULT 0,
    observed_upload_bytes INTEGER NOT NULL DEFAULT 0,
    observed_download_bytes INTEGER NOT NULL DEFAULT 0,
    core_resets INTEGER NOT NULL DEFAULT 0,
    sampling_gaps INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_audit_buckets_date ON traffic_audit_buckets (bucket_date);

CREATE TABLE IF NOT EXISTS collector_audit_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    socket_identity TEXT NOT NULL DEFAULT '',
    last_poll_ts REAL NOT NULL DEFAULT 0,
    last_upload_total INTEGER NOT NULL DEFAULT 0,
    last_download_total INTEGER NOT NULL DEFAULT 0,
    recent_gaps_json TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE IF NOT EXISTS traffic_minute_buckets (
    bucket_minute TEXT NOT NULL,
    bucket_date TEXT NOT NULL,
    app_name TEXT NOT NULL,
    effective_host TEXT NOT NULL,
    upload_bytes INTEGER NOT NULL DEFAULT 0,
    download_bytes INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (bucket_minute, app_name, effective_host)
);
CREATE INDEX IF NOT EXISTS idx_minute_buckets_date ON traffic_minute_buckets (bucket_date);
`

type ConnRecord struct {
	ID              string  `json:"id"`
	FirstSeen       string  `json:"first_seen"`
	LastSeen        string  `json:"last_seen"`
	ClosedAt        *string `json:"closed_at"`
	StartTime       string  `json:"start_time"`
	AppName         string  `json:"app_name"`
	Process         string  `json:"process"`
	ProcessPath     string  `json:"process_path"`
	Host            string  `json:"host"`
	SniffHost       string  `json:"sniff_host"`
	EffectiveHost   string  `json:"effective_host"`
	DestinationIP   string  `json:"destination_ip"`
	DestinationPort string  `json:"destination_port"`
	Network         string  `json:"network"`
	ConnType        string  `json:"conn_type"`
	ChainsJSON      string  `json:"-"`
	ProxyGroup      string  `json:"proxy_group"`
	ProxyNode       string  `json:"proxy_node"`
	IsTarget        int     `json:"is_target"`
	Rule            string  `json:"rule"`
	RulePayload     string  `json:"rule_payload"`
	UploadBytes     int64   `json:"upload_bytes"`
	DownloadBytes   int64   `json:"download_bytes"`
	TotalBytes      int64   `json:"total_bytes"`
}

type BucketKey struct {
	BucketHour    string
	BucketDate    string
	AppName       string
	Process       string
	ProcessPath   string
	EffectiveHost string
	ProxyGroup    string
	ProxyNode     string
	IsTarget      int
	Rule          string
	RulePayload   string
}

type BucketDelta struct {
	Key           BucketKey
	UploadBytes   int64
	DownloadBytes int64
	ConnCount     int64
}

type AuditBucketKey struct {
	BucketHour string
	BucketDate string
}

type MinuteBucketKey struct {
	BucketMinute  string
	BucketDate    string
	AppName       string
	EffectiveHost string
}

type MinuteBucketDelta struct {
	Key           MinuteBucketKey
	UploadBytes   int64
	DownloadBytes int64
}

type AuditBucketDelta struct {
	Key                   AuditBucketKey
	KernelUploadBytes     int64
	KernelDownloadBytes   int64
	ObservedUploadBytes   int64
	ObservedDownloadBytes int64
	CoreResets            int64
	SamplingGaps          int64
}

type GapEvent struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type AuditState struct {
	SocketIdentity    string
	LastPollTS        float64
	LastUploadTotal   int64
	LastDownloadTotal int64
	RecentGaps        []GapEvent
}

type Heartbeat struct {
	Connected         bool   `json:"connected"`
	MihomoVersion     string `json:"mihomo_version"`
	Endpoint          string `json:"endpoint"`
	LastPollAt        string `json:"last_poll_at"`
	ActiveConns       int    `json:"active_conns"`
	ActiveTargetConns int    `json:"active_target_conns"`
	ErrorMsg          string `json:"error_msg"`
}

type CycleOffset struct {
	CycleID     string `json:"cycle_id"`
	OffsetBytes int64  `json:"offset_bytes"`
	Note        string `json:"note"`
	UpdatedAt   string `json:"updated_at"`
}

type ClosedUpdate struct {
	ID       string
	ClosedAt string
}

type Store struct {
	db *core.DB
}

func NewStore(db *core.DB) (*Store, error) {
	s := &Store{db: db}
	db.WriteMu.Lock()
	defer db.WriteMu.Unlock()
	if _, err := db.SQL.Exec(schemaSQL); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) LoadOpenConnections() ([]ConnRecord, error) {
	rows, err := s.db.SQL.Query(`
		SELECT id, first_seen, last_seen, start_time, app_name, process, process_path,
		       host, sniff_host, effective_host, destination_ip, destination_port,
		       network, conn_type, chains_json, proxy_group, proxy_node, is_target,
		       rule, rule_payload, upload_bytes, download_bytes
		FROM connections WHERE closed_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ConnRecord
	for rows.Next() {
		var r ConnRecord
		var startTime sql.NullString
		if err := rows.Scan(
			&r.ID, &r.FirstSeen, &r.LastSeen, &startTime, &r.AppName, &r.Process, &r.ProcessPath,
			&r.Host, &r.SniffHost, &r.EffectiveHost, &r.DestinationIP, &r.DestinationPort,
			&r.Network, &r.ConnType, &r.ChainsJSON, &r.ProxyGroup, &r.ProxyNode, &r.IsTarget,
			&r.Rule, &r.RulePayload, &r.UploadBytes, &r.DownloadBytes,
		); err != nil {
			return nil, err
		}
		r.StartTime = startTime.String
		r.TotalBytes = r.UploadBytes + r.DownloadBytes
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetHostsForDate(bucketDate string) (map[string]struct{}, error) {
	rows, err := s.db.SQL.Query(
		`SELECT DISTINCT effective_host FROM traffic_buckets WHERE bucket_date = ? AND effective_host != '__other__'`,
		bucketDate,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err == nil && h != "" {
			out[h] = struct{}{}
		}
	}
	return out, rows.Err()
}

func (s *Store) FlushBatch(
	conns []ConnRecord,
	buckets []BucketDelta,
	closed []ClosedUpdate,
	auditBuckets []AuditBucketDelta,
	auditState *AuditState,
	hb *Heartbeat,
	minuteBuckets ...MinuteBucketDelta,
) error {
	if len(conns) == 0 && len(buckets) == 0 && len(closed) == 0 && len(auditBuckets) == 0 && auditState == nil && hb == nil && len(minuteBuckets) == 0 {
		return nil
	}
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()

	tx, err := s.db.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if len(conns) > 0 {
		stmt, err2 := tx.Prepare(`
			INSERT INTO connections (
				id, first_seen, last_seen, closed_at, start_time,
				app_name, process, process_path,
				host, sniff_host, effective_host,
				destination_ip, destination_port,
				network, conn_type,
				chains_json, proxy_group, proxy_node, is_target,
				rule, rule_payload,
				upload_bytes, download_bytes, total_bytes
			) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET
				last_seen = excluded.last_seen,
				closed_at = excluded.closed_at,
				app_name = excluded.app_name,
				process = excluded.process,
				process_path = excluded.process_path,
				host = excluded.host,
				sniff_host = excluded.sniff_host,
				effective_host = excluded.effective_host,
				chains_json = excluded.chains_json,
				proxy_group = excluded.proxy_group,
				proxy_node = excluded.proxy_node,
				is_target = excluded.is_target,
				rule = excluded.rule,
				rule_payload = excluded.rule_payload,
				upload_bytes = excluded.upload_bytes,
				download_bytes = excluded.download_bytes,
				total_bytes = excluded.total_bytes`)
		if err2 != nil {
			err = err2
			return err
		}
		for _, r := range conns {
			if _, err = stmt.Exec(
				r.ID, r.FirstSeen, r.LastSeen, r.ClosedAt, r.StartTime,
				r.AppName, r.Process, r.ProcessPath,
				r.Host, r.SniffHost, r.EffectiveHost,
				r.DestinationIP, r.DestinationPort,
				r.Network, r.ConnType,
				r.ChainsJSON, r.ProxyGroup, r.ProxyNode, r.IsTarget,
				r.Rule, r.RulePayload,
				r.UploadBytes, r.DownloadBytes, r.TotalBytes,
			); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if len(buckets) > 0 {
		stmt, err2 := tx.Prepare(`
			INSERT INTO traffic_buckets (
				bucket_hour, bucket_date,
				app_name, process, process_path,
				effective_host,
				proxy_group, proxy_node, is_target,
				rule, rule_payload,
				upload_bytes, download_bytes, conn_count
			) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(
				bucket_hour, app_name, process, effective_host,
				proxy_group, proxy_node, is_target, rule, rule_payload
			) DO UPDATE SET
				upload_bytes = upload_bytes + excluded.upload_bytes,
				download_bytes = download_bytes + excluded.download_bytes,
				conn_count = conn_count + excluded.conn_count,
				process_path = CASE WHEN excluded.process_path != '' THEN excluded.process_path ELSE process_path END`)
		if err2 != nil {
			err = err2
			return err
		}
		for _, b := range buckets {
			if _, err = stmt.Exec(
				b.Key.BucketHour, b.Key.BucketDate,
				b.Key.AppName, b.Key.Process, b.Key.ProcessPath,
				b.Key.EffectiveHost,
				b.Key.ProxyGroup, b.Key.ProxyNode, b.Key.IsTarget,
				b.Key.Rule, b.Key.RulePayload,
				b.UploadBytes, b.DownloadBytes, b.ConnCount,
			); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if len(closed) > 0 {
		stmt, err2 := tx.Prepare(`
			UPDATE connections
			SET closed_at = ?, last_seen = CASE WHEN last_seen < ? THEN ? ELSE last_seen END
			WHERE id = ? AND closed_at IS NULL`)
		if err2 != nil {
			err = err2
			return err
		}
		for _, c := range closed {
			if _, err = stmt.Exec(c.ClosedAt, c.ClosedAt, c.ClosedAt, c.ID); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if len(minuteBuckets) > 0 {
		stmt, err2 := tx.Prepare(`
			INSERT INTO traffic_minute_buckets (
				bucket_minute, bucket_date, app_name, effective_host, upload_bytes, download_bytes
			) VALUES (?,?,?,?,?,?)
			ON CONFLICT(bucket_minute, app_name, effective_host) DO UPDATE SET
				upload_bytes = upload_bytes + excluded.upload_bytes,
				download_bytes = download_bytes + excluded.download_bytes`)
		if err2 != nil {
			err = err2
			return err
		}
		for _, mb := range minuteBuckets {
			if _, err = stmt.Exec(
				mb.Key.BucketMinute, mb.Key.BucketDate, mb.Key.AppName, mb.Key.EffectiveHost,
				mb.UploadBytes, mb.DownloadBytes,
			); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if len(auditBuckets) > 0 {
		stmt, err2 := tx.Prepare(`
			INSERT INTO traffic_audit_buckets (
				bucket_hour, bucket_date,
				kernel_upload_bytes, kernel_download_bytes,
				observed_upload_bytes, observed_download_bytes,
				core_resets, sampling_gaps
			) VALUES (?,?,?,?,?,?,?,?)
			ON CONFLICT(bucket_hour) DO UPDATE SET
				kernel_upload_bytes = kernel_upload_bytes + excluded.kernel_upload_bytes,
				kernel_download_bytes = kernel_download_bytes + excluded.kernel_download_bytes,
				observed_upload_bytes = observed_upload_bytes + excluded.observed_upload_bytes,
				observed_download_bytes = observed_download_bytes + excluded.observed_download_bytes,
				core_resets = core_resets + excluded.core_resets,
				sampling_gaps = sampling_gaps + excluded.sampling_gaps`)
		if err2 != nil {
			err = err2
			return err
		}
		for _, a := range auditBuckets {
			if _, err = stmt.Exec(
				a.Key.BucketHour, a.Key.BucketDate,
				a.KernelUploadBytes, a.KernelDownloadBytes,
				a.ObservedUploadBytes, a.ObservedDownloadBytes,
				a.CoreResets, a.SamplingGaps,
			); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if auditState != nil {
		gapsJSON, _ := json.Marshal(auditState.RecentGaps)
		if _, err = tx.Exec(`
			INSERT INTO collector_audit_state (
				id, socket_identity, last_poll_ts,
				last_upload_total, last_download_total, recent_gaps_json
			) VALUES (1,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET
				socket_identity = excluded.socket_identity,
				last_poll_ts = excluded.last_poll_ts,
				last_upload_total = excluded.last_upload_total,
				last_download_total = excluded.last_download_total,
				recent_gaps_json = excluded.recent_gaps_json`,
			auditState.SocketIdentity, auditState.LastPollTS,
			auditState.LastUploadTotal, auditState.LastDownloadTotal, string(gapsJSON),
		); err != nil {
			return err
		}
	}

	if hb != nil {
		if err = upsertHeartbeat(tx, *hb); err != nil {
			return err
		}
	}

	err = tx.Commit()
	return err
}

func upsertHeartbeat(exec interface {
	Exec(query string, args ...any) (sql.Result, error)
}, hb Heartbeat) error {
	connInt := 0
	if hb.Connected {
		connInt = 1
	}
	_, err := exec.Exec(`
		INSERT INTO collector_heartbeat (
			id, connected, mihomo_version, endpoint, last_poll_at,
			active_conns, active_target_conns, error_msg
		) VALUES (1,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			connected = excluded.connected,
			mihomo_version = COALESCE(NULLIF(excluded.mihomo_version, ''), mihomo_version),
			endpoint = COALESCE(NULLIF(excluded.endpoint, ''), endpoint),
			last_poll_at = excluded.last_poll_at,
			active_conns = excluded.active_conns,
			active_target_conns = excluded.active_target_conns,
			error_msg = excluded.error_msg`,
		connInt, hb.MihomoVersion, hb.Endpoint, hb.LastPollAt,
		hb.ActiveConns, hb.ActiveTargetConns, hb.ErrorMsg,
	)
	return err
}

func (s *Store) UpdateHeartbeat(hb Heartbeat) error {
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	return upsertHeartbeat(s.db.SQL, hb)
}

func (s *Store) GetHeartbeat() (Heartbeat, bool) {
	var hb Heartbeat
	var connInt int
	var ver, ep, last, errMsg sql.NullString
	err := s.db.SQL.QueryRow(`
		SELECT connected, mihomo_version, endpoint, last_poll_at, active_conns, active_target_conns, error_msg
		FROM collector_heartbeat WHERE id = 1`).
		Scan(&connInt, &ver, &ep, &last, &hb.ActiveConns, &hb.ActiveTargetConns, &errMsg)
	if err != nil {
		return hb, false
	}
	hb.Connected = connInt == 1
	hb.MihomoVersion = ver.String
	hb.Endpoint = ep.String
	hb.LastPollAt = last.String
	hb.ErrorMsg = errMsg.String
	return hb, true
}

func (s *Store) GetAuditState() (AuditState, bool) {
	var st AuditState
	var gapsJSON string
	err := s.db.SQL.QueryRow(`
		SELECT socket_identity, last_poll_ts, last_upload_total, last_download_total, recent_gaps_json
		FROM collector_audit_state WHERE id = 1`).
		Scan(&st.SocketIdentity, &st.LastPollTS, &st.LastUploadTotal, &st.LastDownloadTotal, &gapsJSON)
	if err != nil {
		return st, false
	}
	_ = json.Unmarshal([]byte(gapsJSON), &st.RecentGaps)
	return st, true
}

func (s *Store) GetCycleOffset(cycleID string) CycleOffset {
	out := CycleOffset{CycleID: cycleID}
	_ = s.db.SQL.QueryRow(
		`SELECT offset_bytes, note, updated_at FROM cycle_offsets WHERE cycle_id = ?`,
		cycleID,
	).Scan(&out.OffsetBytes, &out.Note, &out.UpdatedAt)
	return out
}

func (s *Store) SetCycleOffset(cycleID string, offsetBytes int64, note string) (CycleOffset, error) {
	if offsetBytes < 0 {
		offsetBytes = 0
	}
	updatedAt := time.Now().Format(time.RFC3339)
	s.db.WriteMu.Lock()
	_, err := s.db.SQL.Exec(`
		INSERT INTO cycle_offsets (cycle_id, offset_bytes, note, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(cycle_id) DO UPDATE SET
			offset_bytes = excluded.offset_bytes,
			note = excluded.note,
			updated_at = excluded.updated_at`,
		cycleID, offsetBytes, note, updatedAt,
	)
	s.db.WriteMu.Unlock()
	if err != nil {
		return CycleOffset{}, err
	}
	return s.GetCycleOffset(cycleID), nil
}

func (s *Store) PruneOldConnections(retentionDays int) (int64, error) {
	if retentionDays < 1 {
		retentionDays = 1
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays).Format(time.RFC3339)
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	res, err := s.db.SQL.Exec(
		`DELETE FROM connections WHERE closed_at IS NOT NULL AND closed_at < ?`,
		cutoff,
	)
	if err != nil {
		return 0, err
	}
	minuteCutoff := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	_, _ = s.db.SQL.Exec(`DELETE FROM traffic_minute_buckets WHERE bucket_date < ?`, minuteCutoff)
	return res.RowsAffected()
}
