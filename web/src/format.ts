import { locale } from './i18n.ts'
import type { AccountBalance } from './types'

export const formatRubles = (value: number) => new Intl.NumberFormat(locale(), { style: 'currency', currency: 'RUB', maximumFractionDigits: 0 }).format(value)

export const currencyCodes = ['RUB', 'USD', 'EUR', 'GEL', 'KZT', 'TRY', 'AMD', 'CNY', 'AED', 'THB', 'GBP', 'JPY', 'CHF', 'ILS', 'PLN', 'CZK', 'HUF', 'RON', 'BGN', 'DKK', 'NOK', 'SEK', 'SGD', 'HKD', 'NZD', 'AUD', 'CAD', 'BRL', 'MXN', 'INR', 'IDR', 'VND', 'KRW']

const currencySymbols: Record<string, string> = {
  RUB: '₽', USD: '$', EUR: '€', GEL: '₾', KZT: '₸', TRY: '₺', AMD: '֏', CNY: '¥', AED: 'د.إ', THB: '฿', GBP: '£', JPY: '¥', CHF: '₣', ILS: '₪', PLN: 'zł', CZK: 'Kč', HUF: 'Ft', RON: 'lei', BGN: 'лв', DKK: 'kr', NOK: 'kr', SEK: 'kr', SGD: 'S$', HKD: 'HK$', NZD: 'NZ$', AUD: 'A$', CAD: 'CA$', BRL: 'R$', MXN: 'MX$', INR: '₹', IDR: 'Rp', VND: '₫', KRW: '₩',
}

export function currencySymbol(code: string) {
  return currencySymbols[code] ?? code
}

export function formatLimitMoney(value: number, currency = 'RUB') {
  const code = currency || 'RUB'
  const hasCents = Math.round(Math.abs(value) * 100) % 100 !== 0
  const digits = hasCents ? { minimumFractionDigits: 2, maximumFractionDigits: 2 } : { maximumFractionDigits: 0 }
  const symbol = currencySymbols[code]
  if (code === 'RUB' && !hasCents) return formatRubles(value)
  if (symbol) return `${new Intl.NumberFormat(locale(), digits).format(value)}\u00A0${symbol}`
  return new Intl.NumberFormat(locale(), { style: 'currency', currency: code, ...digits }).format(value)
}

export const accountLabel = (account: Pick<AccountBalance, 'name' | 'currency'>) => `${account.name} · ${account.currency}`

export function formatPrice(value: number, currency: string) {
  const abs = Math.abs(value)
  if (abs > 0 && abs < 0.0001) {
    const [mantissa, exponent] = abs.toExponential(3).split('e')
    const zeros = -Number(exponent) - 1
    if (zeros >= 4) {
      const digits = mantissa.replace('.', '').replace(/0+$/, '').padEnd(2, '0')
      const symbol = currencySymbol(currency)
      const count = String(zeros).replace(/\d/g, digit => '₀₁₂₃₄₅₆₇₈₉'[Number(digit)])
      return `${value < 0 ? '−' : ''}0,0${count}${digits}\u00A0${symbol}`
    }
  }
  const digits = abs >= 1 || !value ? { minimumFractionDigits: 2, maximumFractionDigits: 2 } : { minimumSignificantDigits: 2, maximumSignificantDigits: 3 }
  const symbol = currencySymbols[currency]
  if (symbol) return `${new Intl.NumberFormat(locale(), digits).format(value)}\u00A0${symbol}`
  return new Intl.NumberFormat(locale(), { style: 'currency', currency, ...digits }).format(value)
}

export function formatMoney(value: number, currency = 'RUB') {
  if (currency === 'USDT') return `${new Intl.NumberFormat(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value)}\u00A0USDT`
  const symbol = currencySymbols[currency]
  if (symbol) return `${new Intl.NumberFormat(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value)}\u00A0${symbol}`
  return new Intl.NumberFormat(locale(), { style: 'currency', currency }).format(value)
}
