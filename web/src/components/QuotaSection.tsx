import { useMemo } from 'react';
import { formatBytes, formatPct, formatTime, type OverviewData } from '../api';
import { useI18n } from '../i18n';
import type { I18nKey } from '../i18n/en';
import { EChart } from './EChart';

export function QuotaSection({ data }: { data: OverviewData }) {
  const { t } = useI18n();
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
          data: [{ value: Math.min(100, quota.pct_of_target), name: t('quota.gaugeName') }],
        },
      ],
    };
  }, [quota.pace_status, quota.pct_of_target, t]);

  const fillPct = Math.max(0, Math.min(100, quota.pct_of_cap));
  const fillTone =
    quota.pace_status === 'warning'
      ? ' warning'
      : quota.pace_status === 'safe'
        ? ''
        : ' danger';
  const markerPct = quota.cap_bytes > 0 ? Math.min(100, (quota.target_bytes / quota.cap_bytes) * 100) : 90;

  let auditText = t('quota.auditWaiting');
  let auditTitle = t('quota.auditWaitingTip');
  if (audit && audit.kernel_total_bytes > 0) {
    const gapNote =
      audit.unattributed_bytes > 0 ? t('quota.auditGapNote', { val: formatBytes(audit.unattributed_bytes) }) : '';
    auditText = `${formatPct(audit.coverage_pct)}${gapNote}`;
    auditTitle = t('quota.auditTooltip', {
      kernel: formatBytes(audit.kernel_total_bytes),
      obs: formatBytes(audit.observed_total_bytes),
      gap: formatBytes(audit.unattributed_bytes),
      resets: audit.core_resets,
      gaps: audit.sampling_gaps,
    });
  } else if (audit && (audit.core_resets > 0 || audit.sampling_gaps > 0)) {
    auditText = t('quota.auditRestartOnly', { resets: audit.core_resets, gaps: audit.sampling_gaps });
    auditTitle = t('quota.auditRestartTip', { resets: audit.core_resets, gaps: audit.sampling_gaps });
  }

  const paceKey = `pace.${quota.pace_status}` as I18nKey;
  const paceLabel = t(paceKey) === paceKey ? t('pace.default') : t(paceKey);
  const rangeKey = `range.${range.key}` as I18nKey;
  const rangeLabel = t(rangeKey) === rangeKey ? range.label : t(rangeKey);

  return (
    <section className="kpi-grid" aria-label={t('quota.aria')}>
      <article className="card kpi-hero">
        <div className="card-head">
          <div>
            <span className="eyebrow">{t('quota.title', { chain: quota.target_chain, day: cycle.reset_day })}</span>
            <div className="muted small">
              {t('quota.cycleMeta', {
                start: cycle.start_date,
                end: cycle.end_date,
                elapsed: cycle.elapsed_days,
                total: cycle.total_days,
              })}
            </div>
          </div>
          <span className={`badge ${quota.pace_status}`}>{paceLabel}</span>
        </div>
        <div className="quota-body">
          <div className="gauge-box">
            <EChart option={gaugeOption} height={116} />
          </div>
          <div className="quota-stats">
            <div className="quota-primary">
              <span className="metric-xl">{formatBytes(quota.total_used_bytes)}</span>
              <span className="muted">{t('quota.targetLabel', { target: quota.target_gb, cap: quota.cap_gb })}</span>
            </div>
            <div className="dual-progress" aria-label={t('quota.progressAria')}>
              <div className="dual-progress-track">
                <div className={`dual-progress-fill${fillTone}`} style={{ width: `${fillPct.toFixed(2)}%` }} />
                <div className="dual-progress-marker" style={{ left: `${markerPct.toFixed(1)}%` }} title={t('quota.targetMarker')} />
              </div>
              <div className="dual-progress-legend">
                <span>{t('quota.remTarget', { gb: quota.target_gb, val: formatBytes(quota.remaining_target_bytes) })}</span>
                <span>{t('quota.remCap', { gb: quota.cap_gb, val: formatBytes(quota.remaining_cap_bytes) })}</span>
              </div>
            </div>
            <div className="quota-subrow">
              <span>{t('quota.tracked')} <strong>{formatBytes(quota.tracked_bytes)}</strong></span>
              {quota.offset_bytes > 0 && (
                <span>{t('quota.offset')} <strong>{formatBytes(quota.offset_bytes)}</strong></span>
              )}
            </div>
          </div>
        </div>
      </article>

      <article className="card kpi-card">
        <div className="eyebrow">{t('quota.paceTitle')}</div>
        <div className="metric-lg">{formatBytes(quota.daily_avg_bytes)}{t('quota.perDay')}</div>
        <div className="muted small">
          {t('quota.safeDaily')} <strong>{formatBytes(quota.safe_daily_budget_bytes)}{t('quota.perDay')}</strong>
        </div>
        <div className="kv-list">
          <div className="kv-row"><span>{t('quota.remDaily')}</span><strong>{formatBytes(quota.remaining_daily_budget_bytes)}{t('quota.perDay')}</strong></div>
          <div className="kv-row"><span>{t('quota.projected')}</span><strong>{formatBytes(quota.projected_cycle_bytes)}</strong></div>
          <div className="kv-row"><span>{t('quota.daysRemaining')}</span><strong>{t('quota.daysUnit', { n: cycle.days_remaining })}</strong></div>
        </div>
      </article>

      <article className="card kpi-card">
        <div className="eyebrow">{t('quota.todayTitle', { date: today.date })}</div>
        <div className="metric-lg">{formatBytes(today.total_bytes)}</div>
        <div className="updown-row">
          <span className="chip-up">↑ {formatBytes(today.upload_bytes)}</span>
          <span className="chip-down">↓ {formatBytes(today.download_bytes)}</span>
        </div>
        <div className="kv-list">
          <div className="kv-row">
            <span>{t('quota.todayTopApp')}</span>
            <strong className="truncate">
              {today.top_app ? `${today.top_app.app_name} (${formatBytes(today.top_app.total_bytes)})` : '—'}
            </strong>
          </div>
          <div className="kv-row">
            <span>{t('quota.todayTopDomain')}</span>
            <strong className="truncate mono">{today.top_domain ? today.top_domain.host : '—'}</strong>
          </div>
          <div className="kv-row"><span>{t('quota.todayConns')}</span><strong>{today.conn_count || 0}</strong></div>
        </div>
      </article>

      <article className="card kpi-card">
        <div className="eyebrow">{t('quota.rangeTitle', { label: rangeLabel })}</div>
        <div className="metric-lg">{formatBytes(rs.total_bytes)}</div>
        <div className="updown-row">
          <span className="chip-up">↑ {formatBytes(rs.upload_bytes)}</span>
          <span className="chip-down">↓ {formatBytes(rs.download_bytes)}</span>
        </div>
        <div className="kv-list">
          <div className="kv-row"><span>{t('quota.activeConns')}</span><strong>{live.active_target_conns} / {live.active_conns}</strong></div>
          <div className="kv-row"><span>{t('quota.uniqueCounts')}</span><strong>{rs.unique_apps} / {rs.unique_domains}</strong></div>
          <div className="kv-row"><span>{t('quota.auditCoverage')}</span><strong title={auditTitle}>{auditText}</strong></div>
          <div className="kv-row"><span>{t('quota.lastPoll')}</span><strong>{formatTime(live.last_poll_at)}</strong></div>
        </div>
      </article>
    </section>
  );
}
