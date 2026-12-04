import { locale, t } from './i18n.ts'
import type { MonthTotals, YearReport } from './types'

export type ShareCardOptions = {
  hideAmounts: boolean
  includeCategories: boolean
  includeSavingsRate: boolean
  includePeakMonth: boolean
}

export type ShareCategoryItem = {
  category: string
  sharePercent: number
  label: string
}

export type ShareablePeriodCard = {
  title: string
  subtitle: string
  activeMonthsCount: number
  isNewcomer: boolean
  lines: string[]
  categories: ShareCategoryItem[]
  text: string
}

export function formatMonthLabel(date: string) {
  const monthIndex = Number(date.slice(5, 7)) - 1
  if (!(monthIndex >= 0 && monthIndex <= 11)) return date
  const [year, month] = date.split('-').map(Number)
  return new Date(year, month - 1, 1).toLocaleDateString(locale(), { month: 'long' })
}

function formatCardMoney(value: number, currency = 'RUB') {
  return new Intl.NumberFormat(locale(), { style: 'currency', currency }).format(value)
}

function formatSignedCardMoney(value: number, currency = 'RUB') {
  return `${value > 0 ? '+' : value < 0 ? '−' : ''}${formatCardMoney(Math.abs(value), currency)}`
}

function pluralMonths(count: number) {
  const mod100 = count % 100
  const mod10 = count % 10
  if (mod100 >= 11 && mod100 <= 14) return t('{n} месяцев учёта', { n: count })
  if (mod10 === 1) return t('{n} месяц учёта', { n: count })
  if (mod10 >= 2 && mod10 <= 4) return t('{n} месяца учёта', { n: count })
  return t('{n} месяцев учёта', { n: count })
}

export function buildShareablePeriodCard(report: YearReport, today: string, options: ShareCardOptions): ShareablePeriodCard {
  const months = report.months.filter(item => item.month <= today)
  const active = months.filter(item => item.income > 0 || item.expense > 0)
  const isNewcomer = active.length < 2
  const title = isNewcomer
    ? active.length === 1
      ? t('Первые итоги · {month}', { month: formatMonthLabel(active[0].month).toLowerCase() })
      : t('Первые итоги {year}', { year: report.year })
    : t('Итоги {year} года', { year: report.year })
  const subtitle = `${pluralMonths(active.length)} · ${options.hideAmounts ? t('без личных сумм') : report.currency}`

  const lines: string[] = []
  if (!options.hideAmounts) {
    if (report.income > 0) lines.push(t('Получено: {amount}', { amount: formatCardMoney(report.income, report.currency) }))
    if (report.expense > 0) lines.push(t('Потрачено: {amount}', { amount: formatCardMoney(report.expense, report.currency) }))
    if (report.income > 0 || report.expense > 0) lines.push(t('Накоплено: {amount}', { amount: formatSignedCardMoney(report.saved, report.currency) }))
  }
  if (options.includeSavingsRate && report.income > 0 && report.saved > 0) {
    const savedPct = Math.round((report.saved / report.income) * 100)
    if (savedPct > 0) lines.push(t('Отложено {pct}% дохода', { pct: savedPct }))
  }
  if (options.includePeakMonth && active.length >= 2) {
    const costliest = active.reduce<MonthTotals | null>((best, item) => (!best || item.expense > best.expense ? item : best), null)
    if (costliest && costliest.expense > 0) {
      if (options.hideAmounts) {
        const peakShare = report.expense > 0 ? Math.round((costliest.expense / report.expense) * 100) : 0
        lines.push(`Самый затратный месяц — ${formatMonthLabel(costliest.month).toLowerCase()}${peakShare > 0 ? ` (${peakShare}% трат периода)` : ''}`)
      } else {
        lines.push(`Самый затратный месяц — ${formatMonthLabel(costliest.month).toLowerCase()} (${formatCardMoney(costliest.expense, report.currency)})`)
      }
    }
  }

  const categories: ShareCategoryItem[] = options.includeCategories && report.expense > 0
    ? report.expenses
        .filter(item => item.amount > 0)
        .slice(0, 3)
        .map(item => {
          const sharePercent = Math.max(1, Math.round((item.amount / report.expense) * 100))
          return {
            category: item.category,
            sharePercent,
            label: options.hideAmounts
              ? `${t(item.category)} — ${sharePercent}%`
              : `${t(item.category)} — ${sharePercent}% (${formatCardMoney(item.amount, report.currency)})`,
          }
        })
    : []

  const textLines = [
    `🐱 ТратКот · ${title}`,
    subtitle,
    ...lines.map(line => `• ${line}`),
    ...(categories.length > 0 ? ['Топ категорий расходов:', ...categories.map(item => `• ${item.label}`)] : []),
  ]

  return {
    title,
    subtitle,
    activeMonthsCount: active.length,
    isNewcomer,
    lines,
    categories,
    text: textLines.join('\n'),
  }
}
