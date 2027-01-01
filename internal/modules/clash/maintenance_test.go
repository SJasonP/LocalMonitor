package clash

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

func insertTestConn(t *testing.T, store *Store, id string, closedAt *string) {
	t.Helper()
	nowStr := time.Now().Format(time.RFC3339)
	_, err := store.db.SQL.Exec(`
		INSERT INTO connections (
			id, first_seen, last_seen, closed_at, start_time,
			app_name, process, process_path, host, sniff_host, effective_host,
			destination_ip, destination_port, network, conn_type, chains_json,
			proxy_group, proxy_node, is_target, rule, rule_payload,
			upload_bytes, download_bytes, total_bytes
		) VALUES (?, ?, ?, ?, ?, 'App', 'app', '/app', 'example.com', '', 'example.com',
		          '1.1.1.1', '443', 'tcp', 'https', '["PROXY"]',
		          'PROXY', 'node1', 1, 'DOMAIN', 'example.com',
		          10, 20, 30)`,
		id, nowStr, nowStr, closedAt, nowStr,
	)
	if err != nil {
		t.Fatalf("insertTestConn %s: %v", id, err)
	}
}

func TestMaintainStoragePruneCapRollupAndVacuum(t *testing.T) {
	db, err := core.OpenDB(filepath.Join(t.TempDir(), "localmonitor.db"))
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer db.Close()

	store, err := NewStore(db)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	now := time.Now()
	oldClosed := now.AddDate(0, 0, -5).Format(time.RFC3339)
	recentClosed := now.AddDate(0, 0, -1).Format(time.RFC3339)

	insertTestConn(t, store, "active-1", nil)
	insertTestConn(t, store, "closed-old", &oldClosed)
	insertTestConn(t, store, "closed-recent", &recentClosed)

	// Minute buckets: 1 old (40d), 1 today
	oldMinDate := now.AddDate(0, 0, -40).Format("2006-01-02")
	todayDate := now.Format("2006-01-02")
	if _, err := db.SQL.Exec(`
		INSERT INTO traffic_minute_buckets (bucket_minute, bucket_date, app_name, effective_host, upload_bytes, download_bytes)
		VALUES (?, ?, 'App', 'example.com', 100, 200),
		       (?, ?, 'App', 'example.com', 300, 400)`,
		oldMinDate+" 12:00", oldMinDate,
		todayDate+" 12:00", todayDate,
	); err != nil {
		t.Fatalf("insert minute buckets: %v", err)
	}

	// Hourly traffic buckets: 3 rows on an old date (100d ago), 2 rows today
	oldDate := now.AddDate(0, 0, -100).Format("2006-01-02")
	for _, h := range []string{"01:00:00", "02:00:00", "03:00:00"} {
		if _, err := db.SQL.Exec(`
			INSERT INTO traffic_buckets (
				bucket_hour, bucket_date, app_name, process, process_path,
				effective_host, proxy_group, proxy_node, is_target, rule, rule_payload,
				upload_bytes, download_bytes, conn_count
			) VALUES (?, ?, 'App', 'app', '/app', 'example.com', 'PROXY', 'node1', 1, 'DOMAIN', 'example.com', 100, 200, 2)`,
			oldDate+" "+h, oldDate,
		); err != nil {
			t.Fatalf("insert old bucket %s: %v", h, err)
		}
	}
	for _, h := range []string{"08:00:00", "09:00:00"} {
		if _, err := db.SQL.Exec(`
			INSERT INTO traffic_buckets (
				bucket_hour, bucket_date, app_name, process, process_path,
				effective_host, proxy_group, proxy_node, is_target, rule, rule_payload,
				upload_bytes, download_bytes, conn_count
			) VALUES (?, ?, 'App', 'app', '/app', 'example.com', 'PROXY', 'node1', 1, 'DOMAIN', 'example.com', 50, 60, 1)`,
			todayDate+" "+h, todayDate,
		); err != nil {
			t.Fatalf("insert today bucket %s: %v", h, err)
		}
	}

	res, err := store.MaintainStorage(3, true)
	if err != nil {
		t.Fatalf("MaintainStorage(3, true): %v", err)
	}
	if !res.Compacted {
		t.Fatalf("expected Compacted=true")
	}
	if res.PrunedConnections != 1 {
		t.Fatalf("expected 1 pruned conn, got %d", res.PrunedConnections)
	}
	if res.PrunedMinuteBuckets != 1 {
		t.Fatalf("expected 1 pruned minute bucket, got %d", res.PrunedMinuteBuckets)
	}
	if res.RolledUpDays != 1 || res.RolledUpBucketRows != 2 {
		t.Fatalf("unexpected rollup result: days=%d rows=%d", res.RolledUpDays, res.RolledUpBucketRows)
	}

	// Verify active + recent closed survive
	stats := store.GetStorageStats()
	if stats.ActiveConnections != 1 || stats.ClosedConnections != 1 {
		t.Fatalf("unexpected conn counts: active=%d closed=%d", stats.ActiveConnections, stats.ClosedConnections)
	}

	// Verify old date rolled up to single 00:00:00 row with summed totals
	var oldRows int
	var oldHour string
	var upSum, downSum, connSum int64
	if err := db.SQL.QueryRow(`
		SELECT COUNT(*), MIN(bucket_hour), SUM(upload_bytes), SUM(download_bytes), SUM(conn_count)
		FROM traffic_buckets WHERE bucket_date = ?`, oldDate,
	).Scan(&oldRows, &oldHour, &upSum, &downSum, &connSum); err != nil {
		t.Fatalf("query rolled up old date: %v", err)
	}
	if oldRows != 1 || oldHour != oldDate+" 00:00:00" || upSum != 300 || downSum != 600 || connSum != 6 {
		t.Fatalf("unexpected rolled up row: rows=%d hour=%s up=%d down=%d conn=%d", oldRows, oldHour, upSum, downSum, connSum)
	}

	// Verify today's 2 hourly rows untouched
	var todayRows int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM traffic_buckets WHERE bucket_date = ?`, todayDate).Scan(&todayRows); err != nil {
		t.Fatalf("query today buckets: %v", err)
	}
	if todayRows != 2 {
		t.Fatalf("expected 2 today hourly rows, got %d", todayRows)
	}

	// Verify retentionDays=0 deletes all closed connections while preserving active
	res0, err := store.MaintainStorage(0, false)
	if err != nil {
		t.Fatalf("MaintainStorage(0, false): %v", err)
	}
	if res0.PrunedConnections != 1 {
		t.Fatalf("expected 1 closed conn pruned at retention=0, got %d", res0.PrunedConnections)
	}
	stats0 := store.GetStorageStats()
	if stats0.ActiveConnections != 1 || stats0.ClosedConnections != 0 {
		t.Fatalf("expected active=1 closed=0 after retention=0, got active=%d closed=%d", stats0.ActiveConnections, stats0.ClosedConnections)
	}
}
