import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { Clock, Play, Sparkles, Trash2, XCircle } from 'lucide-react';
import {
  api,
  formatTime,
  type CodexOverview,
  type CodexSession,
  type CodexTask,
} from '../api';

function toLocalInputValue(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

const STATUS_LABEL: Record<string, string> = {
  watching: '智能监听中',
  scheduled: '已排程待发',
  running: '发送中',
  sent: '已发送',
  failed: '发送失败',
  cancelled: '已取消',
};

export function CodexPanel() {
  const [overview, setOverview] = useState<CodexOverview | null>(null);
  const [sessions, setSessions] = useState<CodexSession[]>([]);
  const [tasks, setTasks] = useState<CodexTask[]>([]);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const [mode, setMode] = useState<'smart' | 'manual'>('smart');
  const [selectedThreadId, setSelectedThreadId] = useState('');
  const [manualThreadId, setManualThreadId] = useState('');
  const [message, setMessage] = useState('继续');
  const [bufferSec, setBufferSec] = useState(60);
  const [autoRewatch, setAutoRewatch] = useState(true);
  const [scheduledLocal, setScheduledLocal] = useState(() => toLocalInputValue(new Date(Date.now() + 3600_000)));
  const [submitting, setSubmitting] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const [ov, ss, ts] = await Promise.all([
        api.fetchCodexOverview(),
        api.fetchCodexSessions(),
        api.fetchCodexTasks(),
      ]);
      setError('');
      setOverview(ov);
      setSessions(ss.items || []);
      setTasks(ts.items || []);
      if (!selectedThreadId && ss.items?.length) {
        setSelectedThreadId(ss.items[0].id);
      }
    } catch (err) {
      setError(`加载 Codex 模块失败：${err instanceof Error ? err.message : String(err)}`);
    }
  }, [selectedThreadId]);

  useEffect(() => {
    refresh();
    const id = setInterval(refresh, 10000);
    return () => clearInterval(id);
  }, [refresh]);

  const primary = overview?.rate_limits?.primary;
  const secondary = overview?.rate_limits?.secondary;

  const fillFromReset = () => {
    const resetUnix = primary?.resets_at;
    if (!resetUnix) return;
    const d = new Date((resetUnix + 60) * 1000);
    setScheduledLocal(toLocalInputValue(d));
  };

  async function handleCreate(e: FormEvent) {
    e.preventDefault();
    const threadId = (manualThreadId.trim() || selectedThreadId.trim());
    if (!threadId) {
      setError('请选择一个会话或填写 Thread UUID');
      return;
    }
    setSubmitting(true);
    setError('');
    setNotice('');
    try {
      const sess = sessions.find((s) => s.id === threadId);
      const payload: Record<string, unknown> = {
        mode,
        thread_id: threadId,
        thread_title: sess?.title || '',
        thread_cwd: sess?.cwd || '',
        message: message.trim() || '继续',
        buffer_sec: Number(bufferSec) || 60,
        auto_rewatch: autoRewatch,
      };
      if (mode === 'manual') {
        const dt = new Date(scheduledLocal);
        if (Number.isNaN(dt.getTime())) {
          throw new Error('请选择有效的触发时间');
        }
        payload.scheduled_at = dt.toISOString();
      }
      await api.createCodexTask(payload);
      setNotice(mode === 'smart' ? '已创建智能监听任务，触发限额后将按官方重置时间自动续跑' : '已创建手动定时任务');
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : '创建任务失败');
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <>
      {error && <div className="error-banner" role="alert">{error}</div>}
      {notice && <div className="modal-msg ok" style={{ marginBottom: 0 }}>{notice}</div>}

      {/* Quota & Status KPI Row */}
      <section className="kpi-grid" aria-label="Codex 限额概览">
        <article className="card kpi-card">
          <div className="eyebrow">5 小时滚动限额（Primary）</div>
          <div className="metric-lg">{primary ? `${primary.used_percent.toFixed(0)}%` : '—'}</div>
          <div className="dual-progress" style={{ margin: '6px 0' }}>
            <div className="dual-progress-track">
              <div
                className={`dual-progress-fill${(primary?.used_percent || 0) >= 95 ? ' danger' : (primary?.used_percent || 0) >= 75 ? ' warning' : ''}`}
                style={{ width: `${Math.min(100, primary?.used_percent || 0)}%` }}
              />
            </div>
          </div>
          <div className="muted small">
            重置时间：<strong>{primary?.resets_at_iso ? formatTime(primary.resets_at_iso) : '暂无快照'}</strong>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">周限额（Secondary）</div>
          <div className="metric-lg">{secondary ? `${secondary.used_percent.toFixed(0)}%` : '—'}</div>
          <div className="dual-progress" style={{ margin: '6px 0' }}>
            <div className="dual-progress-track">
              <div
                className={`dual-progress-fill${(secondary?.used_percent || 0) >= 95 ? ' danger' : (secondary?.used_percent || 0) >= 75 ? ' warning' : ''}`}
                style={{ width: `${Math.min(100, secondary?.used_percent || 0)}%` }}
              />
            </div>
          </div>
          <div className="muted small">
            重置时间：<strong>{secondary?.resets_at_iso ? formatTime(secondary.resets_at_iso) : '暂无快照'}</strong>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">Codex CLI 执行通道</div>
          <div className="metric-lg">{overview?.codex_ready ? '就绪' : '未检测到'}</div>
          <div className="muted small mono" style={{ wordBreak: 'break-all' }}>
            {overview?.codex_binary || '未在 PATH 中找到 codex'}
          </div>
          <div className="small muted" style={{ marginTop: 6 }}>使用官方 <code>codex queue --resume</code> 精准投递</div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">活跃续跑任务</div>
          <div className="metric-lg">{overview?.active_tasks ?? 0}</div>
          <div className="kv-list">
            <div className="kv-row"><span>总任务数</span><strong>{overview?.total_tasks ?? 0}</strong></div>
            <div className="kv-row"><span>近期已发现会话</span><strong>{sessions.length}</strong></div>
          </div>
        </article>
      </section>

      {/* Create Task Card */}
      <section className="card" aria-label="创建续跑任务">
        <div className="card-head">
          <div>
            <h2>新建 Codex 续跑任务</h2>
            <p className="muted small">
              支持两种模式：<strong>智能模式</strong>自动读取官方 <code>resets_at</code> 并在重置后防重续跑；<strong>手动定时模式</strong>按你指定的确切时间发送。
            </p>
          </div>
          <div className="segmented" role="group" aria-label="续跑模式">
            <button
              type="button"
              className={`seg-btn${mode === 'smart' ? ' active' : ''}`}
              onClick={() => setMode('smart')}
            >
              <Sparkles size={13} style={{ verticalAlign: '-2px', marginRight: 4 }} />
              智能模式
            </button>
            <button
              type="button"
              className={`seg-btn${mode === 'manual' ? ' active' : ''}`}
              onClick={() => setMode('manual')}
            >
              <Clock size={13} style={{ verticalAlign: '-2px', marginRight: 4 }} />
              手动定时
            </button>
          </div>
        </div>

        <form onSubmit={handleCreate}>
          <div className="form-grid">
            <label className="field field-full">
              <span>选择本机 Codex 会话（自动读取 ~/.codex）</span>
              <select
                className="select"
                value={selectedThreadId}
                onChange={(e) => setSelectedThreadId(e.target.value)}
              >
                {sessions.length === 0 && <option value="">未发现本地会话，请在下方手动输入 Thread UUID</option>}
                {sessions.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.hit_usage_limit ? '[已触发限额] ' : ''}
                    {(s.title || s.id).slice(0, 60)} — {s.cwd || s.id.slice(0, 8)}
                  </option>
                ))}
              </select>
            </label>

            <label className="field">
              <span>或手动指定 Thread UUID（留空则用上方所选）</span>
              <input
                className="input mono"
                type="text"
                placeholder="例如：01a26e08-e8ef-7670-..."
                value={manualThreadId}
                onChange={(e) => setManualThreadId(e.target.value)}
              />
            </label>

            <label className="field">
              <span>发送的续跑消息内容</span>
              <input
                className="input"
                type="text"
                required
                value={message}
                onChange={(e) => setMessage(e.target.value)}
              />
            </label>

            {mode === 'smart' ? (
              <>
                <label className="field">
                  <span>重置后延迟缓冲（秒）</span>
                  <input
                    className="input"
                    type="number"
                    min={0}
                    max={3600}
                    value={bufferSec}
                    onChange={(e) => setBufferSec(Number(e.target.value))}
                  />
                  <small className="muted">建议 60 秒，避免刚到整点时服务端窗口尚未完全刷新</small>
                </label>
                <div className="field" style={{ justifyContent: 'center' }}>
                  <label className="checkbox-label">
                    <input
                      type="checkbox"
                      checked={autoRewatch}
                      onChange={(e) => setAutoRewatch(e.target.checked)}
                    />
                    <span>续跑后继续监听下一轮限额（适合过夜长任务）</span>
                  </label>
                </div>
              </>
            ) : (
              <label className="field field-full">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span>指定触发时间（本地时间）</span>
                  {primary?.resets_at && (
                    <button type="button" className="link-btn" onClick={fillFromReset}>
                      一键填入 5h 重置后 +1 分钟 ({formatTime(primary.resets_at_iso)})
                    </button>
                  )}
                </div>
                <input
                  className="input"
                  type="datetime-local"
                  required
                  value={scheduledLocal}
                  onChange={(e) => setScheduledLocal(e.target.value)}
                />
              </label>
            )}
          </div>

          <div style={{ marginTop: 14, display: 'flex', justifyContent: 'flex-end' }}>
            <button type="submit" className="btn-primary" disabled={submitting}>
              {submitting ? '创建中...' : mode === 'smart' ? '启动智能监听' : '创建定时续跑'}
            </button>
          </div>
        </form>
      </section>

      {/* Tasks List */}
      <section className="card" aria-label="续跑任务列表">
        <div className="card-head">
          <div>
            <h2>续跑任务列表</h2>
            <p className="muted small">后台每 5 秒检查一次；智能模式发送前会二次确认，若已人工恢复则自动跳过</p>
          </div>
          <span className="muted small">{tasks.length} 条任务</span>
        </div>

        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>状态</th>
                <th>模式</th>
                <th>目标会话</th>
                <th>消息</th>
                <th>计划触发时间</th>
                <th>说明</th>
                <th className="num">操作</th>
              </tr>
            </thead>
            <tbody>
              {tasks.length === 0 ? (
                <tr><td colSpan={7} className="empty-state">暂无续跑任务</td></tr>
              ) : (
                tasks.map((t) => (
                  <tr key={t.id}>
                    <td>
                      <span className={t.status === 'watching' || t.status === 'scheduled' || t.status === 'running' ? 'pill-live' : 'pill-closed'}>
                        {STATUS_LABEL[t.status] || t.status}
                      </span>
                    </td>
                    <td>{t.mode === 'smart' ? '智能' : '手动'}</td>
                    <td>
                      <div className="cell-main" title={t.thread_title || t.thread_id}>
                        {(t.thread_title || t.thread_id).slice(0, 42)}
                      </div>
                      <div className="cell-sub mono">{t.thread_id}</div>
                    </td>
                    <td><span className="mono">{t.message}</span></td>
                    <td className="small">{t.scheduled_at ? formatTime(t.scheduled_at) : '等待触发限额'}</td>
                    <td className="small muted" style={{ maxWidth: 260 }}>{t.last_status_note || '—'}</td>
                    <td className="num">
                      <div style={{ display: 'inline-flex', gap: 6 }}>
                        <button
                          type="button"
                          className="icon-btn"
                          title="立即发送一次"
                          onClick={async () => {
                            if (!window.confirm(`确定立即向会话 ${t.thread_id.slice(0, 8)} 发送「${t.message}」吗？`)) return;
                            await api.runCodexTaskNow(t.id);
                            refresh();
                          }}
                        >
                          <Play size={14} />
                        </button>
                        {(t.status === 'watching' || t.status === 'scheduled') && (
                          <button
                            type="button"
                            className="icon-btn"
                            title="取消任务"
                            onClick={async () => {
                              await api.cancelCodexTask(t.id);
                              refresh();
                            }}
                          >
                            <XCircle size={14} />
                          </button>
                        )}
                        <button
                          type="button"
                          className="icon-btn"
                          title="删除任务"
                          onClick={async () => {
                            await api.deleteCodexTask(t.id);
                            refresh();
                          }}
                        >
                          <Trash2 size={14} />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {/* Execution History */}
      <section className="card" aria-label="续跑执行记录">
        <div className="card-head">
          <div>
            <h2>近期执行记录</h2>
            <p className="muted small">记录每次实际触发 `codex queue --resume` 的时间与输出</p>
          </div>
        </div>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>结果</th>
                <th>模式</th>
                <th>目标会话</th>
                <th>消息</th>
                <th>CLI 输出</th>
              </tr>
            </thead>
            <tbody>
              {(overview?.recent_history || []).length === 0 ? (
                <tr><td colSpan={6} className="empty-state">暂无执行记录</td></tr>
              ) : (
                (overview?.recent_history || []).map((h) => (
                  <tr key={h.id}>
                    <td className="small muted">{formatTime(h.executed_at)}</td>
                    <td>
                      <span className={h.status === 'sent' ? 'pill-live' : 'pill-closed'}>
                        {h.status === 'sent' ? '成功' : '失败'}
                      </span>
                    </td>
                    <td>{h.mode === 'smart' ? '智能' : '手动'}</td>
                    <td className="mono small">{h.thread_title || h.thread_id}</td>
                    <td className="mono">{h.message}</td>
                    <td className="small muted mono">{h.output || '—'}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>
    </>
  );
}
