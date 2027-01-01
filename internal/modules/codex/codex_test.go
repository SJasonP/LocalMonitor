package codex

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

func setupMockCodexHome(t *testing.T, threadID, rolloutContent string) (string, string) {
	t.Helper()
	home := t.TempDir()
	rolloutPath := filepath.Join(home, "rollout-test.jsonl")
	if err := os.WriteFile(rolloutPath, []byte(rolloutContent), 0o644); err != nil {
		t.Fatal(err)
	}

	statePath := filepath.Join(home, "state_5.sqlite")
	sqlDB, err := sql.Open("sqlite", statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	_, err = sqlDB.Exec(`
		CREATE TABLE threads (
			id TEXT PRIMARY KEY,
			title TEXT,
			cwd TEXT,
			updated_at INTEGER,
			rollout_path TEXT,
			archived INTEGER DEFAULT 0
		);
		INSERT INTO threads (id, title, cwd, updated_at, rollout_path, archived)
		VALUES (?, 'Test Task', '/tmp/project', ?, ?, 0);
	`, threadID, time.Now().Unix(), rolloutPath)
	if err != nil {
		t.Fatal(err)
	}
	return home, rolloutPath
}

func TestInspectRolloutFile(t *testing.T) {
	resetAt := int64(1798365493)
	content := fmt.Sprintf(`{"timestamp":"2026-12-27T01:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":100.0,"window_minutes":300,"resets_at":%d},"secondary":{"used_percent":12.0,"window_minutes":10080,"resets_at":1798952293}}}}
{"timestamp":"2026-12-27T01:00:05Z","type":"event_msg","payload":{"type":"task_complete","error":{"message":"You've hit your usage limit. Try again at 4:00 AM."}}}
`, resetAt)

	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := InspectRolloutFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !st.HitUsageLimit {
		t.Fatal("expected HitUsageLimit=true")
	}
	if st.RateLimits == nil || st.RateLimits.Primary == nil || st.RateLimits.Primary.ResetsAt != resetAt {
		t.Fatalf("unexpected rate_limits: %+v", st.RateLimits)
	}

	// Appending a newer user_message clears HitUsageLimit.
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`{"timestamp":"2026-12-27T04:01:00Z","type":"event_msg","payload":{"type":"user_message"}}` + "\n")
	_ = f.Close()

	st2, err := InspectRolloutFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if st2.HitUsageLimit {
		t.Fatal("expected HitUsageLimit=false after newer user_message")
	}
}

