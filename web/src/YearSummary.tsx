import { useEffect, useState } from 'react'
import { api } from './api'
import { capitalize, chartDay } from './date'
import { formatMoney } from './Entries'
import { useRequestGuard } from './useRequestGuard'
import type { MonthTotals, YearReport } from './types'

type Props = { userID: string; year: number; today: string; currency: string; onMonth: (month: string) => void }

const monthName = (date: string) => capitalize(chartDay(date).toLocaleDateString('ru-RU', { month: 'long' }))
const signed = (value: number, currency: string) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${formatMoney(Math.abs(value), currency)}`
const share = (part: number, whole: number) => (whole > 0 ? `${Math.round((part / whole) * 100)}%` : '')

export function YearSummary({ userID, year, today, currency, onMonth }: Props) {
  const [report, setReport] = useState<YearReport>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const beginRequest = useRequestGuard(`${userID}:${year}:${currency}`)

  useEffect(() => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    setReport(undefined)
    api.yearReport(userID, year, currency)
      .then(response => { if (current()) setReport(response) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }, [userID, year, currency])

  if (error) return <p className="error">{error}</p>
  if (!report || report.year !== year || report.currency !== currency) return loading ? <p className="hint">Загрузка итогов года…</p> : null
  if (!report.income && !report.expense) return null

  const months = report.months.filter(item => item.month <= today)
  const active = months.filter(item => item.income || item.expense)
  const costliest = active.reduce<MonthTotals | null>((best, item) => (!best || item.expense > best.expense ? item : best), null)
  const top = report.expenses[0]
  const facts = [
    report.income > 0 && report.saved > 0 && `Отложено ${share(report.saved, report.income)} дохода`,
    top && `Больше всего ушло на «${top.category}» — ${share(top.amount, report.expense)} трат`,
    costliest && costliest.expense > 0 && `Самый дорогой месяц — ${monthName(costliest.month).toLowerCase()}`,
  ].filter(Boolean)

  return (
    <section className="ops-year-summary" aria-label={`Итоги ${year} года`}>
      <div className="ops-year-figures">
        <div><span>Получено за год</span><strong>{formatMoney(report.income, currency)}</strong></div>
        <div><span>Потрачено</span><strong>{formatMoney(report.expense, currency)}</strong></div>
        <div><span>Накоплено</span><strong className={report.saved < 0 ? 'loss' : 'profit'}>{signed(report.saved, currency)}</strong></div>
      </div>
      {facts.length > 0 && <p className="hint ops-year-facts">{facts.join(' · ')}</p>}
      <details className="ops-months">
        <summary>По месяцам</summary>
        <div className="ops-month-list">
          {months.map(item => (
            <button type="button" key={item.month} onClick={() => onMonth(item.month)}>
              <span><strong>{monthName(item.month)}</strong><small>Получено {formatMoney(item.income, currency)} · потрачено {formatMoney(item.expense, currency)}</small></span>
              <span className={item.saved < 0 ? 'loss' : 'profit'}><small>Накоплено</small><strong>{signed(item.saved, currency)}</strong></span>
              <span aria-hidden="true">›</span>
            </button>
          ))}
        </div>
      </details>
    </section>
  )
}
