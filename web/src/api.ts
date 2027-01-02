/* Typed API client & formatting helpers for LocalMonitor */

const GIB = 1024 ** 3;
const MIB = 1024 ** 2;
const KIB = 1024;

export function formatBytes(bytes: number | undefined | null): string {
  const n = Number(bytes) || 0;
  const abs = Math.abs(n);
  if (abs >= GIB) return `${(n / GIB).toFixed(2)} GB`;
  if (abs >= MIB) return `${(n / MIB).toFixed(abs >= 100 * MIB ? 1 : 2)} MB`;
  if (abs >= KIB) return `${(n / KIB).toFixed(abs >= 100 * KIB ? 0 : 1)} KB`;
  return `${Math.round(n)} B`;
}

export function formatBytesShort(bytes: number | undefined | null): string {
  const n = Number(bytes) || 0;
  if (n >= GIB) return `${(n / GIB).toFixed(n >= 10 * GIB ? 0 : 1)}G`;
  if (n >= MIB) return `${(n / MIB).toFixed(n >= 100 * MIB ? 0 : 1)}M`;
  if (n >= KIB) return `${Math.round(n / KIB)}K`;
  return n > 0 ? `${Math.round(n)}B` : '0';
}

export function formatPct(pct: number | undefined | null): string {
  const n = Number(pct) || 0;
  if (n === 0) return '0%';
  if (n < 0.1) return '<0.1%';
  return `${n.toFixed(n >= 10 ? 1 : 2)}%`;
}

