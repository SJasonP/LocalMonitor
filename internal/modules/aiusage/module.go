package aiusage

import (
	"context"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

// Module implements core.Module for unified AI session token, cost, and Clash network correlation.
type Module struct {
	db        *core.DB
	providers []Provider
}

func NewModule(db *core.DB) *Module {
	return &Module{
		db: db,
		providers: []Provider{
			NewCodexProvider(""),
			NewAntigravityProvider(""),
			NewClaudeProvider(""),
		},
	}
}

func (m *Module) ID() string   { return "aiusage" }
func (m *Module) Name() string { return "AI 会话消耗" }
func (m *Module) Description() string {
	return "统一统计 Codex / Antigravity / Claude Code 每会话 Token、等价费用与 Clash 时间窗流量归因"
}

func (m *Module) Start(_ context.Context) error { return nil }
func (m *Module) Stop(_ context.Context) error  { return nil }

func (m *Module) Health() map[string]any {
	since := time.Now().AddDate(0, 0, -6)
	counts := map[string]int{}
	for _, p := range m.providers {
		if list, err := p.Scan(since); err == nil {
			counts[p.ID()] = len(list)
		}
	}
	return map[string]any{
		"status":         "ok",
		"recent_7d_sess": counts,
	}
}
