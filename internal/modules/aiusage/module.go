package aiusage

import (
	"context"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

// Module implements core.Module for unified AI session token, cost, and Clash network correlation.
type Module struct {
	db        *core.DB
	store     *Store
	priceBook *PriceBook
	providers []FileProvider
	scanner   *Scanner
}

func NewModule(db *core.DB) (*Module, error) {
	store, err := NewStore(db)
	if err != nil {
		return nil, err
	}
	pb := NewPriceBook(store)
	providers := []FileProvider{
		NewCodexProvider(""),
		NewAntigravityProvider(""),
		NewClaudeProvider(""),
	}
	return &Module{
		db:        db,
		store:     store,
		priceBook: pb,
		providers: providers,
		scanner:   NewScanner(store, providers, pb),
	}, nil
}

func (m *Module) ID() string   { return "aiusage" }
func (m *Module) Name() string { return "AI 会话消耗" }
func (m *Module) Description() string {
	return "统一统计 Codex / Antigravity / Claude Code 每会话 Token、等价费用与 Clash 时间窗流量归因"
}

func (m *Module) Start(ctx context.Context) error {
	m.scanner.Start(ctx)
	return nil
}

func (m *Module) Stop(_ context.Context) error {
	m.scanner.Stop()
	return nil
}

func (m *Module) Health() map[string]any {
	sinceStr := time.Now().In(time.Local).AddDate(0, 0, -6).Format("2006-01-02")
	counts := map[string]int{}
	if rows, err := m.db.SQL.Query(`
		SELECT provider, COUNT(DISTINCT session_id)
		FROM ai_session_minutes
		WHERE bucket_date >= ?
		GROUP BY provider`, sinceStr); err == nil {
		defer rows.Close()
		for rows.Next() {
			var prov string
			var cnt int
			if err := rows.Scan(&prov, &cnt); err == nil {
				counts[prov] = cnt
			}
		}
	}
	return map[string]any{
		"status":         "ok",
		"recent_7d_sess": counts,
		"pricing_models": m.store.GetPricingMeta().ModelCount,
	}
}
