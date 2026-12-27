package codex

import (
	"context"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

// Module implements core.Module for Codex 5-hour/weekly quota monitoring and auto-resume.
type Module struct {
	store     *Store
	codexHome string
	scheduler *Scheduler
}

func NewModule(db *core.DB) (*Module, error) {
	store, err := NewStore(db)
	if err != nil {
		return nil, err
	}
	home := CodexHomeDir()
	return &Module{
		store:     store,
		codexHome: home,
		scheduler: NewScheduler(store, home, nil),
	}, nil
}

func (m *Module) ID() string   { return "codex" }
func (m *Module) Name() string { return "Codex 自动续跑" }
func (m *Module) Description() string {
	return "监听 Codex 5 小时 / 周限额重置时间，支持智能自动续跑与手动定时发送"
}

func (m *Module) Start(ctx context.Context) error {
	m.scheduler.Start(ctx)
	return nil
}

func (m *Module) Stop(_ context.Context) error {
	m.scheduler.Stop()
	return nil
}

func (m *Module) Health() map[string]any {
	bin := FindCodexBinary()
	tasks, _ := m.store.ListTasks()
	active := 0
	for _, t := range tasks {
		if t.Status == "watching" || t.Status == "scheduled" || t.Status == "running" {
			active++
		}
	}
	return map[string]any{
		"codex_ready":  bin != "",
		"codex_binary": bin,
		"active_tasks": active,
	}
}
