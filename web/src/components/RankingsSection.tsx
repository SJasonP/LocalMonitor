import { formatBytes, formatPct, type AppRankItem, type DomainRankItem, type RuleRankItem } from '../api';
import { useI18n } from '../i18n';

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
  const { t } = useI18n();
  const maxApp = apps[0]?.total_bytes || 0;
  const maxDom = domains[0]?.total_bytes || 0;
  const maxRule = rules[0]?.total_bytes || 0;

  return (
    <>
      <section className="rankings-grid" aria-label={t('rank.aria')}>
        <article className="card">
          <div className="card-head">
            <div>
              <h2>{t('rank.appsTitle')}</h2>
              <p className="muted small">{t('rank.appsSub')}</p>
            </div>
            <span className="muted small">Top {apps.length}</span>
          </div>
          <div className="rank-list">
            {apps.length === 0 ? (
              <div className="empty-state">{t('rank.empty')}</div>
            ) : (
              apps.map((x) => (
                <RankBar
                  key={x.app_name}
                  title={x.app_name}
                  leftMeta={
                    x.top_domain
                      ? t('rank.primaryDomain', { host: x.top_domain })
                      : t('rank.connCount', { n: x.conn_count })
                  }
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
              <h2>{t('rank.domainsTitle')}</h2>
              <p className="muted small">{t('rank.domainsSub')}</p>
            </div>
            <div className="conn-filters">
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  checked={groupRoot}
                  onChange={(e) => onToggleGroupRoot(e.target.checked)}
                />
                <span>{t('rank.groupRoot')}</span>
              </label>
              <span className="muted small">{groupRoot ? t('rank.rootPrefix') : ''}Top {domains.length}</span>
            </div>
          </div>
          <div className="rank-list">
            {domains.length === 0 ? (
              <div className="empty-state">{t('rank.empty')}</div>
            ) : (
              domains.map((x) => {
                const prefix =
                  x.grouped_root && x.subdomain_count > 1 ? t('rank.subdomains', { n: x.subdomain_count }) : '';
                return (
                  <RankBar
                    key={x.host}
                    mono
                    title={x.host}
                    leftMeta={`${prefix}${x.top_app || t('rank.unknownApp')}${x.top_rule ? ' · ' + x.top_rule : ''}`}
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

      <section className="card" aria-label={t('rank.rulesAria')}>
        <div className="card-head">
          <div>
            <h2>{t('rank.rulesTitle')}</h2>
            <p className="muted small">{t('rank.rulesSub')}</p>
          </div>
          <span className="muted small">Top {rules.length}</span>
        </div>
        <div className="rank-list rank-list-grid">
          {rules.length === 0 ? (
            <div className="empty-state">{t('rank.empty')}</div>
          ) : (
            rules.map((x, idx) => (
              <RankBar
                key={`${x.raw_rule}:${x.rule_payload}:${idx}`}
                mono
                title={x.rule_payload ? `${x.rule}: ${x.rule_payload}` : x.rule}
                leftMeta={t('rank.mainMeta', {
                  app: x.top_app || '—',
                  dom: x.top_domain ? ' / ' + x.top_domain : '',
                })}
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
