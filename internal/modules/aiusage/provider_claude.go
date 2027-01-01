package aiusage

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ClaudeProvider struct {
	baseDir string
	cache   *fileParseCache
}

func NewClaudeProvider(baseDir string) *ClaudeProvider {
	if baseDir == "" {
		if env := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); env != "" {
			baseDir = env
		} else if h, err := os.UserHomeDir(); err == nil {
			baseDir = filepath.Join(h, ".claude")
		}
	}
	return &ClaudeProvider{baseDir: baseDir, cache: newFileParseCache()}
}

func (p *ClaudeProvider) ID() string   { return "claude" }
func (p *ClaudeProvider) Name() string { return "Claude Code" }

func (p *ClaudeProvider) Scan(since time.Time) ([]SessionUsage, error) {
	if p.baseDir == "" {
		return []SessionUsage{}, nil
	}
	projectsDir := filepath.Join(p.baseDir, "projects")
	projEntries, err := os.ReadDir(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []SessionUsage{}, nil
		}
		return nil, err
	}

	var out []SessionUsage
	for _, pe := range projEntries {
		if !pe.IsDir() {
			continue
		}
		pDir := filepath.Join(projectsDir, pe.Name())
		files, err := os.ReadDir(pDir)
		if err != nil {
			continue
		}
		for _, fe := range files {
			if fe.IsDir() || !strings.HasSuffix(fe.Name(), ".jsonl") {
				continue
			}
			sessionID := strings.TrimSuffix(fe.Name(), ".jsonl")
			fullPath := filepath.Join(pDir, fe.Name())
			pf, err := p.cache.getOrParse(fullPath, parseClaudeJSONL)
			if err != nil {
				continue
			}
			title := pf.Title
			if title == "" {
				title = sessionID
			}
			if s, ok := buildSessionFromMinutes(p.ID(), p.Name(), sessionID, title, pf.Cwd, "claude", pf, since); ok {
				out = append(out, s)
			}
		}
	}
	return out, nil
}

type claudeUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
}

type claudeLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Cwd       string `json:"cwd"`
	Message   *struct {
		ID      string          `json:"id"`
		Role    string          `json:"role"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *claudeUsage    `json:"usage"`
	} `json:"message"`
}

type claudeStep struct {
	ts    time.Time
	model string
	usage claudeUsage
}

func extractClaudeText(raw json.RawMessage) string {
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
		for _, b := range blocks {
			if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
				return strings.TrimSpace(b.Text)
			}
		}
	}
	return ""
}

func parseClaudeJSONL(path string) (*parsedFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	pf := &parsedFile{Minutes: make(map[string]*MinuteActivity)}
	// Deduplicate streaming updates by message.id, keeping highest output_tokens / latest record.
	byMsgID := make(map[string]claudeStep)
	var anonSteps []claudeStep

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 128*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev claudeLine
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		if pf.Cwd == "" && ev.Cwd != "" {
			pf.Cwd = ev.Cwd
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

		if ev.Message == nil {
			continue
		}
		if pf.Title == "" && (ev.Type == "user" || ev.Message.Role == "user") {
			if text := extractClaudeText(ev.Message.Content); text != "" {
				pf.Title = truncateRunes(text, 72)
			}
		}
		if ev.Message.Usage == nil || !hasTS {
			continue
		}
		u := *ev.Message.Usage
		if u.InputTokens <= 0 && u.CacheReadInputTokens <= 0 && u.CacheCreationInputTokens <= 0 && u.OutputTokens <= 0 {
			continue
		}
		model := strings.TrimSpace(ev.Message.Model)
		if model == "" {
			model = "claude"
		}
		step := claudeStep{ts: ts, model: model, usage: u}
		msgID := strings.TrimSpace(ev.Message.ID)
		if msgID != "" {
			if prev, exists := byMsgID[msgID]; !exists || step.usage.OutputTokens >= prev.usage.OutputTokens {
				byMsgID[msgID] = step
			}
		} else {
			anonSteps = append(anonSteps, step)
		}
	}

	apply := func(st claudeStep) {
		minKey := st.ts.Format("2006-01-02 15:04")
		dateKey := st.ts.Format("2006-01-02")
		ma, ok := pf.Minutes[minKey]
		if !ok {
			ma = newMinuteActivity(minKey, dateKey)
			pf.Minutes[minKey] = ma
		}
		uncached := maxZero(st.usage.InputTokens)
		cached := maxZero(st.usage.CacheReadInputTokens)
		cacheWrite := maxZero(st.usage.CacheCreationInputTokens)
		outTok := maxZero(st.usage.OutputTokens)
		cost := EstimateCostUSD(st.model, uncached, cached, cacheWrite, outTok)
		ma.add(st.model, uncached, cached, cacheWrite, outTok, 0, cost)
	}
	for _, st := range byMsgID {
		apply(st)
	}
	for _, st := range anonSteps {
		apply(st)
	}
	return pf, nil
}
