import { X } from 'lucide-react';
import { formatBytes, formatPct, type DrilldownData } from '../api';
import { useI18n } from '../i18n';
import type { I18nKey } from '../i18n/en';

interface DrilldownDrawerProps {
  open: boolean;
  loading: boolean;
  error: string;
  title: string;
  kind: string;
  data: DrilldownData | null;
  onClose: () => void;
}

export function DrilldownDrawer({ open, loading, error, title, kind, data, onClose }: DrilldownDrawerProps) {
  const { t } = useI18n();
  if (!open) return null;

  const kindKey = `dd.${kind}` as I18nKey;
  const kindLabel = t(kindKey) === kindKey ? t('dd.default') : t(kindKey);

  return (
    <>
      <div className="backdrop" onClick={onClose} />
      <aside className="drawer" aria-label={t('dd.aria')}>
        <div className="drawer-head">
          <div>
            <div className="eyebrow">{kindLabel}</div>
            <h3 className="drawer-title">{title}</h3>
            <div className="muted small">
              {loading
                ? t('dd.loading')
                : data
                  ? t('dd.summary', {
                      range: data.range,
                      total: formatBytes(data.total_bytes),
                      up: formatBytes(data.upload_bytes),
                      down: formatBytes(data.download_bytes),
                      conns: data.conn_count,
                    })
                  : ''}
            </div>
          </div>
          <button type="button" className="icon-btn" aria-label={t('dd.close')} onClick={onClose}>
            <X size={18} />
          </button>
        </div>

        <div className="drawer-body">
          {error && <div className="error-banner">{error}</div>}
          {!loading && !error && data && (
            <>
              {data.by_app.length > 0 && (
                <div className="drawer-section">
                  <h4>{t('dd.byApp')}</h4>
                  <div className="mini-list">
                    {data.by_app.map((r) => (
                      <div className="mini-row" key={r.label}>
                        <span className="mini-row-label mono" title={r.label}>{r.label}</span>
                        <span className="mini-row-val">{formatBytes(r.total_bytes)} · {formatPct(r.share_pct)}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {data.by_domain.length > 0 && (
                <div className="drawer-section">
                  <h4>{t('dd.byDomain')}</h4>
                  <div className="mini-list">
                    {data.by_domain.map((r) => (
                      <div className="mini-row" key={r.label}>
                        <span className="mini-row-label mono" title={r.label}>{r.label}</span>
                        <span className="mini-row-val">{formatBytes(r.total_bytes)} · {formatPct(r.share_pct)}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {data.by_rule.length > 0 && (
                <div className="drawer-section">
                  <h4>{t('dd.byRule')}</h4>
                  <div className="mini-list">
                    {data.by_rule.map((r, i) => {
                      const lbl = r.rule_payload ? `${r.rule}: ${r.rule_payload}` : (r.rule || '(no rule)');
                      return (
                        <div className="mini-row" key={`${lbl}-${i}`}>
                          <span className="mini-row-label mono" title={lbl}>{lbl}</span>
                          <span className="mini-row-val">{formatBytes(r.total_bytes)} · {formatPct(r.share_pct)}</span>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}

              {data.processes.length > 0 && (
                <div className="drawer-section">
                  <h4>{t('dd.processes')}</h4>
                  <div className="mini-list">
                    {data.processes.map((p, i) => (
                      <div className="mini-row" key={`${p.process}-${i}`} style={{ flexDirection: 'column', alignItems: 'flex-start', gap: 3 }}>
                        <div style={{ display: 'flex', justifyContent: 'space-between', width: '100%', gap: 8 }}>
                          <strong>{p.process || '(unknown)'}</strong>
                          <span className="mini-row-val">{formatBytes(p.total_bytes)}</span>
                        </div>
                        <div className="small muted mono" style={{ wordBreak: 'break-all' }}>
                          {p.process_path || t('dd.noPath')}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      </aside>
    </>
  );
}
