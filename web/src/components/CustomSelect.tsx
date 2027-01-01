import { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown } from 'lucide-react';

export interface SelectOption {
  value: string;
  label: string;
  description?: string;
}

interface CustomSelectProps {
  value: string;
  options: SelectOption[];
  onChange: (value: string) => void;
  placeholder?: string;
  size?: 'md' | 'sm';
  ariaLabel?: string;
  actionMode?: boolean;
  align?: 'left' | 'right';
  fullWidth?: boolean;
}

export function CustomSelect({
  value,
  options,
  onChange,
  placeholder = 'Select...',
  size = 'md',
  ariaLabel,
  actionMode = false,
  align = 'left',
  fullWidth = false,
}: CustomSelectProps) {
  const [open, setOpen] = useState(false);
  const [activeIdx, setActiveIdx] = useState(0);
  const rootRef = useRef<HTMLDivElement>(null);

  const selectedOption = options.find((o) => o.value === value);
  const triggerLabel = actionMode ? placeholder : selectedOption?.label || placeholder;

  useEffect(() => {
    if (!open) return;
    const idx = options.findIndex((o) => o.value === value);
    setActiveIdx(idx >= 0 ? idx : 0);

    const onMouseDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setActiveIdx((prev) => Math.min(options.length - 1, prev + 1));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setActiveIdx((prev) => Math.max(0, prev - 1));
      } else if (e.key === 'Enter' && options[activeIdx]) {
        e.preventDefault();
        onChange(options[activeIdx].value);
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onMouseDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open, options, value, activeIdx, onChange]);

  return (
    <div ref={rootRef} className={`cselect-root${fullWidth ? ' full' : ''}`}>
      <button
        type="button"
        className={`cselect-trigger${size === 'sm' ? ' sm' : ''}${fullWidth ? ' full' : ''}${open ? ' open' : ''}`}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <span className="cselect-label">{triggerLabel}</span>
        <ChevronDown size={size === 'sm' ? 13 : 14} className="cselect-chevron" />
      </button>

      {open && (
        <div className={`cselect-popover${align === 'right' ? ' align-right' : ''}`} role="listbox">
          {options.map((opt, idx) => {
            const isSelected = !actionMode && opt.value === value;
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={isSelected}
                className={`cselect-option${size === 'sm' ? ' sm' : ''}${isSelected ? ' selected' : ''}${idx === activeIdx ? ' active' : ''}`}
                onMouseEnter={() => setActiveIdx(idx)}
                onClick={() => {
                  onChange(opt.value);
                  setOpen(false);
                }}
              >
                <span className="cselect-option-body">
                  <span>{opt.label}</span>
                  {opt.description && <span className="cselect-option-desc">{opt.description}</span>}
                </span>
                {isSelected && <Check size={14} />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
