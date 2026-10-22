import { useEffect, useMemo, useState } from 'react'
import { api } from './api'
import { formatMoney } from './Entries'
import type { Debt, DebtList, DebtStatus, User } from './types'

type Props = { users: User[]; today: string }

const statusLabels: Record<DebtStatus, string> = {
  personal: 'только у вас',
  pending: 'ждёт подтверждения',
  confirmed: 'подтверждён',
  rejected: 'отклонён',
}

export function Debts({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  const [closed, setClosed] = useState(false)
  const [list, setList] = useState<DebtList>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  useEffect(() => {
    setLoading(true)
    setError('')
    api.debts(userID, closed)
      .then(setList)
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setLoading(false))
  }, [userID, closed])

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
        <label className="check">
          <input type="checkbox" checked={closed} onChange={event => setClosed(event.target.checked)} />
          Показывать возвращённые
        </label>
      </section>

      {error && <p className="error">{error}</p>}
      {list?.warning && <p className="error">{list.warning}</p>}
      {loading && !list ? <p>Загрузка…</p> : (
        <>
          <section className="cards">
            <div className="card">
              <span>Мне должны</span>
              <strong>{formatMoney(list?.owed_to_me_rub ?? 0)}</strong>
            </div>
            <div className="card">
              <span>Мои долги</span>
              <strong className={list?.i_owe_rub ? 'loss' : ''}>{formatMoney(list?.i_owe_rub ?? 0)}</strong>
            </div>
          </section>
          {!list?.items.length ? (
            <p className="empty">Долгов нет. Напишите боту, например: «дал Васе в долг 5000 до 15 ноября».</p>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Член семьи</th>
                    <th>С кем</th>
                    <th>Кто кому</th>
                    <th>Сумма</th>
                    <th>Вернули</th>
                    <th>Остаток</th>
                    <th>В рублях</th>
                    <th>Дата</th>
                    <th>Срок</th>
                    <th>Статус</th>
                    <th>Комментарий</th>
                  </tr>
                </thead>
                <tbody>
                  {list.items.map(debt => (
                    <tr key={`${debt.user_id}-${debt.id}`}>
                      <td>{names.get(debt.user_id) ?? debt.user_id}</td>
                      <td>
                        {debt.counterparty}
                        {debt.account && debt.account !== debt.counterparty && <> <span className="tag">{debt.account}</span></>}
                      </td>
                      <td>{debt.direction === 'owed_to_me' ? 'мне должны' : 'мой долг'}</td>
                      <td>{formatMoney(debt.amount, debt.currency)}</td>
                      <td>
                        {formatMoney(debt.repaid, debt.currency)}
                        {debt.awaiting_confirmation > 0 && <small> +{formatMoney(debt.awaiting_confirmation, debt.currency)} ждёт подтверждения</small>}
                      </td>
                      <td><strong>{formatMoney(debt.remaining, debt.currency)}</strong></td>
                      <td>{debt.remaining_rub == null ? '—' : formatMoney(debt.remaining_rub)}</td>
                      <td>{debt.lent_at}</td>
                      <td className={overdue(debt, today) ? 'loss' : ''}>{debt.due_at ?? '—'}</td>
                      <td>{statusLabels[debt.status]}</td>
                      <td>{debt.comment || '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="hint">Записывать, возвращать и отправлять долги второму человеку можно в боте: раздел «🤝 Долги».</p>
        </>
      )}
    </>
  )
}

function overdue(debt: Debt, today: string) {
  return debt.due_at !== null && debt.remaining > 0 && debt.due_at < today
}
