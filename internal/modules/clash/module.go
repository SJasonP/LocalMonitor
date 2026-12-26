package clash

import (
	"context"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

// Module implements core.Module for Clash Verge Rev / mihomo traffic monitoring.
type Module struct {
	db        *core.DB
	cfg       *core.ConfigStore
	store     *Store
	collector *Collector
	analytics *Analytics
}

func NewModule(db *core.DB, cfg *core.ConfigStore) (*Module, error) {
	store, err := NewStore(db)
	if err != nil {
		return nil, err
	}
	client := NewMihomoClient(4 * time.Second)
	collector := NewCollector(store, cfg, client)
	analytics := NewAnalytics(db, store, cfg, collector)
	return &Module{
		db:        db,
		cfg:       cfg,
		store:     store,
		collector: collector,
		analytics: analytics,
	}, nil
}

func (m *Module) ID() string   { return "clash" }
func (m *Module) Name() string { return "Clash 网络流量" }
func (m *Module) Description() string {
	return "Clash Verge Rev / mihomo 本地离线流量采集、账期预算、内核对账与多维归因"
}

func (m *Module) Start(ctx context.Context) error {
	m.collector.Start(ctx)
	return nil
}

func (m *Module) Stop(_ context.Context) error {
	m.collector.Stop()
	return nil
}

func (m *Module) Health() map[string]any {
	return m.analytics.GetHealth()
}
