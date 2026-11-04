import { useRequestGuard } from './useRequestGuard'
import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { api } from './api'
import { formatMoney } from './Entries'
import { chartDay, daysBetween, relativeDay } from './date'
import type { CreditResponse, User } from './types'

type Props = { users: User[]; today: string }
type CreditForm = { user_id: string; name: string; amount: string; due_day: string }

const blankForm = (userID: string): CreditForm => ({ user_id: userID, name: '', amount: '', due_day: '' })

export function Credits({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  const [items, setItems] = useState<CreditResponse[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<CreditResponse | null>(null)
  const [form, setForm] = useState<CreditForm>(() => blankForm(''))
  const [saving, setSaving] = useState(false)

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
    api.credits(userID)
      .then(response => { if (current()) setItems(response.items) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(load, [userID, today])

  const openCreate = () => {
    setEditing(null)
    setForm(blankForm(userID || String(users[0]?.telegram_id ?? '')))
    setModalOpen(true)
  }

  const openEdit = (credit: CreditResponse) => {
    setEditing(credit)
    setForm({
      user_id: String(credit.user_id),
      name: credit.name,
      amount: credit.amount.toFixed(2),
      due_day: String(credit.due_day),
    })
    setModalOpen(true)
  }

  const save = (event: FormEvent) => {
    event.preventDefault()
    const amount = form.amount.trim().replace(',', '.')
    const dueDay = Number(form.due_day)
    const owner = Number(form.user_id)
    if (!Number.isFinite(Number(amount)) || Number(amount) <= 0 || !Number.isInteger(dueDay) || dueDay < 1 || dueDay > 31) {
      setError('Укажите положительную сумму и день платежа от 1 до 31.')
      return
    }
    setSaving(true)
    setError('')
    const request = editing
      ? api.updateCredit(editing.id, owner, { name: form.name, amount, due_day: dueDay })
      : api.createCredit({ user_id: owner, name: form.name, amount, due_day: dueDay })
    request
      .then(() => {
        setEditing(null)
        setModalOpen(false)
        load()
      })
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setSaving(false))
  }

  const toggle = (credit: CreditResponse) => {
    api.updateCredit(credit.id, credit.user_id, { active: !credit.active })
      .then(load)
      .catch((cause: Error) => setError(cause.message))
  }

  const family = users.length > 1 && !userID
  const formUsers = users.length > 1 ? users : []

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
          <button onClick={openCreate} disabled={!users.length}>+ График кредита</button>
        </div>
      </section>

      <p className="hint">Напоминания приходят после 10:00 в день платежа. При подтверждении в Telegram расход записывается за эту дату. Автоматического списания и подключения к банкам нет.</p>
      {error && <p className="error">{error}</p>}
      {loading && !items.length ? <p>Загрузка…</p> : !items.length ? (
        <p className="empty">Графиков пока нет. Добавьте кредит, чтобы получать напоминания о ежемесячном платеже.</p>
      ) : (
        <div className="table-wrap">
          <table className="compact wrap">
            <tbody>
              {items.map(item => (
                <tr key={`${item.user_id}-${item.id}`}>
                  <td>
                    <strong>{item.name}</strong>
                    {family && <small className="sub">{names.get(item.user_id) ?? item.user_id}</small>}
                    <small className={`sub${item.active && daysBetween(today, item.next_due_at) <= 7 ? ' due' : ''}`}>
                      {item.active ? `Следующий платёж ${chartDay(item.next_due_at).toLocaleDateString('ru-RU')} · ${relativeDay(item.next_due_at, today)}` : `до ${item.due_day}-го числа каждого месяца`}
                    </small>
                    <div className="card-actions">
                      <button className="text" onClick={() => openEdit(item)}>Изменить</button>
                      <button className="text" onClick={() => toggle(item)}>{item.active ? 'Пауза' : 'Возобновить'}</button>
                    </div>
                  </td>
                  <td className="num">
                    <strong>{formatMoney(item.amount)}</strong>
                    <small className="sub">{item.active ? 'напоминания включены' : 'на паузе'}</small>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {modalOpen ? (
        <div className="overlay" onMouseDown={event => {
          if (event.target === event.currentTarget) setModalOpen(false)
        }}>
          <form className="modal" onSubmit={save}>
            <h2>{editing ? 'Изменить график кредита' : 'Новый график кредита'}</h2>
            {formUsers.length > 0 && (
              <label>
                Член семьи
                <select required value={form.user_id} onChange={event => setForm({ ...form, user_id: event.target.value })}>
                  <option value="">Выберите пользователя</option>
                  {formUsers.map(user => (
                    <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
                  ))}
                </select>
              </label>
            )}
            <label>
              Название
              <input required maxLength={80} autoFocus value={form.name} onChange={event => setForm({ ...form, name: event.target.value })} placeholder="Ипотека" />
            </label>
            <label>
              Ежемесячный платёж, ₽
              <input required type="number" min="0.01" step="0.01" value={form.amount} onChange={event => setForm({ ...form, amount: event.target.value })} placeholder="35000" />
            </label>
            <label>
              Платить до числа месяца
              <input required type="number" min="1" max="31" step="1" value={form.due_day} onChange={event => setForm({ ...form, due_day: event.target.value })} placeholder="15" />
            </label>
            <p className="hint">Если такого числа в месяце нет, напоминание придёт в последний день месяца.</p>
            <div className="actions">
              <button className="text" type="button" onClick={() => setModalOpen(false)}>Отмена</button>
              <button type="submit" disabled={saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
            </div>
          </form>
        </div>
      ) : null}
    </>
  )
}
