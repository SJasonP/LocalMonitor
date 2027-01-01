import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { Clock, Play, Sparkles, Trash2, XCircle } from 'lucide-react';
import {
  api,
  formatTime,
  type CodexOverview,
  type CodexSession,
  type CodexTask,
} from '../api';
import { useI18n } from '../i18n';
import type { I18nKey } from '../i18n/en';
import { CodexSessionPicker } from './CodexSessionPicker';
import { DateTimePicker } from './DateTimePicker';

export function CodexPanel() {
  const { t } = useI18n();
  const [overview, setOverview] = useState<CodexOverview | null>(null);
  const [sessions, setSessions] = useState<CodexSession[]>([]);
  const [tasks, setTasks] = useState<CodexTask[]>([]);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const [mode, setMode] = useState<'smart' | 'manual'>('smart');
  const [selectedThreadId, setSelectedThreadId] = useState('');
  const [manualThreadId, setManualThreadId] = useState('');
  const [message, setMessage] = useState(() => t('codex.defaultMsg'));
  const [bufferSec, setBufferSec] = useState(60);
  const [autoRewatch, setAutoRewatch] = useState(true);
  const [scheduledDate, setScheduledDate] = useState<Date>(() => new Date(Date.now() + 3600_000));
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
      setError(t('codex.loadErr', { msg: err instanceof Error ? err.message : String(err) }));
    }
  }, [selectedThreadId, t]);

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
    setScheduledDate(new Date((resetUnix + 60) * 1000));
  };

  const statusLabel = (st: string) => {
    const key = `codex.st.${st}` as I18nKey;
    return t(key) === key ? st : t(key);
  };

  async function handleCreate(e: FormEvent) {
    e.preventDefault();
    const threadId = manualThreadId.trim() || selectedThreadId.trim();
    if (!threadId) {
      setError(t('codex.needThread'));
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
        message: message.trim() || t('codex.defaultMsg'),
        buffer_sec: Number(bufferSec) || 60,
        auto_rewatch: autoRewatch,
      };
      if (mode === 'manual') {
        if (Number.isNaN(scheduledDate.getTime())) {
          throw new Error(t('codex.badTime'));
        }
        payload.scheduled_at = scheduledDate.toISOString();
      }
      await api.createCodexTask(payload);
      setNotice(mode === 'smart' ? t('codex.createdSmart') : t('codex.createdManual'));
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : t('codex.createErr'));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <>
      {error && <div className="error-banner" role="alert">{error}</div>}
      {notice && <div className="modal-msg ok" style={{ marginBottom: 0 }}>{notice}</div>}

      <section className="kpi-grid" aria-label={t('mod.codex')}>
        <article className="card kpi-card">
          <div className="eyebrow">{t('codex.primaryTitle')}</div>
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
            {t('codex.resetsAt')} <strong>{primary?.resets_at_iso ? formatTime(primary.resets_at_iso) : t('codex.noSnapshot')}</strong>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">{t('codex.secondaryTitle')}</div>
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
            {t('codex.resetsAt')} <strong>{secondary?.resets_at_iso ? formatTime(secondary.resets_at_iso) : t('codex.noSnapshot')}</strong>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">{t('codex.cliTitle')}</div>
          <div className="metric-lg">{overview?.codex_ready ? t('codex.cliReady') : t('codex.cliMissing')}</div>
          <div className="muted small mono" style={{ wordBreak: 'break-all' }}>
            {overview?.codex_binary || t('codex.cliMissingHint')}
          </div>
          <div className="small muted" style={{ marginTop: 6 }}>
            {t('codex.cliHint')} <code>codex queue --resume</code>
          </div>
        </article>

        <article className="card kpi-card">
          <div className="eyebrow">{t('codex.activeTasks')}</div>
          <div className="metric-lg">{overview?.active_tasks ?? 0}</div>
          <div className="kv-list">
            <div className="kv-row"><span>{t('codex.totalTasks')}</span><strong>{overview?.total_tasks ?? 0}</strong></div>
            <div className="kv-row"><span>{t('codex.discoveredSessions')}</span><strong>{sessions.length}</strong></div>
          </div>
        </article>
      </section>

      <section className="card" aria-label={t('codex.newTaskTitle')}>
        <div className="card-head">
          <div>
            <h2>{t('codex.newTaskTitle')}</h2>
            <p className="muted small">{t('codex.newTaskSub')}</p>
          </div>
          <div className="segmented" role="group" aria-label={t('codex.modeAria')}>
            <button
              type="button"
              className={`seg-btn${mode === 'smart' ? ' active' : ''}`}
              onClick={() => setMode('smart')}
            >
              <Sparkles size={13} style={{ verticalAlign: '-2px', marginRight: 4 }} />
              {t('codex.modeSmart')}
            </button>
            <button
              type="button"
              className={`seg-btn${mode === 'manual' ? ' active' : ''}`}
              onClick={() => setMode('manual')}
            >
              <Clock size={13} style={{ verticalAlign: '-2px', marginRight: 4 }} />
              {t('codex.modeManual')}
            </button>
          </div>
        </div>

        <form onSubmit={handleCreate}>
          <div className="form-grid">
            <div className="field field-full">
              <span>{t('codex.selectSessionLabel')}</span>
              <CodexSessionPicker
                sessions={sessions}
                value={selectedThreadId}
                onChange={setSelectedThreadId}
              />
            </div>

            <label className="field">
              <span>{t('codex.manualUuidLabel')}</span>
              <input
                className="input mono"
                type="text"
                placeholder={t('codex.manualUuidPlaceholder')}
                value={manualThreadId}
                onChange={(e) => setManualThreadId(e.target.value)}
              />
            </label>

            <label className="field">
              <span>{t('codex.messageLabel')}</span>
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
                  <span>{t('codex.bufferLabel')}</span>
                  <input
                    className="input"
                    type="number"
                    min={0}
                    max={3600}
                    value={bufferSec}
                    onChange={(e) => setBufferSec(Number(e.target.value))}
                  />
                  <small className="muted">{t('codex.bufferHint')}</small>
                </label>
                <div className="field" style={{ justifyContent: 'center' }}>
                  <label className="checkbox-label">
                    <input
                      type="checkbox"
                      checked={autoRewatch}
                      onChange={(e) => setAutoRewatch(e.target.checked)}
                    />
                    <span>{t('codex.autoRewatch')}</span>
                  </label>
                </div>
              </>
            ) : (
              <div className="field field-full">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span>{t('codex.triggerTimeLabel')}</span>
                  {primary?.resets_at && (
                    <button type="button" className="link-btn" onClick={fillFromReset}>
                      {t('codex.fillResetBtn', { time: formatTime(primary.resets_at_iso) })}
                    </button>
                  )}
                </div>
                <DateTimePicker
                  value={scheduledDate}
                  onChange={setScheduledDate}
                  resetPreset={primary?.resets_at ? { unixSec: primary.resets_at, label: t('codex.resetPreset') } : undefined}
                />
              </div>
            )}
          </div>

          <div style={{ marginTop: 14, display: 'flex', justifyContent: 'flex-end' }}>
            <button type="submit" className="btn-primary" disabled={submitting}>
              {submitting ? t('codex.submitting') : mode === 'smart' ? t('codex.submitSmart') : t('codex.submitManual')}
            </button>
          </div>
        </form>
      </section>

      <section className="card" aria-label={t('codex.tasksTitle')}>
        <div className="card-head">
          <div>
            <h2>{t('codex.tasksTitle')}</h2>
            <p className="muted small">{t('codex.tasksSub')}</p>
          </div>
          <span className="muted small">{t('codex.tasksCount', { n: tasks.length })}</span>
        </div>

        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t('codex.colStatus')}</th>
                <th>{t('codex.colMode')}</th>
                <th>{t('codex.colSession')}</th>
                <th>{t('codex.colMsg')}</th>
                <th>{t('codex.colSched')}</th>
                <th>{t('codex.colNote')}</th>
                <th className="num">{t('codex.colActions')}</th>
              </tr>
            </thead>
            <tbody>
              {tasks.length === 0 ? (
                <tr><td colSpan={7} className="empty-state">{t('codex.noTasks')}</td></tr>
              ) : (
                tasks.map((task) => (
                  <tr key={task.id}>
                    <td>
                      <span className={task.status === 'watching' || task.status === 'scheduled' || task.status === 'running' ? 'pill-live' : 'pill-closed'}>
                        {statusLabel(task.status)}
                      </span>
                    </td>
                    <td>{task.mode === 'smart' ? t('codex.modeSmartShort') : t('codex.modeManualShort')}</td>
                    <td>
                      <div className="cell-main" title={task.thread_title || task.thread_id}>
                        {(task.thread_title || task.thread_id).slice(0, 42)}
                      </div>
                      <div className="cell-sub mono">{task.thread_id}</div>
                    </td>
                    <td><span className="mono">{task.message}</span></td>
                    <td className="small">{task.scheduled_at ? formatTime(task.scheduled_at) : t('codex.waitLimit')}</td>
                    <td className="small muted" style={{ maxWidth: 260 }}>{task.last_status_note || '—'}</td>
                    <td className="num">
                      <div style={{ display: 'inline-flex', gap: 6 }}>
                        <button
                          type="button"
                          className="icon-btn"
                          title={t('codex.runNowTitle')}
                          onClick={async () => {
                            if (!window.confirm(t('codex.runNowConfirm', { id: task.thread_id.slice(0, 8), msg: task.message }))) return;
                            await api.runCodexTaskNow(task.id);
                            refresh();
                          }}
                        >
                          <Play size={14} />
                        </button>
                        {(task.status === 'watching' || task.status === 'scheduled') && (
                          <button
                            type="button"
                            className="icon-btn"
                            title={t('codex.cancelTitle')}
                            onClick={async () => {
                              await api.cancelCodexTask(task.id);
                              refresh();
                            }}
                          >
                            <XCircle size={14} />
                          </button>
                        )}
                        <button
                          type="button"
                          className="icon-btn"
                          title={t('codex.deleteTitle')}
                          onClick={async () => {
                            await api.deleteCodexTask(task.id);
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

      <section className="card" aria-label={t('codex.historyTitle')}>
        <div className="card-head">
          <div>
            <h2>{t('codex.historyTitle')}</h2>
            <p className="muted small">{t('codex.historySub')}</p>
          </div>
        </div>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t('codex.colTime')}</th>
                <th>{t('codex.colResult')}</th>
                <th>{t('codex.colMode')}</th>
                <th>{t('codex.colSession')}</th>
                <th>{t('codex.colMsg')}</th>
                <th>{t('codex.colOutput')}</th>
              </tr>
            </thead>
            <tbody>
              {(overview?.recent_history || []).length === 0 ? (
                <tr><td colSpan={6} className="empty-state">{t('codex.noHistory')}</td></tr>
              ) : (
                (overview?.recent_history || []).map((h) => (
                  <tr key={h.id}>
                    <td className="small muted">{formatTime(h.executed_at)}</td>
                    <td>
                      <span className={h.status === 'sent' ? 'pill-live' : 'pill-closed'}>
                        {h.status === 'sent' ? t('codex.ok') : t('codex.fail')}
                      </span>
                    </td>
                    <td>{h.mode === 'smart' ? t('codex.modeSmartShort') : t('codex.modeManualShort')}</td>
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
