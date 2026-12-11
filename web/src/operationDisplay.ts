import type { Entry } from './types'

export const validDisplayCurrency = (value: string) => /^[A-Z]{3}$/.test(value)

export function originalOperationMoney(entry: Entry) {
  if (entry.display) return { amount: entry.display.original_amount, currency: entry.display.original_currency }
  if (entry.source && entry.source.amount > 0 && validDisplayCurrency(entry.source.currency)) {
    return { amount: entry.source.amount, currency: entry.source.currency }
  }
  return { amount: entry.amount, currency: 'RUB' }
}

export function displayedOperationMoney(entry: Entry, currency: string) {
  const original = originalOperationMoney(entry)
  const rubles = { amount: entry.amount, currency: 'RUB', approximate: false }
  if (currency !== 'RUB' && (entry.display || original.currency === currency)) {
    return {
      primary: { amount: entry.display?.amount ?? original.amount, currency, approximate: currency !== original.currency },
      secondary: rubles,
    }
  }
  return {
    primary: rubles,
    secondary: original.currency !== 'RUB' ? { ...original, approximate: false } : null,
  }
}
