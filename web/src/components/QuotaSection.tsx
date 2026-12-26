import { useMemo } from 'react';
import { formatBytes, formatPct, formatTime, type OverviewData } from '../api';
import { EChart } from './EChart';

const PACE_TEXT: Record<string, string> = {
  safe: '节奏安全',
  warning: '偏快提醒',
  danger: '可能超上限',
  over_target: '已超安全目标',
  over_cap: '已超月度上限',
};

export function QuotaSection({ data }: { data: OverviewData }) {
  const { cycle, quota, range, range_summary: rs, today, live, audit } = data;

  const gaugeOption = useMemo(() => {
    const color =
      quota.pace_status === 'warning'
        ? '#f59e0b'
        : quota.pace_status === 'safe'
          ? '#10b981'
          : '#ef4444';
    return {
      series: [
        {
          type: 'gauge',
          startAngle: 210,
          endAngle: -30,
          min: 0,
          max: 100,
          radius: '96%',
          progress: { show: true, width: 10, roundCap: true, itemStyle: { color } },
          axisLine: { roundCap: true, lineStyle: { width: 10, color: [[1, 'rgba(148,163,184,0.22)']] } },
          pointer: { show: false },
          axisTick: { show: false },
          splitLine: { show: false },
          axisLabel: { show: false },
          detail: {
            valueAnimation: true,
            offsetCenter: [0, '8%'],
            formatter: () => `${Math.min(999, quota.pct_of_target).toFixed(1)}%`,
            fontSize: 18,
            fontWeight: 700,
            color: 'inherit',
          },
          title: { show: true, offsetCenter: [0, '42%'], fontSize: 11, color: '#94a3b8' },
          data: [{ value: Math.min(100, quota.pct_of_target), name: '目标进度' }],
        },
      ],
    };
  }, [quota.pace_status, quota.pct_of_target]);

  const fillPct = Math.max(0, Math.min(100, quota.pct_of_cap));
  const fillTone =
    quota.pace_status === 'warning'
      ? ' warning'
      : quota.pace_status === 'safe'
        ? ''
        : ' danger';
  const markerPct = quota.cap_bytes > 0 ? Math.min(100, (quota.target_bytes / quota.cap_bytes) * 100) : 90;

  let auditText = '等待内核增量';
  let auditTitle = '开始采集内核全局增量后将显示覆盖率与短连接差额';
  if (audit && audit.kernel_total_bytes > 0) {
    const gapNote = audit.unattributed_bytes > 0 ? ` · 差额 ${formatBytes(audit.unattributed_bytes)}` : '';
    auditText = `${formatPct(audit.coverage_pct)}${gapNote}`;
    auditTitle = `内核总增量: ${formatBytes(audit.kernel_total_bytes)} | 已归属: ${formatBytes(audit.observed_total_bytes)} | 未归属短连接差额: ${formatBytes(audit.unattributed_bytes)} | 内核重启: ${audit.core_resets} 次 | 采样断点: ${audit.sampling_gaps} 次`;
  } else if (audit && (audit.core_resets > 0 || audit.sampling_gaps > 0)) {
    auditText = `重启 ${audit.core_resets} / 断点 ${audit.sampling_gaps}`;
    auditTitle = `内核重启: ${audit.core_resets} 次 | 采样断点: ${audit.sampling_gaps} 次`;
  }

  return (
    <section className="kpi-grid" aria-label="核心概览">
      <article className="card kpi-hero">
        <div className="card-head">
          <div>
            <span className="eyebrow">{quota.target_chain} 月度预算（每月 {cycle.reset_day} 日重置）</span>
            <div className="muted small">
              账期 {cycle.start_date} ~ {cycle.end_date} · 第 {cycle.elapsed_days} / {cycle.total_days} 天
            </div>
          </div>
          <span className={`badge ${quota.pace_status}`}>{PACE_TEXT[quota.pace_status] || '监控中'}</span>
        </div>
        <div className="quota-body">
          <div className="gauge-box">
            <EChart option={gaugeOption} height={116} />
          </div>
          <div className="quota-stats">
            <div className="quota-primary">
              <span className="metric-xl">{formatBytes(quota.total_used_bytes)}</span>
              <span className="muted">/ {quota.target_gb} GB 安全目标（总上限 {quota.cap_gb} GB）</span>
            </div>
            <div className="dual-progress" aria-label="月度配额进度">
              <div className="dual-progress-track">
                <div className={`dual-progress-fill${fillTone}`} style={{ width: `${fillPct.toFixed(2)}%` }} />
                <div className="dual-progress-marker" style={{ left: `${markerPct.toFixed(1)}%` }} title="安全目标线" />
              </div>
              <div className="dual-progress-legend">
                <span>距 {quota.target_gb} GB 目标剩 {formatBytes(quota.remaining_target_bytes)}</span>
                <span>距 {quota.cap_gb} GB 上限剩 {formatBytes(quota.remaining_cap_bytes)}</span>
              </div>
            </div>
            <div className="quota-subrow">
              <span>采集累计：<strong>{formatBytes(quota.tracked_bytes)}</strong></span>
              {quota.offset_bytes > 0 && (
                <span>初始修正：<strong>{formatBytes(quota.offset_bytes)}</strong></span>
              )}
            </div>
          </div>
        </div>
      </article>

      <article className="card kpi-card">
        <div className="eyebrow">消耗节奏与预测</div>
        <div className="metric-lg">{formatBytes(quota.daily_avg_bytes)}/天</div>
        <div className="muted small">安全日均预算：<strong>{formatBytes(quota.safe_daily_budget_bytes)}/天</strong></div>
        <div className="kv-list">
          <div className="kv-row"><span>剩余每日可用</span><strong>{formatBytes(quota.remaining_daily_budget_bytes)}/天</strong></div>
          <div className="kv-row"><span>按当前速度预测</span><strong>{formatBytes(quota.projected_cycle_bytes)}</strong></div>
          <div className="kv-row"><span>本周期剩余天数</span><strong>{cycle.days_remaining} 天</strong></div>
        </div>
      </article>

      <article className="card kpi-card">
        <div className="eyebrow">今日概览（{today.date}）</div>
        <div className="metric-lg">{formatBytes(today.total_bytes)}</div>
        <div className="updown-row">
          <span className="chip-up">↑ {formatBytes(today.upload_bytes)}</span>
          <span className="chip-down">↓ {formatBytes(today.download_bytes)}</span>
        </div>
        <div className="kv-list">
          <div className="kv-row">
            <span>今日 Top 应用</span>
            <strong className="truncate">
              {today.top_app ? `${today.top_app.app_name} (${formatBytes(today.top_app.total_bytes)})` : '—'}
            </strong>
          </div>
          <div className="kv-row">
            <span>今日 Top 域名</span>
            <strong className="truncate mono">{today.top_domain ? today.top_domain.host : '—'}</strong>
          </div>
          <div className="kv-row"><span>今日新建连接</span><strong>{today.conn_count || 0}</strong></div>
        </div>
      </article>

      <article className="card kpi-card">
        <div className="eyebrow">范围汇总 · {range.label}</div>
        <div className="metric-lg">{formatBytes(rs.total_bytes)}</div>
        <div className="updown-row">
          <span className="chip-up">↑ {formatBytes(rs.upload_bytes)}</span>
          <span className="chip-down">↓ {formatBytes(rs.download_bytes)}</span>
        </div>
        <div className="kv-list">
          <div className="kv-row"><span>当前活跃连接</span><strong>{live.active_target_conns} / {live.active_conns}</strong></div>
          <div className="kv-row"><span>涉及应用 / 域名</span><strong>{rs.unique_apps} / {rs.unique_domains}</strong></div>
          <div className="kv-row"><span>内核对账覆盖率</span><strong title={auditTitle}>{auditText}</strong></div>
          <div className="kv-row"><span>最近采集时间</span><strong>{formatTime(live.last_poll_at)}</strong></div>
        </div>
      </article>
    </section>
  );
}
