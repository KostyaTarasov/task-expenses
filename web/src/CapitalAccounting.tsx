import { useEffect, useState, type FormEvent } from 'react'
import { api } from './api'
import { formatMoney } from './Entries'
import { useRequestGuard } from './useRequestGuard'
import type { NetWorth, Opening, User } from './types'

type Props = {
  worth: NetWorth
  userID: string
  users: User[]
  today: string
  onRefresh: () => void
  onError: (message: string) => void
}

export function CapitalAccounting({ worth, userID, users, today, onRefresh, onError }: Props) {
  const [openingVisible, setOpeningVisible] = useState(false)
  return (
    <details className="capital-accounting">
      <summary>Учёт и стартовые накопления</summary>
      <div className="table-wrap breakdown">
        <table>
          <tbody>
            <tr><td>Стартовые деньги на руках (с новыми деньгами на других счетах)</td><td>{formatMoney(worth.opening_cash)}</td></tr>
            <tr><td>Доходы за всё время</td><td>{formatMoney(worth.income_amount)}</td></tr>
            <tr><td>Расходы за всё время</td><td>− {formatMoney(worth.expense_amount)}</td></tr>
            <tr><td>Вложено в крипту и акции (в рублях на день покупки)</td><td>− {formatMoney(worth.invested_in_assets)}</td></tr>
            {worth.assets_sold > 0 && <tr><td>Получено от продажи крипты и акций</td><td>+ {formatMoney(worth.assets_sold)}</td></tr>}
            <tr><td>Вложено во вклады</td><td>− {formatMoney(worth.invested_in_deposits)}</td></tr>
            {worth.deposit_returned > 0 && <tr><td>Возвращено со вкладов: снятия и тело при закрытии</td><td>+ {formatMoney(worth.deposit_returned)}</td></tr>}
            <tr><td>Выплачено процентов и получено при закрытии вкладов</td><td>+ {formatMoney(worth.deposit_paid_out)}</td></tr>
            {worth.debts_cash_shift !== 0 && (
              <tr>
                <td>Отдано и получено в долг с начала учёта</td>
                <td>{worth.debts_cash_shift > 0 ? '+' : '−'} {formatMoney(Math.abs(worth.debts_cash_shift))}</td>
              </tr>
            )}
            {Math.abs(worth.revaluation) >= 1 && (
              <tr>
                <td>Переоценка валютных счетов к курсу ЦБ на сегодня</td>
                <td>{worth.revaluation > 0 ? '+' : '−'} {formatMoney(Math.abs(worth.revaluation))}</td>
              </tr>
            )}
            {worth.debts_owed_to_me !== 0 && <tr><td>Мне должны</td><td>+ {formatMoney(worth.debts_owed_to_me)}</td></tr>}
            {worth.debts_i_owe !== 0 && <tr><td>Мои долги</td><td>− {formatMoney(worth.debts_i_owe)}</td></tr>}
          </tbody>
        </table>
      </div>
      <details className="capital-opening" onToggle={event => setOpeningVisible(event.currentTarget.open)}>
        <summary>Стартовые накопления</summary>
        {openingVisible && <OpeningEditor userID={userID || (users.length === 1 ? String(users[0].telegram_id) : '')} users={users} today={today} onSaved={onRefresh} onError={onError} />}
      </details>
    </details>
  )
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
      <p className="hint">
        Деньги на картах и наличные, которые были к началу учёта, — они не считаются доходом месяца. Если часть из них
        лежит на отдельном счёте (например, в лари), добавьте его в разделе «Счета»: остаток перенесётся с основного
        счёта и не задвоится. Вклады и
        крипту, которые уже были, добавьте как обычно, но с их настоящей датой до начала учёта: тогда они войдут в
        капитал, но не будут вычитаться из денег на руках и не попадут во «вложено» за месяц.
      </p>
      {userID ? (
        <form className="filters" onSubmit={submit}>
          <label>
            Деньги на руках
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
    </section>
  )
}
