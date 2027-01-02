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

type AntigravityProvider struct {
	baseDir   string
	extraDirs []string
	autoT3    bool
	cache     *fileParseCache
}

func NewAntigravityProvider(baseDir string) *AntigravityProvider {
	if baseDir != "" {
		return &AntigravityProvider{baseDir: baseDir, autoT3: false, cache: newFileParseCache()}
	}
	resolved := ""
	if env := strings.TrimSpace(os.Getenv("ANTIGRAVITY_DIR")); env != "" {
		resolved = env
	} else if h, err := os.UserHomeDir(); err == nil {
		resolved = filepath.Join(h, ".gemini", "antigravity")
	}
	return &AntigravityProvider{baseDir: resolved, autoT3: true, cache: newFileParseCache()}
}

// NewAntigravityProviderWithDirs constructs a provider scanning explicit roots only (no host auto-discovery).
func NewAntigravityProviderWithDirs(dirs ...string) *AntigravityProvider {
	var clean []string
	for _, d := range dirs {
		if strings.TrimSpace(d) != "" {
			clean = append(clean, d)
		}
	}
	var base string
	var extra []string
	if len(clean) > 0 {
		base = clean[0]
		extra = clean[1:]
	}
	return &AntigravityProvider{baseDir: base, extraDirs: extra, autoT3: false, cache: newFileParseCache()}
}

func (p *AntigravityProvider) resolvedBaseDirs() []string {
	seen := make(map[string]bool)
	var out []string
	add := func(dir string) {
		d := strings.TrimSpace(dir)
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}

	add(p.baseDir)
	for _, d := range p.extraDirs {
		add(d)
	}
	if p.autoT3 {
		t3Home := strings.TrimSpace(os.Getenv("T3CODE_HOME"))
		if t3Home == "" {
			if h, err := os.UserHomeDir(); err == nil && h != "" {
				t3Home = filepath.Join(h, ".t3")
			}
		}
		if t3Home != "" {
			pattern := filepath.Join(t3Home, "userdata", "providers", "antigravity", "*", "antigravity-acp")
			if matches, err := filepath.Glob(pattern); err == nil {
				sort.Strings(matches)
				for _, m := range matches {
					if info, err := os.Stat(m); err == nil && info.IsDir() {
						add(m)
					}
				}
			}
		}
	}
	return out
}

func (p *AntigravityProvider) ID() string   { return "antigravity" }
func (p *AntigravityProvider) Name() string { return "Antigravity" }

type agSummaryMeta struct {
	Title        string
	WorkspaceURI string
	LastModified string
}

func (p *AntigravityProvider) loadSummaryMapForDir(dir string) map[string]agSummaryMeta {
	out := make(map[string]agSummaryMeta)
	if dir == "" {
		return out
	}
	dbPath := filepath.Join(dir, "conversation_summaries.db")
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

type agDiscoveredCandidate struct {
	file    DiscoveredFile
	modNano int64
	size    int64
}

func (p *AntigravityProvider) DiscoverFiles() ([]DiscoveredFile, error) {
	dirs := p.resolvedBaseDirs()
	if len(dirs) == 0 {
		return []DiscoveredFile{}, nil
	}
	bySession := make(map[string]agDiscoveredCandidate)
	for _, dir := range dirs {
		brainDir := filepath.Join(dir, "brain")
		entries, err := os.ReadDir(brainDir)
		if err != nil {
			continue
		}
		summaries := p.loadSummaryMapForDir(dir)
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			convID := entry.Name()
			trPath := filepath.Join(brainDir, convID, ".system_generated", "logs", "transcript.jsonl")
			info, err := os.Stat(trPath)
			if err != nil {
				continue
			}
			meta := summaries[convID]
			cand := agDiscoveredCandidate{
				file: DiscoveredFile{
					Provider:     p.ID(),
					ProviderName: p.Name(),
					SessionID:    convID,
					Title:        meta.Title,
					Cwd:          meta.WorkspaceURI,
					DefaultModel: "gemini",
					Path:         trPath,
				},
				modNano: info.ModTime().UnixNano(),
				size:    info.Size(),
			}
			if prev, ok := bySession[convID]; !ok {
				bySession[convID] = cand
			} else if cand.modNano > prev.modNano || (cand.modNano == prev.modNano && cand.size > prev.size) {
				if cand.file.Title == "" {
					cand.file.Title = prev.file.Title
				}
				if cand.file.Cwd == "" {
					cand.file.Cwd = prev.file.Cwd
				}
				bySession[convID] = cand
			} else {
				if prev.file.Title == "" {
					prev.file.Title = cand.file.Title
				}
				if prev.file.Cwd == "" {
					prev.file.Cwd = cand.file.Cwd
				}
				bySession[convID] = prev
			}
		}
	}
	ids := make([]string, 0, len(bySession))
	for id := range bySession {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]DiscoveredFile, 0, len(ids))
	for _, id := range ids {
		out = append(out, bySession[id].file)
	}
	return out, nil
}

func (p *AntigravityProvider) ParseDiscovered(f DiscoveredFile) (*parsedFile, error) {
	return parseAntigravityTranscriptForSession(f.Path, f.SessionID)
}

func (p *AntigravityProvider) Scan(since time.Time) ([]SessionUsage, error) {
	files, err := p.DiscoverFiles()
	if err != nil {
		return nil, err
	}
	var out []SessionUsage
	for _, f := range files {
		pf, err := p.cache.getOrParse(f.Path, func(path string) (*parsedFile, error) {
			return parseAntigravityTranscriptForSession(path, f.SessionID)
		})
		if err != nil {
			continue
		}
		title := f.Title
		if title == "" {
			title = pf.Title
		}
		if title == "" {
			title = f.SessionID
		}
		if s, ok := buildSessionFromMinutes(p.ID(), p.Name(), f.SessionID, title, f.Cwd, "gemini", pf, since); ok {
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
	return parseAntigravityTranscriptForSession(path, "")
}

func parseAntigravityTranscriptForSession(path, sessionID string) (*parsedFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	pf := &parsedFile{Minutes: make(map[string]*MinuteActivity)}
	byMM := make(map[minuteModelKey]*StoredMinuteRow)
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

		accumulateMinuteModel(pf.Minutes, byMM, "antigravity", sessionID, ts, model, uncachedIn, cachedIn, 0, outTok, 0)
	}
	pf.MinuteModelRows = finalizeMinuteModelRows(byMM)
	return pf, nil
}
