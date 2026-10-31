import { useEffect, useMemo, useState } from 'react'
import { api } from './api'
import { chartDay } from './Chart'
import { formatMoney } from './Entries'
import { useRequestGuard } from './useRequestGuard'
import type { User } from './types'

type Props = { users: User[]; today: string }

type Event = {
  key: string
  date: string
  userID: number
  title: string
  note: string
  amount: string
  incoming: boolean
  late: string
}

const daysBetween = (from: string, to: string) => Math.round((chartDay(to).getTime() - chartDay(from).getTime()) / 86_400_000)

const dayLabel = (date: string) => chartDay(date).toLocaleDateString('ru-RU', { weekday: 'short', day: 'numeric', month: 'long' })

const monthLabel = (date: string) => {
  const label = chartDay(date).toLocaleDateString('ru-RU', { month: 'long', year: 'numeric' }).replace(' г.', '')
  return label.charAt(0).toUpperCase() + label.slice(1)
}

const relative = (event: Event, today: string) => {
  const days = daysBetween(today, event.date)
  if (days < 0) return `${event.late}, ${chartDay(event.date).toLocaleDateString('ru-RU')}`
  if (days === 0) return 'сегодня'
  if (days === 1) return 'завтра'
  return `через ${days} дн.`
}

export function Calendar({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  const [events, setEvents] = useState<Event[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  const beginRequest = useRequestGuard(userID)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    Promise.all([api.credits(userID), api.deposits(userID), api.debts(userID, false)])
      .then(([credits, deposits, debts]) => {
        if (!current()) return
        const list: Event[] = []
        for (const credit of credits.items) {
          if (!credit.active) continue
          list.push({
            key: `credit-${credit.user_id}-${credit.id}`, date: credit.next_due_at, userID: credit.user_id,
            title: `Кредит «${credit.name}»`, note: `платёж ${credit.due_day}-го числа каждого месяца`,
            amount: formatMoney(credit.amount), incoming: false, late: 'просрочено',
          })
        }
        for (const deposit of deposits.items) {
          if (deposit.closed_at) continue
          const bank = deposit.bank || 'Вклад'
          if (deposit.maturity_at) {
            list.push({
              key: `maturity-${deposit.id}`, date: deposit.maturity_at, userID: deposit.user_id,
              title: `Окончание вклада: ${bank}`, note: 'сумма вклада без процентов',
              amount: formatMoney(deposit.balance, deposit.currency), incoming: true, late: 'срок истёк — можно забрать',
            })
          }
          if (deposit.next_payout_at && deposit.next_payout_at !== deposit.maturity_at) {
            list.push({
              key: `payout-${deposit.id}`, date: deposit.next_payout_at, userID: deposit.user_id,
              title: `Проценты по вкладу: ${bank}`, note: 'выплата процентов',
              amount: '', incoming: true, late: 'выплата была',
            })
          }
        }
        for (const debt of debts.items) {
          if (!debt.due_at || debt.status === 'rejected' || debt.remaining <= 0) continue
          const incoming = debt.direction === 'owed_to_me'
          list.push({
            key: `debt-${debt.user_id}-${debt.id}`, date: debt.due_at, userID: debt.user_id,
            title: incoming ? `Вам вернёт: ${debt.counterparty}` : `Вернуть долг: ${debt.counterparty}`,
            note: debt.comment, amount: formatMoney(debt.remaining, debt.currency), incoming, late: 'просрочено',
          })
        }
        list.sort((a, b) => a.date.localeCompare(b.date) || a.title.localeCompare(b.title, 'ru'))
        setEvents(list)
      })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(load, [userID])

  const family = users.length > 1 && !userID
  const overdue = events.filter(event => event.date < today)
  const months = new Map<string, Event[]>()
  for (const event of events) {
    if (event.date < today) continue
    const month = event.date.slice(0, 7)
    months.set(month, [...(months.get(month) ?? []), event])
  }

  const rows = (list: Event[]) => (
    <div className="table-wrap">
      <table className="compact wrap">
        <tbody>
          {list.map(event => (
            <tr key={event.key}>
              <td>
                <strong>{event.title}</strong>
                <small className={event.date < today ? 'sub due' : 'sub'}>{dayLabel(event.date)} · {relative(event, today)}</small>
                {event.note && <small className="sub">{event.note}</small>}
                {family && <small className="sub">{names.get(event.userID) ?? event.userID}</small>}
              </td>
              <td className="num">
                {event.amount ? <strong className={event.incoming ? 'profit' : ''}>{event.incoming ? '+' : '−'}{event.amount}</strong> : <span className="hint">—</span>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )

  return (
    <>
      <section className="filters">
        {users.length > 1 && (
          <label>
            Член семьи
            <select value={userID} onChange={event => setUserID(event.target.value)}>
              <option value="">Все</option>
              {users.map(user => (
                <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
              ))}
            </select>
          </label>
        )}
        <div className="actions push">
          <button className="text" onClick={load} disabled={loading}>Обновить</button>
        </div>
      </section>

      <p className="hint">Ближайшие платежи по кредитам, проценты и окончание вкладов, сроки возврата долгов. Календарь только показывает даты и ничего не отправляет.</p>
      {error && <p className="error">{error}</p>}
      {loading && !events.length ? <p>Загрузка…</p> : !events.length ? (
        <p className="empty">Ближайших дат нет. Здесь появятся кредиты, вклады со сроком и долги с датой возврата.</p>
      ) : (
        <>
          {overdue.length > 0 && (
            <div>
              <p className="hint group-title"><span>Требует внимания</span></p>
              {rows(overdue)}
            </div>
          )}
          {[...months].map(([month, list]) => (
            <div key={month}>
              <p className="hint group-title"><span>{monthLabel(`${month}-01`)}</span></p>
              {rows(list)}
            </div>
          ))}
        </>
      )}
    </>
  )
}
