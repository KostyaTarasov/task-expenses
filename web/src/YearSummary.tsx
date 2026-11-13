import { useEffect, useState } from 'react'
import { api } from './api'
import { capitalize, chartDay } from './date'
import { formatMoney } from './format'
import { useRequestGuard } from './useRequestGuard'
import { buildShareablePeriodCard } from './yearShareCard'
import type { MonthTotals, YearReport } from './types'

type Props = { userID: string; year: number; today: string; currency: string; active: boolean; onMonth: (month: string) => void }

const monthName = (date: string) => capitalize(chartDay(date).toLocaleDateString('ru-RU', { month: 'long' }))
const signed = (value: number, currency: string) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${formatMoney(Math.abs(value), currency)}`
const share = (part: number, whole: number) => (whole > 0 ? `${Math.round((part / whole) * 100)}%` : '')

export function YearSummary({ userID, year, today, currency, active: screenActive, onMonth }: Props) {
  const scope = `${userID}:${year}:${currency}`
  const [result, setResult] = useState<{ scope: string; report: YearReport }>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [hideAmounts, setHideAmounts] = useState(true)
  const [includeCategories, setIncludeCategories] = useState(true)
  const [includeSavingsRate, setIncludeSavingsRate] = useState(true)
  const [includePeakMonth, setIncludePeakMonth] = useState(true)
  const [copied, setCopied] = useState(false)
  const report = result?.scope === scope ? result.report : undefined
  const beginRequest = useRequestGuard(scope)

  useEffect(() => {
    if (!screenActive) return
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    api.yearReport(userID, year, currency)
      .then(response => { if (current()) setResult({ scope, report: response }) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }, [screenActive, userID, year, currency])

  if (!report || report.year !== year || report.currency !== currency) {
    if (error) return <p className="error">{error}</p>
    return loading ? <p className="hint">Загрузка итогов года…</p> : null
  }
  if (!report.income && !report.expense) return null

  const months = report.months.filter(item => item.month <= today)
  const active = months.filter(item => item.income || item.expense)
  const costliest = active.length >= 2
    ? active.reduce<MonthTotals | null>((best, item) => (!best || item.expense > best.expense ? item : best), null)
    : null
  const top = report.expenses[0]
  const facts = [
    report.income > 0 && report.saved > 0 && `Отложено ${share(report.saved, report.income)} дохода`,
    top && `Больше всего ушло на «${top.category}» — ${share(top.amount, report.expense)} трат`,
    costliest && costliest.expense > 0 && `Самый дорогой месяц — ${monthName(costliest.month).toLowerCase()}`,
  ].filter(Boolean)

  const shareCard = buildShareablePeriodCard(report, today, {
    hideAmounts,
    includeCategories,
    includeSavingsRate,
    includePeakMonth,
  })
  const hasShareContent = shareCard.lines.length > 0 || shareCard.categories.length > 0

  const copyShareCard = () => {
    if (!navigator.clipboard?.writeText) return
    navigator.clipboard.writeText(shareCard.text).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    }).catch(() => {})
  }

  return (
    <section className="ops-year-summary" aria-label={`Итоги ${year} года`}>
      {error && <p className="error">{error}</p>}
      <div className="ops-year-figures">
        <div><span>Получено за год</span><strong>{formatMoney(report.income, currency)}</strong></div>
        <div><span>Потрачено</span><strong>{formatMoney(report.expense, currency)}</strong></div>
        <div><span>Накоплено</span><strong className={report.saved < 0 ? 'loss' : 'profit'}>{signed(report.saved, currency)}</strong></div>
      </div>
      {shareCard.isNewcomer && (
        <p className="hint ops-year-facts">История за год только набирается — пока удобнее опираться на итог недели в боте или статистику за месяц.</p>
      )}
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
      <details className="ops-months ops-share-card">
        <summary>Карточка для публикации</summary>
        <div className="ops-share-body">
          <p className="hint">Без имён, счетов и реквизитов. Только ты выбираешь, какие данные попадут в карточку.</p>
          <div className="ops-share-toggles">
            <label>
              <input type="checkbox" checked={hideAmounts} onChange={event => setHideAmounts(event.target.checked)} />
              <span>Скрыть суммы (оставить только доли и проценты)</span>
            </label>
            {report.expense > 0 && (
              <label>
                <input type="checkbox" checked={includeCategories} onChange={event => setIncludeCategories(event.target.checked)} />
                <span>Топ категорий расходов</span>
              </label>
            )}
            {report.income > 0 && report.saved > 0 && (
              <label>
                <input type="checkbox" checked={includeSavingsRate} onChange={event => setIncludeSavingsRate(event.target.checked)} />
                <span>Доля накоплений от дохода</span>
              </label>
            )}
            {costliest && costliest.expense > 0 && (
              <label>
                <input type="checkbox" checked={includePeakMonth} onChange={event => setIncludePeakMonth(event.target.checked)} />
                <span>Самый затратный месяц</span>
              </label>
            )}
          </div>
          <div className="ops-share-preview" role="region" aria-label="Предпросмотр карточки итогов">
            <div className="ops-share-preview-head">
              <strong>🐱 ТратКот · {shareCard.title}</strong>
              <small>{shareCard.subtitle}</small>
            </div>
            {hasShareContent ? (
              <>
                {shareCard.lines.length > 0 && (
                  <ul className="ops-share-lines">
                    {shareCard.lines.map(line => <li key={line}>{line}</li>)}
                  </ul>
                )}
                {shareCard.categories.length > 0 && (
                  <div className="ops-share-cats">
                    <span className="ops-share-cats-title">Топ категорий расходов</span>
                    {shareCard.categories.map(item => (
                      <div key={item.category} className="ops-share-cat-row">
                        <div className="ops-share-cat-meta">
                          <span>{item.label}</span>
                        </div>
                        <div className="ops-share-cat-track" aria-hidden="true">
                          <div className="ops-share-cat-fill" style={{ width: `${Math.min(100, item.sharePercent)}%` }} />
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </>
            ) : (
              <p className="hint">Отметь хотя бы один пункт выше, чтобы сформировать карточку.</p>
            )}
          </div>
          <div className="ops-share-actions">
            <button type="button" className="secondary" disabled={!hasShareContent} onClick={copyShareCard}>
              {copied ? 'Скопировано в буфер' : 'Скопировать карточку'}
            </button>
          </div>
        </div>
      </details>
    </section>
  )
}
