import { useMemo } from 'react';
import { formatBytes, formatBytesShort, type DailySeriesData, type HourlySeriesData } from '../api';
import { useI18n } from '../i18n';
import { EChart } from './EChart';

interface TrendChartsProps {
  daily: DailySeriesData | null;
  hourly: HourlySeriesData | null;
  selectedDate: string;
  onSelectDate: (date: string) => void;
  onResetToday: () => void;
}

export function TrendCharts({ daily, hourly, selectedDate, onSelectDate, onResetToday }: TrendChartsProps) {
  const { t } = useI18n();

  const dailyOption = useMemo(() => {
    const days = daily?.days || [];
    const safeBudget = daily?.safe_daily_budget_bytes || 0;
    const labels = days.map((d) => d.date);
    return {
      grid: { top: 18, right: 16, bottom: 26, left: 52 },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: (params: Array<{ dataIndex: number }>) => {
          const idx = params?.[0]?.dataIndex;
          const d = days[idx];
          if (!d) return '';
          return `<strong>${d.date}</strong><br/>${t('trend.total')}: ${formatBytes(d.total_bytes)}<br/>${t('trend.download')}: ${formatBytes(d.download_bytes)}<br/>${t('trend.upload')}: ${formatBytes(d.upload_bytes)}<br/>${t('trend.newConns')}: ${d.conn_count}`;
        },
      },
      xAxis: {
        type: 'category',
        data: labels,
        axisLine: { lineStyle: { color: 'rgba(148,163,184,0.35)' } },
        axisLabel: {
          color: '#94a3b8',
          fontSize: 11,
          formatter: (val: string) => val.slice(5),
        },
      },
      yAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: 'rgba(148,163,184,0.16)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11, formatter: (v: number) => formatBytesShort(v) },
      },
      series: [
        {
          name: t('trend.download'),
          type: 'bar',
          stack: 'total',
          barMaxWidth: 22,
          data: days.map((d) => ({
            value: d.download_bytes,
            itemStyle: {
              color: d.date === selectedDate ? '#1d4ed8' : '#3b82f6',
              opacity: d.is_future ? 0.25 : 1,
            },
          })),
          markLine: safeBudget > 0 ? {
            symbol: 'none',
            silent: true,
            lineStyle: { type: 'dashed', color: '#10b981', width: 1.5 },
            label: { formatter: t('trend.budgetLabel', { val: formatBytesShort(safeBudget) }), position: 'insideEndTop', color: '#10b981', fontSize: 11 },
            data: [{ yAxis: safeBudget }],
          } : undefined,
        },
        {
          name: t('trend.upload'),
          type: 'bar',
          stack: 'total',
          barMaxWidth: 22,
          itemStyle: { color: '#f59e0b', borderRadius: [3, 3, 0, 0] },
          data: days.map((d) => d.upload_bytes),
        },
      ],
    };
  }, [daily, selectedDate, t]);

  const hourlyOption = useMemo(() => {
    const hours = hourly?.hours || [];
    return {
      grid: { top: 18, right: 14, bottom: 26, left: 52 },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: (params: Array<{ dataIndex: number }>) => {
          const idx = params?.[0]?.dataIndex;
          const h = hours[idx];
          if (!h) return '';
          return `<strong>${hourly?.date || ''} ${h.hour}</strong><br/>${t('trend.total')}: ${formatBytes(h.total_bytes)}<br/>${t('trend.download')}: ${formatBytes(h.download_bytes)}<br/>${t('trend.upload')}: ${formatBytes(h.upload_bytes)}<br/>${t('trend.newConns')}: ${h.conn_count}`;
        },
      },
      xAxis: {
        type: 'category',
        data: hours.map((h) => h.hour.slice(0, 2)),
        axisLine: { lineStyle: { color: 'rgba(148,163,184,0.35)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: 'rgba(148,163,184,0.16)' } },
        axisLabel: { color: '#94a3b8', fontSize: 11, formatter: (v: number) => formatBytesShort(v) },
      },
      series: [
        {
          name: t('trend.download'),
          type: 'bar',
          stack: 'total',
          barMaxWidth: 16,
          itemStyle: { color: '#3b82f6' },
          data: hours.map((h) => h.download_bytes),
        },
        {
          name: t('trend.upload'),
          type: 'bar',
          stack: 'total',
          barMaxWidth: 16,
          itemStyle: { color: '#f59e0b', borderRadius: [3, 3, 0, 0] },
          data: hours.map((h) => h.upload_bytes),
        },
      ],
    };
  }, [hourly, t]);

  return (
    <section className="charts-grid" aria-label={t('trend.aria')}>
      <article className="card chart-card">
        <div className="card-head">
          <div>
            <h2>{t('trend.dailyTitle')}</h2>
            <p className="muted small">{t('trend.dailySub')}</p>
          </div>
          <div className="legend-inline">
            <span className="legend-dot download" />{t('trend.download')}
            <span className="legend-dot upload" />{t('trend.upload')}
            <span className="legend-line" />{t('trend.budget')}
          </div>
        </div>
        <EChart option={dailyOption} height={220} onBarClick={onSelectDate} />
      </article>

      <article className="card chart-card">
        <div className="card-head">
          <div>
            <h2>{t('trend.hourlyTitle')}</h2>
            <p className="muted small">{t('trend.viewingDate')} <strong>{hourly?.date || selectedDate || '—'}</strong></p>
          </div>
          <button type="button" className="link-btn" onClick={onResetToday}>{t('trend.backToday')}</button>
        </div>
        <EChart option={hourlyOption} height={220} />
      </article>
    </section>
  );
}