export function formatTime(iso: string | undefined | null): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  const pad = (x: number) => String(x).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function formatRelativeTime(iso: string | undefined | null, lang: 'en-US' | 'zh-CN' = 'en-US'): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  const isZh = lang === 'zh-CN';
  const diffSec = Math.floor((Date.now() - d.getTime()) / 1000);
  if (diffSec < 60 && diffSec >= -60) return isZh ? '刚刚' : 'just now';
  if (diffSec >= 60 && diffSec < 3600) {
    const m = Math.floor(diffSec / 60);
    return isZh ? `${m}分钟前` : `${m}m ago`;
  }
  if (diffSec >= 3600 && diffSec < 86400) {
    const h = Math.floor(diffSec / 3600);
    return isZh ? `${h}小时前` : `${h}h ago`;
  }
  const pad = (x: number) => String(x).padStart(2, '0');
  const now = new Date();
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (
    d.getFullYear() === yesterday.getFullYear() &&
    d.getMonth() === yesterday.getMonth() &&
    d.getDate() === yesterday.getDate()
  ) {
    return `${isZh ? '昨天' : 'Yesterday'} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

async function getJson<T>(path: string, params: Record<string, string | number | boolean | undefined> = {}): Promise<T> {
  const url = new URL(path, window.location.origin);
  Object.entries(params).forEach(([k, v]) => {
    if (v !== undefined && v !== null && v !== '') {
      url.searchParams.set(k, String(v));
    }
  });
  const resp = await fetch(url.toString(), { cache: 'no-store' });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok) {
    throw new Error(data.error || `请求失败 (${resp.status})`);
  }
  return data as T;
}

async function postJson<T>(path: string, body: Record<string, unknown>): Promise<T> {
  const resp = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok) {
    throw new Error(data.error || `提交失败 (${resp.status})`);
  }
  return data as T;
}

export interface ModuleMeta {
  id: string;
  name: string;
  description: string;
}

export interface AuditSummary {
  kernel_upload_bytes: number;
  kernel_download_bytes: number;
  kernel_total_bytes: number;
  observed_upload_bytes: number;
  observed_download_bytes: number;
  observed_total_bytes: number;
  unattributed_bytes: number;
  coverage_pct: number;
  core_resets: number;
  sampling_gaps: number;
}

export interface OverviewData {
  cycle: {
    cycle_id: string;
    start_date: string;
    end_date: string;
    total_days: number;
    elapsed_days: number;
    days_remaining: number;
    reset_day: number;
  };
  range: { key: string; label: string; start_date: string; end_date: string; total_days: number };
  quota: {
    target_chain: string;
    cap_gb: number;
    target_gb: number;
    cap_bytes: number;
    target_bytes: number;
    tracked_bytes: number;
    offset_bytes: number;
    total_used_bytes: number;
    remaining_target_bytes: number;
    remaining_cap_bytes: number;
    pct_of_target: number;
    pct_of_cap: number;
    daily_avg_bytes: number;
    safe_daily_budget_bytes: number;
    remaining_daily_budget_bytes: number;
    projected_cycle_bytes: number;
    pace_status: string;
  };
  range_summary: {
    upload_bytes: number;
    download_bytes: number;
    total_bytes: number;
    conn_count: number;
    unique_apps: number;
    unique_domains: number;
  };
  today: {
    date: string;
    upload_bytes: number;
    download_bytes: number;
    total_bytes: number;
    conn_count: number;
    top_app: { app_name: string; total_bytes: number } | null;
    top_domain: { host: string; total_bytes: number } | null;
  };
  live: {
    connected: boolean;
    mihomo_version: string;
    active_conns: number;
    active_target_conns: number;
    last_poll_at: string;
    error_msg: string;
  };
  audit: AuditSummary;
  groups: string[];
}

export interface DailySeriesData {
  safe_daily_budget_bytes: number;
  days: Array<{
    date: string;
    upload_bytes: number;
    download_bytes: number;
    total_bytes: number;
    conn_count: number;
    is_future: boolean;
    is_today: boolean;
  }>;
}

export interface HourlySeriesData {
  date: string;
  hours: Array<{
    hour: string;
    hour_num: number;
    upload_bytes: number;
    download_bytes: number;
    total_bytes: number;
    conn_count: number;
  }>;
}

export interface AppRankItem {
  app_name: string;
  upload_bytes: number;
  download_bytes: number;
  total_bytes: number;
  conn_count: number;
  share_pct: number;
  top_domain: string;
}

export interface DomainRankItem {
  host: string;
  upload_bytes: number;
  download_bytes: number;
  total_bytes: number;
  conn_count: number;
  share_pct: number;
  top_app: string;
  top_rule: string;
  subdomain_count: number;
  grouped_root: boolean;
}

export interface RuleRankItem {
  rule: string;
  raw_rule: string;
  rule_payload: string;
  upload_bytes: number;
  download_bytes: number;
  total_bytes: number;
  conn_count: number;
  share_pct: number;
  top_app: string;
  top_domain: string;
}

export interface ConnectionRow {
  id: string;
  last_seen: string;
  closed_at: string | null;
  app_name: string;
  process: string;
  process_path: string;
  effective_host: string;
  destination_ip: string;
  destination_port: string;
  network: string;
  proxy_group: string;
  proxy_node: string;
  rule: string;
  rule_payload: string;
  upload_bytes: number;
  download_bytes: number;
  total_bytes: number;
}

export interface DrilldownData {
  kind: string;
  value: string;
  payload: string;
  range: string;
  upload_bytes: number;
  download_bytes: number;
  total_bytes: number;
  conn_count: number;
  by_app: Array<{ label: string; total_bytes: number; share_pct: number }>;
  by_domain: Array<{ label: string; total_bytes: number; share_pct: number }>;
  by_rule: Array<{ rule: string; rule_payload: string; total_bytes: number; share_pct: number }>;
  processes: Array<{ process: string; process_path: string; total_bytes: number }>;
}

export interface StorageStats {
  db_size_bytes: number;
  freelist_bytes: number;
  active_connections: number;
  closed_connections: number;
  traffic_bucket_rows: number;
}

export interface StorageCompactResult {
  pruned_connections: number;
  pruned_minute_buckets: number;
  rolled_up_bucket_rows: number;
  rolled_up_days: number;
  compacted: boolean;
  before_bytes: number;
  after_bytes: number;
}

export interface UpdateStatus {
  enabled: boolean;
  disabled_by_flag: boolean;
  is_git_repo: boolean;
  branch: string;
  upstream: string;
  current_commit: string;
  remote_commit: string;
  behind_count: number;
  ahead_count: number;
  dirty: boolean;
  state: 'idle' | 'checking' | 'updating' | 'up_to_date' | 'available' | 'restarting' | 'skipped' | 'error';
  reason_code: string;
  message: string;
  last_checked_at: string;
  last_updated_at: string;
  last_error: string;
}

export interface SettingsData {
  config: {
    target_chain: string;
    billing_reset_day: number;
    monthly_cap_gb: number;
    monthly_target_gb: number;
    connection_retention_days: number;
    auto_update: boolean;
  };
  cycle: { start_date: string; end_date: string };
  cycle_offset: { offset_gb: number; note: string };
  storage?: StorageStats;
}

export interface CodexRateLimitWindow {
  used_percent: number;
  window_minutes: number;
  resets_at: number;
  resets_at_iso?: string;
}

export interface CodexRateLimits {
  limit_id: string;
  captured_at: string;
  primary?: CodexRateLimitWindow;
  secondary?: CodexRateLimitWindow;
}

export interface CodexRecentMessage {
  role: 'user' | 'assistant';
  text: string;
  timestamp: string;
}

export interface CodexSession {
  id: string;
  title: string;
  cwd: string;
  updated_at: number;
  updated_at_iso: string;
  hit_usage_limit: boolean;
  last_event_at?: string;
  last_error?: string;
  rate_limits?: CodexRateLimits;
  recent_messages?: CodexRecentMessage[];
}

export interface CodexTask {
  id: string;
  mode: 'smart' | 'manual';
  thread_id: string;
  thread_title: string;
  thread_cwd: string;
  message: string;
  scheduled_at: string;
  buffer_sec: number;
  auto_rewatch: boolean;
  status: string;
  last_status_note: string;
  created_at: string;
  executed_at: string;
}

export interface CodexHistory {
  id: number;
  task_id: string;
  thread_id: string;
  thread_title: string;
  mode: string;
  message: string;
  status: string;
  output: string;
  executed_at: string;
}

export interface CodexOverview {
  codex_binary: string;
  codex_ready: boolean;
  codex_home: string;
  rate_limits: CodexRateLimits | null;
  active_tasks: number;
  total_tasks: number;
  recent_history: CodexHistory[];
}

export interface AIProviderSummary {
  provider: string;
  provider_name: string;
  session_count: number;
  total_tokens: number;
  input_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
  output_tokens: number;
  estimated_cost_usd: number;
  net_upload_bytes: number;
  net_download_bytes: number;
  net_total_bytes: number;
}

export interface AIModelSummary {
  model: string;
  provider: string;
  total_tokens: number;
  estimated_cost_usd: number;
}

export interface AIDailyUsage {
  date: string;
  turns: number;
  total_tokens: number;
  cost_usd: number;
  net_bytes: number;
}

export interface AIHeatmapDay {
  date: string;
  total_tokens: number;
  turns: number;
  cost_usd: number;
}

export interface AIPricingMeta {
  source_url: string;
  model_count: number;
  last_synced_at: string;
  last_error: string;
}

export interface AISyncResult {
  scanned_files: number;
  updated_files: number;
  skipped_files: number;
  error_files: number;
  synced_at: string;
}

export interface AIOverview {
  range: string;
  start_date: string;
  end_date: string;
  session_count: number;
  turns: number;
  input_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
  output_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
  cache_hit_pct: number;
  estimated_cost_usd: number;
  cache_saved_usd: number;
  net_upload_bytes: number;
  net_download_bytes: number;
  net_total_bytes: number;
  by_provider: AIProviderSummary[];
  by_model: AIModelSummary[];
  daily: AIDailyUsage[];
  heatmap: AIHeatmapDay[];
  pricing_meta: AIPricingMeta;
  pricing_note: string;
}

export interface AISessionUsage {
  provider: string;
  provider_name: string;
  session_id: string;
  title: string;
  cwd: string;
  primary_model: string;
  models: string[];
  started_at: string;
  updated_at: string;
  turns: number;
  input_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
  output_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
  cache_hit_pct: number;
  estimated_cost_usd: number;
  cache_saved_usd: number;
  net_upload_bytes: number;
  net_download_bytes: number;
  net_total_bytes: number;
  net_attribution: 'exact' | 'shared' | 'hourly' | 'none';
  active_minutes: number;
}

export interface AISessionModelBreakdown {
  model: string;
  turns: number;
  input_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
  output_tokens: number;
  total_tokens: number;
  cost_usd: number;
  cache_saved_usd: number;
  share_pct: number;
}

export interface AISessionTimelineBucket {
  label: string;
  turns: number;
  total_tokens: number;
  cost_usd: number;
}

export interface AISessionDetail {
  session: AISessionUsage;
  by_model: AISessionModelBreakdown[];
  timeline: AISessionTimelineBucket[];
}

export function formatTokens(n: number | undefined | null): string {
  const v = Number(n) || 0;
  if (v >= 1_000_000_000) return `${(v / 1_000_000_000).toFixed(2)}B`;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1)}K`;
  return String(Math.round(v));
}

