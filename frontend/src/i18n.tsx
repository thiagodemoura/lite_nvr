import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'

import { pt, type TKey } from './i18n/pt'
import { en } from './i18n/en'

export type Language = 'pt' | 'en'

export type { TKey }

interface I18nValue {
  language: Language
  setLanguage: (language: Language) => void
  t: (key: TKey, values?: Record<string, string | number>) => string
  locale: string
}

const I18nContext = createContext<I18nValue | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [language, setLanguageState] = useState<Language>(() =>
    localStorage.getItem('litenvr-language') === 'en' ? 'en' : 'pt',
  )

  const setLanguage = (next: Language) => {
    localStorage.setItem('litenvr-language', next)
    setLanguageState(next)
  }

  useEffect(() => {
    document.documentElement.lang = language === 'en' ? 'en' : 'pt-BR'
  }, [language])

  const value = useMemo<I18nValue>(() => ({
    language,
    setLanguage,
    locale: language === 'en' ? 'en-US' : 'pt-BR',
    t: (key, values = {}) => {
      const translated = language === 'en' ? en[key] : pt[key]
      return translated.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? `{${key}}`))
    },
  }), [language])

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n() {
  const context = useContext(I18nContext)
  if (!context) throw new Error('useI18n must be used within I18nProvider')
  return context
}
