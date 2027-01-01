import { useEffect, useMemo, useRef, useState } from 'react';
import { CalendarClock, ChevronLeft, ChevronRight } from 'lucide-react';
import { useI18n } from '../i18n';

interface DateTimePickerProps {
  value: Date;
  onChange: (next: Date) => void;
  resetPreset?: { unixSec: number; label: string };
}

const WEEKDAYS_ZH = ['一', '二', '三', '四', '五', '六', '日'];
const WEEKDAYS_EN = ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'];
const MONTHS_EN = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const QUICK_MINUTES = [0, 5, 15, 30, 45];

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

function formatDisplay(d: Date): string {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

export function DateTimePicker({ value, onChange, resetPreset }: DateTimePickerProps) {
  const { lang, t } = useI18n();
  const [open, setOpen] = useState(false);
  const [viewYear, setViewYear] = useState(value.getFullYear());
  const [viewMonth, setViewMonth] = useState(value.getMonth());
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    setViewYear(value.getFullYear());
    setViewMonth(value.getMonth());

    const onMouseDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onMouseDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open, value]);

  const calendarCells = useMemo(() => {
    const first = new Date(viewYear, viewMonth, 1);
    const startOffset = (first.getDay() + 6) % 7;
    const startDate = new Date(viewYear, viewMonth, 1 - startOffset);
    return Array.from({ length: 42 }, (_, i) => {
      const d = new Date(startDate.getFullYear(), startDate.getMonth(), startDate.getDate() + i);
      return { date: d, inMonth: d.getMonth() === viewMonth };
    });
  }, [viewYear, viewMonth]);

  const today = new Date();
  const isSameDay = (a: Date, b: Date) =>
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate();

  const shiftMonth = (delta: number) => {
    const next = new Date(viewYear, viewMonth + delta, 1);
    setViewYear(next.getFullYear());
    setViewMonth(next.getMonth());
  };

  const setHour = (h: number) => {
    const next = new Date(value);
    next.setHours((h + 24) % 24);
    onChange(next);
  };

  const setMinute = (m: number) => {
    const next = new Date(value);
    next.setMinutes((m + 60) % 60);
    onChange(next);
  };

  const applyTomorrow4AM = () => {
    const d = new Date();
    d.setDate(d.getDate() + 1);
    d.setHours(4, 5, 0, 0);
    onChange(d);
    setOpen(false);
  };

  const weekdays = lang === 'zh-CN' ? WEEKDAYS_ZH : WEEKDAYS_EN;
  const monthHeader = lang === 'zh-CN' ? `${viewYear} 年 ${viewMonth + 1} 月` : `${MONTHS_EN[viewMonth]} ${viewYear}`;

  return (
    <div ref={rootRef} className="cselect-root full">
      <button
        type="button"
        className={`cselect-trigger full${open ? ' open' : ''}`}
        onClick={() => setOpen((v) => !v)}
      >
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <CalendarClock size={15} className="muted" />
          <span className="mono" style={{ fontSize: 13, fontWeight: 600 }}>{formatDisplay(value)}</span>
        </span>
        <span className="small muted">{t('dtp.pickTime')}</span>
      </button>

      {open && (
        <div className="dtp-popover" role="dialog" aria-label={t('dtp.dialogAria')}>
          <div className="dtp-header">
            <button type="button" className="dtp-nav-btn" aria-label={t('dtp.prevMonth')} onClick={() => shiftMonth(-1)}>
              <ChevronLeft size={14} />
            </button>
            <span>{monthHeader}</span>
            <button type="button" className="dtp-nav-btn" aria-label={t('dtp.nextMonth')} onClick={() => shiftMonth(1)}>
              <ChevronRight size={14} />
            </button>
          </div>

          <div className="dtp-grid">
            {weekdays.map((w) => (
              <div key={w} className="dtp-weekday">{w}</div>
            ))}
            {calendarCells.map((cell, i) => (
              <button
                key={i}
                type="button"
                className={`dtp-day${cell.inMonth ? '' : ' muted-day'}${isSameDay(cell.date, today) ? ' today' : ''}${isSameDay(cell.date, value) ? ' selected' : ''}`}
                onClick={() => {
                  const next = new Date(value);
                  next.setFullYear(cell.date.getFullYear(), cell.date.getMonth(), cell.date.getDate());
                  onChange(next);
                  setViewYear(cell.date.getFullYear());
                  setViewMonth(cell.date.getMonth());
                }}
              >
                {cell.date.getDate()}
              </button>
            ))}
          </div>

          <div className="dtp-time-row">
            <span className="small muted">{t('dtp.time')}</span>
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <div className="dtp-stepper">
                <button type="button" className="dtp-step-btn" onClick={() => setHour(value.getHours() - 1)}>−</button>
                <span className="dtp-time-val">{pad2(value.getHours())}</span>
                <button type="button" className="dtp-step-btn" onClick={() => setHour(value.getHours() + 1)}>+</button>
              </div>
              <span className="mono">:</span>
              <div className="dtp-stepper">
                <button type="button" className="dtp-step-btn" onClick={() => setMinute(value.getMinutes() - 1)}>−</button>
                <span className="dtp-time-val">{pad2(value.getMinutes())}</span>
                <button type="button" className="dtp-step-btn" onClick={() => setMinute(value.getMinutes() + 1)}>+</button>
              </div>
            </div>
          </div>

          <div className="dtp-chips">
            {QUICK_MINUTES.map((m) => (
              <button key={m} type="button" className="dtp-chip" onClick={() => setMinute(m)}>
                :{pad2(m)}
              </button>
            ))}
          </div>

          <div className="dtp-chips">
            <button
              type="button"
              className="dtp-chip"
              onClick={() => {
                onChange(new Date(Date.now() + 15 * 60_000));
                setOpen(false);
              }}
            >
              {t('dtp.plus15m')}
            </button>
            <button
              type="button"
              className="dtp-chip"
              onClick={() => {
                onChange(new Date(Date.now() + 60 * 60_000));
                setOpen(false);
              }}
            >
              {t('dtp.plus1h')}
            </button>
            <button type="button" className="dtp-chip" onClick={applyTomorrow4AM}>
              {t('dtp.tomorrow4am')}
            </button>
            {resetPreset && (
              <button
                type="button"
                className="dtp-chip"
                onClick={() => {
                  onChange(new Date((resetPreset.unixSec + 60) * 1000));
                  setOpen(false);
                }}
              >
                {resetPreset.label}
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
