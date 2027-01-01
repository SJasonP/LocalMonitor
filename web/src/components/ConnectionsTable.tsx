import { formatBytes, formatTime, type ConnectionRow } from '../api';
import { useI18n } from '../i18n';
import { CustomSelect } from './CustomSelect';

interface ConnectionsTableProps {
  total: number;
  limit: number;
  offset: number;
  items: ConnectionRow[];
  search: string;
  activeOnly: boolean;
  sortBy: string;
  onSearchChange: (v: string) => void;
  onActiveOnlyChange: (v: boolean) => void;
  onSortChange: (v: string) => void;
  onPageChange: (nextOffset: number) => void;
}

export function ConnectionsTable({
  total,
  limit,
  offset,
  items,
  search,
  activeOnly,
  sortBy,
  onSearchChange,
  onActiveOnlyChange,
  onSortChange,
  onPageChange,
}: ConnectionsTableProps) {
  const { t } = useI18n();
  const start = total === 0 ? 0 : offset + 1;
  const end = Math.min(total, offset + items.length);

  return (
    <section className="card" aria-label={t('conn.aria')}>
      <div className="card-head conn-head">
        <div>
          <h2>{t('conn.title')}</h2>
          <p className="muted small">{t('conn.matched', { n: total })}</p>
        </div>
        <div className="conn-filters">
          <input
            type="search"
            className="input"
            placeholder={t('conn.searchPlaceholder')}
            value={search}
            onChange={(e) => onSearchChange(e.target.value)}
          />
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={activeOnly}
              onChange={(e) => onActiveOnlyChange(e.target.checked)}
            />
            <span>{t('conn.activeOnly')}</span>
          </label>
          <CustomSelect
            size="sm"
            align="right"
            ariaLabel={t('conn.sortAria')}
            value={sortBy}
            onChange={onSortChange}
            options={[
              { value: 'total', label: t('conn.sortTotal') },
              { value: 'recent', label: t('conn.sortRecent') },
            ]}
          />
        </div>
      </div>

      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('conn.colStatus')}</th>
              <th>{t('conn.colApp')}</th>
              <th>{t('conn.colHost')}</th>
              <th>{t('conn.colNode')}</th>
              <th>{t('conn.colRule')}</th>
              <th className="num">{t('conn.colUp')}</th>
              <th className="num">{t('conn.colDown')}</th>
              <th className="num">{t('conn.colTotal')}</th>
              <th>{t('conn.colLastSeen')}</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 ? (
              <tr>
                <td colSpan={9} className="empty-state">{t('conn.empty')}</td>
              </tr>
            ) : (
              items.map((c) => {
                const isLive = !c.closed_at;
                const ruleText = c.rule ? `${c.rule}${c.rule_payload ? ': ' + c.rule_payload : ''}` : '—';
                const hostSub = c.destination_ip
                  ? `${c.destination_ip}:${c.destination_port}`
                  : `${(c.network || '').toUpperCase()} :${c.destination_port}`;
                return (
                  <tr key={c.id}>
                    <td>
                      <span className={isLive ? 'pill-live' : 'pill-closed'}>{isLive ? t('conn.live') : t('conn.closed')}</span>
                    </td>
                    <td>
                      <div className="cell-main" title={c.app_name}>{c.app_name}</div>
                      <div className="cell-sub mono" title={c.process_path || c.process}>{c.process || '—'}</div>
                    </td>
                    <td>
                      <div className="cell-main mono" title={c.effective_host}>{c.effective_host}</div>
                      <div className="cell-sub">{hostSub}</div>
                    </td>
                    <td>
                      <div className="cell-main" title={c.proxy_node}>{c.proxy_node}</div>
                      <div className="cell-sub">{c.proxy_group}</div>
                    </td>
                    <td>
                      <div className="cell-sub mono" title={ruleText}>{ruleText}</div>
                    </td>
                    <td className="num">{formatBytes(c.upload_bytes)}</td>
                    <td className="num">{formatBytes(c.download_bytes)}</td>
                    <td className="num"><strong>{formatBytes(c.total_bytes)}</strong></td>
                    <td className="small muted">{formatTime(c.last_seen)}</td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>

      <div className="pagination">
        <button
          type="button"
          className="btn-secondary btn-sm"
          disabled={offset <= 0}
          onClick={() => onPageChange(Math.max(0, offset - limit))}
        >
          {t('conn.prevPage')}
        </button>
        <span className="muted small">{start}–{end} / {total}</span>
        <button
          type="button"
          className="btn-secondary btn-sm"
          disabled={offset + limit >= total}
          onClick={() => onPageChange(offset + limit)}
        >
          {t('conn.nextPage')}
        </button>
      </div>
    </section>
  );
}
