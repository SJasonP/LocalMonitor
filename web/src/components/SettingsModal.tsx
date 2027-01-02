import { useEffect, useState, type FormEvent } from 'react';
import { X } from 'lucide-react';
import { api, formatBytes, type StorageStats, type UpdateStatus } from '../api';
import { useI18n } from '../i18n';

interface SettingsModalProps {
  open: boolean;
  autoRefresh: boolean;
  onAutoRefreshChange: (v: boolean) => void;
  onSaved: () => void;
  onClose: () => void;
}

export function SettingsModal({
  open,
  autoRefresh,
  onAutoRefreshChange,
  onSaved,
  onClose,
}: SettingsModalProps) {
  const { t } = useI18n();
  const [targetChain, setTargetChain] = useState('PROXY');
  const [resetDay, setResetDay] = useState(1);
  const [capGb, setCapGb] = useState(100);
  const [targetGb, setTargetGb] = useState(90);
  const [retentionDays, setRetentionDays] = useState(3);
  const [autoUpdate, setAutoUpdate] = useState(true);
  const [offsetGb, setOffsetGb] = useState(0);
  const [offsetNote, setOffsetNote] = useState('');
  const [cycleHint, setCycleHint] = useState('');
  const [storage, setStorage] = useState<StorageStats | null>(null);
  const [updateStatus, setUpdateStatus] = useState<UpdateStatus | null>(null);
  const [compacting, setCompacting] = useState(false);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [autoRef, setAutoRef] = useState(autoRefresh);
  const [msg, setMsg] = useState<{ text: string; ok: boolean } | null>(null);

  useEffect(() => {
    if (!open) return;
    setMsg(null);
    setAutoRef(autoRefresh);
    Promise.all([api.fetchSettings(), api.fetchUpdateStatus().catch(() => null)])
      .then(([data, upd]) => {
        setTargetChain(data.config.target_chain || 'PROXY');
        setResetDay(data.config.billing_reset_day || 1);
        setCapGb(data.config.monthly_cap_gb || 100);
        setTargetGb(data.config.monthly_target_gb || 90);
        setRetentionDays(data.config.connection_retention_days ?? 3);
        setAutoUpdate(data.config.auto_update ?? true);
        setOffsetGb(data.cycle_offset?.offset_gb || 0);
        setOffsetNote(data.cycle_offset?.note || '');
        setStorage(data.storage ?? null);
        setUpdateStatus(upd);
        setCycleHint(t('set.offsetHint', { start: data.cycle.start_date, end: data.cycle.end_date }));
      })
      .catch((err) => setMsg({ text: t('set.loadErr', { msg: err.message }), ok: false }));
  }, [open, autoRefresh, t]);

  if (!open) return null;

  function describeUpdateStatus(st: UpdateStatus): string {
    if (st.disabled_by_flag) return t('set.updateDisabledFlag');
    if (st.state === 'restarting') return t('set.updateRestarting', { commit: st.remote_commit || st.current_commit });
    if (st.state === 'up_to_date') return t('set.updateUpToDate');
    if (st.state === 'error') return t('set.updateErr', { msg: st.last_error || st.message });
    if (st.reason_code === 'dirty_worktree') return t('set.updateSkippedDirty');
    if (st.reason_code === 'diverged') return t('set.updateSkippedDiverged', { ahead: st.ahead_count });
    if (st.reason_code === 'not_git_repo') return t('set.updateSkippedNotGit');
    if (st.reason_code === 'no_upstream') return t('set.updateSkippedNoUpstream');
    if (st.reason_code === 'detached_head') return t('set.updateSkippedDetached');
    if (st.state === 'checking' || st.state === 'updating') return t('set.updateChecking');
    return '';
  }

  async function handleCheckUpdate() {
    setCheckingUpdate(true);
    setMsg(null);
    try {
      const resp = await api.triggerUpdateCheck(true);
      setUpdateStatus(resp.status);
      const text = describeUpdateStatus(resp.status) || resp.status.message || t('set.updateUpToDate');
      setMsg({ text, ok: resp.ok && resp.status.state !== 'error' });
      if (resp.status.state === 'restarting') {
        setTimeout(() => window.location.reload(), 3500);
      }
    } catch (err) {
      setMsg({
        text: t('set.updateErr', { msg: err instanceof Error ? err.message : String(err) }),
        ok: false,
      });
    } finally {
      setCheckingUpdate(false);
    }
  }

  async function handleCompact() {
    setCompacting(true);
    setMsg(null);
    try {
      const resp = await api.compactStorage();
      setStorage(resp.storage);
      setMsg({
        text: t('set.compactDone', {
          before: formatBytes(resp.result.before_bytes),
          after: formatBytes(resp.result.after_bytes),
          pruned: resp.result.pruned_connections.toLocaleString(),
        }),
        ok: true,
      });
      onSaved();
    } catch (err) {
      setMsg({
        text: t('set.compactErr', { msg: err instanceof Error ? err.message : String(err) }),
        ok: false,
      });
    } finally {
      setCompacting(false);
    }
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    try {
      await api.saveSettings({
        target_chain: targetChain.trim(),
        billing_reset_day: Number(resetDay),
        monthly_cap_gb: Number(capGb),
        monthly_target_gb: Number(targetGb),
        connection_retention_days: Number(retentionDays),
        auto_update: autoUpdate,
        offset_gb: Number(offsetGb || 0),
        offset_note: offsetNote.trim(),
      });
      onAutoRefreshChange(autoRef);
      setMsg({ text: t('set.saved'), ok: true });
      onSaved();
      setTimeout(onClose, 400);
    } catch (err) {
      setMsg({ text: err instanceof Error ? err.message : t('set.saveErr'), ok: false });
    }
  }

  const updateMetaText =
    updateStatus && updateStatus.is_git_repo && updateStatus.current_commit
      ? t('set.updateMeta', { branch: updateStatus.branch || 'HEAD', commit: updateStatus.current_commit })
      : '';
  const updateSummaryText = updateStatus ? describeUpdateStatus(updateStatus) : '';

  return (
    <>
      <div className="backdrop" onClick={onClose} />
      <div className="modal" role="dialog" aria-modal="true" aria-labelledby="settingsTitle">
        <div className="modal-head">
          <h3 id="settingsTitle">{t('set.title')}</h3>
          <button type="button" className="icon-btn" aria-label={t('dd.close')} onClick={onClose}>
            <X size={18} />
          </button>
        </div>
        <form className="modal-body" onSubmit={handleSubmit}>
          <div className="form-grid">
            <label className="field">
              <span>{t('set.targetChain')}</span>
              <input className="input" type="text" required value={targetChain} onChange={(e) => setTargetChain(e.target.value)} />
              <small className="muted">{t('set.targetChainHint')}</small>
            </label>
            <label className="field">
              <span>{t('set.resetDay')}</span>
              <input className="input" type="number" min={1} max={31} required value={resetDay} onChange={(e) => setResetDay(Number(e.target.value))} />
              <small className="muted">{t('set.resetDayHint')}</small>
            </label>
            <label className="field">
              <span>{t('set.capGb')}</span>
              <input className="input" type="number" min={1} step={0.1} required value={capGb} onChange={(e) => setCapGb(Number(e.target.value))} />
            </label>
            <label className="field">
              <span>{t('set.targetGb')}</span>
              <input className="input" type="number" min={1} step={0.1} required value={targetGb} onChange={(e) => setTargetGb(Number(e.target.value))} />
              <small className="muted">{t('set.targetGbHint')}</small>
            </label>
            <label className="field field-full">
              <span>{t('set.offsetGb')}</span>
              <input className="input" type="number" min={0} step={0.01} value={offsetGb} onChange={(e) => setOffsetGb(Number(e.target.value))} />
              <small className="muted">{cycleHint}</small>
            </label>
            <label className="field field-full">
              <span>{t('set.offsetNote')}</span>
              <input className="input" type="text" placeholder={t('set.offsetNotePlaceholder')} value={offsetNote} onChange={(e) => setOffsetNote(e.target.value)} />
            </label>
            <label className="field field-full">
              <span>{t('set.retentionDays')}</span>
              <input
                className="input"
                type="number"
                min={0}
                max={365}
                required
                value={retentionDays}
                onChange={(e) => setRetentionDays(Number(e.target.value))}
              />
              <small className="muted">{t('set.retentionDaysHint')}</small>
            </label>
            {storage && (
              <div
                className="field field-full"
                style={{
                  border: '1px solid var(--border)',
                  background: 'var(--surface-alt)',
                  borderRadius: 10,
                  padding: '10px 12px',
                  flexDirection: 'row',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 12,
                  flexWrap: 'wrap',
                }}
              >
                <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                  <span>{t('set.storageTitle')}</span>
                  <small className="muted">
                    {t('set.storageSummary', {
                      size: formatBytes(storage.db_size_bytes),
                      closed: storage.closed_connections.toLocaleString(),
                      buckets: storage.traffic_bucket_rows.toLocaleString(),
                    })}
                  </small>
                </div>
                <button
                  type="button"
                  className="btn-secondary btn-sm"
                  disabled={compacting}
                  onClick={handleCompact}
                >
                  {compacting ? t('set.compacting') : t('set.compactBtn')}
                </button>
              </div>
            )}
            <div
              className="field field-full"
              style={{
                border: '1px solid var(--border)',
                background: 'var(--surface-alt)',
                borderRadius: 10,
                padding: '10px 12px',
                gap: 8,
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                  <span>{t('set.autoUpdateTitle')}</span>
                  <small className="muted">
                    {[updateMetaText, updateSummaryText].filter(Boolean).join(' · ')}
                  </small>
                </div>
                <button
                  type="button"
                  className="btn-secondary btn-sm"
                  disabled={checkingUpdate}
                  onClick={handleCheckUpdate}
                >
                  {checkingUpdate ? t('set.updateChecking') : t('set.updateCheckBtn')}
                </button>
              </div>
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  checked={autoUpdate}
                  disabled={Boolean(updateStatus?.disabled_by_flag)}
                  onChange={(e) => setAutoUpdate(e.target.checked)}
                />
                <span>{t('set.autoUpdateToggle')}</span>
              </label>
            </div>
          </div>
          {msg && <div className={`modal-msg${msg.ok ? ' ok' : ''}`}>{msg.text}</div>}
          <div className="modal-foot">
            <label className="checkbox-label">
              <input type="checkbox" checked={autoRef} onChange={(e) => setAutoRef(e.target.checked)} />
              <span>{t('set.autoRefresh')}</span>
            </label>
            <div className="modal-actions">
              <button type="button" className="btn-secondary" onClick={onClose}>{t('set.cancel')}</button>
              <button type="submit" className="btn-primary">{t('set.save')}</button>
            </div>
          </div>
        </form>
      </div>
    </>
  );
}
