package aiusage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

func TestParseCodexRolloutDedupAndUncachedMath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	// Note: Codex input_tokens (1000) INCLUDES cached_input_tokens (600) => uncached = 400.
	// Second token_count has same total_tokens (1100) => must be deduplicated.
	// Third token_count delta is +200 in (100 cached => 100 uncached), +50 out.
	content := `{"timestamp":"2027-01-01T10:00:01Z","type":"turn_context","payload":{"model":"gpt-5-codex","cwd":"/tmp/app"}}
{"timestamp":"2027-01-01T10:00:10Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":1000,"cached_input_tokens":600,"output_tokens":100,"total_tokens":1100},"total_token_usage":{"input_tokens":1000,"cached_input_tokens":600,"output_tokens":100,"total_tokens":1100}}}}
{"timestamp":"2027-01-01T10:00:15Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":1000,"cached_input_tokens":600,"output_tokens":100,"total_tokens":1100},"total_token_usage":{"input_tokens":1000,"cached_input_tokens":600,"output_tokens":100,"total_tokens":1100}}}}
{"timestamp":"2027-01-01T10:00:30Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":200,"cached_input_tokens":100,"output_tokens":50,"total_tokens":250},"total_token_usage":{"input_tokens":1200,"cached_input_tokens":700,"output_tokens":150,"total_tokens":1350}}}}
`
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	pf, err := parseCodexRollout(p, "codex")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := buildSessionFromMinutes("codex", "Codex", "sess-1", "Test", "", "codex", pf, time.Time{})
	if !ok {
		t.Fatal("expected session activity")
	}
	if s.Turns != 2 {
		t.Fatalf("expected 2 deduplicated turns, got %d", s.Turns)
	}
	if s.InputTokens != 500 || s.CachedTokens != 700 || s.OutputTokens != 150 || s.TotalTokens != 1350 {
		t.Fatalf("unexpected codex tokens: in=%d cached=%d out=%d tot=%d", s.InputTokens, s.CachedTokens, s.OutputTokens, s.TotalTokens)
	}
	if s.PrimaryModel != "gpt-5-codex" {
		t.Fatalf("expected gpt-5-codex, got %s", s.PrimaryModel)
	}
}

func TestParseAntigravityTranscriptSeparateCache(t *testing.T) {
	p := filepath.Join(t.TempDir(), "transcript.jsonl")
	// Antigravity input_tokens (500) is ALREADY uncached; cache_read_tokens (2000) is separate.
	content := `{"type":"USER_INPUT","created_at":"2027-01-01T11:00:00Z","content":"Hello Antigravity"}
{"type":"PLANNER_RESPONSE","created_at":"2027-01-01T11:00:05Z","model":"gemini-4-neon-medium","input_tokens":500,"cache_read_tokens":2000,"output_tokens":300}
`
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	pf, err := parseAntigravityTranscript(p)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := buildSessionFromMinutes("antigravity", "Antigravity", "ag-1", "", "", "gemini", pf, time.Time{})
	if !ok {
		t.Fatal("expected session activity")
	}
	if s.Title != "Hello Antigravity" {
		t.Fatalf("unexpected title: %q", s.Title)
	}
	if s.InputTokens != 500 || s.CachedTokens != 2000 || s.OutputTokens != 300 || s.TotalTokens != 2800 {
		t.Fatalf("unexpected ag tokens: in=%d cached=%d out=%d tot=%d", s.InputTokens, s.CachedTokens, s.OutputTokens, s.TotalTokens)
	}
}

func TestParseClaudeJSONLDedupByMessageID(t *testing.T) {
	p := filepath.Join(t.TempDir(), "session.jsonl")
	content := `{"type":"user","timestamp":"2027-01-01T12:00:00Z","cwd":"/tmp/cc","message":{"role":"user","content":"Fix the bug"}}
{"type":"assistant","timestamp":"2027-01-01T12:00:05Z","message":{"id":"msg_1","role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":100,"cache_creation_input_tokens":400,"cache_read_input_tokens":500,"output_tokens":20}}}
{"type":"assistant","timestamp":"2027-01-01T12:00:08Z","message":{"id":"msg_1","role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":100,"cache_creation_input_tokens":400,"cache_read_input_tokens":500,"output_tokens":120}}}
`
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	pf, err := parseClaudeJSONL(p)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := buildSessionFromMinutes("claude", "Claude Code", "cc-1", "", "", "claude", pf, time.Time{})
	if !ok {
		t.Fatal("expected session activity")
	}
	if s.Title != "Fix the bug" || s.Cwd != "/tmp/cc" || s.Turns != 1 {
		t.Fatalf("unexpected meta: title=%q cwd=%q turns=%d", s.Title, s.Cwd, s.Turns)
	}
	if s.InputTokens != 100 || s.CacheWriteTokens != 400 || s.CachedTokens != 500 || s.OutputTokens != 120 || s.TotalTokens != 1120 {
		t.Fatalf("unexpected claude tokens: %+v", s)
	}
}

