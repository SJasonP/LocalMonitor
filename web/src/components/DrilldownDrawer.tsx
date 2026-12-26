import { X } from 'lucide-react';
import { formatBytes, formatPct, type DrilldownData } from '../api';

const KIND_LABELS: Record<string, string> = {
  app: '应用下钻分析',
  domain: '域名下钻分析',
  root_domain: '主域名下钻分析',
  rule: '规则下钻分析',
};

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
  if (!open) return null;

  return (
    <>
      <div className="backdrop" onClick={onClose} />
      <aside className="drawer" aria-label="详情下钻">
        <div className="drawer-head">
          <div>
            <div className="eyebrow">{KIND_LABELS[kind] || '详情'}</div>
            <h3 className="drawer-title">{title}</h3>
            <div className="muted small">
              {loading
                ? '加载中...'
                : data
                  ? `${data.range} · 总计 ${formatBytes(data.total_bytes)}（↑ ${formatBytes(data.upload_bytes)} / ↓ ${formatBytes(data.download_bytes)}）· ${data.conn_count} 连接`
                  : ''}
            </div>
          </div>
          <button type="button" className="icon-btn" aria-label="关闭" onClick={onClose}>
            <X size={18} />
          </button>
        </div>

        <div className="drawer-body">
          {error && <div className="error-banner">{error}</div>}
          {!loading && !error && data && (
            <>
              {data.by_app.length > 0 && (
                <div className="drawer-section">
                  <h4>发起应用分布</h4>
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
                  <h4>访问域名分布</h4>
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
                  <h4>命中规则分布</h4>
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
                  <h4>涉及的底层进程与路径</h4>
                  <div className="mini-list">
                    {data.processes.map((p, i) => (
                      <div className="mini-row" key={`${p.process}-${i}`} style={{ flexDirection: 'column', alignItems: 'flex-start', gap: 3 }}>
                        <div style={{ display: 'flex', justifyContent: 'space-between', width: '100%', gap: 8 }}>
                          <strong>{p.process || '(unknown)'}</strong>
                          <span className="mini-row-val">{formatBytes(p.total_bytes)}</span>
                        </div>
                        <div className="small muted mono" style={{ wordBreak: 'break-all' }}>
                          {p.process_path || '无路径信息'}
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
