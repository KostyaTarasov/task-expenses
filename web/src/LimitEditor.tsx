import { useState } from 'react'
import { api } from './api'
import { currencyCodes, formatRubles, formatWholeMoney } from './format'

type Props = {
  spent: number
  spentRub: number
  limit: number
  currency: string
  userID: string
  canEdit: boolean
  onSave: (amount: string, currency: string) => Promise<void>
}

export function LimitEditor({ spent, spentRub, limit, currency, userID, canEdit, onSave }: Props) {
  const [editing, setEditing] = useState(false)
  const [value, setValue] = useState('')
  const [code, setCode] = useState(currency || 'RUB')
  const [saving, setSaving] = useState(false)
  const save = (amount: string) => {
    setSaving(true)
    onSave(amount, code).then(() => setEditing(false), () => undefined).finally(() => setSaving(false))
  }
  if (editing) {
    return (
      <form className="ops-limit-form" onSubmit={event => { event.preventDefault(); if (value.trim()) save(value.trim()) }}>
        <input inputMode="decimal" autoFocus placeholder="Лимит на месяц" aria-label={`Лимит на месяц в ${code}`} value={value} onChange={event => setValue(event.target.value)} />
        <select aria-label="Валюта лимита" value={code} onChange={event => setCode(event.target.value)}>
          {Array.from(new Set([code, ...currencyCodes])).map(item => <option key={item} value={item}>{item}</option>)}
        </select>
        <button type="submit" disabled={saving || !value.trim()}>Сохранить</button>
        {limit > 0 && <button type="button" className="text danger" disabled={saving} onClick={() => save('0')}>Убрать</button>}
        <button type="button" className="text" onClick={() => setEditing(false)}>Отмена</button>
      </form>
    )
  }
  const start = () => {
    setValue(limit ? String(limit) : '')
    setCode(currency || 'RUB')
    setEditing(true)
    if (!limit && !currency && userID) {
      api.inputCurrency(userID).then(setting => { if (setting.currency) setCode(setting.currency) }, () => undefined)
    }
  }
  if (!limit) {
    return canEdit
      ? <button className="text ops-limit-add" onClick={start}>+ Лимит на месяц</button>
      : <span className="hint">Лимит можно поставить только себе.</span>
  }
  const money = (amount: number) => formatWholeMoney(amount, currency)
  const left = limit - spent
  return (
    <div className="ops-limit">
      <div className="ops-limit-bar" role="progressbar" aria-valuemin={0} aria-valuemax={limit} aria-valuenow={spent}>
        <span className={left < 0 ? 'over' : ''} style={{ width: `${Math.min(100, (spent / limit) * 100)}%` }} />
      </div>
      <span className={left < 0 ? 'loss' : 'hint'}>
        {left >= 0 ? `Осталось ${money(left)} из ${money(limit)}` : `Лимит ${money(limit)} превышен на ${money(-left)}`}
        {currency !== 'RUB' && spentRub > 0 && ` · потрачено ≈ ${formatRubles(spentRub)}`}
      </span>
      {canEdit && <button className="text" onClick={start}>Изменить</button>}
    </div>
  )
}
