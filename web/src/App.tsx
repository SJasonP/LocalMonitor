import { useCallback, useEffect, useState } from 'react';
import { Activity, RefreshCw, Settings } from 'lucide-react';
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
import { CustomSelect } from './components/CustomSelect';
import { useI18n, type Lang } from './i18n';
import type { I18nKey } from './i18n/en';

const RANGE_KEYS = ['cycle', 'today', '7d', '30d', 'prev_cycle'] as const;

export default function App() {
  const { lang, setLang, t } = useI18n();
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
    delete document.documentElement.dataset.theme;
    localStorage.removeItem('ctm_theme');
    api.fetchModules().then((res) => setModules(res.modules || [])).catch(() => {});
  }, []);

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
      setError(t('topbar.loadError', { msg: err instanceof Error ? err.message : String(err) }));
    }
  }, [range, scope, groupRoot, hourlyDate, refreshHourly, refreshConnections, t]);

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

  const targetChain = overview?.quota.target_chain || 'PROXY';
  const live = overview?.live;

  const moduleLabel = (m: ModuleMeta) => {
    const key = `mod.${m.id}` as I18nKey;
    const translated = t(key);
    return translated === key ? m.name : translated;
  };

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
                  <div className="segmented" role="tablist" aria-label={t('topbar.modulesAria')}>
                    {modules.map((m) => (
                      <button
                        key={m.id}
                        type="button"
                        role="tab"
                        aria-selected={activeModule === m.id}
                        className={`seg-btn${activeModule === m.id ? ' active' : ''}`}
                        onClick={() => setActiveModule(m.id)}
                      >
                        {moduleLabel(m)}
                      </button>
                    ))}
                  </div>
                )}
              </div>
              <div className="brand-sub">
                <span className={`status-dot ${live ? (live.connected ? 'ok' : 'err') : ''}`} />
                <span>
                  {!live
                    ? t('topbar.connecting')
                    : live.connected
                      ? t('topbar.connected', {
                          version: live.mihomo_version || '',
                          active: live.active_conns,
                          chain: targetChain,
                          target: live.active_target_conns,
                        })
                      : t('topbar.disconnected', {
                          err: live.error_msg ? ' · ' + live.error_msg.slice(0, 48) : '',
                        })}
                </span>
              </div>
            </div>
          </div>

          <div className="controls">
            <CustomSelect
              size="sm"
              align="right"
              ariaLabel={t('topbar.langAria')}
              value={lang}
              onChange={(v) => setLang(v as Lang)}
              options={[
                { value: 'en-US', label: 'English' },
                { value: 'zh-CN', label: '简体中文' },
              ]}
            />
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
            <section className="card" style={{ padding: '12px 16px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                  <CustomSelect
                    ariaLabel={t('topbar.scopeAria')}
                    value={scope}
                    onChange={(val) => {
                      setScope(val);
                      setConnOffset(0);
                    }}
                    options={[
                      { value: 'target', label: t('topbar.scopeTarget', { chain: targetChain }) },
                      { value: 'all', label: t('topbar.scopeAll') },
                      ...(overview?.groups || [])
                        .filter((g) => g !== targetChain)
                        .map((g) => ({ value: `group:${g}`, label: t('topbar.scopeGroup', { group: g }) })),
                    ]}
                  />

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
                  <button type="button" className="btn-secondary btn-sm" onClick={refreshAll}>
                    <RefreshCw size={13} />
                    {t('topbar.refresh')}
                  </button>

                  <CustomSelect
                    size="sm"
                    align="right"
                    actionMode
                    ariaLabel={t('topbar.exportAria')}
                    placeholder={t('topbar.export')}
                    value=""
                    onChange={(kind) => {
                      const a = document.createElement('a');
                      a.href = api.buildExportUrl(kind, range, scope, groupRoot);
                      a.download = '';
                      document.body.appendChild(a);
                      a.click();
                      a.remove();
                    }}
                    options={[
                      { value: 'domains', label: t('topbar.exportDomains') },
                      { value: 'apps', label: t('topbar.exportApps') },
                      { value: 'rules', label: t('topbar.exportRules') },
                      { value: 'daily', label: t('topbar.exportDaily') },
                    ]}
                  />

                  <button type="button" className="btn-secondary btn-sm" onClick={() => setSettingsOpen(true)}>
                    <Settings size={13} />
                    {t('topbar.settings')}
                  </button>
                </div>
              </div>
            </section>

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
        <span>{t('footer.text')}</span>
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