func TestCorrelateNetworkExactSharedAndHourly(t *testing.T) {
	db, err := core.OpenDB(filepath.Join(t.TempDir(), "localmonitor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.SQL.Exec(`
		CREATE TABLE traffic_minute_buckets (
			bucket_minute TEXT NOT NULL, bucket_date TEXT NOT NULL,
			app_name TEXT NOT NULL, effective_host TEXT NOT NULL,
			upload_bytes INTEGER NOT NULL, download_bytes INTEGER NOT NULL,
			PRIMARY KEY (bucket_minute, app_name, effective_host)
		);
		CREATE TABLE traffic_buckets (
			bucket_hour TEXT NOT NULL, bucket_date TEXT NOT NULL,
			process TEXT NOT NULL, process_path TEXT NOT NULL, rule TEXT NOT NULL,
			effective_host TEXT NOT NULL,
			upload_bytes INTEGER NOT NULL, download_bytes INTEGER NOT NULL
		);
		-- Minute 10:01 single active antigravity session (exclude play.googleapis.com telemetry!)
		INSERT INTO traffic_minute_buckets VALUES ('2027-01-01 10:01', '2027-01-01', 'Antigravity', 'daily-cloudcode-pa.googleapis.com', 100, 900);
		INSERT INTO traffic_minute_buckets VALUES ('2027-01-01 10:01', '2027-01-01', 'Antigravity', 'play.googleapis.com', 5000, 5000);
		-- Minute 10:02 two concurrent codex sessions (100 vs 300 tokens => 25% / 75% split)
		INSERT INTO traffic_minute_buckets VALUES ('2027-01-01 10:02', '2027-01-01', 'ChatGPT', 'chatgpt.com', 400, 1200);
		-- Historical hour 09 without minute buckets (claude)
		INSERT INTO traffic_buckets VALUES ('2027-01-01 09:00:00', '2027-01-01', 'claude', '/usr/local/bin/claude', 'RULE', 'api.anthropic.com', 200, 800);
	`)
	if err != nil {
		t.Fatal(err)
	}

	sessions := []SessionUsage{
		{
			Provider: "antigravity", SessionID: "ag1",
			Minutes: map[string]*MinuteActivity{"2027-01-01 10:01": {Minute: "2027-01-01 10:01", TotalTokens: 1000}},
		},
		{
			Provider: "codex", SessionID: "cx1",
			Minutes: map[string]*MinuteActivity{"2027-01-01 10:02": {Minute: "2027-01-01 10:02", TotalTokens: 100}},
		},
		{
			Provider: "codex", SessionID: "cx2",
			Minutes: map[string]*MinuteActivity{"2027-01-01 10:02": {Minute: "2027-01-01 10:02", TotalTokens: 300}},
		},
		{
			Provider: "claude", SessionID: "cl1",
			Minutes: map[string]*MinuteActivity{"2027-01-01 09:30": {Minute: "2027-01-01 09:30", TotalTokens: 500}},
		},
	}

	CorrelateNetwork(db, sessions, "2027-01-01", "2027-01-01")

	if sessions[0].NetTotalBytes != 1000 || sessions[0].NetAttribution != "exact" {
		t.Fatalf("expected ag1 exact 1000B, got %d (%s)", sessions[0].NetTotalBytes, sessions[0].NetAttribution)
	}
	if sessions[1].NetTotalBytes != 400 || sessions[1].NetAttribution != "shared" {
		t.Fatalf("expected cx1 shared 400B, got %d (%s)", sessions[1].NetTotalBytes, sessions[1].NetAttribution)
	}
	if sessions[2].NetTotalBytes != 1200 || sessions[2].NetAttribution != "shared" {
		t.Fatalf("expected cx2 shared 1200B, got %d (%s)", sessions[2].NetTotalBytes, sessions[2].NetAttribution)
	}
	if sessions[3].NetTotalBytes != 1000 || sessions[3].NetAttribution != "hourly" {
		t.Fatalf("expected cl1 hourly 1000B, got %d (%s)", sessions[3].NetTotalBytes, sessions[3].NetAttribution)
	}
}

func TestCodexProviderUsesRenamedName(t *testing.T) {
	home := t.TempDir()
	rPath := filepath.Join(home, "rollout.jsonl")
	content := `{"timestamp":"2027-01-01T10:00:10Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100,"cached_input_tokens":20,"output_tokens":30,"total_tokens":130},"total_token_usage":{"input_tokens":100,"cached_input_tokens":20,"output_tokens":30,"total_tokens":130}}}}` + "\n"
	if err := os.WriteFile(rPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := sql.Open("sqlite", filepath.Join(home, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	_, err = sqlDB.Exec(`
		CREATE TABLE threads (
			id TEXT PRIMARY KEY, name TEXT, title TEXT, cwd TEXT,
			recency_at INTEGER, updated_at INTEGER, rollout_path TEXT,
			model TEXT, archived INTEGER DEFAULT 0
		);
		INSERT INTO threads VALUES ('t1', 'Kadath-1', 'long first prompt', '/tmp/k', 500, 400, ?, 'gpt-6.3-astra', 0);
	`, rPath)
	if err != nil {
		t.Fatal(err)
	}

	prov := NewCodexProvider(home)
	list, err := prov.Scan(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Title != "Kadath-1" {
		t.Fatalf("expected renamed title Kadath-1, got %+v", list)
	}
}

func TestParseModelsDevJSONAndPriceBook(t *testing.T) {
	sample := []byte(`{
		"openrouter": {
			"models": {
				"gpt-5-2026-01-01": {"cost": {"input": 9.0, "output": 90.0, "cache_read": 0.9, "cache_write": 9.0}}
			}
		},
		"openai": {
			"models": {
				"gpt-5-2026-01-01": {"cost": {"input": 2.0, "output": 10.0, "cache_read": 0.2, "cache_write": 2.0}}
			}
		},
		"anthropic": {
			"models": {
				"claude-sonnet-5": {"cost": {"input": 3.0, "output": 15.0, "cache_read": 0.3, "cache_write": 3.75}}
			}
		}
	}`)

	prices, err := ParseModelsDevJSON(sample)
	if err != nil {
		t.Fatal(err)
	}
	// Canonical provider "openai" must override "openrouter".
	if got := prices["gpt-5"].Rate.InputPer1M; got != 2.0 {
		t.Fatalf("expected canonical openai input price 2.0, got %v", got)
	}
	pb := NewPriceBook(nil)
	pb.SetRates(prices)

	// Date-suffixed and prefixed IDs normalize cleanly.
	r := pb.Lookup("openai/gpt-5-2026-05-12")
	if r.InputPer1M != 2.0 || r.OutputPer1M != 10.0 {
		t.Fatalf("unexpected normalized rate: %+v", r)
	}
	saved := pb.EstimateCacheSaved("gpt-5", 1_000_000)
	if saved < 1.79 || saved > 1.81 {
		t.Fatalf("expected cache saved ~1.80, got %v", saved)
	}
}

func TestIncrementalScannerHeatmapAndDetail(t *testing.T) {
	db, err := core.OpenDB(filepath.Join(t.TempDir(), "ai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	pb := NewPriceBook(store)

	agDir := t.TempDir()
	logDir := filepath.Join(agDir, "brain", "conv-1", ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(time.Local).Format("2006-01-02")
	trPath := filepath.Join(logDir, "transcript.jsonl")
	line1 := `{"type":"USER_INPUT","created_at":"` + today + `T01:00:00Z","content":"First prompt"}` + "\n" +
		`{"type":"PLANNER_RESPONSE","created_at":"` + today + `T01:00:05Z","model":"gemini-2.5-pro","input_tokens":1000,"cache_read_tokens":4000,"output_tokens":500}` + "\n"
	if err := os.WriteFile(trPath, []byte(line1), 0o644); err != nil {
		t.Fatal(err)
	}

	sc := NewScanner(store, []FileProvider{NewAntigravityProvider(agDir)}, pb)
	res1, err := sc.SyncLogs(context.Background())
	if err != nil || res1.UpdatedFiles != 1 || res1.SkippedFiles != 0 {
		t.Fatalf("unexpected first sync: %+v err=%v", res1, err)
	}
	// Second sync without file modification must skip parsing.
	res2, err := sc.SyncLogs(context.Background())
	if err != nil || res2.UpdatedFiles != 0 || res2.SkippedFiles != 1 {
		t.Fatalf("unexpected second sync: %+v err=%v", res2, err)
	}

	// Verify heatmap returns 90 days and today's tokens are counted.
	hm := QueryHeatmap(store, pb, "all", 90)
	if len(hm) != 90 {
		t.Fatalf("expected 90 heatmap days, got %d", len(hm))
	}
	var sumTok int64
	for _, d := range hm {
		sumTok += d.TotalTokens
	}
	if sumTok != 5500 {
		t.Fatalf("expected heatmap token sum 5500, got %d", sumTok)
	}

	// Verify drill-down detail.
	detail, err := QuerySessionDetail(store, db, pb, "antigravity", "conv-1", "30d")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Session.TotalTokens != 5500 || detail.Session.CacheSavedUSD <= 0 {
		t.Fatalf("unexpected session detail: %+v", detail.Session)
	}
	if len(detail.ByModel) != 1 || detail.ByModel[0].Model != "gemini-2.5-pro" || len(detail.Timeline) == 0 {
		t.Fatalf("unexpected detail breakdown: by_model=%+v timeline=%+v", detail.ByModel, detail.Timeline)
	}
}

func writeAGTranscript(t *testing.T, root, convID, body string, modTime time.Time) string {
	t.Helper()
	logDir := filepath.Join(root, "brain", convID, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(logDir, "transcript.jsonl")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAntigravityMultiRootT3DiscoveryAndDedup(t *testing.T) {
	nativeRoot := t.TempDir()
	t3Root := t.TempDir()

	tOld := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	tNew := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

	writeAGTranscript(t, nativeRoot, "sess-native",
		`{"type":"USER_INPUT","created_at":"2027-01-02T10:00:00Z","content":"native only"}`+"\n"+
			`{"type":"MODEL_RESPONSE","created_at":"2027-01-02T10:01:00Z","model":"gemini-2.5-pro","input_tokens":100,"cache_read_tokens":0,"output_tokens":50}`+"\n",
		tOld)
	writeAGTranscript(t, t3Root, "sess-t3",
		`{"type":"USER_INPUT","created_at":"2027-01-02T11:00:00Z","content":"t3 only"}`+"\n"+
			`{"type":"MODEL_RESPONSE","created_at":"2027-01-02T11:01:00Z","model":"gemini-2.5-pro","input_tokens":200,"cache_read_tokens":0,"output_tokens":100}`+"\n",
		tOld)

	// Duplicate session ID present in both roots; t3Root has newer mtime and higher token count.
	writeAGTranscript(t, nativeRoot, "sess-dup",
		`{"type":"USER_INPUT","created_at":"2027-01-02T10:00:00Z","content":"dup old"}`+"\n"+
			`{"type":"MODEL_RESPONSE","created_at":"2027-01-02T10:01:00Z","model":"gemini-2.5-pro","input_tokens":10,"cache_read_tokens":0,"output_tokens":5}`+"\n",
		tOld)
	writeAGTranscript(t, t3Root, "sess-dup",
		`{"type":"USER_INPUT","created_at":"2027-01-02T12:00:00Z","content":"dup new"}`+"\n"+
			`{"type":"MODEL_RESPONSE","created_at":"2027-01-02T12:01:00Z","model":"gemini-2.5-pro","input_tokens":500,"cache_read_tokens":0,"output_tokens":250}`+"\n",
		tNew)

	p := NewAntigravityProviderWithDirs(nativeRoot, t3Root)
	files, err := p.DiscoverFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 deduplicated files, got %d: %+v", len(files), files)
	}

	sessions, err := p.Scan(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]SessionUsage, len(sessions))
	for _, s := range sessions {
		byID[s.SessionID] = s
	}
	if len(byID) != 3 {
		t.Fatalf("expected 3 unique sessions, got %d", len(byID))
	}
	if byID["sess-native"].TotalTokens != 150 || byID["sess-t3"].TotalTokens != 300 {
		t.Fatalf("unexpected tokens: native=%d t3=%d", byID["sess-native"].TotalTokens, byID["sess-t3"].TotalTokens)
	}
	if byID["sess-dup"].TotalTokens != 750 || byID["sess-dup"].Title != "dup new" {
		t.Fatalf("expected newer t3 transcript to win for sess-dup, got tokens=%d title=%q", byID["sess-dup"].TotalTokens, byID["sess-dup"].Title)
	}
}
