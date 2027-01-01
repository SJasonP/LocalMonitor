import { useMemo, useState } from 'react';
import { formatTokens, formatUSD, type AIHeatmapDay } from '../api';
import { useI18n } from '../i18n';

interface ActivityHeatmapProps {
  days: AIHeatmapDay[];
}

const MONTHS_EN = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

interface GridCell {
  date: string;
  cost: number;
  tokens: number;
  turns: number;
  level: 0 | 1 | 2 | 3 | 4;
  placeholder?: boolean;
}

function parseLocalDate(iso: string): Date {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(y, (m || 1) - 1, d || 1);
}

function computeLevel(val: number, thresholds: [number, number, number]): 0 | 1 | 2 | 3 | 4 {
  if (val <= 0) return 0;
  if (val <= thresholds[0]) return 1;
  if (val <= thresholds[1]) return 2;
  if (val <= thresholds[2]) return 3;
  return 4;
}

export function ActivityHeatmap({ days }: ActivityHeatmapProps) {
  const { lang, t } = useI18n();
  const [hover, setHover] = useState<{ cell: GridCell; x: number; y: number } | null>(null);

  const { weeks, monthHeaders, totals, startLabel, endLabel } = useMemo(() => {
    if (!days.length) {
      return {
        weeks: [] as GridCell[][],
        monthHeaders: [] as Array<{ col: number; label: string }>,
        totals: { tokens: 0, turns: 0, cost: 0 },
        startLabel: '',
        endLabel: '',
      };
    }

    // Use quantile thresholds over non-zero days so outliers do not wash out normal active days.
    const nonZero = days
      .map((d) => (d.cost_usd > 0 ? d.cost_usd : d.total_tokens > 0 ? 0.0001 : 0))
      .filter((v) => v > 0)
      .sort((a, b) => a - b);

    const q = (p: number) =>
      nonZero.length > 0 ? nonZero[Math.min(nonZero.length - 1, Math.floor(nonZero.length * p))] : 0;
    const thresholds: [number, number, number] = [q(0.25), q(0.55), q(0.82)];

    let sumTokens = 0;
    let sumTurns = 0;
    let sumCost = 0;
    for (const d of days) {
      sumTokens += d.total_tokens;
      sumTurns += d.turns;
      sumCost += d.cost_usd;
    }

    // Align first column to Monday (0 = Mon ... 6 = Sun).
    const firstDate = parseLocalDate(days[0].date);
    const leadingPad = (firstDate.getDay() + 6) % 7;

    const flat: GridCell[] = [];
    for (let i = 0; i < leadingPad; i++) {
      flat.push({ date: '', cost: 0, tokens: 0, turns: 0, level: 0, placeholder: true });
    }
    for (const d of days) {
      const metric = d.cost_usd > 0 ? d.cost_usd : d.total_tokens > 0 ? 0.0001 : 0;
      flat.push({
        date: d.date,
        cost: d.cost_usd,
        tokens: d.total_tokens,
        turns: d.turns,
        level: computeLevel(metric, thresholds),
      });
    }
    while (flat.length % 7 !== 0) {
      flat.push({ date: '', cost: 0, tokens: 0, turns: 0, level: 0, placeholder: true });
    }

    const cols: GridCell[][] = [];
    for (let i = 0; i < flat.length; i += 7) {
      cols.push(flat.slice(i, i + 7));
    }

    const headers: Array<{ col: number; label: string }> = [];
    let lastMonth = -1;
    cols.forEach((week, colIdx) => {
      const firstReal = week.find((c) => !c.placeholder);
      if (!firstReal) return;
      const dt = parseLocalDate(firstReal.date);
      const m = dt.getMonth();
      if (m !== lastMonth) {
        if (headers.length === 0 || colIdx - headers[headers.length - 1].col >= 3) {
          headers.push({
            col: colIdx,
            label: lang === 'zh-CN' ? `${m + 1}月` : MONTHS_EN[m],
          });
        }
        lastMonth = m;
      }
    });

    return {
      weeks: cols,
      monthHeaders: headers,
      totals: { tokens: sumTokens, turns: sumTurns, cost: sumCost },
      startLabel: days[0].date,
      endLabel: days[days.length - 1].date,
    };
  }, [days, lang]);

  if (!weeks.length) {
    return <div className="empty-state">{t('ai.heatmapEmpty')}</div>;
  }

  const weekdayLabels =
    lang === 'zh-CN'
      ? ['周一', '', '周三', '', '周五', '', '周日']
      : ['Mon', '', 'Wed', '', 'Fri', '', 'Sun'];

  return (
    <div className="hm-wrap">
      <div className="hm-summary">
        <span className="hm-range">
          {startLabel} – {endLabel}
        </span>
        <span className="muted small">
          {formatTokens(totals.tokens)} Tokens · {totals.turns.toLocaleString()} {t('ai.turnsUnit')} · {formatUSD(totals.cost)}
        </span>
      </div>

      <div className="hm-scroll">
        <div className="hm-board" style={{ ['--hm-cols' as string]: weeks.length }}>
          {/* Month labels row */}
          <div className="hm-corner" />
          <div className="hm-months">
            {monthHeaders.map((mh) => (
              <span
                key={`${mh.col}-${mh.label}`}
                className="hm-month-lbl"
                style={{ gridColumnStart: mh.col + 1 }}
              >
                {mh.label}
              </span>
            ))}
          </div>

          {/* Weekday labels column */}
          <div className="hm-weekdays">
            {weekdayLabels.map((lbl, idx) => (
              <span key={idx} className="hm-weekday-lbl">{lbl}</span>
            ))}
          </div>

          {/* 53 x 7 square tiles */}
          <div className="hm-grid" onMouseLeave={() => setHover(null)}>
            {weeks.map((week, wi) =>
              week.map((cell, di) =>
                cell.placeholder ? (
                  <span key={`${wi}-${di}`} className="hm-cell placeholder" />
                ) : (
                  <span
                    key={cell.date}
                    className={`hm-cell lv-${cell.level}`}
                    onMouseEnter={(e) => {
                      const rect = e.currentTarget.getBoundingClientRect();
                      setHover({ cell, x: rect.left + rect.width / 2, y: rect.top });
                    }}
                  />
                ),
              ),
            )}
          </div>
        </div>
      </div>

      <div className="hm-footer">
        <span className="muted small">{t('ai.heatmapSub')}</span>
        <div className="hm-legend">
          <span className="muted small">{t('ai.heatmapLess')}</span>
          <span className="hm-cell lv-0" />
          <span className="hm-cell lv-1" />
          <span className="hm-cell lv-2" />
          <span className="hm-cell lv-3" />
          <span className="hm-cell lv-4" />
          <span className="muted small">{t('ai.heatmapMore')}</span>
        </div>
      </div>

      {hover && (
        <div
          className="hm-tooltip"
          style={{ left: hover.x, top: hover.y - 10 }}
        >
          <strong>{hover.cell.date}</strong>
          <div>{t('ai.colCost')}: {formatUSD(hover.cell.cost)}</div>
          <div>{t('ai.kpiTokens')}: {formatTokens(hover.cell.tokens)}</div>
          <div>{t('ai.colTurns')}: {hover.cell.turns}</div>
        </div>
      )}
    </div>
  );
}
