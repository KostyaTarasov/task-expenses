import { useState } from 'react'
import { formatRubles } from './format'

export function LimitEditor({ spent, limit, canEdit, onSave }: { spent: number; limit: number; canEdit: boolean; onSave: (amount: string) => Promise<void> }) {
  const [editing, setEditing] = useState(false)
  const [value, setValue] = useState('')
  const [saving, setSaving] = useState(false)
  const save = (amount: string) => {
    setSaving(true)
    onSave(amount).then(() => setEditing(false), () => undefined).finally(() => setSaving(false))
  }
  if (editing) {
    return (
      <form className="ops-limit-form" onSubmit={event => { event.preventDefault(); if (value.trim()) save(value.trim()) }}>
        <input inputMode="decimal" autoFocus placeholder="Лимит на месяц, ₽" aria-label="Лимит на месяц в рублях" value={value} onChange={event => setValue(event.target.value)} />
        <button type="submit" disabled={saving || !value.trim()}>Сохранить</button>
        {limit > 0 && <button type="button" className="text danger" disabled={saving} onClick={() => save('0')}>Убрать</button>}
        <button type="button" className="text" onClick={() => setEditing(false)}>Отмена</button>
      </form>
    )
  }
  const start = () => {
    setValue(limit ? String(limit) : '')
    setEditing(true)
  }
  if (!limit) {
    return canEdit
      ? <button className="text ops-limit-add" onClick={start}>+ Лимит на месяц в ₽</button>
      : <span className="hint">Лимит можно поставить только себе.</span>
  }
  const left = limit - spent
  return (
    <div className="ops-limit">
      <div className="ops-limit-bar" role="progressbar" aria-valuemin={0} aria-valuemax={limit} aria-valuenow={spent}>
        <span className={left < 0 ? 'over' : ''} style={{ width: `${Math.min(100, (spent / limit) * 100)}%` }} />
      </div>
      <span className={left < 0 ? 'loss' : 'hint'}>
        {left >= 0 ? `Осталось ${formatRubles(left)} из ${formatRubles(limit)}` : `Лимит ${formatRubles(limit)} превышен на ${formatRubles(-left)}`}
      </span>
      {canEdit && <button className="text" onClick={start}>Изменить</button>}
    </div>
  )
}
