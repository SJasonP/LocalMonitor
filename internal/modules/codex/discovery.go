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

const tailReadBytes = 512 * 1024

type RecentMessage struct {
	Role      string `json:"role"` // "user" or "assistant"
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"`
}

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
	RecentMessages []RecentMessage     `json:"recent_messages,omitempty"`
}

type RolloutStatus struct {
	HitUsageLimit  bool
	LastEventAt    string
	LastEventType  string
	LastError      string
	RateLimits     *RateLimitsSnapshot
	RecentMessages []RecentMessage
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

func threadSelectExpressions(sqlDB *sql.DB) (titleExpr, timeExpr string) {
	hasName := false
	hasRecency := false
	rows, err := sqlDB.Query(`PRAGMA table_info(threads)`)
	if err == nil {
		for rows.Next() {
			var cid, notNull, pk int
			var colName, colType string
			var dflt sql.NullString
			if err := rows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err == nil {
				if colName == "name" {
					hasName = true
				} else if colName == "recency_at" {
					hasRecency = true
				}
			}
		}
		_ = rows.Close()
	}
	if hasName {
		titleExpr = "COALESCE(NULLIF(TRIM(name), ''), COALESCE(title, ''))"
	} else {
		titleExpr = "COALESCE(title, '')"
	}
	if hasRecency {
		timeExpr = "COALESCE(NULLIF(recency_at, 0), COALESCE(updated_at, 0))"
	} else {
		timeExpr = "COALESCE(updated_at, 0)"
	}
	return titleExpr, timeExpr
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

	titleExpr, timeExpr := threadSelectExpressions(sqlDB)
	query := fmt.Sprintf(`
		SELECT id, %s, COALESCE(cwd, ''), %s AS sort_ts, COALESCE(rollout_path, '')
		FROM threads
		WHERE COALESCE(archived, 0) = 0
		ORDER BY sort_ts DESC
		LIMIT ?`, titleExpr, timeExpr)

	rows, err := sqlDB.Query(query, limit)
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
		if strings.TrimSpace(s.Title) == "" && strings.TrimSpace(s.RolloutPath) == "" {
			continue
		}
		if strings.TrimSpace(s.Title) == "" {
			if len(s.ID) >= 8 {
				s.Title = s.ID[:8]
			} else {
				s.Title = s.ID
			}
		}
		if s.UpdatedAt > 0 {
			s.UpdatedAtISO = time.Unix(s.UpdatedAt, 0).Format(time.RFC3339)
		}
		s.RecentMessages = []RecentMessage{}
		if s.RolloutPath != "" {
			if st, err := InspectRolloutFile(s.RolloutPath); err == nil {
				s.HitUsageLimit = st.HitUsageLimit
				s.LastEventAt = st.LastEventAt
				s.LastEventType = st.LastEventType
				s.LastError = st.LastError
				s.RateLimits = st.RateLimits
				if len(st.RecentMessages) > 0 {
					s.RecentMessages = st.RecentMessages
				}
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

	titleExpr, timeExpr := threadSelectExpressions(sqlDB)
	query := fmt.Sprintf(`
		SELECT id, %s, COALESCE(cwd, ''), %s, COALESCE(rollout_path, '')
		FROM threads WHERE id = ?`, titleExpr, timeExpr)

	var s SessionInfo
	err = sqlDB.QueryRow(query, threadID).
		Scan(&s.ID, &s.Title, &s.Cwd, &s.UpdatedAt, &s.RolloutPath)
	if err != nil {
		return nil, nil
	}
	if s.UpdatedAt > 0 {
		s.UpdatedAtISO = time.Unix(s.UpdatedAt, 0).Format(time.RFC3339)
	}
	s.RecentMessages = []RecentMessage{}
	if s.RolloutPath != "" {
		if st, err := InspectRolloutFile(s.RolloutPath); err == nil {
			s.HitUsageLimit = st.HitUsageLimit
			s.LastEventAt = st.LastEventAt
			s.LastEventType = st.LastEventType
			s.LastError = st.LastError
			s.RateLimits = st.RateLimits
			if len(st.RecentMessages) > 0 {
				s.RecentMessages = st.RecentMessages
			}
		}
	}
	return &s, nil
}

type rawRolloutEvent struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type       string          `json:"type"`
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		Message    string          `json:"message"`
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

func isBoilerplatePrompt(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return true
	}
	prefixes := []string{
		"<environment_context>",
		"<INSTRUCTIONS>",
		"<permissions",
		"<user_instructions>",
		"<turn_aborted>",
		"<collaboration_mode>",
		"# AGENTS.md",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(trimmed, p) {
			return true
		}
	}
	return false
}

func extractMessageText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		return strings.TrimSpace(asStr)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var parts []string
		for _, b := range blocks {
			if (b.Type == "input_text" || b.Type == "output_text" || b.Type == "text") && strings.TrimSpace(b.Text) != "" {
				parts = append(parts, strings.TrimSpace(b.Text))
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func compactAndClipMessage(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(s), " ")
	r := []rune(cleaned)
	if len(r) <= maxRunes {
		return cleaned
	}
	return string(r[:maxRunes]) + "…"
}

func appendRecentMessage(list []RecentMessage, role, text, ts string) []RecentMessage {
	if isBoilerplatePrompt(text) {
		return list
	}
	clipped := compactAndClipMessage(text, 180)
	if clipped == "" {
		return list
	}
	if len(list) > 0 && list[len(list)-1].Role == role && list[len(list)-1].Text == clipped {
		return list
	}
	list = append(list, RecentMessage{Role: role, Text: clipped, Timestamp: ts})
	if len(list) > 5 {
		list = list[len(list)-5:]
	}
	return list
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
// the latest rate_limits snapshot, usage-limit stoppage state, and up to 5 recent messages.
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

	status, err := scanRolloutTail(f, info.Size(), tailReadBytes)
	if err != nil {
		return RolloutStatus{}, err
	}
	const fallbackTailBytes = 4 * 1024 * 1024
	if len(status.RecentMessages) < 5 && info.Size() > tailReadBytes {
		if expanded, err2 := scanRolloutTail(f, info.Size(), fallbackTailBytes); err2 == nil {
			status.RecentMessages = expanded.RecentMessages
			if status.RateLimits == nil {
				status.RateLimits = expanded.RateLimits
			}
		}
	}
	return status, nil
}

func scanRolloutTail(f *os.File, fileSize, maxBytes int64) (RolloutStatus, error) {
	start := fileSize - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return RolloutStatus{}, err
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
		if ev.Type == "response_item" && ev.Payload.Type == "message" && (ev.Payload.Role == "user" || ev.Payload.Role == "assistant") {
			if txt := extractMessageText(ev.Payload.Content); txt != "" {
				status.RecentMessages = appendRecentMessage(status.RecentMessages, ev.Payload.Role, txt, ev.Timestamp)
			}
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
			if strings.TrimSpace(ev.Payload.Message) != "" {
				role := "user"
				if ev.Payload.Type == "agent_message" {
					role = "assistant"
				}
				status.RecentMessages = appendRecentMessage(status.RecentMessages, role, ev.Payload.Message, ev.Timestamp)
			}
		}
	}
	return status, nil
}
