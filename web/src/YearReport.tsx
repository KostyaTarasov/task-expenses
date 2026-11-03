import { useEffect, useState } from 'react'
import { api } from './api'
import { chartDay } from './Chart'
import { formatMoney } from './Entries'
import { useRequestGuard } from './useRequestGuard'
import type { CategoryAmount, MonthTotals, User, YearReport as Report } from './types'

type Props = { users: User[]; today: string }

const capitalize = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

const monthName = (date: string) => capitalize(chartDay(date).toLocaleDateString('ru-RU', { month: 'long' }))

const signed = (value: number) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${formatMoney(Math.abs(value))}`

const share = (part: number, whole: number) => (whole > 0 ? `${Math.round((part / whole) * 100)}%` : '')

function Categories({ title, items, total }: { title: string; items: CategoryAmount[]; total: number }) {
  if (!items.length) return null
  return (
    <div>
      <p className="hint group-title"><span>{title}</span><span>{formatMoney(total)}</span></p>
      <div className="table-wrap">
        <table className="compact wrap">
          <tbody>
            {items.map(item => (
              <tr key={item.category}>
                <td>
                  <strong>{capitalize(item.category)}</strong>
                  <small className="sub">{share(item.amount, total)}</small>
                </td>
                <td className="num"><strong>{formatMoney(item.amount)}</strong></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

function YearCard({ report, months }: { report: Report; months: MonthTotals[] }) {
  const active = months.filter(item => item.income || item.expense)
  const costliest = active.reduce<MonthTotals | null>((best, item) => (!best || item.expense > best.expense ? item : best), null)
  const top = report.expenses[0]
  const facts = [
    report.income > 0 && report.saved > 0 && `Отложено ${share(report.saved, report.income)} дохода`,
    top && `Больше всего ушло на «${top.category}» — ${formatMoney(top.amount)}, ${share(top.amount, report.expense)} трат`,
    costliest && costliest.expense > 0 && `Самый дорогой месяц — ${monthName(costliest.month).toLowerCase()}: ${formatMoney(costliest.expense)}`,
    active.length > 0 && report.expense > 0 && `В среднем ${formatMoney(report.expense / active.length)} трат в месяц с записями`,
  ].filter(Boolean)
  return (
    <div className="total-card year-card">
      <span>Мой {report.year} год</span>
      <strong>{signed(report.saved)}</strong>
      <span>накоплено: получено {formatMoney(report.income)}, потрачено {formatMoney(report.expense)}</span>
      {facts.length > 0 && <ul>{facts.map(fact => <li key={String(fact)}>{fact}</li>)}</ul>}
    </div>
  )
}

export function YearReport({ users, today }: Props) {
  const currentYear = Number(today.slice(0, 4))
  const [year, setYear] = useState(currentYear)
  const [userID, setUserID] = useState('')
  const [report, setReport] = useState<Report | null>(null)
  const [month, setMonth] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const beginRequest = useRequestGuard(`${userID}:${year}`)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    setMonth('')
    api.yearReport(userID, year)
      .then(response => { if (current()) setReport(response) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(load, [userID, year])

  const shown = report && report.year === year ? report : null
  const months = shown ? shown.months.filter(item => item.month <= today) : []
  const selected = shown?.months.find(item => item.month === month)
  const period = selected ? `${monthName(selected.month)} ${year}` : `${year} год`

  return (
    <>
      <section className="filters">
        {users.length > 1 && (
          <label>
            Член семьи
            <select value={userID} onChange={event => setUserID(event.target.value)}>
              <option value="">Вся семья</option>
              {users.map(user => (
                <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
              ))}
            </select>
          </label>
        )}
        <label>
          Год
          <select value={year} onChange={event => setYear(Number(event.target.value))}>
            {Array.from({ length: 10 }, (_, index) => currentYear - index).map(item => (
              <option key={item} value={item}>{item}</option>
            ))}
          </select>
        </label>
        <div className="actions push">
          <button className="text" onClick={load} disabled={loading}>Обновить</button>
        </div>
      </section>

      {error && <p className="error">{error}</p>}
      {!shown ? (loading && <p>Загрузка…</p>) : !shown.income && !shown.expense ? (
        <p className="empty">За {year} год записей нет.</p>
      ) : (
        <>
          <YearCard report={shown} months={months} />

          <h2 className="section-title">По месяцам</h2>
          <p className="hint">Нажмите на месяц, чтобы увидеть его категории. Суммы совпадают с «Бюджетом за месяц» на вкладке «Обзор».</p>
          <div className="table-wrap">
            <table className="compact wrap">
              <tbody>
                {months.map(item => (
                  <tr
                    key={item.month}
                    className={item.month === month ? 'clickable selected' : 'clickable'}
                    aria-selected={item.month === month}
                    onClick={() => {
                      setMonth(item.month === month ? '' : item.month)
                      if (item.month !== month) requestAnimationFrame(() => document.getElementById('year-period')?.scrollIntoView({ behavior: 'smooth' }))
                    }}
                  >
                    <td>
                      <strong>{monthName(item.month)}</strong>
                      <small className="sub">получено {formatMoney(item.income)}</small>
                    </td>
                    <td className="num">
                      <strong>{item.expense ? `−${formatMoney(item.expense)}` : formatMoney(0)}</strong>
                      <small className={item.saved < 0 ? 'sub loss' : 'sub profit'}>накоплено {signed(item.saved)}</small>
                    </td>
                    <td className="chevron">›</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <h2 className="section-title" id="year-period">{period}</h2>
          {selected && <button className="text" onClick={() => setMonth('')}>← Весь {year} год</button>}
          {selected && !selected.income && !selected.expense && <p className="empty">За этот месяц записей нет.</p>}
          <Categories title="Расходы по категориям" items={selected ? selected.expenses : shown.expenses} total={selected ? selected.expense : shown.expense} />
          <Categories title="Доходы по категориям" items={selected ? selected.incomes : shown.incomes} total={selected ? selected.income : shown.income} />
        </>
      )}
    </>
  )
}
