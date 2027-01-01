import { formatBytes, formatTime, type ConnectionRow } from '../api';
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
  const start = total === 0 ? 0 : offset + 1;
  const end = Math.min(total, offset + items.length);

  return (
    <section className="card" aria-label="连接明细">
      <div className="card-head conn-head">
        <div>
          <h2>连接明细探索器</h2>
          <p className="muted small">共匹配 {total} 条连接记录</p>
        </div>
        <div className="conn-filters">
          <input
            type="search"
            className="input"
            placeholder="搜索应用、域名、规则或 IP..."
            value={search}
            onChange={(e) => onSearchChange(e.target.value)}
          />
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={activeOnly}
              onChange={(e) => onActiveOnlyChange(e.target.checked)}
            />
            <span>仅活跃</span>
          </label>
          <CustomSelect
            size="sm"
            align="right"
            ariaLabel="连接排序"
            value={sortBy}
            onChange={onSortChange}
            options={[
              { value: 'total', label: '按总流量' },
              { value: 'recent', label: '按最近活跃' },
            ]}
          />
        </div>
      </div>

      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr>
              <th>状态</th>
              <th>应用 / 进程</th>
              <th>目标域名 / IP</th>
              <th>链路节点</th>
              <th>命中规则</th>
              <th className="num">上传</th>
              <th className="num">下载</th>
              <th className="num">总计</th>
              <th>最近活跃</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 ? (
              <tr>
                <td colSpan={9} className="empty-state">暂无符合条件的连接记录</td>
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
                      <span className={isLive ? 'pill-live' : 'pill-closed'}>{isLive ? '活跃' : '已关闭'}</span>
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
          上一页
        </button>
        <span className="muted small">{start}–{end} / {total}</span>
        <button
          type="button"
          className="btn-secondary btn-sm"
          disabled={offset + limit >= total}
          onClick={() => onPageChange(offset + limit)}
        >
          下一页
        </button>
      </div>
    </section>
  );
}
