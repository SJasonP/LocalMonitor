package codex

import (
	"database/sql"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

const codexSchemaSQL = `
CREATE TABLE IF NOT EXISTS codex_tasks (
    id TEXT PRIMARY KEY,
    mode TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    thread_title TEXT NOT NULL DEFAULT '',
    thread_cwd TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '继续',
    scheduled_at TEXT NOT NULL DEFAULT '',
    buffer_sec INTEGER NOT NULL DEFAULT 60,
    auto_rewatch INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'watching',
    last_detected_limit_at TEXT NOT NULL DEFAULT '',
    last_status_note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    executed_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_codex_tasks_status ON codex_tasks (status);

CREATE TABLE IF NOT EXISTS codex_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    thread_title TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL,
    message TEXT NOT NULL,
    status TEXT NOT NULL,
    output TEXT NOT NULL DEFAULT '',
    executed_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_codex_history_executed_at ON codex_history (executed_at DESC);
`

type Task struct {
	ID                  string `json:"id"`
	Mode                string `json:"mode"` // "smart" or "manual"
	ThreadID            string `json:"thread_id"`
	ThreadTitle         string `json:"thread_title"`
	ThreadCwd           string `json:"thread_cwd"`
	Message             string `json:"message"`
	ScheduledAt         string `json:"scheduled_at"`
	BufferSec           int    `json:"buffer_sec"`
	AutoRewatch         bool   `json:"auto_rewatch"`
	Status              string `json:"status"` // watching, scheduled, running, sent, failed, cancelled
	LastDetectedLimitAt string `json:"last_detected_limit_at"`
	LastStatusNote      string `json:"last_status_note"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
	ExecutedAt          string `json:"executed_at"`
}

type HistoryEntry struct {
	ID          int64  `json:"id"`
	TaskID      string `json:"task_id"`
	ThreadID    string `json:"thread_id"`
	ThreadTitle string `json:"thread_title"`
	Mode        string `json:"mode"`
	Message     string `json:"message"`
	Status      string `json:"status"`
	Output      string `json:"output"`
	ExecutedAt  string `json:"executed_at"`
}

type Store struct {
	db *core.DB
}

func NewStore(db *core.DB) (*Store, error) {
	s := &Store{db: db}
	db.WriteMu.Lock()
	defer db.WriteMu.Unlock()
	if _, err := db.SQL.Exec(codexSchemaSQL); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) CreateTask(t Task) error {
	now := time.Now().Format(time.RFC3339)
	if t.CreatedAt == "" {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	rewatchInt := 0
	if t.AutoRewatch {
		rewatchInt = 1
	}
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	_, err := s.db.SQL.Exec(`
		INSERT INTO codex_tasks (
			id, mode, thread_id, thread_title, thread_cwd, message,
			scheduled_at, buffer_sec, auto_rewatch, status,
			last_detected_limit_at, last_status_note, created_at, updated_at, executed_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.Mode, t.ThreadID, t.ThreadTitle, t.ThreadCwd, t.Message,
		t.ScheduledAt, t.BufferSec, rewatchInt, t.Status,
		t.LastDetectedLimitAt, t.LastStatusNote, t.CreatedAt, t.UpdatedAt, t.ExecutedAt,
	)
	return err
}

func (s *Store) UpdateTask(t Task) error {
	t.UpdatedAt = time.Now().Format(time.RFC3339)
	rewatchInt := 0
	if t.AutoRewatch {
		rewatchInt = 1
	}
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	_, err := s.db.SQL.Exec(`
		UPDATE codex_tasks
		SET thread_title = ?, thread_cwd = ?, message = ?,
		    scheduled_at = ?, buffer_sec = ?, auto_rewatch = ?,
		    status = ?, last_detected_limit_at = ?, last_status_note = ?,
		    updated_at = ?, executed_at = ?
		WHERE id = ?`,
		t.ThreadTitle, t.ThreadCwd, t.Message,
		t.ScheduledAt, t.BufferSec, rewatchInt,
		t.Status, t.LastDetectedLimitAt, t.LastStatusNote,
		t.UpdatedAt, t.ExecutedAt, t.ID,
	)
	return err
}

func (s *Store) DeleteTask(id string) error {
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	_, err := s.db.SQL.Exec(`DELETE FROM codex_tasks WHERE id = ?`, id)
	return err
}

func scanTask(scanner interface{ Scan(dest ...any) error }) (Task, error) {
	var t Task
	var rewatchInt int
	err := scanner.Scan(
		&t.ID, &t.Mode, &t.ThreadID, &t.ThreadTitle, &t.ThreadCwd, &t.Message,
		&t.ScheduledAt, &t.BufferSec, &rewatchInt, &t.Status,
		&t.LastDetectedLimitAt, &t.LastStatusNote, &t.CreatedAt, &t.UpdatedAt, &t.ExecutedAt,
	)
	t.AutoRewatch = rewatchInt == 1
	return t, err
}

func (s *Store) GetTask(id string) (*Task, error) {
	row := s.db.SQL.QueryRow(`
		SELECT id, mode, thread_id, thread_title, thread_cwd, message,
		       scheduled_at, buffer_sec, auto_rewatch, status,
		       last_detected_limit_at, last_status_note, created_at, updated_at, executed_at
		FROM codex_tasks WHERE id = ?`, id)
	t, err := scanTask(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) ListTasks() ([]Task, error) {
	rows, err := s.db.SQL.Query(`
		SELECT id, mode, thread_id, thread_title, thread_cwd, message,
		       scheduled_at, buffer_sec, auto_rewatch, status,
		       last_detected_limit_at, last_status_note, created_at, updated_at, executed_at
		FROM codex_tasks
		ORDER BY CASE status WHEN 'running' THEN 0 WHEN 'scheduled' THEN 1 WHEN 'watching' THEN 2 ELSE 3 END,
		         created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		if t, err := scanTask(rows); err == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (s *Store) AppendHistory(h HistoryEntry) error {
	if h.ExecutedAt == "" {
		h.ExecutedAt = time.Now().Format(time.RFC3339)
	}
	s.db.WriteMu.Lock()
	defer s.db.WriteMu.Unlock()
	_, err := s.db.SQL.Exec(`
		INSERT INTO codex_history (task_id, thread_id, thread_title, mode, message, status, output, executed_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		h.TaskID, h.ThreadID, h.ThreadTitle, h.Mode, h.Message, h.Status, h.Output, h.ExecutedAt,
	)
	return err
}

func (s *Store) ListHistory(limit int) ([]HistoryEntry, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.SQL.Query(`
		SELECT id, task_id, thread_id, thread_title, mode, message, status, output, executed_at
		FROM codex_history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		if err := rows.Scan(&h.ID, &h.TaskID, &h.ThreadID, &h.ThreadTitle, &h.Mode, &h.Message, &h.Status, &h.Output, &h.ExecutedAt); err == nil {
			out = append(out, h)
		}
	}
	return out, rows.Err()
}
