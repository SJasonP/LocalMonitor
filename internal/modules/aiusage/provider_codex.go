package aiusage

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type CodexProvider struct {
	homeDir string
	cache   *fileParseCache
}

func NewCodexProvider(homeDir string) *CodexProvider {
	if homeDir == "" {
		if env := strings.TrimSpace(os.Getenv("CODEX_HOME")); env != "" {
			homeDir = env
		} else if h, err := os.UserHomeDir(); err == nil {
			homeDir = filepath.Join(h, ".codex")
		}
	}
	return &CodexProvider{homeDir: homeDir, cache: newFileParseCache()}
}

func (p *CodexProvider) ID() string   { return "codex" }
func (p *CodexProvider) Name() string { return "Codex" }

func (p *CodexProvider) latestStateDB() string {
	if p.homeDir == "" {
		return ""
	}
	matches, err := filepath.Glob(filepath.Join(p.homeDir, "state_*.sqlite"))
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

func (p *CodexProvider) DiscoverFiles() ([]DiscoveredFile, error) {
	dbPath := p.latestStateDB()
	if dbPath == "" {
		return []DiscoveredFile{}, nil
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer sqlDB.Close()

	hasName := false
	hasRecency := false
	if cols, err := sqlDB.Query(`PRAGMA table_info(threads)`); err == nil {
		for cols.Next() {
			var cid, notNull, pk int
			var colName, colType string
			var dflt sql.NullString
			if err := cols.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err == nil {
				if colName == "name" {
					hasName = true
				} else if colName == "recency_at" {
					hasRecency = true
				}
			}
		}
		_ = cols.Close()
	}
	titleExpr := "COALESCE(title, '')"
	if hasName {
		titleExpr = "COALESCE(NULLIF(TRIM(name), ''), COALESCE(title, ''))"
	}
	timeExpr := "COALESCE(updated_at, 0)"
	if hasRecency {
		timeExpr = "COALESCE(NULLIF(recency_at, 0), COALESCE(updated_at, 0))"
	}

	query := fmt.Sprintf(`
		SELECT id, %s, COALESCE(cwd, ''), %s AS sort_ts,
		       COALESCE(rollout_path, ''), COALESCE(model, '')
		FROM threads
		WHERE COALESCE(archived, 0) = 0
		ORDER BY sort_ts DESC
		LIMIT 300`, titleExpr, timeExpr)

	rows, err := sqlDB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DiscoveredFile
	for rows.Next() {
		var id, title, cwd, rolloutPath, fallbackModel string
		var updatedAt int64
		if err := rows.Scan(&id, &title, &cwd, &updatedAt, &rolloutPath, &fallbackModel); err != nil {
			continue
		}
		if rolloutPath == "" {
			continue
		}
		var upd time.Time
		if updatedAt > 0 {
			upd = time.Unix(updatedAt, 0).In(time.Local)
		}
		out = append(out, DiscoveredFile{
			Provider:     p.ID(),
			ProviderName: p.Name(),
			SessionID:    id,
			Title:        strings.TrimSpace(title),
			Cwd:          cwd,
			DefaultModel: fallbackModel,
			Path:         rolloutPath,
			UpdatedAt:    upd,
		})
	}
	return out, rows.Err()
}

func (p *CodexProvider) ParseDiscovered(f DiscoveredFile) (*parsedFile, error) {
	return parseCodexRolloutForSession(f.Path, f.SessionID, f.DefaultModel)
}

func (p *CodexProvider) Scan(since time.Time) ([]SessionUsage, error) {
	files, err := p.DiscoverFiles()
	if err != nil {
		return nil, err
	}
	var out []SessionUsage
	for _, f := range files {
		pf, err := p.cache.getOrParse(f.Path, func(path string) (*parsedFile, error) {
			return parseCodexRolloutForSession(path, f.SessionID, f.DefaultModel)
		})
		if err != nil {
			continue
		}
		if pf.UpdatedAt.IsZero() && !f.UpdatedAt.IsZero() {
			pf.UpdatedAt = f.UpdatedAt
		}
		if s, ok := buildSessionFromMinutes(p.ID(), p.Name(), f.SessionID, f.Title, f.Cwd, f.DefaultModel, pf, since); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

type codexTokenCounts struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

type codexRolloutLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type  string `json:"type"`
		Model string `json:"model"`
		Cwd   string `json:"cwd"`
		Info  *struct {
			LastTokenUsage  *codexTokenCounts `json:"last_token_usage"`
			TotalTokenUsage *codexTokenCounts `json:"total_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

func parseCodexRollout(path, defaultModel string) (*parsedFile, error) {
	return parseCodexRolloutForSession(path, "", defaultModel)
}

func parseCodexRolloutForSession(path, sessionID, defaultModel string) (*parsedFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	pf := &parsedFile{Minutes: make(map[string]*MinuteActivity)}
	byMM := make(map[minuteModelKey]*StoredMinuteRow)
	currentModel := strings.TrimSpace(defaultModel)
	if currentModel == "" {
		currentModel = "codex"
	}

	var prevTotal codexTokenCounts
	hasPrevTotal := false

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 128*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev codexRolloutLine
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		ts, hasTS := parseTimestamp(ev.Timestamp)
		if hasTS {
			if pf.StartedAt.IsZero() || ts.Before(pf.StartedAt) {
				pf.StartedAt = ts
			}
			if ts.After(pf.UpdatedAt) {
				pf.UpdatedAt = ts
			}
		}

		if ev.Type == "turn_context" {
			if m := strings.TrimSpace(ev.Payload.Model); m != "" {
				currentModel = m
			}
			if pf.Cwd == "" && ev.Payload.Cwd != "" {
				pf.Cwd = ev.Payload.Cwd
			}
			continue
		}

		if ev.Type != "event_msg" || ev.Payload.Type != "token_count" || ev.Payload.Info == nil {
			continue
		}
		info := ev.Payload.Info
		var step codexTokenCounts
		if info.TotalTokenUsage != nil {
			curr := *info.TotalTokenUsage
			if hasPrevTotal {
				if curr.TotalTokens <= prevTotal.TotalTokens {
					// Duplicate heartbeat with no new token consumption.
					continue
				}
				step = codexTokenCounts{
					InputTokens:           maxZero(curr.InputTokens - prevTotal.InputTokens),
					CachedInputTokens:     maxZero(curr.CachedInputTokens - prevTotal.CachedInputTokens),
					CacheWriteInputTokens: maxZero(curr.CacheWriteInputTokens - prevTotal.CacheWriteInputTokens),
					OutputTokens:          maxZero(curr.OutputTokens - prevTotal.OutputTokens),
					ReasoningOutputTokens: maxZero(curr.ReasoningOutputTokens - prevTotal.ReasoningOutputTokens),
					TotalTokens:           maxZero(curr.TotalTokens - prevTotal.TotalTokens),
				}
			} else if info.LastTokenUsage != nil {
				step = *info.LastTokenUsage
			} else {
				step = curr
			}
			prevTotal = curr
			hasPrevTotal = true
		} else if info.LastTokenUsage != nil {
			step = *info.LastTokenUsage
		} else {
			continue
		}

		if !hasTS {
			continue
		}
		// Codex input_tokens INCLUDES cached_input_tokens.
		uncachedIn := maxZero(step.InputTokens - step.CachedInputTokens)
		cachedIn := maxZero(step.CachedInputTokens)
		cacheWrite := maxZero(step.CacheWriteInputTokens)
		outTok := maxZero(step.OutputTokens)
		reasoning := maxZero(step.ReasoningOutputTokens)
		if uncachedIn == 0 && cachedIn == 0 && cacheWrite == 0 && outTok == 0 {
			continue
		}

		accumulateMinuteModel(pf.Minutes, byMM, "codex", sessionID, ts, currentModel, uncachedIn, cachedIn, cacheWrite, outTok, reasoning)
	}
	pf.MinuteModelRows = finalizeMinuteModelRows(byMM)
	return pf, nil
}

func maxZero(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
