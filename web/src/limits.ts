import { t } from './i18n.ts'
import { currencyCodes, formatLimitMoney } from './format.ts'
import { validDisplayCurrency } from './operationDisplay.ts'
import type { ReportLimit } from './types'

export type LimitCurrencyState = {
  code: string
  resolved: boolean
  touched: boolean
}

export function limitCurrencyOptions(current: string, extra: string[] = []) {
  return Array.from(new Set([
    ...currencyCodes,
    ...extra.filter(validDisplayCurrency),
    ...(validDisplayCurrency(current) ? [current] : []),
  ]))
}

export function describeChipLimit(limit: Pick<ReportLimit, 'amount' | 'spent' | 'currency'> | undefined, displayCurrency: string) {
  if (!limit || limit.amount <= 0) return null
  const code = validDisplayCurrency(limit.currency) ? limit.currency : 'RUB'
  const shown = validDisplayCurrency(displayCurrency) ? displayCurrency : 'RUB'
  const over = limit.spent > limit.amount
  const text = code === shown
    ? t('из {amount}', { amount: formatLimitMoney(limit.amount, code) })
    : t('{spent} из {amount}', { spent: formatLimitMoney(limit.spent, code), amount: formatLimitMoney(limit.amount, code) })
  return { text, over }
}

export function initialLimitCurrencyState(limit: number, currency: string, defaultCurrency?: string, hasUser?: boolean): LimitCurrencyState {
  if (limit > 0 || validDisplayCurrency(currency)) {
    return { code: validDisplayCurrency(currency) ? currency : 'RUB', resolved: true, touched: false }
  }
  if (defaultCurrency && validDisplayCurrency(defaultCurrency)) {
    return { code: defaultCurrency, resolved: true, touched: false }
  }
  return { code: 'RUB', resolved: !hasUser, touched: false }
}

export function applyLoadedInputCurrency(state: LimitCurrencyState, loadedCurrency: string): LimitCurrencyState {
  if (state.touched) return { ...state, resolved: true }
  return {
    code: validDisplayCurrency(loadedCurrency) ? loadedCurrency : state.code,
    resolved: true,
    touched: false,
  }
}

export function submittedLimitCurrency(amount: string, state: LimitCurrencyState) {
  if (amount === '0' || !state.resolved) return ''
  return state.code
}
