package clash

import (
	"time"
)

const (
	DefaultMaxClosedConnections = 20000
	MinuteBucketsRetentionDays  = 30
	HourlyRollupAfterDays       = 90
	AutoVacuumPrunedThreshold   = 5000
	AutoVacuumFreelistBytes     = 10 * 1024 * 1024 // 10 MB
)

type MaintenanceResult struct {
	PrunedConnections   int64 `json:"pruned_connections"`
	PrunedMinuteBuckets int64 `json:"pruned_minute_buckets"`
	RolledUpBucketRows  int64 `json:"rolled_up_bucket_rows"`
	RolledUpDays        int   `json:"rolled_up_days"`
	Compacted           bool  `json:"compacted"`
	BeforeBytes         int64 `json:"before_bytes"`
	AfterBytes          int64 `json:"after_bytes"`
}

type StorageStats struct {
	DBSizeBytes       int64 `json:"db_size_bytes"`
	FreelistBytes     int64 `json:"freelist_bytes"`
	ActiveConnections int64 `json:"active_connections"`
	ClosedConnections int64 `json:"closed_connections"`
	TrafficBucketRows int64 `json:"traffic_bucket_rows"`
}

func (s *Store) GetStorageStats() StorageStats {
	stats := StorageStats{
		DBSizeBytes:   s.db.SizeBytes(),
		FreelistBytes: s.db.FreelistBytes(),
	}
	_ = s.db.SQL.QueryRow(`SELECT COUNT(*) FROM connections WHERE closed_at IS NULL`).Scan(&stats.ActiveConnections)
	_ = s.db.SQL.QueryRow(`SELECT COUNT(*) FROM connections WHERE closed_at IS NOT NULL`).Scan(&stats.ClosedConnections)
	_ = s.db.SQL.QueryRow(`SELECT COUNT(*) FROM traffic_buckets`).Scan(&stats.TrafficBucketRows)
	return stats
}

type rolledBucketRow struct {
	appName       string
	process       string
	processPath   string
	effectiveHost string
	proxyGroup    string
	proxyNode     string
	isTarget      int
	rule          string
	rulePayload   string
	uploadBytes   int64
	downloadBytes int64
	connCount     int64
}

// MaintainStorage enforces tiered retention across Clash tables and optionally
// compacts the SQLite database file with VACUUM when enough space can be reclaimed.
func (s *Store) MaintainStorage(retentionDays int, forceCompact bool) (MaintenanceResult, error) {
	if retentionDays < 0 {
		retentionDays = 0
	}
	res := MaintenanceResult{
		BeforeBytes: s.db.SizeBytes(),
	}

	s.db.WriteMu.Lock()
	err := s.runMaintenanceDeletes(retentionDays, &res)
	s.db.WriteMu.Unlock()
	if err != nil {
		res.AfterBytes = s.db.SizeBytes()
		return res, err
	}

	totalRemoved := res.PrunedConnections + res.PrunedMinuteBuckets + res.RolledUpBucketRows
	if forceCompact || totalRemoved >= AutoVacuumPrunedThreshold || s.db.FreelistBytes() >= AutoVacuumFreelistBytes {
		_, after, err := s.db.Vacuum()
		if err != nil {
			res.AfterBytes = s.db.SizeBytes()
			return res, err
		}
		res.Compacted = true
		res.AfterBytes = after
	} else {
		res.AfterBytes = s.db.SizeBytes()
	}
	return res, nil
}

