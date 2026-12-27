package codex

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const tailReadBytes = 256 * 1024

type RateLimitWindow struct {
	UsedPercent   float64 `json:"used_percent"`
	WindowMinutes int     `json:"window_minutes"`
	ResetsAt      int64   `json:"resets_at"`
	ResetsAtISO   string  `json:"resets_at_iso,omitempty"`
}

type RateLimitsSnapshot struct {
	LimitID    string           `json:"limit_id"`
	CapturedAt string           `json:"captured_at"`
	Primary    *RateLimitWindow `json:"primary,omitempty"`
	Secondary  *RateLimitWindow `json:"secondary,omitempty"`
}

type SessionInfo struct {
	ID             string              `json:"id"`
	Title          string              `json:"title"`
	Cwd            string              `json:"cwd"`
	UpdatedAt      int64               `json:"updated_at"`
	UpdatedAtISO   string              `json:"updated_at_iso"`
	RolloutPath    string              `json:"rollout_path"`
	HitUsageLimit  bool                `json:"hit_usage_limit"`
	LastEventAt    string              `json:"last_event_at,omitempty"`
	LastEventType  string              `json:"last_event_type,omitempty"`
	LastError      string              `json:"last_error,omitempty"`
	RateLimits     *RateLimitsSnapshot `json:"rate_limits,omitempty"`
}

type RolloutStatus struct {
	HitUsageLimit bool
	LastEventAt   string
	LastEventType string
	LastError     string
	RateLimits    *RateLimitsSnapshot
}

func CodexHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("CODEX_HOME")); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

func FindCodexBinary() string {
	if p, err := exec.LookPath("codex"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	var candidates []string
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		candidates = []string{
			filepath.Join(home, ".local", "bin", "codex.exe"),
			filepath.Join(appData, "npm", "codex.cmd"),
			filepath.Join(appData, "npm", "codex.exe"),
		}
	} else {
		candidates = []string{
			filepath.Join(home, ".local", "bin", "codex"),
			"/opt/homebrew/bin/codex",
			"/usr/local/bin/codex",
		}
	}
	for _, c := range candidates {
		if c != "" {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				return c
			}
		}
	}
	return ""
}

