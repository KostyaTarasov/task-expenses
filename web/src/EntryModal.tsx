import { useEffect, useState, type FormEvent } from 'react'
import { entryAmount, entryDate, entryFields } from './entryPatch'
import { useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { api } from './api'
import { accountLabel } from './format'
import type { KindConfig } from './Entries'
import type { AccountBalance, Entry, User } from './types'

type ModalProps = {
  config: KindConfig
  users: User[]
  categories: string[]
  entry: Entry | null
  today: string
  onClose: () => void
  onSaved: () => void
  onError: (message: string) => void
  onRemove: (entry: Entry) => void
}

export function EntryModal({ config, users, categories, entry, today, onClose, onSaved, onError, onRemove }: ModalProps) {
  const dialog = useModalFocus(true, onClose)
  const [form, setForm] = useState(() => (
    entry
      ? { user_id: String(entry.user_id), amount: entryAmount(entry), category: entry.category as string, date: entryDate(entry), comment: entry.comment, account_id: entry.account_id ?? 0 }
      : { user_id: users[0] ? String(users[0].telegram_id) : '', amount: '', category: config.defaultCategory, date: today, comment: '', account_id: 0 }
  ))
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [accountOwner, setAccountOwner] = useState('')
  const [accountError, setAccountError] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let active = true
    setAccountOwner('')
    setAccountError('')
    if (form.user_id) api.accounts(form.user_id).then(response => {
      if (active) { setAccounts(response.items); setAccountOwner(form.user_id) }
    }).catch(() => { if (active) setAccountError('Не удалось загрузить счета. Закройте форму и попробуйте ещё раз.') })
    return () => { active = false }
  }, [form.user_id])

  const options = accounts.filter(account => !account.archived || account.id === (entry?.account_id ?? 0))
  const amountAccountID = entry ? (entry.account_id ?? 0) : form.account_id
  const currency = amountAccountID === 0 ? 'RUB' : accounts.find(account => account.id === amountAccountID)?.currency
  const selectedCurrency = form.account_id === 0 ? 'RUB' : accounts.find(account => account.id === form.account_id)?.currency
  const ready = accountOwner === form.user_id && !!currency && !!selectedCurrency

  const changeAccount = (value: string) => setForm({ ...form, account_id: Number(value) })

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!ready || saving) return
    const fields = entryFields(form, entry, config.dateKey, currency!)
    if (entry && Object.keys(fields).length === 0) { onSaved(); return }
    setSaving(true)
    const request = entry
      ? config.update(entry.id, fields)
      : config.create({ ...fields, user_id: Number(form.user_id) })
    request.then(onSaved).catch((cause: Error) => onError(cause.message)).finally(() => setSaving(false))
  }

  return (
    <div className="overlay">
      <form className="modal" role="dialog" aria-modal="true" aria-label={entry ? `Изменить ${config.one}` : config.add} {...dialog} onSubmit={submit}>
        <ModalHeading title={entry ? `Изменить ${config.one}` : config.add} onClose={onClose} />
        {accountError && <p className="error">{accountError}</p>}
        {!ready && !accountError && <p>Загрузка счетов…</p>}
        <label>
          Член семьи
          <select
            required
            disabled={!!entry}
            value={form.user_id}
            onChange={event => setForm({ ...form, user_id: event.target.value, account_id: 0 })}
          >
            <option value="" disabled>Выберите</option>
            {users.map(user => (
              <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
            ))}
          </select>
        </label>
        {options.length > 1 && (
          <label>
            Счёт
            <select value={form.account_id} onChange={event => changeAccount(event.target.value)}>
              {options.map(account => <option key={account.id} value={account.id}>{accountLabel(account)}</option>)}
            </select>
          </label>
        )}
        <label>
          Сумма{currency && currency !== 'RUB' && `, ${currency}`}
          <input
            required
            inputMode="decimal"
            value={form.amount}
            onChange={event => setForm({ ...form, amount: event.target.value })}
            placeholder="350.00"
          />
        </label>
        {entry && ready && selectedCurrency !== currency && <p>Сумма указана в {currency}. При переносе на счёт в {selectedCurrency} она будет пересчитана по курсу на дату операции.</p>}
        <label>
          Категория
          <select value={form.category} onChange={event => setForm({ ...form, category: event.target.value })}>
            {categories.map(category => <option key={category}>{category}</option>)}
          </select>
        </label>
        <label>
          Дата
          <input required type="date" value={form.date} onChange={event => setForm({ ...form, date: event.target.value })} />
        </label>
        <label>
          Комментарий
          <input value={form.comment} onChange={event => setForm({ ...form, comment: event.target.value })} />
        </label>
        <div className="actions">
          {entry && <button className="text danger" type="button" onClick={() => onRemove(entry)}>Удалить</button>}
          <button type="submit" disabled={!ready || saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
        </div>
      </form>
    </div>
  )
}
