import { t } from './i18n.ts'
import { useEffect, useState, type FormEvent } from 'react'
import { cleanEntryComment, entryAmount, entryDate, entryFields, entryRateNote, quickTemplates, rememberedCategory, type EntryForm } from './entryPatch'
import { useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { api } from './api'
import { initialEntryAccountID } from './defaultAccount'
import { accountLabel } from './format'
import type { KindConfig } from './Entries'
import type { AccountBalance, Entry, User } from './types'

type ModalProps = {
  config: KindConfig
  users: User[]
  categories: string[]
  entry: Entry | null
  recentEntries?: Entry[]
  today: string
  onClose: () => void
  onSaved: () => void
  onRemove: (entry: Entry) => void
}

export function EntryModal({ config, users, categories, entry, recentEntries = [], today, onClose, onSaved, onRemove }: ModalProps) {
  const dialog = useModalFocus(true, onClose)
  const [form, setForm] = useState<EntryForm & { user_id: string }>(() => (
    entry
      ? { user_id: String(entry.user_id), amount: entryAmount(entry), currency: entry.source?.currency, category: entry.category as string, date: entryDate(entry), comment: cleanEntryComment(entry.comment), account_id: entry.account_id ?? 0 }
      : { user_id: users[0] ? String(users[0].telegram_id) : '', amount: '', category: config.defaultCategory, date: today, comment: '', account_id: 0 }
  ))
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [accountOwner, setAccountOwner] = useState('')
  const [accountError, setAccountError] = useState('')
  const [saveError, setSaveError] = useState('')
  const [saving, setSaving] = useState(false)
  const [categoryTouched, setCategoryTouched] = useState(Boolean(entry))

  useEffect(() => {
    let active = true
    setAccountOwner('')
    setAccountError('')
    if (form.user_id) {
      Promise.all([
        api.accounts(form.user_id),
        entry ? Promise.resolve(undefined) : api.inputCurrency(form.user_id).catch(() => undefined),
      ]).then(([response, setting]) => {
        if (!active) return
        setAccounts(response.items)
        if (!entry) {
          setForm(previous => ({ ...previous, account_id: initialEntryAccountID(response.items, setting) }))
        }
        setAccountOwner(form.user_id)
      }).catch(() => { if (active) setAccountError(t('Не удалось загрузить счета. Закрой форму и попробуй ещё раз.')) })
    }
    return () => { active = false }
  }, [entry, form.user_id])

  const options = accounts.filter(account => !account.archived || account.id === (entry?.account_id ?? 0))
  const selectedCurrency = form.account_id === 0 ? 'RUB' : accounts.find(account => account.id === form.account_id)?.currency
  const currency = form.currency ?? selectedCurrency
  const ready = accountOwner === form.user_id && !!currency && !!selectedCurrency

  const changeAccount = (value: string) => setForm({ ...form, account_id: Number(value), currency: undefined })
  const templates = entry ? [] : quickTemplates(recentEntries, Number(form.user_id), categories)
  const rateNote = entry ? entryRateNote(entry) : ''

  const applyTemplate = (item: Entry) => {
    const accountID = options.find(account => account.id === item.account_id)?.id ?? 0
    const amount = item.source || accountID ? entryAmount(item) : String(item.amount)
    setCategoryTouched(true)
    setForm({ ...form, amount, currency: item.source?.currency, category: item.category, comment: item.comment, account_id: accountID })
  }

  const changeComment = (comment: string) => {
    const remembered = !entry && !categoryTouched ? rememberedCategory(recentEntries, Number(form.user_id), comment, categories) : null
    setForm({ ...form, comment, ...(remembered ? { category: remembered } : {}) })
  }

  const repeatToday = () => {
    if (!ready || saving || !entry) return
    const fields = entryFields({ ...form, date: today }, null, config.dateKey, currency!)
    setSaving(true)
    setSaveError('')
    config.create({ ...fields, user_id: Number(form.user_id) })
      .then(onSaved)
      .catch((cause: Error) => setSaveError(cause.message))
      .finally(() => setSaving(false))
  }

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!ready || saving) return
    const fields = entryFields(form, entry, config.dateKey, currency!)
    if (entry && Object.keys(fields).length === 0) { onSaved(); return }
    setSaving(true)
    setSaveError('')
    const request = entry
      ? config.update(entry.id, fields)
      : config.create({ ...fields, user_id: Number(form.user_id) })
    request.then(onSaved).catch((cause: Error) => setSaveError(cause.message)).finally(() => setSaving(false))
  }

  return (
    <div className="overlay">
      <form className="modal" role="dialog" aria-modal="true" aria-label={entry ? t('Изменить {one}', { one: t(config.one) }) : t(config.add)} {...dialog} onSubmit={submit}>
        <ModalHeading title={entry ? t('Изменить {one}', { one: t(config.one) }) : t(config.add)} onClose={onClose} />
        {accountError && <p className="error">{accountError}</p>}
        {saveError && <p className="error" role="alert">{saveError}</p>}
        {!ready && !accountError && <p>{t('Загрузка счетов…')}</p>}
        {templates.length > 0 && (
          <div className="quick-templates" role="group" aria-label={t('Частые операции')}>
            {templates.map(item => (
              <button key={item.id} type="button" className="text" onClick={() => applyTemplate(item)}>
                {item.comment || t(item.category)} · {entryAmount(item)}{item.source && ` ${item.source.currency}`}
              </button>
            ))}
          </div>
        )}
        {options.length > 1 && (
          <label>
            {t('Счёт')}
            <select value={form.account_id} onChange={event => changeAccount(event.target.value)}>
              {options.map(account => <option key={account.id} value={account.id}>{accountLabel(account)}</option>)}
            </select>
          </label>
        )}
        <label>
          {t('Сумма')}{currency && `, ${currency}`}
          <input
            required
            inputMode="decimal"
            data-modal-focus
            value={form.amount}
            onChange={event => setForm({ ...form, amount: event.target.value })}
            placeholder="350.00"
          />
        </label>
        {rateNote && <p className="hint">{rateNote}</p>}
        {ready && selectedCurrency !== currency && <p className="hint">{t('На счёте учитывается эквивалент в {currency} по курсу на дату операции.', { currency: selectedCurrency })}</p>}
        <label>
          {t('Категория')}
          <select value={form.category} onChange={event => { setCategoryTouched(true); setForm({ ...form, category: event.target.value }) }}>
            {categories.map(category => <option key={category} value={category}>{t(category)}</option>)}
          </select>
        </label>
        <label>
          {t('Дата')}
          <input required type="date" value={form.date} onChange={event => setForm({ ...form, date: event.target.value })} />
        </label>
        <label>
          {t('Комментарий')}
          <input value={form.comment} onChange={event => changeComment(event.target.value)} />
        </label>
        <div className="actions">
          {entry && <button className="text danger" type="button" onClick={() => onRemove(entry)}>{t('Удалить')}</button>}
          {entry && <button className="text" type="button" disabled={!ready || saving} onClick={repeatToday}>{t('Повторить сегодня')}</button>}
          <button type="submit" disabled={!ready || saving}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
        </div>
      </form>
    </div>
  )
}
