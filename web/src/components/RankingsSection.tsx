import { formatBytes, formatPct, type AppRankItem, type DomainRankItem, type RuleRankItem } from '../api';

interface RankingsSectionProps {
  apps: AppRankItem[];
  domains: DomainRankItem[];
  rules: RuleRankItem[];
  groupRoot: boolean;
  onToggleGroupRoot: (checked: boolean) => void;
  onDrilldown: (kind: string, value: string, payload?: string) => void;
}

function RankBar({
  title,
  leftMeta,
  totalBytes,
  sharePct,
  maxBytes,
  mono,
  onClick,
}: {
  title: string;
  leftMeta: string;
  totalBytes: number;
  sharePct: number;
  maxBytes: number;
  mono?: boolean;
  onClick: () => void;
}) {
  const widthPct = maxBytes > 0 ? Math.max(2, (totalBytes / maxBytes) * 100) : 0;
  return (
    <button type="button" className="rank-item" onClick={onClick}>
      <div className="rank-top">
        <span className={`rank-title${mono ? ' mono' : ''}`} title={title}>{title}</span>
        <span className="rank-val">{formatBytes(totalBytes)}</span>
      </div>
      <div className="rank-bar-track">
        <div className="rank-bar-fill" style={{ width: `${widthPct.toFixed(1)}%` }} />
      </div>
      <div className="rank-meta">
        <span className="truncate-meta" title={leftMeta}>{leftMeta}</span>
        <span>{formatPct(sharePct)}</span>
      </div>
    </button>
  );
}

export function RankingsSection({
  apps,
  domains,
  rules,
  groupRoot,
  onToggleGroupRoot,
  onDrilldown,
}: RankingsSectionProps) {
  const maxApp = apps[0]?.total_bytes || 0;
  const maxDom = domains[0]?.total_bytes || 0;
  const maxRule = rules[0]?.total_bytes || 0;

  return (
    <>
      <section className="rankings-grid" aria-label="归因排行">
        <article className="card">
          <div className="card-head">
            <div>
              <h2>应用程序排行</h2>
              <p className="muted small">点击任意应用查看它访问的域名和命中规则</p>
            </div>
            <span className="muted small">Top {apps.length}</span>
          </div>
          <div className="rank-list">
            {apps.length === 0 ? (
              <div className="empty-state">暂无记录</div>
            ) : (
              apps.map((x) => (
                <RankBar
                  key={x.app_name}
                  title={x.app_name}
                  leftMeta={x.top_domain ? `主要域名: ${x.top_domain}` : `${x.conn_count} 次连接`}
                  totalBytes={x.total_bytes}
                  sharePct={x.share_pct}
                  maxBytes={maxApp}
                  onClick={() => onDrilldown('app', x.app_name)}
                />
              ))
            )}
          </div>
        </article>

        <article className="card">
          <div className="card-head">
            <div>
              <h2>域名 / 目标排行</h2>
              <p className="muted small">点击任意域名查看发起应用和匹配规则</p>
            </div>
            <div className="conn-filters">
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  checked={groupRoot}
                  onChange={(e) => onToggleGroupRoot(e.target.checked)}
                />
                <span>按主域名归并</span>
              </label>
              <span className="muted small">{groupRoot ? '主域名 ' : ''}Top {domains.length}</span>
            </div>
          </div>
          <div className="rank-list">
            {domains.length === 0 ? (
              <div className="empty-state">暂无记录</div>
            ) : (
              domains.map((x) => {
                const prefix = x.grouped_root && x.subdomain_count > 1 ? `${x.subdomain_count} 个子域名 · ` : '';
                return (
                  <RankBar
                    key={x.host}
                    mono
                    title={x.host}
                    leftMeta={`${prefix}${x.top_app || '未知应用'}${x.top_rule ? ' · ' + x.top_rule : ''}`}
                    totalBytes={x.total_bytes}
                    sharePct={x.share_pct}
                    maxBytes={maxDom}
                    onClick={() => onDrilldown(x.grouped_root ? 'root_domain' : 'domain', x.host)}
                  />
                );
              })
            )}
          </div>
        </article>
      </section>

      <section className="card" aria-label="规则归因">
        <div className="card-head">
          <div>
            <h2>Clash 规则归因</h2>
            <p className="muted small">清楚定位是哪条分流规则把流量送进了指定链路（点击查看触发应用与域名）</p>
          </div>
          <span className="muted small">Top {rules.length}</span>
        </div>
        <div className="rank-list rank-list-grid">
          {rules.length === 0 ? (
            <div className="empty-state">暂无记录</div>
          ) : (
            rules.map((x, idx) => (
              <RankBar
                key={`${x.raw_rule}:${x.rule_payload}:${idx}`}
                mono
                title={x.rule_payload ? `${x.rule}: ${x.rule_payload}` : x.rule}
                leftMeta={`主要: ${x.top_app || '—'}${x.top_domain ? ' / ' + x.top_domain : ''}`}
                totalBytes={x.total_bytes}
                sharePct={x.share_pct}
                maxBytes={maxRule}
                onClick={() => onDrilldown('rule', x.raw_rule || '(no rule)', x.rule_payload || '')}
              />
            ))
          )}
        </div>
      </section>
    </>
  );
}
