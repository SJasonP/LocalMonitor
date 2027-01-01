package aiusage

import (
	"database/sql"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

const aiUsageSchemaSQL = `
CREATE TABLE IF NOT EXISTS ai_model_prices (
    model_id TEXT PRIMARY KEY,
    source_provider TEXT NOT NULL DEFAULT '',
    input_per_1m REAL NOT NULL DEFAULT 0,
    cached_per_1m REAL NOT NULL DEFAULT 0,
    cache_write_per_1m REAL NOT NULL DEFAULT 0,
    output_per_1m REAL NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ai_pricing_meta (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    source_url TEXT NOT NULL DEFAULT '',
    model_count INTEGER NOT NULL DEFAULT 0,
    last_synced_at TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS ai_file_state (
    path TEXT PRIMARY KEY,
    provider TEXT NOT NULL,
    session_id TEXT NOT NULL,
    file_size INTEGER NOT NULL DEFAULT 0,
    mod_time_nano INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ai_sessions (
    provider TEXT NOT NULL,
    session_id TEXT NOT NULL,
    provider_name TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    cwd TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (provider, session_id)
);

CREATE TABLE IF NOT EXISTS ai_session_minutes (
    provider TEXT NOT NULL,
    session_id TEXT NOT NULL,
    bucket_minute TEXT NOT NULL,
    bucket_date TEXT NOT NULL,
    model TEXT NOT NULL,
    turns INTEGER NOT NULL DEFAULT 0,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    cached_tokens INTEGER NOT NULL DEFAULT 0,
    cache_write_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    reasoning_tokens INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (provider, session_id, bucket_minute, model)
);

CREATE INDEX IF NOT EXISTS idx_ai_minutes_date ON ai_session_minutes (bucket_date, provider);
CREATE INDEX IF NOT EXISTS idx_ai_minutes_sess ON ai_session_minutes (provider, session_id);
`

type FileState struct {
	Path        string
	Provider    string
	SessionID   string
	FileSize    int64
	ModTimeNano int64
	UpdatedAt   string
}

type StoredSession struct {
	Provider     string
	SessionID    string
	ProviderName string
	Title        string
	Cwd          string
	StartedAt    string
	UpdatedAt    string
}

type StoredMinuteRow struct {
	Provider         string
	SessionID        string
	BucketMinute     string
	BucketDate       string
	Model            string
	Turns            int
	InputTokens      int64
	CachedTokens     int64
	CacheWriteTokens int64
	OutputTokens     int64
	ReasoningTokens  int64
}

type Store struct {
	db *core.DB
}

func NewStore(db *core.DB) (*Store, error) {
	s := &Store{db: db}
	db.WriteMu.Lock()
	defer db.WriteMu.Unlock()
	if _, err := db.SQL.Exec(aiUsageSchemaSQL); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) LoadModelPrices() (map[string]ModelRate, error) {
	rows, err := s.db.SQL.Query(`
		SELECT model_id, input_per_1m, cached_per_1m, cache_write_per_1m, output_per_1m
		FROM ai_model_prices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]ModelRate)
	for rows.Next() {
		var id string
		var r ModelRate
		if err := rows.Scan(&id, &r.InputPer1M, &r.CachedPer1M, &r.CacheWritePer1M, &r.OutputPer1M); err == nil && id != "" {
			out[id] = r
		}
	}
	return out, rows.Err()
}

func (s *Store) SaveModelPrices(sourceURL string, prices map[string]SyncedPrice) error {
	now := time.Now().Format(time.RFC3339)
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

	if _, err = tx.Exec(`DELETE FROM ai_model_prices`); err != nil {
		return err
	}
	stmt, err2 := tx.Prepare(`
		INSERT INTO ai_model_prices (
			model_id, source_provider, input_per_1m, cached_per_1m, cache_write_per_1m, output_per_1m, updated_at
		) VALUES (?,?,?,?,?,?,?)`)
	if err2 != nil {
		err = err2
		return err
	}
	for id, sp := range prices {
		if _, err = stmt.Exec(
			id, sp.SourceProvider,
			sp.Rate.InputPer1M, sp.Rate.CachedPer1M, sp.Rate.CacheWritePer1M, sp.Rate.OutputPer1M,
			now,
		); err != nil {
			_ = stmt.Close()
			return err
		}
	}
	_ = stmt.Close()

	if _, err = tx.Exec(`
		INSERT INTO ai_pricing_meta (id, source_url, model_count, last_synced_at, last_error)
		VALUES (1, ?, ?, ?, '')
		ON CONFLICT(id) DO UPDATE SET
			source_url = excluded.source_url,
			model_count = excluded.model_count,
			last_synced_at = excluded.last_synced_at,
			last_error = ''`,
		sourceURL, len(prices), now,
	); err != nil {
		return err
	}
	err = tx.Commit()
	return err
}

func (s *Store) RecordPricingError(sourceURL, errMsg string) {
	if len(errMsg) > 300 {
		errMsg = errMsg[:300]
	}
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	_, _ = s.db.SQL.Exec(`
		INSERT INTO ai_pricing_meta (id, source_url, model_count, last_synced_at, last_error)
		VALUES (1, ?, 0, '', ?)
		ON CONFLICT(id) DO UPDATE SET
			source_url = excluded.source_url,
			last_error = excluded.last_error`,
		sourceURL, errMsg,
	)
}

func (s *Store) GetPricingMeta() PricingMeta {
	var m PricingMeta
	var src, lastSync, lastErr sql.NullString
	err := s.db.SQL.QueryRow(`
		SELECT source_url, model_count, last_synced_at, last_error
		FROM ai_pricing_meta WHERE id = 1`).
		Scan(&src, &m.ModelCount, &lastSync, &lastErr)
	if err != nil {
		m.SourceURL = ModelsDevURL
		return m
	}
	m.SourceURL = src.String
	m.LastSyncedAt = lastSync.String
	m.LastError = lastErr.String
	if m.SourceURL == "" {
		m.SourceURL = ModelsDevURL
	}
	return m
}

func (s *Store) GetFileStateMap() (map[string]FileState, error) {
	rows, err := s.db.SQL.Query(`
		SELECT path, provider, session_id, file_size, mod_time_nano, updated_at
		FROM ai_file_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]FileState)
	for rows.Next() {
		var fs FileState
		if err := rows.Scan(&fs.Path, &fs.Provider, &fs.SessionID, &fs.FileSize, &fs.ModTimeNano, &fs.UpdatedAt); err == nil {
			out[fs.Path] = fs
		}
	}
	return out, rows.Err()
}

