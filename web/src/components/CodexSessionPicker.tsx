import { useEffect, useMemo, useRef, useState } from 'react';
import { ChevronDown, Search } from 'lucide-react';
import { formatRelativeTime, type CodexSession } from '../api';
import { useI18n } from '../i18n';

function dirBase(cwd: string): string {
  if (!cwd) return '';
  const cleaned = cwd.replace(/\\/g, '/').replace(/\/+$/, '');
  const parts = cleaned.split('/');
  return parts[parts.length - 1] || cwd;
}

interface CodexSessionPickerProps {
  sessions: CodexSession[];
  value: string;
  onChange: (threadId: string) => void;
}

export function CodexSessionPicker({ sessions, value, onChange }: CodexSessionPickerProps) {
  const { lang, t } = useI18n();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [previewId, setPreviewId] = useState('');
  const rootRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  const selected = useMemo(
    () => sessions.find((s) => s.id === value) || sessions[0] || null,
    [sessions, value],
  );

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return sessions;
    return sessions.filter(
      (s) =>
        (s.title || '').toLowerCase().includes(q) ||
        (s.cwd || '').toLowerCase().includes(q) ||
        s.id.toLowerCase().includes(q),
    );
  }, [sessions, search]);

  const preview = useMemo(() => {
    return (
      filtered.find((s) => s.id === previewId) ||
      filtered.find((s) => s.id === value) ||
      filtered[0] ||
      null
    );
  }, [filtered, previewId, value]);

  useEffect(() => {
    if (!open) return;
    setPreviewId(value || sessions[0]?.id || '');
    setTimeout(() => searchRef.current?.focus(), 0);

    const onMouseDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
      } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        if (!filtered.length) return;
        e.preventDefault();
        const curIdx = filtered.findIndex((s) => s.id === preview?.id);
        const nextIdx =
          e.key === 'ArrowDown'
            ? Math.min(filtered.length - 1, curIdx + 1)
            : Math.max(0, curIdx - 1);
        setPreviewId(filtered[nextIdx].id);
      } else if (e.key === 'Enter' && preview) {
        e.preventDefault();
        onChange(preview.id);
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onMouseDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open, value, sessions, filtered, preview, onChange]);

  return (
    <div ref={rootRef} className="cselect-root full">
      <button
        type="button"
        className={`cselect-trigger full${open ? ' open' : ''}`}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <div className="spicker-trigger-body">
          {selected ? (
            <>
              {selected.hit_usage_limit && <span className="spicker-limit-pill">{t('spicker.limited')}</span>}
              <span className="spicker-trigger-title">{selected.title || selected.id.slice(0, 8)}</span>
              {selected.cwd && <span className="spicker-trigger-meta">{dirBase(selected.cwd)}</span>}
              <span className="spicker-trigger-meta">{formatRelativeTime(selected.updated_at_iso, lang)}</span>
            </>
          ) : (
            <span className="muted">{t('spicker.emptyTrigger')}</span>
          )}
        </div>
        <ChevronDown size={15} className="cselect-chevron" />
      </button>

      {open && (
        <div className="spicker-popover" role="dialog" aria-label={t('spicker.dialogAria')}>
          <div className="spicker-left">
            <div className="spicker-search-wrap">
              <Search size={14} className="muted" />
              <input
                ref={searchRef}
                type="text"
                className="spicker-search-input"
                placeholder={t('spicker.searchPlaceholder')}
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
            <div className="spicker-list" role="listbox">
              {filtered.length === 0 ? (
                <div className="empty-state" style={{ padding: 20 }}>{t('spicker.noMatch')}</div>
              ) : (
                filtered.map((s) => {
                  const isSel = s.id === value;
                  const isFocused = preview?.id === s.id;
                  return (
                    <button
                      key={s.id}
                      type="button"
                      role="option"
                      aria-selected={isSel}
                      className={`spicker-item${isSel ? ' selected' : ''}${isFocused ? ' focused' : ''}`}
                      onMouseEnter={() => setPreviewId(s.id)}
                      onFocus={() => setPreviewId(s.id)}
                      onClick={() => {
                        onChange(s.id);
                        setOpen(false);
                      }}
                    >
                      <div className="spicker-item-top">
                        <span className="spicker-item-title">{s.title || s.id.slice(0, 8)}</span>
                        {s.hit_usage_limit && <span className="spicker-limit-pill">{t('spicker.limited')}</span>}
                      </div>
                      <div className="spicker-item-sub">
                        <span className="spicker-item-dir">{dirBase(s.cwd) || s.id.slice(0, 12)}</span>
                        <span style={{ flexShrink: 0 }}>{formatRelativeTime(s.updated_at_iso, lang)}</span>
                      </div>
                    </button>
                  );
                })
              )}
            </div>
          </div>

          <div className="spicker-preview">
            {preview ? (
              <>
                <div className="spicker-preview-head">
                  <div className="spicker-preview-title" title={preview.title}>
                    {preview.title || preview.id}
                  </div>
                  <div className="spicker-preview-meta">
                    <span className="mono">{preview.id.slice(0, 13)}…</span>
                    {preview.cwd && <span>{dirBase(preview.cwd)}</span>}
                    {preview.rate_limits?.primary && (
                      <span>{t('spicker.used5h', { pct: preview.rate_limits.primary.used_percent.toFixed(0) })}</span>
                    )}
                  </div>
                </div>
                <div className="spicker-messages">
                  {preview.recent_messages && preview.recent_messages.length > 0 ? (
                    preview.recent_messages.map((m, idx) => (
                      <div key={idx} className={`spicker-msg ${m.role}`}>
                        <div className="spicker-msg-head">
                          <span className="spicker-msg-role">
                            {m.role === 'user' ? t('spicker.roleUser') : t('spicker.roleAssistant')}
                          </span>
                          <span>{formatRelativeTime(m.timestamp, lang)}</span>
                        </div>
                        <div className="spicker-msg-text">{m.text}</div>
                      </div>
                    ))
                  ) : (
                    <div className="empty-state" style={{ padding: 24 }}>{t('spicker.noMsgs')}</div>
                  )}
                </div>
              </>
            ) : (
              <div className="empty-state" style={{ padding: 24 }}>{t('spicker.hoverHint')}</div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
