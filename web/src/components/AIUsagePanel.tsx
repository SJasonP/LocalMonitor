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
import { EChart } from './EChart';
import { CustomSelect } from './CustomSelect';

const PROVIDERS = [
  { key: 'all', label: '全部工具' },
  { key: 'codex', label: 'Codex' },
  { key: 'antigravity', label: 'Antigravity' },
  { key: 'claude', label: 'Claude Code' },
];

const RANGES = [
  { key: 'today', label: '今天' },
  { key: '7d', label: '近7天' },
  { key: '30d', label: '近30天' },
  { key: 'all', label: '全部' },
];

const ATTR_META: Record<string, { label: string; cls: string; tip: string }> = {
  exact: { label: '单活精准', cls: 'pill-live', tip: '存在单会话活跃分钟，直接归属 Clash 分钟级流量' },
  shared: { label: '并发分摊', cls: 'badge warning', tip: '存在多会话同分钟并发，按 Token 占比分摊流量' },
  hourly: { label: '小时估算', cls: 'pill-closed', tip: '历史时段无分钟级数据，按小时桶 Token 占比估算' },
  none: { label: '无记录', cls: 'pill-closed', tip: '该时间窗内未匹配到推理域名流量记录' },
};

const PROVIDER_COLOR: Record<string, string> = {
  codex: '#10b981',
  antigravity: '#3b82f6',
  claude: '#f59e0b',
};

