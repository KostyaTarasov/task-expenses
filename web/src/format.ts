import type { AccountBalance } from './types'

const rubles = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB', maximumFractionDigits: 0 })
export const formatRubles = (value: number) => rubles.format(value)

export const currencyCodes = ['RUB', 'USD', 'EUR', 'GEL', 'KZT', 'TRY', 'AMD', 'CNY', 'AED', 'THB']

export function formatWholeMoney(value: number, currency: string) {
  return currency === 'RUB' ? formatRubles(value) : new Intl.NumberFormat('ru-RU', { style: 'currency', currency, maximumFractionDigits: 0 }).format(value)
}

export const accountLabel = (account: Pick<AccountBalance, 'name' | 'currency'>) => `${account.name} · ${account.currency}`

export function formatPrice(value: number, currency: string) {
  const digits = Math.abs(value) >= 1 || !value ? { minimumFractionDigits: 2, maximumFractionDigits: 2 } : { minimumSignificantDigits: 2, maximumSignificantDigits: 3 }
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency, ...digits }).format(value)
}

export function formatMoney(value: number, currency = 'RUB') {
  if (currency === 'USDT') return `${new Intl.NumberFormat('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value)} USDT`
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency }).format(value)
}