func (s *Store) runMaintenanceDeletes(retentionDays int, res *MaintenanceResult) error {
	now := time.Now()

	// 1. Prune closed connections by age (retentionDays == 0 keeps only active connections).
	if retentionDays == 0 {
		r, err := s.db.SQL.Exec(`DELETE FROM connections WHERE closed_at IS NOT NULL`)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err == nil {
			res.PrunedConnections += n
		}
	} else {
		cutoff := now.AddDate(0, 0, -retentionDays).Format(time.RFC3339)
		r, err := s.db.SQL.Exec(
			`DELETE FROM connections WHERE closed_at IS NOT NULL AND closed_at < ?`,
			cutoff,
		)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err == nil {
			res.PrunedConnections += n
		}

		// 2. Enforce hard row cap on closed connections.
		var closedCount int64
		if err := s.db.SQL.QueryRow(`SELECT COUNT(*) FROM connections WHERE closed_at IS NOT NULL`).Scan(&closedCount); err == nil && closedCount > DefaultMaxClosedConnections {
			rCap, err := s.db.SQL.Exec(`
				DELETE FROM connections
				WHERE closed_at IS NOT NULL
				  AND id NOT IN (
					SELECT id FROM connections
					WHERE closed_at IS NOT NULL
					ORDER BY closed_at DESC
					LIMIT ?
				  )`,
				DefaultMaxClosedConnections,
			)
			if err != nil {
				return err
			}
			if n, err := rCap.RowsAffected(); err == nil {
				res.PrunedConnections += n
			}
		}
	}

	// 3. Prune old minute-level buckets used for AI session correlation.
	minuteCutoff := now.AddDate(0, 0, -MinuteBucketsRetentionDays).Format("2006-01-02")
	if rMin, err := s.db.SQL.Exec(`DELETE FROM traffic_minute_buckets WHERE bucket_date < ?`, minuteCutoff); err == nil {
		if n, err := rMin.RowsAffected(); err == nil {
			res.PrunedMinuteBuckets = n
		}
	}

	// 4. Roll up hourly traffic_buckets older than 90 days into daily rows (00:00:00).
	rollupCutoff := now.AddDate(0, 0, -HourlyRollupAfterDays).Format("2006-01-02")
	rows, err := s.db.SQL.Query(`
		SELECT DISTINCT bucket_date
		FROM traffic_buckets
		WHERE bucket_date < ?
		  AND bucket_hour != bucket_date || ' 00:00:00'`,
		rollupCutoff,
	)
	if err != nil {
		return err
	}
	var dates []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err == nil && d != "" {
			dates = append(dates, d)
		}
	}
	rows.Close()

	if len(dates) > 0 {
		tx, err := s.db.SQL.Begin()
		if err != nil {
			return err
		}
		for _, d := range dates {
			var beforeCount int64
			if err := tx.QueryRow(`SELECT COUNT(*) FROM traffic_buckets WHERE bucket_date = ?`, d).Scan(&beforeCount); err != nil {
				_ = tx.Rollback()
				return err
			}
			aggRows, err := tx.Query(`
				SELECT app_name, process, MAX(process_path), effective_host, proxy_group, proxy_node,
				       is_target, rule, rule_payload,
				       SUM(upload_bytes), SUM(download_bytes), SUM(conn_count)
				FROM traffic_buckets
				WHERE bucket_date = ?
				GROUP BY app_name, process, effective_host, proxy_group, proxy_node, is_target, rule, rule_payload`,
				d,
			)
			if err != nil {
				_ = tx.Rollback()
				return err
			}
			var agg []rolledBucketRow
			for aggRows.Next() {
				var item rolledBucketRow
				if err := aggRows.Scan(
					&item.appName, &item.process, &item.processPath, &item.effectiveHost,
					&item.proxyGroup, &item.proxyNode, &item.isTarget, &item.rule, &item.rulePayload,
					&item.uploadBytes, &item.downloadBytes, &item.connCount,
				); err != nil {
					aggRows.Close()
					_ = tx.Rollback()
					return err
				}
				agg = append(agg, item)
			}
			aggRows.Close()

			if _, err := tx.Exec(`DELETE FROM traffic_buckets WHERE bucket_date = ?`, d); err != nil {
				_ = tx.Rollback()
				return err
			}
			bucketHour := d + " 00:00:00"
			for _, item := range agg {
				if _, err := tx.Exec(`
					INSERT INTO traffic_buckets (
						bucket_hour, bucket_date, app_name, process, process_path,
						effective_host, proxy_group, proxy_node, is_target, rule, rule_payload,
						upload_bytes, download_bytes, conn_count
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					bucketHour, d, item.appName, item.process, item.processPath,
					item.effectiveHost, item.proxyGroup, item.proxyNode, item.isTarget, item.rule, item.rulePayload,
					item.uploadBytes, item.downloadBytes, item.connCount,
				); err != nil {
					_ = tx.Rollback()
					return err
				}
			}
			res.RolledUpDays++
			if beforeCount > int64(len(agg)) {
				res.RolledUpBucketRows += beforeCount - int64(len(agg))
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}

	return nil
}

// PruneOldConnections is a compatibility wrapper around MaintainStorage.
func (s *Store) PruneOldConnections(retentionDays int) (int64, error) {
	res, err := s.MaintainStorage(retentionDays, false)
	return res.PrunedConnections, err
}
