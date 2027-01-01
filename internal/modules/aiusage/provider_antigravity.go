package aiusage

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type AntigravityProvider struct {
	baseDir string
	cache   *fileParseCache
}

func NewAntigravityProvider(baseDir string) *AntigravityProvider {
	if baseDir == "" {
		if env := strings.TrimSpace(os.Getenv("ANTIGRAVITY_DIR")); env != "" {
			baseDir = env
		} else if h, err := os.UserHomeDir(); err == nil {
			baseDir = filepath.Join(h, ".gemini", "antigravity")
		}
	}
	return &AntigravityProvider{baseDir: baseDir, cache: newFileParseCache()}
}

func (p *AntigravityProvider) ID() string   { return "antigravity" }
func (p *AntigravityProvider) Name() string { return "Antigravity" }

type agSummaryMeta struct {
	Title        string
	WorkspaceURI string
	LastModified string
}

func (p *AntigravityProvider) loadSummaryMap() map[string]agSummaryMeta {
	out := make(map[string]agSummaryMeta)
	if p.baseDir == "" {
		return out
	}
	dbPath := filepath.Join(p.baseDir, "conversation_summaries.db")
	if _, err := os.Stat(dbPath); err != nil {
		return out
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return out
	}
	defer sqlDB.Close()

	rows, err := sqlDB.Query(`
		SELECT conversation_id, COALESCE(title, ''), COALESCE(workspace_uris, ''), COALESCE(last_modified_time, '')
		FROM conversation_summaries`)
	if err != nil {
		return out
	}
	defer rows.Close()

	for rows.Next() {
		var id, title, wsURIs, lastMod string
		if err := rows.Scan(&id, &title, &wsURIs, &lastMod); err == nil && id != "" {
			out[id] = agSummaryMeta{
				Title:        strings.TrimSpace(title),
				WorkspaceURI: extractFirstWorkspace(wsURIs),
				LastModified: lastMod,
			}
		}
	}
	return out
}

func extractFirstWorkspace(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var arr []string
	if err := json.Unmarshal([]byte(s), &arr); err == nil && len(arr) > 0 {
		s = arr[0]
	}
	s = strings.TrimPrefix(s, "file://")
	return strings.TrimSpace(s)
}

func (p *AntigravityProvider) Scan(since time.Time) ([]SessionUsage, error) {
	if p.baseDir == "" {
		return []SessionUsage{}, nil
	}
	brainDir := filepath.Join(p.baseDir, "brain")
	entries, err := os.ReadDir(brainDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []SessionUsage{}, nil
		}
		return nil, err
	}

	summaries := p.loadSummaryMap()
	var out []SessionUsage
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		convID := entry.Name()
		trPath := filepath.Join(brainDir, convID, ".system_generated", "logs", "transcript.jsonl")
		if _, err := os.Stat(trPath); err != nil {
			continue
		}
		pf, err := p.cache.getOrParse(trPath, parseAntigravityTranscript)
		if err != nil {
			continue
		}
		meta := summaries[convID]
		title := meta.Title
		if title == "" {
			title = pf.Title
		}
		if title == "" {
			title = convID
		}
		if s, ok := buildSessionFromMinutes(p.ID(), p.Name(), convID, title, meta.WorkspaceURI, "gemini", pf, since); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

type agTranscriptLine struct {
	Type            string `json:"type"`
	CreatedAt       string `json:"created_at"`
	Model           string `json:"model"`
	InputTokens     int64  `json:"input_tokens"`
	CacheReadTokens int64  `json:"cache_read_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	Content         string `json:"content"`
}

func parseAntigravityTranscript(path string) (*parsedFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	pf := &parsedFile{Minutes: make(map[string]*MinuteActivity)}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 128*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev agTranscriptLine
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		if pf.Title == "" && ev.Type == "USER_INPUT" && strings.TrimSpace(ev.Content) != "" {
			pf.Title = truncateRunes(strings.TrimSpace(ev.Content), 72)
		}
		if ev.InputTokens <= 0 && ev.CacheReadTokens <= 0 && ev.OutputTokens <= 0 {
			continue
		}
		ts, hasTS := parseTimestamp(ev.CreatedAt)
		if !hasTS {
			continue
		}
		if pf.StartedAt.IsZero() || ts.Before(pf.StartedAt) {
			pf.StartedAt = ts
		}
		if ts.After(pf.UpdatedAt) {
			pf.UpdatedAt = ts
		}

		// In Antigravity transcript.jsonl, input_tokens is ALREADY uncached and cache_read_tokens is separate.
		uncachedIn := maxZero(ev.InputTokens)
		cachedIn := maxZero(ev.CacheReadTokens)
		outTok := maxZero(ev.OutputTokens)
		model := strings.TrimSpace(ev.Model)
		if model == "" {
			model = "gemini"
		}

		minKey := ts.Format("2006-01-02 15:04")
		dateKey := ts.Format("2006-01-02")
		ma, ok := pf.Minutes[minKey]
		if !ok {
			ma = newMinuteActivity(minKey, dateKey)
			pf.Minutes[minKey] = ma
		}
		cost := EstimateCostUSD(model, uncachedIn, cachedIn, 0, outTok)
		ma.add(model, uncachedIn, cachedIn, 0, outTok, 0, cost)
	}
	return pf, nil
}