export function AIUsagePanel() {
  const [provider, setProvider] = useState('all');
  const [range, setRange] = useState('30d');
  const [sortBy, setSortBy] = useState('cost');
  const [search, setSearch] = useState('');
  const [overview, setOverview] = useState<AIOverview | null>(null);
  const [sessions, setSessions] = useState<{ total: number; items: AISessionUsage[] }>({ total: 0, items: [] });
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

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
      setError(`加载 AI 会话消耗失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setLoading(false);
    }
  }, [range, provider, sortBy, search]);

  useEffect(() => {
    const t = setTimeout(() => {
      refresh();
    }, search ? 220 : 0);
    return () => clearTimeout(t);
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
          return `<strong>${d.date}</strong><br/>折算费用: ${formatUSD(d.cost_usd)}<br/>总 Token: ${formatTokens(d.total_tokens)}<br/>关联流量: ${formatBytes(d.net_bytes)}`;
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
          name: '折算费用',
          type: 'bar',
          barMaxWidth: 22,
          itemStyle: { color: '#3b82f6', borderRadius: [3, 3, 0, 0] },
          data: days.map((d) => d.cost_usd),
        },
        {
          name: 'Token',
          type: 'bar',
          yAxisIndex: 1,
          barMaxWidth: 10,
          itemStyle: { color: 'rgba(16, 185, 129, 0.55)', borderRadius: [2, 2, 0, 0] },
          data: days.map((d) => d.total_tokens),
        },
      ],
    };
  }, [overview]);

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
          return `<strong>${m.model}</strong> (${m.provider})<br/>折算费用: ${formatUSD(m.estimated_cost_usd)}<br/>总 Token: ${formatTokens(m.total_tokens)}`;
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
  }, [overview]);

  const provLine = (overview?.by_provider || [])
    .map((p) => `${p.provider_name} ${p.session_count}`)
    .join(' · ');

  return (
    <>
      <section className="card" style={{ padding: '12px 16px' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            <div className="segmented" role="group" aria-label="AI 工具筛选">
              {PROVIDERS.map((p) => (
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
            <div className="segmented" role="group" aria-label="时间范围">
              {RANGES.map((r) => (
                <button
                  key={r.key}
                  type="button"
                  className={`seg-btn${range === r.key ? ' active' : ''}`}
                  onClick={() => setRange(r.key)}
                >
                  {r.label}
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <button type="button" className="icon-btn" title="刷新" onClick={refresh} disabled={loading}>
              <RefreshCw size={15} />
            </button>
            <a className="btn-secondary btn-sm" href={api.buildAIExportUrl(range, provider)} download>
              <Download size={14} />
              导出 CSV
            </a>
          </div>
        </div>
      </section>

      {error && <div className="error-banner" role="alert">{error}</div>}

      <section className="kpi-grid" aria-label="AI 消耗概览">
        <article className="card kpi-card">
          <div className="eyebrow">折算 API 费用（参考）</div>
          <div className="metric-lg">{formatUSD(overview?.estimated_cost_usd)}</div>
          <div className="muted small">按公开 API 单价估算 · 订阅制无额外扣费</div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">总 Token 消耗</div>
          <div className="metric-lg">{formatTokens(overview?.total_tokens)}</div>
          <div className="kv-list">
            <div className="kv-row"><span>输入 / 缓存命中</span><strong>{formatTokens(overview?.input_tokens)} / {formatTokens(overview?.cached_tokens)}</strong></div>
            <div className="kv-row"><span>输出 / 缓存率</span><strong>{formatTokens(overview?.output_tokens)} / {formatPct(overview?.cache_hit_pct)}</strong></div>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">关联推理网络流量</div>
          <div className="metric-lg">{formatBytes(overview?.net_total_bytes)}</div>
          <div className="updown-row">
            <span className="chip-up">↑ {formatBytes(overview?.net_upload_bytes)}</span>
            <span className="chip-down">↓ {formatBytes(overview?.net_download_bytes)}</span>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">活跃会话数</div>
          <div className="metric-lg">{overview?.session_count ?? 0}</div>
          <div className="muted small">{provLine || '暂无会话记录'}</div>
        </article>
      </section>

      <section className="charts-grid" aria-label="AI 消耗趋势">
        <article className="card chart-card">
          <div className="card-head">
            <div>
              <h2>每日费用与 Token 趋势</h2>
              <p className="muted small">蓝柱为折算 API 费用（USD），绿柱为总 Token</p>
            </div>
          </div>
          <EChart option={dailyOption} height={220} />
        </article>

        <article className="card chart-card">
          <div className="card-head">
            <div>
              <h2>模型费用排行</h2>
              <p className="muted small">按工具着色（绿 Codex / 蓝 Antigravity / 橙 Claude）</p>
            </div>
          </div>
          <EChart option={modelOption} height={220} />
        </article>
      </section>

      <section className="card" aria-label="AI 会话明细">
        <div className="card-head conn-head">
          <div>
            <h2>会话级明细（Token / 费用 / 关联流量）</h2>
            <p className="muted small">共 {sessions.total} 条活跃会话 · {overview?.pricing_note || ''}</p>
          </div>
          <div className="conn-filters">
            <input
              type="search"
              className="input"
              placeholder="搜索标题、项目路径、模型或 ID..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <CustomSelect
              size="sm"
              align="right"
              ariaLabel="会话排序"
              value={sortBy}
              onChange={setSortBy}
              options={[
                { value: 'cost', label: '按折算费用' },
                { value: 'tokens', label: '按总 Token' },
                { value: 'network', label: '按网络流量' },
                { value: 'recent', label: '按最近活跃' },
              ]}
            />
          </div>
        </div>

        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>工具</th>
                <th>会话 / 项目</th>
                <th>主模型</th>
                <th className="num">输入 / 缓存 / 输出</th>
                <th className="num">缓存率</th>
                <th className="num">折算费用</th>
                <th className="num">关联流量</th>
                <th>精度</th>
                <th>最近活跃</th>
              </tr>
            </thead>
            <tbody>
              {sessions.items.length === 0 ? (
                <tr><td colSpan={9} className="empty-state">暂无匹配的 AI 会话记录</td></tr>
              ) : (
                sessions.items.map((s) => {
                  const meta = ATTR_META[s.net_attribution] || ATTR_META.none;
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
