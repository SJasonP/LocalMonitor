import { X } from 'lucide-react';
import {
  formatBytes,
  formatPct,
  formatTime,
  formatTokens,
  formatUSD,
  type AISessionDetail,
} from '../api';
import { useI18n } from '../i18n';

interface AISessionDrawerProps {
  open: boolean;
  loading: boolean;
  error: string;
  title: string;
  detail: AISessionDetail | null;
  onClose: () => void;
}

export function AISessionDrawer({ open, loading, error, title, detail, onClose }: AISessionDrawerProps) {
  const { t } = useI18n();
  if (!open) return null;

  const s = detail?.session;
  const maxTlTok = Math.max(1, ...(detail?.timeline || []).map((b) => b.total_tokens));

  return (
    <>
      <div className="backdrop" onClick={onClose} />
      <aside className="drawer" aria-label={t('ai.ddAria')}>
        <div className="drawer-head">
          <div style={{ minWidth: 0 }}>
            <div className="eyebrow">
              {s ? `${s.provider_name} · ${t('ai.ddTitle')}` : t('ai.ddTitle')}
            </div>
            <h3 className="drawer-title">{title}</h3>
            {loading && <div className="muted small">{t('dd.loading')}</div>}
            {!loading && s && (
              <div className="muted small mono" style={{ wordBreak: 'break-all' }}>
                {s.cwd || s.session_id}
              </div>
            )}
          </div>
          <button type="button" className="icon-btn" aria-label={t('dd.close')} onClick={onClose}>
            <X size={18} />
          </button>
        </div>

        <div className="drawer-body">
          {error && <div className="error-banner">{error}</div>}
          {!loading && !error && s && detail && (
            <>
              <div className="drawer-section">
                <div className="kv-list" style={{ marginTop: 0 }}>
                  <div className="kv-row">
                    <span>{t('ai.kpiCost')}</span>
                    <strong>{formatUSD(s.estimated_cost_usd)}</strong>
                  </div>
                  <div className="kv-row">
                    <span>{t('ai.cacheSavedLabel')}</span>
                    <strong style={{ color: 'var(--safe)' }}>{formatUSD(s.cache_saved_usd)}</strong>
                  </div>
                  <div className="kv-row">
                    <span>{t('ai.kpiTokens')}</span>
                    <strong className="mono">{formatTokens(s.total_tokens)} ({formatPct(s.cache_hit_pct)} {t('ai.colHit')})</strong>
                  </div>
                  <div className="kv-row">
                    <span>{t('ai.colTurns')}</span>
                    <strong>{s.turns}</strong>
                  </div>
                  <div className="kv-row">
                    <span>{t('ai.colNet')}</span>
                    <strong>
                      {formatBytes(s.net_total_bytes)} (↑{formatBytes(s.net_upload_bytes)} ↓{formatBytes(s.net_download_bytes)})
                    </strong>
                  </div>
                  <div className="kv-row">
                    <span>{t('ai.colUpdated')}</span>
                    <span>{formatTime(s.updated_at)}</span>
                  </div>
                </div>
              </div>

              {detail.by_model.length > 0 && (
                <div className="drawer-section">
                  <h4>{t('ai.ddByModel')}</h4>
                  <div className="mini-list">
                    {detail.by_model.map((m) => (
                      <div key={m.model} className="mini-row" style={{ flexDirection: 'column', alignItems: 'stretch', gap: 3 }}>
                        <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                          <span className="mono" style={{ fontWeight: 600 }}>{m.model}</span>
                          <span className="mini-row-val">{formatUSD(m.cost_usd)} · {formatPct(m.share_pct)}</span>
                        </div>
                        <div className="small muted mono">
                          {t('ai.colTokens')}: {formatTokens(m.input_tokens)} / {formatTokens(m.cached_tokens)} / {formatTokens(m.output_tokens)}
                          {m.cache_saved_usd > 0 ? ` · ${t('ai.cacheSavedInline', { val: formatUSD(m.cache_saved_usd) })}` : ''}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {detail.timeline.length > 0 && (
                <div className="drawer-section">
                  <h4>{t('ai.ddTimeline')}</h4>
                  <div className="mini-list">
                    {detail.timeline.map((b) => {
                      const pctWidth = Math.max(3, (b.total_tokens / maxTlTok) * 100);
                      return (
                        <div key={b.label} className="mini-row" style={{ flexDirection: 'column', alignItems: 'stretch', gap: 4 }}>
                          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                            <span className="mono">{b.label}</span>
                            <span className="muted">
                              {formatTokens(b.total_tokens)} · {formatUSD(b.cost_usd)} · {b.turns} {t('ai.turnsUnit')}
                            </span>
                          </div>
                          <div className="rank-bar-track">
                            <div className="rank-bar-fill" style={{ width: `${pctWidth.toFixed(1)}%` }} />
                          </div>
                        </div>
                      );
                    })}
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