func (s *Store) UpsertSessionMetadata(provider, sessionID, providerName, title, cwd string) error {
	if title == "" && cwd == "" {
		return nil
	}
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	_, err := s.db.SQL.Exec(`
		UPDATE ai_sessions
		SET provider_name = ?,
		    title = CASE WHEN ? != '' THEN ? ELSE title END,
		    cwd = CASE WHEN ? != '' THEN ? ELSE cwd END
		WHERE provider = ? AND session_id = ?
		  AND ((? != '' AND title != ?) OR (? != '' AND cwd != ?))`,
		providerName, title, title, cwd, cwd,
		provider, sessionID,
		title, title, cwd, cwd,
	)
	return err
}

func (s *Store) ReplaceSessionData(fs FileState, sess StoredSession, minutes []StoredMinuteRow) error {
	now := time.Now().Format(time.RFC3339)
	fs.UpdatedAt = now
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

	if _, err = tx.Exec(`DELETE FROM ai_session_minutes WHERE provider = ? AND session_id = ?`, sess.Provider, sess.SessionID); err != nil {
		return err
	}

	if len(minutes) > 0 {
		stmt, err2 := tx.Prepare(`
			INSERT INTO ai_session_minutes (
				provider, session_id, bucket_minute, bucket_date, model,
				turns, input_tokens, cached_tokens, cache_write_tokens, output_tokens, reasoning_tokens
			) VALUES (?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(provider, session_id, bucket_minute, model) DO UPDATE SET
				turns = turns + excluded.turns,
				input_tokens = input_tokens + excluded.input_tokens,
				cached_tokens = cached_tokens + excluded.cached_tokens,
				cache_write_tokens = cache_write_tokens + excluded.cache_write_tokens,
				output_tokens = output_tokens + excluded.output_tokens,
				reasoning_tokens = reasoning_tokens + excluded.reasoning_tokens`)
		if err2 != nil {
			err = err2
			return err
		}
		for _, r := range minutes {
			if _, err = stmt.Exec(
				r.Provider, r.SessionID, r.BucketMinute, r.BucketDate, r.Model,
				r.Turns, r.InputTokens, r.CachedTokens, r.CacheWriteTokens, r.OutputTokens, r.ReasoningTokens,
			); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if _, err = tx.Exec(`
		INSERT INTO ai_sessions (provider, session_id, provider_name, title, cwd, started_at, updated_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(provider, session_id) DO UPDATE SET
			provider_name = excluded.provider_name,
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE title END,
			cwd = CASE WHEN excluded.cwd != '' THEN excluded.cwd ELSE cwd END,
			started_at = CASE WHEN excluded.started_at != '' THEN excluded.started_at ELSE started_at END,
			updated_at = CASE WHEN excluded.updated_at != '' THEN excluded.updated_at ELSE updated_at END`,
		sess.Provider, sess.SessionID, sess.ProviderName, sess.Title, sess.Cwd, sess.StartedAt, sess.UpdatedAt,
	); err != nil {
		return err
	}

	if _, err = tx.Exec(`
		INSERT INTO ai_file_state (path, provider, session_id, file_size, mod_time_nano, updated_at)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT(path) DO UPDATE SET
			provider = excluded.provider,
			session_id = excluded.session_id,
			file_size = excluded.file_size,
			mod_time_nano = excluded.mod_time_nano,
			updated_at = excluded.updated_at`,
		fs.Path, fs.Provider, fs.SessionID, fs.FileSize, fs.ModTimeNano, fs.UpdatedAt,
	); err != nil {
		return err
	}

	err = tx.Commit()
	return err
}
