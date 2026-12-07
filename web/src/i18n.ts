import { en } from './i18n.en.ts'

export type Language = 'ru' | 'en'

let current: Language = 'ru'

export function language(): Language {
  return current
}

export function isSpendCatHost(hostname: string): boolean {
  return hostname.toLowerCase() === 'spendcat.ward-hub.com'
}

export function setLanguage(value: string | null | undefined, hostname = typeof location === 'undefined' ? '' : location.hostname): void {
  current = isSpendCatHost(hostname) || value === 'en' ? 'en' : 'ru'
  if (typeof document !== 'undefined') document.documentElement.lang = current
}

export function t(text: string, vars?: Record<string, string | number>): string {
  const out = current === 'en' ? (en[text] ?? text) : text
  if (!vars) return out
  return out.replace(/\{(\w+)\}/g, (match, name) => (name in vars ? String(vars[name]) : match))
}

export function locale(): string {
  return current === 'en' ? 'en-US' : 'ru-RU'
}