export function formatUSD(v: number | undefined | null): string {
  const n = Number(v) || 0;
  if (n === 0) return '$0.00';
  if (n < 0.01) return `$${n.toFixed(4)}`;
  return `$${n.toFixed(2)}`;
}

async function deleteJson<T>(path: string): Promise<T> {
  const resp = await fetch(path, { method: 'DELETE' });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok) throw new Error(data.error || `Delete failed (${resp.status})`);
  return data as T;
}

export const api = {
  fetchModules: () => getJson<{ modules: ModuleMeta[] }>('/api/modules'),
  fetchOverview: (range: string, scope: string) => getJson<OverviewData>('/api/overview', { range, scope }),
  fetchDaily: (range: string, scope: string) => getJson<DailySeriesData>('/api/daily', { range, scope }),
  fetchHourly: (date: string, scope: string) => getJson<HourlySeriesData>('/api/hourly', { date, scope }),
  fetchApps: (range: string, scope: string, limit = 20) =>
    getJson<{ items: AppRankItem[] }>('/api/apps', { range, scope, limit }),
  fetchDomains: (range: string, scope: string, limit = 30, groupRoot = false) =>
    getJson<{ group_root: boolean; items: DomainRankItem[] }>('/api/domains', {
      range,
      scope,
      limit,
      group_root: groupRoot ? 1 : 0,
    }),
  fetchRules: (range: string, scope: string, limit = 20) =>
    getJson<{ items: RuleRankItem[] }>('/api/rules', { range, scope, limit }),
  fetchDrilldown: (params: Record<string, string>) => getJson<DrilldownData>('/api/drilldown', params),
  fetchConnections: (params: Record<string, string | number>) =>
    getJson<{ total: number; limit: number; offset: number; items: ConnectionRow[] }>('/api/connections', params),
  fetchSettings: () => getJson<SettingsData>('/api/settings'),
  saveSettings: (payload: Record<string, unknown>) => postJson<SettingsData>('/api/settings', payload),
  compactStorage: () =>
    postJson<{ ok: boolean; result: StorageCompactResult; storage: StorageStats }>('/api/storage/compact', {}),
  fetchUpdateStatus: () => getJson<UpdateStatus>('/api/system/update'),
  triggerUpdateCheck: (apply = true) =>
    postJson<{ ok: boolean; status: UpdateStatus }>('/api/system/update/check', { apply }),
  buildExportUrl: (kind: string, range: string, scope: string, groupRoot: boolean) => {
    const url = new URL('/api/export.csv', window.location.origin);
    url.searchParams.set('kind', kind);
    url.searchParams.set('range', range);
    url.searchParams.set('scope', scope);
    if (groupRoot) url.searchParams.set('group_root', '1');
    return url.toString();
  },
  fetchCodexOverview: () => getJson<CodexOverview>('/api/codex/overview'),
  fetchCodexSessions: () => getJson<{ items: CodexSession[] }>('/api/codex/sessions'),
  fetchCodexTasks: () => getJson<{ items: CodexTask[] }>('/api/codex/tasks'),
  createCodexTask: (payload: Record<string, unknown>) => postJson<CodexTask>('/api/codex/tasks', payload),
  cancelCodexTask: (id: string) => postJson<CodexTask>(`/api/codex/tasks/${encodeURIComponent(id)}/cancel`, {}),
  runCodexTaskNow: (id: string) => postJson<CodexTask>(`/api/codex/tasks/${encodeURIComponent(id)}/run`, {}),
  deleteCodexTask: (id: string) => deleteJson<{ ok: boolean }>(`/api/codex/tasks/${encodeURIComponent(id)}`),
  fetchAIOverview: (range: string, provider: string) =>
    getJson<AIOverview>('/api/ai/overview', { range, provider }),
  fetchAISessions: (range: string, provider: string, sort: string, search: string, limit = 80) =>
    getJson<{ total: number; items: AISessionUsage[] }>('/api/ai/sessions', {
      range,
      provider,
      sort,
      search,
      limit,
    }),
  fetchAISessionDetail: (provider: string, sessionId: string, range: string) =>
    getJson<AISessionDetail>(
      `/api/ai/sessions/${encodeURIComponent(provider)}/${encodeURIComponent(sessionId)}`,
      { range },
    ),
  syncAILogs: () => postJson<AISyncResult>('/api/ai/sync', {}),
  syncAIPricing: () => postJson<AIPricingMeta>('/api/ai/pricing/sync', {}),
  buildAIExportUrl: (range: string, provider: string) => {
    const url = new URL('/api/ai/export.csv', window.location.origin);
    url.searchParams.set('range', range);
    url.searchParams.set('provider', provider);
    return url.toString();
  },
};
