import { useCallback, useEffect, useState } from 'react';
import { Activity, RefreshCw, Settings, SunMoon } from 'lucide-react';
import {
  api,
  type AppRankItem,
  type ConnectionRow,
  type DailySeriesData,
  type DomainRankItem,
  type DrilldownData,
  type HourlySeriesData,
  type ModuleMeta,
  type OverviewData,
  type RuleRankItem,
} from './api';
import { QuotaSection } from './components/QuotaSection';
import { TrendCharts } from './components/TrendCharts';
import { RankingsSection } from './components/RankingsSection';
import { ConnectionsTable } from './components/ConnectionsTable';
import { DrilldownDrawer } from './components/DrilldownDrawer';
import { SettingsModal } from './components/SettingsModal';
import { CodexPanel } from './components/CodexPanel';
import { AIUsagePanel } from './components/AIUsagePanel';

const RANGES = [
  { key: 'cycle', label: '本周期' },
  { key: 'today', label: '今天' },
  { key: '7d', label: '近7天' },
  { key: '30d', label: '近30天' },
  { key: 'prev_cycle', label: '上周期' },
];

export default function App() {
  const [modules, setModules] = useState<ModuleMeta[]>([]);
  const [activeModule, setActiveModule] = useState('clash');

  const [range, setRange] = useState('cycle');
  const [scope, setScope] = useState('target');
  const [groupRoot, setGroupRoot] = useState(() => localStorage.getItem('ctm_group_root') === '1');
  const [autoRefresh, setAutoRefresh] = useState(() => localStorage.getItem('ctm_auto_refresh') !== '0');
  const [hourlyDate, setHourlyDate] = useState('');

  const [overview, setOverview] = useState<OverviewData | null>(null);
  const [daily, setDaily] = useState<DailySeriesData | null>(null);
  const [hourly, setHourly] = useState<HourlySeriesData | null>(null);
  const [apps, setApps] = useState<AppRankItem[]>([]);
  const [domains, setDomains] = useState<DomainRankItem[]>([]);
  const [rules, setRules] = useState<RuleRankItem[]>([]);
  const [error, setError] = useState('');

  const [connSearch, setConnSearch] = useState('');
  const [connActiveOnly, setConnActiveOnly] = useState(false);
  const [connSort, setConnSort] = useState('total');
  const [connOffset, setConnOffset] = useState(0);
  const connLimit = 40;
  const [connData, setConnData] = useState<{ total: number; items: ConnectionRow[] }>({ total: 0, items: [] });

  const [drawer, setDrawer] = useState<{
    open: boolean;
    loading: boolean;
    error: string;
    kind: string;
    title: string;
    data: DrilldownData | null;
  }>({ open: false, loading: false, error: '', kind: '', title: '', data: null });

  const [settingsOpen, setSettingsOpen] = useState(false);

  useEffect(() => {
    const saved = localStorage.getItem('ctm_theme');
    if (saved === 'light' || saved === 'dark') {
      document.documentElement.dataset.theme = saved;
    }
    api.fetchModules().then((res) => setModules(res.modules || [])).catch(() => {});
  }, []);

  const toggleTheme = () => {
    const cur = document.documentElement.dataset.theme;
    const isDark = cur
      ? cur === 'dark'
      : window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
    const next = isDark ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    localStorage.setItem('ctm_theme', next);
  };

  const refreshHourly = useCallback(
    async (dateStr?: string) => {
      const target = dateStr || hourlyDate || new Date().toISOString().slice(0, 10);
      try {
        const res = await api.fetchHourly(target, scope);
        setHourly(res);
      } catch {
        // surfaced by refreshAll
      }
    },
    [hourlyDate, scope],
  );

  const refreshConnections = useCallback(async () => {
    try {
      const res = await api.fetchConnections({
        scope,
        search: connSearch.trim(),
        active_only: connActiveOnly ? 1 : 0,
        sort: connSort,
        limit: connLimit,
        offset: connOffset,
      });
      setConnData({ total: res.total, items: res.items });
    } catch {
      // ignore transient error
    }
  }, [scope, connSearch, connActiveOnly, connSort, connOffset]);

  const refreshAll = useCallback(async () => {
    try {
      const [ov, dy, ap, dm, rl] = await Promise.all([
        api.fetchOverview(range, scope),
        api.fetchDaily(range, scope),
        api.fetchApps(range, scope, 20),
        api.fetchDomains(range, scope, 30, groupRoot),
        api.fetchRules(range, scope, 20),
      ]);
      setError('');
      setOverview(ov);
      setDaily(dy);
      setApps(ap.items);
      setDomains(dm.items);
      setRules(rl.items);
      const targetDate = hourlyDate || ov.today.date;
      if (!hourlyDate) setHourlyDate(ov.today.date);
      await Promise.all([refreshHourly(targetDate), refreshConnections()]);
    } catch (err) {
      setError(`加载监控数据失败：${err instanceof Error ? err.message : String(err)}`);
    }
  }, [range, scope, groupRoot, hourlyDate, refreshHourly, refreshConnections]);

  useEffect(() => {
    refreshAll();
  }, [refreshAll]);

  useEffect(() => {
    const t = setTimeout(() => {
      refreshConnections();
    }, 200);
    return () => clearTimeout(t);
  }, [refreshConnections]);

  useEffect(() => {
    if (!autoRefresh) return;
    const id = setInterval(() => {
      if (document.visibilityState === 'visible') {
        refreshAll();
      }
    }, 10000);
    return () => clearInterval(id);
  }, [autoRefresh, refreshAll]);

  const openDrilldown = async (kind: string, value: string, payload = '') => {
    const title = payload ? `${value}: ${payload}` : value;
    setDrawer({ open: true, loading: true, error: '', kind, title, data: null });
    try {
      const data = await api.fetchDrilldown({ kind, value, payload, range, scope });
      setDrawer({ open: true, loading: false, error: '', kind, title, data });
    } catch (err) {
      setDrawer({
        open: true,
        loading: false,
        error: err instanceof Error ? err.message : '加载失败',
        kind,
        title,
        data: null,
      });
    }
  };

  const targetChain = overview?.quota.target_chain || 'ISP';
  const live = overview?.live;

  return (
    <>
      <header className="topbar">
        <div className="topbar-inner">
          <div className="brand">
            <div className="brand-mark" aria-hidden="true">
              <Activity size={20} />
            </div>
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                <h1 className="brand-title">LocalMonitor</h1>
                {modules.length > 0 && (
                  <div className="segmented" role="tablist" aria-label="监控模块">
                    {modules.map((m) => (
                      <button
                        key={m.id}
                        type="button"
                        role="tab"
                        aria-selected={activeModule === m.id}
                        className={`seg-btn${activeModule === m.id ? ' active' : ''}`}
                        onClick={() => setActiveModule(m.id)}
                      >
                        {m.name}
                      </button>
                    ))}
                  </div>
                )}
              </div>
              <div className="brand-sub">
                <span className={`status-dot ${live ? (live.connected ? 'ok' : 'err') : ''}`} />
                <span>
                  {!live
                    ? '正在连接 mihomo...'
                    : live.connected
                      ? `已连接 mihomo ${live.mihomo_version || ''} · 活跃 ${live.active_conns} 连接（${targetChain}: ${live.active_target_conns}）`
                      : `未连接 mihomo${live.error_msg ? ' · ' + live.error_msg.slice(0, 48) : ''}`}
                </span>
              </div>
            </div>
          </div>

          <div className="controls">
            {activeModule === 'clash' && (
              <>
                <select
                  className="select"
                  aria-label="流量范围"
                  value={scope}
                  onChange={(e) => {
                    setScope(e.target.value);
                    setConnOffset(0);
                  }}
                >
                  <option value="target">指定链路 ({targetChain})</option>
                  <option value="all">全部流量 (排除底层中转)</option>
                  {(overview?.groups || [])
                    .filter((g) => g !== targetChain)
                    .map((g) => (
                      <option key={g} value={`group:${g}`}>策略组: {g}</option>
                    ))}
                </select>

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

                <button type="button" className="icon-btn" title="立即刷新" aria-label="立即刷新" onClick={refreshAll}>
                  <RefreshCw size={15} />
                </button>
              </>
            )}

            <button type="button" className="icon-btn" title="切换深浅色主题" aria-label="切换深浅色主题" onClick={toggleTheme}>
              <SunMoon size={16} />
            </button>

            {activeModule === 'clash' && (
              <>
                <select
                  className="select select-sm"
                  aria-label="导出 CSV"
                  defaultValue=""
                  onChange={(e) => {
                    const kind = e.target.value;
                    if (!kind) return;
                    const a = document.createElement('a');
                    a.href = api.buildExportUrl(kind, range, scope, groupRoot);
                    a.download = '';
                    document.body.appendChild(a);
                    a.click();
                    a.remove();
                    e.target.value = '';
                  }}
                >
                  <option value="">导出 CSV…</option>
                  <option value="domains">导出域名排行</option>
                  <option value="apps">导出应用排行</option>
                  <option value="rules">导出规则排行</option>
                  <option value="daily">导出每日趋势</option>
                </select>

                <button type="button" className="btn-secondary" onClick={() => setSettingsOpen(true)}>
                  <Settings size={15} />
                  设置
                </button>
              </>
            )}
          </div>
        </div>
      </header>

      <main className="container">
        {activeModule === 'codex' ? (
          <CodexPanel />
        ) : activeModule === 'aiusage' ? (
          <AIUsagePanel />
        ) : (
          <>
            {error && <div className="error-banner" role="alert">{error}</div>}

            {overview && <QuotaSection data={overview} />}

            <TrendCharts
              daily={daily}
              hourly={hourly}
              selectedDate={hourlyDate}
              onSelectDate={(d) => {
                setHourlyDate(d);
                refreshHourly(d);
              }}
              onResetToday={() => {
                const todayStr = overview?.today.date || new Date().toISOString().slice(0, 10);
                setHourlyDate(todayStr);
                refreshHourly(todayStr);
              }}
            />

            <RankingsSection
              apps={apps}
              domains={domains}
              rules={rules}
              groupRoot={groupRoot}
              onToggleGroupRoot={(checked) => {
                setGroupRoot(checked);
                localStorage.setItem('ctm_group_root', checked ? '1' : '0');
              }}
              onDrilldown={openDrilldown}
            />

            <ConnectionsTable
              total={connData.total}
              limit={connLimit}
              offset={connOffset}
              items={connData.items}
              search={connSearch}
              activeOnly={connActiveOnly}
              sortBy={connSort}
              onSearchChange={(v) => {
                setConnSearch(v);
                setConnOffset(0);
              }}
              onActiveOnlyChange={(v) => {
                setConnActiveOnly(v);
                setConnOffset(0);
              }}
              onSortChange={(v) => {
                setConnSort(v);
                setConnOffset(0);
              }}
              onPageChange={setConnOffset}
            />
          </>
        )}
      </main>

      <footer className="footer">
        <span>LocalMonitor · 纯本地离线监控平台 · 数据单位按 1 GB = 1024 MB (GiB) 计算 · 不向外部服务器通信</span>
      </footer>

      <DrilldownDrawer
        open={drawer.open}
        loading={drawer.loading}
        error={drawer.error}
        kind={drawer.kind}
        title={drawer.title}
        data={drawer.data}
        onClose={() => setDrawer((d) => ({ ...d, open: false }))}
      />

      <SettingsModal
        open={settingsOpen}
        autoRefresh={autoRefresh}
        onAutoRefreshChange={(v) => {
          setAutoRefresh(v);
          localStorage.setItem('ctm_auto_refresh', v ? '1' : '0');
        }}
        onSaved={refreshAll}
        onClose={() => setSettingsOpen(false)}
      />
    </>
  );
}
