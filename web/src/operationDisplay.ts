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
  const primary = original.currency !== 'RUB'
    ? original
    : entry.display
      ? { amount: entry.display.amount, currency }
      : currency === 'RUB' ? { amount: entry.amount, currency } : original
  const secondary = original.currency !== primary.currency
    ? { ...original, approximate: false }
    : primary.currency !== 'RUB' ? { amount: entry.amount, currency: 'RUB', approximate: true } : null
  return { primary, secondary }
}
