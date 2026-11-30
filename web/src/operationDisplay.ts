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
  if (currency !== 'RUB') {
    const selected = entry.display ? { amount: entry.display.amount, currency } : original
    const primary = { amount: entry.amount, currency: 'RUB' }
    const secondary = selected.currency !== primary.currency
      ? { ...selected, approximate: selected.currency !== original.currency }
      : null
    return { primary, secondary }
  }
  const primary = { amount: entry.amount, currency: 'RUB' }
  const secondary = original.currency !== 'RUB' ? { ...original, approximate: false } : null
  return { primary, secondary }
}