func TestSchedulerManualAndSmartModes(t *testing.T) {
	tmp := t.TempDir()
	db, err := core.OpenDB(filepath.Join(tmp, "monitor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	resetUnix := base.Add(2 * time.Hour).Unix() // 04:00 UTC

	rollout := fmt.Sprintf(`{"timestamp":"2026-12-27T01:55:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":100.0,"window_minutes":300,"resets_at":%d}}}}
{"timestamp":"2026-12-27T01:55:02Z","type":"event_msg","payload":{"type":"task_complete","error":{"message":"You've hit your usage limit."}}}
`, resetUnix)
	codexHome, rolloutPath := setupMockCodexHome(t, "thread-smart-1", rollout)

	var calls []string
	sched := NewScheduler(store, codexHome, func(_ context.Context, threadID, message, _ string) (string, error) {
		calls = append(calls, threadID+":"+message)
		return "queued ok", nil
	})

	// 1. Manual task scheduled for 02:30
	_ = store.CreateTask(Task{
		ID:          "task-manual",
		Mode:        "manual",
		ThreadID:    "thread-manual-1",
		Message:     "继续",
		ScheduledAt: base.Add(30 * time.Minute).Format(time.RFC3339),
		Status:      "scheduled",
	})
	// 2. Smart task watching thread-smart-1 (60s buffer, auto_rewatch=true)
	_ = store.CreateTask(Task{
		ID:          "task-smart",
		Mode:        "smart",
		ThreadID:    "thread-smart-1",
		Message:     "继续工作",
		BufferSec:   60,
		AutoRewatch: true,
		Status:      "watching",
	})

	ctx := context.Background()
	// At 02:00: manual shouldn't fire; smart should detect limit and schedule for 04:01:00.
	sched.Tick(ctx, base)
	if len(calls) != 0 {
		t.Fatalf("expected 0 calls at 02:00, got %v", calls)
	}
	smartTask, _ := store.GetTask("task-smart")
	gotSched, err := time.Parse(time.RFC3339, smartTask.ScheduledAt)
	wantSched := base.Add(2*time.Hour + 60*time.Second)
	if smartTask.Status != "scheduled" || err != nil || !gotSched.Equal(wantSched) {
		t.Fatalf("unexpected smart task schedule: %+v (want %s)", smartTask, wantSched.Format(time.RFC3339))
	}

	// At 02:31: manual fires once.
	sched.Tick(ctx, base.Add(31*time.Minute))
	if len(calls) != 1 || calls[0] != "thread-manual-1:继续" {
		t.Fatalf("expected manual task to fire, got %v", calls)
	}
	// Tick again at 02:32: manual must NOT double-fire.
	sched.Tick(ctx, base.Add(32*time.Minute))
	if len(calls) != 1 {
		t.Fatalf("manual task double-fired: %v", calls)
	}

	// At 04:01:05: smart fires once and returns to watching.
	sched.Tick(ctx, base.Add(2*time.Hour+65*time.Second))
	if len(calls) != 2 || calls[1] != "thread-smart-1:继续工作" {
		t.Fatalf("expected smart task to fire, got %v", calls)
	}
	smartTask, _ = store.GetTask("task-smart")
	if smartTask.Status != "watching" {
		t.Fatalf("expected smart task to return to watching, got %s", smartTask.Status)
	}

	// Tick again with same rollout event: must NOT re-schedule for the same limit timestamp!
	sched.Tick(ctx, base.Add(2*time.Hour+70*time.Second))
	smartTask, _ = store.GetTask("task-smart")
	if smartTask.Status != "watching" || len(calls) != 2 {
		t.Fatalf("smart task re-triggered on same limit event: status=%s calls=%v", smartTask.Status, calls)
	}

	// Test fail-closed skip: new limit hit, then user manually resumes before target time.
	reset2 := base.Add(8 * time.Hour).Unix()
	f, _ := os.OpenFile(rolloutPath, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(fmt.Sprintf(`{"timestamp":"2026-12-27T05:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":100.0,"window_minutes":300,"resets_at":%d}}}}`+"\n", reset2))
	_, _ = f.WriteString(`{"timestamp":"2026-12-27T05:00:02Z","type":"event_msg","payload":{"type":"task_complete","error":{"message":"You've hit your usage limit."}}}` + "\n")
	_ = f.Close()

	sched.Tick(ctx, base.Add(3*time.Hour+1*time.Minute))
	smartTask, _ = store.GetTask("task-smart")
	if smartTask.Status != "scheduled" {
		t.Fatalf("expected smart task scheduled for 2nd limit, got %s", smartTask.Status)
	}

	// User manually resumes at 09:00 before scheduled 10:01.
	f, _ = os.OpenFile(rolloutPath, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`{"timestamp":"2026-12-27T09:00:00Z","type":"event_msg","payload":{"type":"user_message"}}` + "\n")
	_ = f.Close()

	// At 10:02: fail-closed must skip sending!
	sched.Tick(ctx, base.Add(8*time.Hour+2*time.Minute))
	if len(calls) != 2 {
		t.Fatalf("expected fail-closed skip, but got calls=%v", calls)
	}
}

func TestRenamedNamesRecencyAndRecentMessages(t *testing.T) {
	home := t.TempDir()
	rollout := `{"timestamp":"2027-01-01T10:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>ignore me</environment_context>"}]}}
{"timestamp":"2027-01-01T10:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"msg 1"}]}}
{"timestamp":"2027-01-01T10:00:02Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"reply 1"}]}}
{"timestamp":"2027-01-01T10:00:03Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"msg 2"}]}}
{"timestamp":"2027-01-01T10:00:04Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"reply 2"}]}}
{"timestamp":"2027-01-01T10:00:05Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"msg 3"}]}}
{"timestamp":"2027-01-01T10:00:06Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"reply 3"}]}}
`
	rPath := filepath.Join(home, "rollout-1.jsonl")
	if err := os.WriteFile(rPath, []byte(rollout), 0o644); err != nil {
		t.Fatal(err)
	}

	statePath := filepath.Join(home, "state_5.sqlite")
	sqlDB, err := sql.Open("sqlite", statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	_, err = sqlDB.Exec(`
		CREATE TABLE threads (
			id TEXT PRIMARY KEY,
			name TEXT,
			title TEXT,
			cwd TEXT,
			recency_at INTEGER,
			updated_at INTEGER,
			rollout_path TEXT,
			archived INTEGER DEFAULT 0
		);
		INSERT INTO threads VALUES ('id-old', 'Older-Renamed', 'first prompt old', '/tmp/a', 100, 999, ?, 0);
		INSERT INTO threads VALUES ('id-new', 'FG-4', 'first prompt new', '/tmp/b', 500, 200, ?, 0);
	`, rPath, rPath)
	if err != nil {
		t.Fatal(err)
	}

	sessions, err := ListRecentSessions(home, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	if sessions[0].ID != "id-new" || sessions[0].Title != "FG-4" {
		t.Fatalf("expected FG-4 first by recency_at, got %+v", sessions[0])
	}
	if sessions[1].Title != "Older-Renamed" {
		t.Fatalf("expected renamed name Older-Renamed, got %q", sessions[1].Title)
	}
	if len(sessions[0].RecentMessages) != 5 {
		t.Fatalf("expected 5 recent messages (boilerplate filtered), got %d: %+v", len(sessions[0].RecentMessages), sessions[0].RecentMessages)
	}
	if sessions[0].RecentMessages[0].Text != "reply 1" || sessions[0].RecentMessages[4].Text != "reply 3" {
		t.Fatalf("unexpected message window: %+v", sessions[0].RecentMessages)
	}
}
