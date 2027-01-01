import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { en, type I18nKey } from './en';
import { zh } from './zh';

export type Lang = 'en-US' | 'zh-CN';

const STORAGE_KEY = 'lm_lang';

function detectInitialLang(): Lang {
  const saved = localStorage.getItem(STORAGE_KEY);
  if (saved === 'en-US' || saved === 'zh-CN') {
    return saved;
  }
  const langs = navigator.languages && navigator.languages.length > 0
    ? navigator.languages
    : [navigator.language || ''];
  for (const raw of langs) {
    const low = String(raw || '').toLowerCase();
    if (low.startsWith('zh')) return 'zh-CN';
    if (low.startsWith('en')) return 'en-US';
  }
  return 'en-US';
}

interface I18nContextValue {
  lang: Lang;
  setLang: (next: Lang) => void;
  t: (key: I18nKey, vars?: Record<string, string | number>) => string;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLangState] = useState<Lang>(detectInitialLang);

  const setLang = (next: Lang) => {
    setLangState(next);
    localStorage.setItem(STORAGE_KEY, next);
  };

  useEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);

  const value = useMemo<I18nContextValue>(() => {
    const dict = lang === 'zh-CN' ? zh : en;
    const t = (key: I18nKey, vars?: Record<string, string | number>): string => {
      let text: string = dict[key] ?? en[key] ?? key;
      if (vars) {
        Object.entries(vars).forEach(([k, v]) => {
          text = text.replaceAll(`{${k}}`, String(v));
        });
      }
      return text;
    };
    return { lang, setLang, t };
  }, [lang]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) throw new Error('useI18n must be used within I18nProvider');
  return ctx;
}
