import { useEffect, useState, type FormEvent } from 'react';
import { X } from 'lucide-react';
import { api } from '../api';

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
  const [targetChain, setTargetChain] = useState('PROXY');
  const [resetDay, setResetDay] = useState(1);
  const [capGb, setCapGb] = useState(100);
  const [targetGb, setTargetGb] = useState(90);
  const [offsetGb, setOffsetGb] = useState(0);
  const [offsetNote, setOffsetNote] = useState('');
  const [cycleHint, setCycleHint] = useState('');
  const [autoRef, setAutoRef] = useState(autoRefresh);
  const [msg, setMsg] = useState<{ text: string; ok: boolean } | null>(null);

  useEffect(() => {
    if (!open) return;
    setMsg(null);
    setAutoRef(autoRefresh);
    api
      .fetchSettings()
      .then((data) => {
        setTargetChain(data.config.target_chain || 'PROXY');
        setResetDay(data.config.billing_reset_day || 1);
        setCapGb(data.config.monthly_cap_gb || 100);
        setTargetGb(data.config.monthly_target_gb || 90);
        setOffsetGb(data.cycle_offset?.offset_gb || 0);
        setOffsetNote(data.cycle_offset?.note || '');
        setCycleHint(`作用于当前周期 ${data.cycle.start_date} ~ ${data.cycle.end_date}；若启用监控前已用部分流量可在此修正`);
      })
      .catch((err) => setMsg({ text: `读取设置失败：${err.message}`, ok: false }));
  }, [open, autoRefresh]);

  if (!open) return null;

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    try {
      await api.saveSettings({
        target_chain: targetChain.trim(),
        billing_reset_day: Number(resetDay),
        monthly_cap_gb: Number(capGb),
        monthly_target_gb: Number(targetGb),
        offset_gb: Number(offsetGb || 0),
        offset_note: offsetNote.trim(),
      });
      onAutoRefreshChange(autoRef);
      setMsg({ text: '已保存并生效', ok: true });
      onSaved();
      setTimeout(onClose, 400);
    } catch (err) {
      setMsg({ text: err instanceof Error ? err.message : '保存失败', ok: false });
    }
  }

  return (
    <>
      <div className="backdrop" onClick={onClose} />
      <div className="modal" role="dialog" aria-modal="true" aria-labelledby="settingsTitle">
        <div className="modal-head">
          <h3 id="settingsTitle">监控与预算设置</h3>
          <button type="button" className="icon-btn" aria-label="关闭" onClick={onClose}>
            <X size={18} />
          </button>
        </div>
        <form className="modal-body" onSubmit={handleSubmit}>
          <div className="form-grid">
            <label className="field">
              <span>目标链路 / 策略组名称</span>
              <input className="input" type="text" required value={targetChain} onChange={(e) => setTargetChain(e.target.value)} />
              <small className="muted">匹配 chains 中等于该名称或以此为前缀（如 ISP-US）的流量</small>
            </label>
            <label className="field">
              <span>每月重置日 (1–31)</span>
              <input className="input" type="number" min={1} max={31} required value={resetDay} onChange={(e) => setResetDay(Number(e.target.value))} />
              <small className="muted">遇到小月会自动取当月最后一天（如 2 月 28 日）</small>
            </label>
            <label className="field">
              <span>月度总上限 (GB)</span>
              <input className="input" type="number" min={1} step={0.1} required value={capGb} onChange={(e) => setCapGb(Number(e.target.value))} />
            </label>
            <label className="field">
              <span>安全目标上限 (GB)</span>
              <input className="input" type="number" min={1} step={0.1} required value={targetGb} onChange={(e) => setTargetGb(Number(e.target.value))} />
              <small className="muted">例如总上限 100 GB、目标 90 GB，即留出 10 GB 富余</small>
            </label>
            <label className="field field-full">
              <span>当前周期已用修正值 (GB)</span>
              <input className="input" type="number" min={0} step={0.01} value={offsetGb} onChange={(e) => setOffsetGb(Number(e.target.value))} />
              <small className="muted">{cycleHint}</small>
            </label>
            <label className="field field-full">
              <span>修正备注（可选）</span>
              <input className="input" type="text" placeholder="例如：启用监控前服务商面板显示已用 12.5 GB" value={offsetNote} onChange={(e) => setOffsetNote(e.target.value)} />
            </label>
          </div>
          {msg && <div className={`modal-msg${msg.ok ? ' ok' : ''}`}>{msg.text}</div>}
          <div className="modal-foot">
            <label className="checkbox-label">
              <input type="checkbox" checked={autoRef} onChange={(e) => setAutoRef(e.target.checked)} />
              <span>每 10 秒自动刷新</span>
            </label>
            <div className="modal-actions">
              <button type="button" className="btn-secondary" onClick={onClose}>取消</button>
              <button type="submit" className="btn-primary">保存设置</button>
            </div>
          </div>
        </form>
      </div>
    </>
  );
}
