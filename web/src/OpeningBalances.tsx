import { useEffect, useState, type FormEvent } from 'react'
import { api } from './api'
import { formatMoney } from './Entries'
import { useRequestGuard } from './useRequestGuard'
import type { Opening, User } from './types'

export function OpeningBalances({ userID, users, today, onSaved, onError }: EditorProps) {
  const [open, setOpen] = useState(false)
  const owner = userID || (users.length === 1 ? String(users[0].telegram_id) : '')
  return <details className="capital-secondary account-opening" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>Стартовые накопления</summary>
    {open && <OpeningEditor userID={owner} users={users} today={today} onSaved={onSaved} onError={onError} />}
  </details>
}

type EditorProps = {
  userID: string
  users: User[]
  today: string
  onSaved: () => void
  onError: (message: string) => void
}

function OpeningEditor({ userID, users, today, onSaved, onError }: EditorProps) {
  const [openings, setOpenings] = useState<Opening[]>([])
  const [form, setForm] = useState({ cash: '', started_at: today })
  const [ready, setReady] = useState(false)
  const [saving, setSaving] = useState(false)
  const beginRequest = useRequestGuard(userID)

  useEffect(() => {
    const current = beginRequest()
    setReady(false)
    api.openings(userID)
      .then(response => {
        if (!current()) return
        setOpenings(response.items)
        const own = response.items[0]
        if (userID && own) setForm({ cash: own.cash ? String(own.cash) : '', started_at: own.started_at })
        setReady(true)
      })
      .catch((cause: Error) => { if (current()) onError(cause.message) })
  }, [beginRequest])

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!ready || saving) return
    const current = beginRequest()
    setSaving(true)
    api.setOpening(Number(userID), { cash: form.cash.trim() || '0', started_at: form.started_at })
      .then(() => { if (current()) onSaved() })
      .catch((cause: Error) => { if (current()) onError(cause.message) })
      .finally(() => { if (current()) setSaving(false) })
  }

  const name = (id: number) => users.find(user => user.telegram_id === id)?.name || String(id)

  return (
    <section className="opening">
      {userID ? (
        <form className="filters" onSubmit={submit}>
          <label>
            Деньги на руках к началу учёта
            <input inputMode="decimal" placeholder="1000000" disabled={!ready || saving} value={form.cash} onChange={event => setForm({ ...form, cash: event.target.value })} />
          </label>
          <label>
            Начало учёта
            <input type="date" required max={today} disabled={!ready || saving} value={form.started_at} onChange={event => setForm({ ...form, started_at: event.target.value })} />
          </label>
          <div className="actions push">
            <button type="submit" disabled={!ready || saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
          </div>
        </form>
      ) : (
        <div className="table-wrap breakdown">
          <table>
            <tbody>
              {openings.map(opening => (
                <tr key={opening.user_id}>
                  <td>{name(opening.user_id)}, учёт с {opening.started_at}</td>
                  <td>{formatMoney(opening.cash)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="hint pad">Чтобы изменить сумму, выберите члена семьи вверху.</p>
        </div>
      )}
      <details className="capital-secondary opening-help">
        <summary>Как учитываются стартовые деньги</summary>
        <p className="hint">
          Деньги на картах и наличные, которые были к началу учёта, — они не считаются доходом месяца. Если часть из них
          лежит на отдельном счёте (например, в лари), добавьте его в разделе «Счета»: остаток перенесётся с основного
          счёта и не задвоится. Вклады и
          крипту, которые уже были, добавьте как обычно, но с их настоящей датой до начала учёта: тогда они войдут в
          капитал, но не будут вычитаться из денег на руках и не попадут во «вложено» за месяц.
        </p>
      </details>
    </section>
  )
}
