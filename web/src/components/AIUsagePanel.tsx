import { useCallback, useEffect, useMemo, useState } from 'react';
import { Download, RefreshCw } from 'lucide-react';
import {
  api,
  formatBytes,
  formatPct,
  formatTime,
  formatTokens,
  formatUSD,
  type AIOverview,
  type AISessionUsage,
} from '../api';
import { useI18n } from '../i18n';
import type { I18nKey } from '../i18n/en';
import { EChart } from './EChart';
import { CustomSelect } from './CustomSelect';

const RANGE_KEYS = ['today', '7d', '30d', 'all'] as const;

const PROVIDER_COLOR: Record<string, string> = {
  codex: '#10b981',
  antigravity: '#3b82f6',
  claude: '#f59e0b',
};

export function AIUsagePanel() {
  const { t } = useI18n();
  const [provider, setProvider] = useState('all');
  const [range, setRange] = useState('30d');
  const [sortBy, setSortBy] = useState('cost');
  const [search, setSearch] = useState('');
  const [overview, setOverview] = useState<AIOverview | null>(null);
  const [sessions, setSessions] = useState<{ total: number; items: AISessionUsage[] }>({ total: 0, items: [] });
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  const providers = [
    { key: 'all', label: t('ai.allTools') },
    { key: 'codex', label: 'Codex' },
    { key: 'antigravity', label: 'Antigravity' },
    { key: 'claude', label: 'Claude Code' },
  ];

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const [ov, ss] = await Promise.all([
        api.fetchAIOverview(range, provider),
        api.fetchAISessions(range, provider, sortBy, search.trim(), 80),
      ]);
      setError('');
      setOverview(ov);
      setSessions(ss);
    } catch (err) {
      setError(t('ai.loadErr', { msg: err instanceof Error ? err.message : String(err) }));
    } finally {
      setLoading(false);
    }
  }, [range, provider, sortBy, search, t]);

  useEffect(() => {
    const timer = setTimeout(() => {
      refresh();
    }, search ? 220 : 0);
    return () => clearTimeout(timer);
  }, [refresh, search]);

  const dailyOption = useMemo(() => {
    const days = overview?.daily || [];
    return {
      grid: { top: 20, right: 56, bottom: 26, left: 52 },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: (params: Array<{ dataIndex: number }>) => {
          const d = days[params?.[0]?.dataIndex];
          if (!d) return '';
          return `<strong>${d.date}</strong><br/>${t('ai.colCost')}: ${formatUSD(d.cost_usd)}<br/>${t('ai.kpiTokens')}: ${formatTokens(d.total_tokens)}<br/>${t('ai.colNet')}: ${formatBytes(d.net_bytes)}`;
        },
      },
      xAxis: {
        type: 'category',
        data: days.map((d) => d.date.slice(5)),
        axisLine: { lineStyle: { color: 'rgba(148,163,184,0.35)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11 },
      },
      yAxis: [
        {
          type: 'value',
          splitLine: { lineStyle: { color: 'rgba(148,163,184,0.16)' } },
          axisLabel: { color: '#94a3b8', fontSize: 11, formatter: (v: number) => `$${v}` },
        },
        {
          type: 'value',
          splitLine: { show: false },
          axisLabel: { color: '#94a3b8', fontSize: 11, formatter: (v: number) => formatTokens(v) },
        },
      ],
      series: [
        {
          name: t('ai.colCost'),
          type: 'bar',
          barMaxWidth: 22,
          itemStyle: { color: '#3b82f6', borderRadius: [3, 3, 0, 0] },
          data: days.map((d) => d.cost_usd),
        },
        {
          name: t('ai.kpiTokens'),
          type: 'bar',
          yAxisIndex: 1,
          barMaxWidth: 10,
          itemStyle: { color: 'rgba(16, 185, 129, 0.55)', borderRadius: [2, 2, 0, 0] },
          data: days.map((d) => d.total_tokens),
        },
      ],
    };
  }, [overview, t]);

  const modelOption = useMemo(() => {
    const list = (overview?.by_model || []).slice(0, 8).reverse();
    return {
      grid: { top: 10, right: 56, bottom: 20, left: 138 },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: (params: Array<{ dataIndex: number }>) => {
          const m = list[params?.[0]?.dataIndex];
          if (!m) return '';
          return `<strong>${m.model}</strong> (${m.provider})<br/>${t('ai.colCost')}: ${formatUSD(m.estimated_cost_usd)}<br/>${t('ai.kpiTokens')}: ${formatTokens(m.total_tokens)}`;
        },
      },
      xAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: 'rgba(148,163,184,0.16)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11, formatter: (v: number) => `$${v}` },
      },
      yAxis: {
        type: 'category',
        data: list.map((m) => m.model),
        axisLine: { lineStyle: { color: 'rgba(148,163,184,0.35)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11, width: 130, overflow: 'truncate' },
      },
      series: [
        {
          type: 'bar',
          barMaxWidth: 16,
          label: {
            show: true,
            position: 'right',
            color: '#94a3b8',
            fontSize: 11,
            formatter: (p: { value: number }) => formatUSD(p.value),
          },
          data: list.map((m) => ({
            value: m.estimated_cost_usd,
            itemStyle: { color: PROVIDER_COLOR[m.provider] || '#3b82f6', borderRadius: [0, 3, 3, 0] },
          })),
        },
      ],
    };
  }, [overview, t]);

  const attrMeta = (code: string) => {
    switch (code) {
      case 'exact':
        return { label: t('ai.attr.exact'), cls: 'pill-live', tip: t('ai.attr.exactTip') };
      case 'shared':
        return { label: t('ai.attr.shared'), cls: 'badge warning', tip: t('ai.attr.sharedTip') };
      case 'hourly':
        return { label: t('ai.attr.hourly'), cls: 'pill-closed', tip: t('ai.attr.hourlyTip') };
      default:
        return { label: t('ai.attr.none'), cls: 'pill-closed', tip: t('ai.attr.noneTip') };
    }
  };

  const provLine = (overview?.by_provider || [])
    .map((p) => `${p.provider_name} ${p.session_count}`)
    .join(' · ');

  return (
    <>
      <section className="card" style={{ padding: '12px 16px' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            <div className="segmented" role="group" aria-label={t('ai.providerAria')}>
              {providers.map((p) => (
                <button
                  key={p.key}
                  type="button"
                  className={`seg-btn${provider === p.key ? ' active' : ''}`}
                  onClick={() => setProvider(p.key)}
                >
                  {p.label}
                </button>
              ))}
            </div>
            <div className="segmented" role="group" aria-label={t('topbar.rangeAria')}>
              {RANGE_KEYS.map((rk) => (
                <button
                  key={rk}
                  type="button"
                  className={`seg-btn${range === rk ? ' active' : ''}`}
                  onClick={() => setRange(rk)}
                >
                  {t(`range.${rk}` as I18nKey)}
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <button type="button" className="icon-btn" title={t('topbar.refresh')} onClick={refresh} disabled={loading}>
              <RefreshCw size={15} />
            </button>
            <a className="btn-secondary btn-sm" href={api.buildAIExportUrl(range, provider)} download>
              <Download size={14} />
              {t('topbar.export')}
            </a>
          </div>
        </div>
      </section>

      {error && <div className="error-banner" role="alert">{error}</div>}

      <section className="kpi-grid" aria-label={t('mod.aiusage')}>
        <article className="card kpi-card">
          <div className="eyebrow">{t('ai.kpiCost')}</div>
          <div className="metric-lg">{formatUSD(overview?.estimated_cost_usd)}</div>
          <div className="muted small">{t('ai.kpiCostSub')}</div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">{t('ai.kpiTokens')}</div>
          <div className="metric-lg">{formatTokens(overview?.total_tokens)}</div>
          <div className="kv-list">
            <div className="kv-row"><span>{t('ai.kpiInCache')}</span><strong>{formatTokens(overview?.input_tokens)} / {formatTokens(overview?.cached_tokens)}</strong></div>
            <div className="kv-row"><span>{t('ai.kpiOutHit')}</span><strong>{formatTokens(overview?.output_tokens)} / {formatPct(overview?.cache_hit_pct)}</strong></div>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">{t('ai.kpiNet')}</div>
          <div className="metric-lg">{formatBytes(overview?.net_total_bytes)}</div>
          <div className="updown-row">
            <span className="chip-up">↑ {formatBytes(overview?.net_upload_bytes)}</span>
            <span className="chip-down">↓ {formatBytes(overview?.net_download_bytes)}</span>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">{t('ai.kpiSessions')}</div>
          <div className="metric-lg">{overview?.session_count ?? 0}</div>
          <div className="muted small">{provLine || t('ai.noSessions')}</div>
        </article>
      </section>

      <section className="charts-grid" aria-label={t('ai.dailyTitle')}>
        <article className="card chart-card">
          <div className="card-head">
            <div>
              <h2>{t('ai.dailyTitle')}</h2>
              <p className="muted small">{t('ai.dailySub')}</p>
            </div>
          </div>
          <EChart option={dailyOption} height={220} />
        </article>

        <article className="card chart-card">
          <div className="card-head">
            <div>
              <h2>{t('ai.modelTitle')}</h2>
              <p className="muted small">{t('ai.modelSub')}</p>
            </div>
          </div>
          <EChart option={modelOption} height={220} />
        </article>
      </section>

      <section className="card" aria-label={t('ai.tableTitle')}>
        <div className="card-head conn-head">
          <div>
            <h2>{t('ai.tableTitle')}</h2>
            <p className="muted small">{t('ai.tableSub', { n: sessions.total })}</p>
          </div>
          <div className="conn-filters">
            <input
              type="search"
              className="input"
              placeholder={t('ai.searchPlaceholder')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <CustomSelect
              size="sm"
              align="right"
              ariaLabel={t('ai.sortAria')}
              value={sortBy}
              onChange={setSortBy}
              options={[
                { value: 'cost', label: t('ai.sortCost') },
                { value: 'tokens', label: t('ai.sortTokens') },
                { value: 'network', label: t('ai.sortNetwork') },
                { value: 'recent', label: t('ai.sortRecent') },
              ]}
            />
          </div>
        </div>

        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t('ai.colTool')}</th>
                <th>{t('ai.colSession')}</th>
                <th>{t('ai.colModel')}</th>
                <th className="num">{t('ai.colTokens')}</th>
                <th className="num">{t('ai.colHit')}</th>
                <th className="num">{t('ai.colCost')}</th>
                <th className="num">{t('ai.colNet')}</th>
                <th>{t('ai.colAttr')}</th>
                <th>{t('ai.colUpdated')}</th>
              </tr>
            </thead>
            <tbody>
              {sessions.items.length === 0 ? (
                <tr><td colSpan={9} className="empty-state">{t('ai.empty')}</td></tr>
              ) : (
                sessions.items.map((s) => {
                  const meta = attrMeta(s.net_attribution);
                  return (
                    <tr key={`${s.provider}:${s.session_id}`}>
                      <td><span className="pill-closed">{s.provider_name}</span></td>
                      <td>
                        <div className="cell-main" title={s.title}>{s.title}</div>
                        <div className="cell-sub mono" title={s.cwd || s.session_id}>{s.cwd || s.session_id.slice(0, 12)}</div>
                      </td>
                      <td className="mono small">{s.primary_model}</td>
                      <td className="num mono small">
                        {formatTokens(s.input_tokens)} / {formatTokens(s.cached_tokens)} / {formatTokens(s.output_tokens)}
                      </td>
                      <td className="num small">{formatPct(s.cache_hit_pct)}</td>
                      <td className="num"><strong>{formatUSD(s.estimated_cost_usd)}</strong></td>
                      <td className="num">
                        <div>{formatBytes(s.net_total_bytes)}</div>
                        <div className="cell-sub">↑{formatBytes(s.net_upload_bytes)} ↓{formatBytes(s.net_download_bytes)}</div>
                      </td>
                      <td><span className={meta.cls} title={meta.tip}>{meta.label}</span></td>
                      <td className="small muted">{formatTime(s.updated_at)}</td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </section>
    </>
  );
}