func latestStateDBPath(codexHome string) string {
	matches, err := filepath.Glob(filepath.Join(codexHome, "state_*.sqlite"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Slice(matches, func(i, j int) bool {
		ii, _ := os.Stat(matches[i])
		ij, _ := os.Stat(matches[j])
		if ii == nil || ij == nil {
			return matches[i] > matches[j]
		}
		return ii.ModTime().After(ij.ModTime())
	})
	return matches[0]
}

// ListRecentSessions reads recent non-archived threads from ~/.codex/state_*.sqlite (read-only).
func ListRecentSessions(codexHome string, limit int) ([]SessionInfo, error) {
	if codexHome == "" {
		codexHome = CodexHomeDir()
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	dbPath := latestStateDBPath(codexHome)
	if dbPath == "" {
		return []SessionInfo{}, nil
	}

	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer sqlDB.Close()

	rows, err := sqlDB.Query(`
		SELECT id, COALESCE(title, ''), COALESCE(cwd, ''), COALESCE(updated_at, 0), COALESCE(rollout_path, '')
		FROM threads
		WHERE COALESCE(archived, 0) = 0
		ORDER BY updated_at DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []SessionInfo{}
	for rows.Next() {
		var s SessionInfo
		if err := rows.Scan(&s.ID, &s.Title, &s.Cwd, &s.UpdatedAt, &s.RolloutPath); err != nil {
			continue
		}
		if s.UpdatedAt > 0 {
			s.UpdatedAtISO = time.Unix(s.UpdatedAt, 0).Format(time.RFC3339)
		}
		if s.RolloutPath != "" {
			if st, err := InspectRolloutFile(s.RolloutPath); err == nil {
				s.HitUsageLimit = st.HitUsageLimit
				s.LastEventAt = st.LastEventAt
				s.LastEventType = st.LastEventType
				s.LastError = st.LastError
				s.RateLimits = st.RateLimits
			}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func FindSessionByID(codexHome, threadID string) (*SessionInfo, error) {
	if codexHome == "" {
		codexHome = CodexHomeDir()
	}
	dbPath := latestStateDBPath(codexHome)
	if dbPath == "" {
		return nil, nil
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer sqlDB.Close()

	var s SessionInfo
	err = sqlDB.QueryRow(`
		SELECT id, COALESCE(title, ''), COALESCE(cwd, ''), COALESCE(updated_at, 0), COALESCE(rollout_path, '')
		FROM threads WHERE id = ?`, threadID).
		Scan(&s.ID, &s.Title, &s.Cwd, &s.UpdatedAt, &s.RolloutPath)
	if err != nil {
		return nil, nil
	}
	if s.UpdatedAt > 0 {
		s.UpdatedAtISO = time.Unix(s.UpdatedAt, 0).Format(time.RFC3339)
	}
	if s.RolloutPath != "" {
		if st, err := InspectRolloutFile(s.RolloutPath); err == nil {
			s.HitUsageLimit = st.HitUsageLimit
			s.LastEventAt = st.LastEventAt
			s.LastEventType = st.LastEventType
			s.LastError = st.LastError
			s.RateLimits = st.RateLimits
		}
	}
	return &s, nil
}

type rawRolloutEvent struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type       string `json:"type"`
		Message    string `json:"message"`
		Error      *struct {
			Message string `json:"message"`
		} `json:"error"`
		RateLimits *struct {
			LimitID   string           `json:"limit_id"`
			Primary   *RateLimitWindow `json:"primary"`
			Secondary *RateLimitWindow `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

func isUsageLimitError(msg string) bool {
	low := strings.ToLower(msg)
	return strings.Contains(low, "usage limit") ||
		strings.Contains(low, "usage_limit") ||
		strings.Contains(low, "5 hour") ||
		strings.Contains(low, "5-hour") ||
		strings.Contains(low, "rate_limit_exceeded") ||
		strings.Contains(low, "hit your limit")
}

// InspectRolloutFile reads the tail of a Codex rollout JSONL file to extract
// the latest rate_limits snapshot and whether the latest turn stopped on a usage limit.
func InspectRolloutFile(path string) (RolloutStatus, error) {
	f, err := os.Open(path)
	if err != nil {
		return RolloutStatus{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return RolloutStatus{}, err
	}
	start := info.Size() - tailReadBytes
	if start < 0 {
		start = 0
	}
	if start > 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return RolloutStatus{}, err
		}
	}

	raw, err := io.ReadAll(f)
	if err != nil {
		return RolloutStatus{}, err
	}
	if start > 0 {
		if idx := bytes.IndexByte(raw, '\n'); idx >= 0 {
			raw = raw[idx+1:]
		}
	}

	var status RolloutStatus
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev rawRolloutEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		if ev.Type != "event_msg" {
			continue
		}
		if ev.Payload.RateLimits != nil {
			rl := &RateLimitsSnapshot{
				LimitID:    ev.Payload.RateLimits.LimitID,
				CapturedAt: ev.Timestamp,
				Primary:    ev.Payload.RateLimits.Primary,
				Secondary:  ev.Payload.RateLimits.Secondary,
			}
			if rl.Primary != nil && rl.Primary.ResetsAt > 0 {
				rl.Primary.ResetsAtISO = time.Unix(rl.Primary.ResetsAt, 0).Format(time.RFC3339)
			}
			if rl.Secondary != nil && rl.Secondary.ResetsAt > 0 {
				rl.Secondary.ResetsAtISO = time.Unix(rl.Secondary.ResetsAt, 0).Format(time.RFC3339)
			}
			status.RateLimits = rl
		}

		switch ev.Payload.Type {
		case "task_complete":
			status.LastEventAt = ev.Timestamp
			status.LastEventType = "task_complete"
			if ev.Payload.Error != nil && isUsageLimitError(ev.Payload.Error.Message) {
				status.HitUsageLimit = true
				status.LastError = ev.Payload.Error.Message
			} else {
				status.HitUsageLimit = false
				status.LastError = ""
			}
		case "error":
			if isUsageLimitError(ev.Payload.Message) {
				status.LastEventAt = ev.Timestamp
				status.LastEventType = "error"
				status.HitUsageLimit = true
				status.LastError = ev.Payload.Message
			}
		case "user_message", "agent_message":
			// A newer user or assistant message means the session moved past a prior limit stop.
			status.LastEventAt = ev.Timestamp
			status.LastEventType = ev.Payload.Type
			status.HitUsageLimit = false
			status.LastError = ""
		}
	}
	return status, nil
}
