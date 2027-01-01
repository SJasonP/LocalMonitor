import { useCallback, useEffect, useMemo, useState } from 'react';
import { CloudDownload, Download, RefreshCw } from 'lucide-react';
import {
  api,
  formatBytes,
  formatBytesShort,
  formatPct,
  formatTime,
  formatTokens,
  formatUSD,
  type AIOverview,
  type AISessionDetail,
  type AISessionUsage,
} from '../api';
import { useI18n } from '../i18n';
import type { I18nKey } from '../i18n/en';
import { EChart } from './EChart';
import { CustomSelect } from './CustomSelect';
import { AISessionDrawer } from './AISessionDrawer';

const RANGE_KEYS = ['today', '7d', '30d', 'all'] as const;
type TrendMetric = 'cost' | 'tokens' | 'turns' | 'network';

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
  const [trendMetric, setTrendMetric] = useState<TrendMetric>('cost');

  const [overview, setOverview] = useState<AIOverview | null>(null);
  const [sessions, setSessions] = useState<{ total: number; items: AISessionUsage[] }>({ total: 0, items: [] });
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [loading, setLoading] = useState(false);
  const [syncingLogs, setSyncingLogs] = useState(false);
  const [syncingPrices, setSyncingPrices] = useState(false);

  const [drawer, setDrawer] = useState<{
    open: boolean;
    loading: boolean;
    error: string;
    title: string;
    detail: AISessionDetail | null;
  }>({ open: false, loading: false, error: '', title: '', detail: null });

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

  const handleSyncLogs = async () => {
    setSyncingLogs(true);
    setError('');
    setNotice('');
    try {
      const res = await api.syncAILogs();
      setNotice(
        t('ai.syncLogsDone', {
          scanned: res.scanned_files,
          updated: res.updated_files,
          skipped: res.skipped_files,
        }),
      );
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSyncingLogs(false);
    }
  };

  const handleSyncPrices = async () => {
    setSyncingPrices(true);
    setError('');
    setNotice('');
    try {
      const meta = await api.syncAIPricing();
      setNotice(t('ai.syncPricesDone', { n: meta.model_count }));
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSyncingPrices(false);
    }
  };

  const openSessionDetail = async (s: AISessionUsage) => {
    setDrawer({ open: true, loading: true, error: '', title: s.title, detail: null });
    try {
      const detail = await api.fetchAISessionDetail(s.provider, s.session_id, range);
      setDrawer({ open: true, loading: false, error: '', title: s.title, detail });
    } catch (err) {
      setDrawer({
        open: true,
        loading: false,
        error: err instanceof Error ? err.message : String(err),
        title: s.title,
        detail: null,
      });
    }
  };

  const heatmapOption = useMemo(() => {
    const list = overview?.heatmap || [];
    if (list.length === 0) return {};
    const startDate = list[0].date;
    const endDate = list[list.length - 1].date;
    const maxCost = Math.max(0.01, ...list.map((d) => d.cost_usd));
    const isDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
    const emptyColor = isDark ? '#1e293b' : '#f1f5f9';
    return {
      tooltip: {
        position: 'top',
        formatter: (p: { value?: [string, number] }) => {
          const date = p?.value?.[0];
          const item = list.find((d) => d.date === date);
          if (!item) return date || '';
          return `<strong>${item.date}</strong><br/>${t('ai.colCost')}: ${formatUSD(item.cost_usd)}<br/>${t('ai.kpiTokens')}: ${formatTokens(item.total_tokens)}<br/>${t('ai.colTurns')}: ${item.turns}`;
        },
      },
      visualMap: {
        min: 0,
        max: maxCost,
        show: false,
        inRange: {
          color: [emptyColor, '#bfdbfe', '#60a5fa', '#2563eb', '#1d4ed8'],
        },
      },
      calendar: {
        top: 22,
        left: 34,
        right: 16,
        bottom: 8,
        cellSize: ['auto', 15],
        range: [startDate, endDate],
        splitLine: { show: false },
        itemStyle: { borderWidth: 2, borderColor: 'transparent', borderRadius: 3 },
        yearLabel: { show: false },
        monthLabel: { color: '#94a3b8', fontSize: 11 },
        dayLabel: { color: '#94a3b8', fontSize: 10, firstDay: 1 },
      },
      series: [
        {
          type: 'heatmap',
          coordinateSystem: 'calendar',
          data: list.map((d) => [d.date, d.cost_usd]),
        },
      ],
    };
  }, [overview?.heatmap, t]);

  const dailyOption = useMemo(() => {
    const days = overview?.daily || [];
    const valueOf = (d: typeof days[number]) => {
      if (trendMetric === 'tokens') return d.total_tokens;
      if (trendMetric === 'turns') return d.turns;
      if (trendMetric === 'network') return d.net_bytes;
      return d.cost_usd;
    };
    const fmtY = (v: number) => {
      if (trendMetric === 'tokens') return formatTokens(v);
      if (trendMetric === 'turns') return String(Math.round(v));
      if (trendMetric === 'network') return formatBytesShort(v);
      return `$${v}`;
    };
    const colorMap: Record<TrendMetric, string> = {
      cost: '#3b82f6',
      tokens: '#10b981',
      turns: '#8b5cf6',
      network: '#f59e0b',
    };
    return {
      grid: { top: 20, right: 18, bottom: 26, left: 56 },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: (params: Array<{ dataIndex: number }>) => {
          const d = days[params?.[0]?.dataIndex];
          if (!d) return '';
          return `<strong>${d.date}</strong><br/>${t('ai.colCost')}: ${formatUSD(d.cost_usd)}<br/>${t('ai.kpiTokens')}: ${formatTokens(d.total_tokens)}<br/>${t('ai.colTurns')}: ${d.turns}<br/>${t('ai.colNet')}: ${formatBytes(d.net_bytes)}`;
        },
      },
      xAxis: {
        type: 'category',
        data: days.map((d) => d.date.slice(5)),
        axisLine: { lineStyle: { color: 'rgba(148,163,184,0.35)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: 'rgba(148,163,184,0.16)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11, formatter: fmtY },
      },
      series: [
        {
          type: 'bar',
          barMaxWidth: 24,
          itemStyle: { color: colorMap[trendMetric], borderRadius: [3, 3, 0, 0] },
          data: days.map(valueOf),
        },
      ],
    };
  }, [overview?.daily, trendMetric, t]);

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
  }, [overview?.by_model, t]);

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
  const pMeta = overview?.pricing_meta;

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

          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span
              className="muted small"
              title={pMeta?.last_synced_at ? `${pMeta.source_url} (${formatTime(pMeta.last_synced_at)})` : undefined}
            >
              {pMeta && pMeta.model_count > 0
                ? t('ai.pricesBadge', { n: pMeta.model_count })
                : t('ai.pricesFallback')}
            </span>
            <button type="button" className="btn-secondary btn-sm" onClick={handleSyncLogs} disabled={syncingLogs}>
              <RefreshCw size={13} />
              {syncingLogs ? t('ai.syncingLogs') : t('ai.syncLogs')}
            </button>
            <button type="button" className="btn-secondary btn-sm" onClick={handleSyncPrices} disabled={syncingPrices}>
              <CloudDownload size={13} />
              {syncingPrices ? t('ai.syncingPrices') : t('ai.syncPrices')}
            </button>
            <a className="btn-secondary btn-sm" href={api.buildAIExportUrl(range, provider)} download>
              <Download size={13} />
              {t('topbar.export')}
            </a>
          </div>
        </div>
      </section>

      {error && <div className="error-banner" role="alert">{error}</div>}
      {notice && <div className="modal-msg ok" style={{ marginBottom: 0 }}>{notice}</div>}

      <section className="kpi-grid" aria-label={t('mod.aiusage')}>
        <article className="card kpi-card">
          <div className="eyebrow">{t('ai.kpiCost')}</div>
          <div className="metric-lg">{formatUSD(overview?.estimated_cost_usd)}</div>
          <div className="small" style={{ color: 'var(--safe)', fontWeight: 600 }}>
            {t('ai.cacheSaved', { val: formatUSD(overview?.cache_saved_usd) })}
          </div>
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
          <div className="muted small">{t('ai.colTurns')}: <strong>{overview?.turns ?? 0}</strong></div>
        </article>
      </section>

      <section className="card" aria-label={t('ai.heatmapTitle')}>
        <div className="card-head" style={{ marginBottom: 6 }}>
          <div>
            <h2>{t('ai.heatmapTitle')}</h2>
            <p className="muted small">{t('ai.heatmapSub')}</p>
          </div>
        </div>
        {(overview?.heatmap || []).length > 0 ? (
          <EChart option={heatmapOption} height={142} />
        ) : (
          <div className="empty-state">{t('ai.heatmapEmpty')}</div>
        )}
      </section>

      <section className="charts-grid" aria-label={t('ai.dailyTitle')}>
        <article className="card chart-card">
          <div className="card-head">
            <div>
              <h2>{t('ai.dailyTitle')}</h2>
              <p className="muted small">{t('ai.dailySub')}</p>
            </div>
            <div className="segmented" role="group">
              {(['cost', 'tokens', 'turns', 'network'] as TrendMetric[]).map((m) => {
                const labelKey =
                  m === 'cost'
                    ? 'ai.metricCost'
                    : m === 'tokens'
                      ? 'ai.metricTokens'
                      : m === 'turns'
                        ? 'ai.metricTurns'
                        : 'ai.metricTraffic';
                return (
                  <button
                    key={m}
                    type="button"
                    className={`seg-btn${trendMetric === m ? ' active' : ''}`}
                    onClick={() => setTrendMetric(m)}
                  >
                    {t(labelKey)}
                  </button>
                );
              })}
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
            <p className="muted small">{t('ai.clickHint')} · {t('ai.tableSub', { n: sessions.total })}</p>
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
                <tr><td colSpan={9} className="empty-state">{loading ? t('dd.loading') : t('ai.empty')}</td></tr>
              ) : (
                sessions.items.map((s) => {
                  const meta = attrMeta(s.net_attribution);
                  return (
                    <tr
                      key={`${s.provider}:${s.session_id}`}
                      style={{ cursor: 'pointer' }}
                      onClick={() => openSessionDetail(s)}
                    >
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
                      <td className="num">
                        <strong>{formatUSD(s.estimated_cost_usd)}</strong>
                        {s.cache_saved_usd > 0 && (
                          <div className="cell-sub" style={{ color: 'var(--safe)' }}>
                            {t('ai.cacheSavedInline', { val: formatUSD(s.cache_saved_usd) })}
                          </div>
                        )}
                      </td>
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

      <AISessionDrawer
        open={drawer.open}
        loading={drawer.loading}
        error={drawer.error}
        title={drawer.title}
        detail={drawer.detail}
        onClose={() => setDrawer((d) => ({ ...d, open: false }))}
      />
    </>
  );
}
