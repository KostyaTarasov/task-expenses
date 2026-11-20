import { useEffect, useRef, useState, type FocusEvent } from 'react'
import { api } from './api'
import { formatLimitMoney, formatRubles } from './format'
import { applyLoadedInputCurrency, initialLimitCurrencyState, limitCurrencyOptions, submittedLimitCurrency, type LimitCurrencyState } from './limits'

type Props = {
  spent: number
  spentRub: number
  limit: number
  currency: string
  defaultCurrency?: string
  currencies?: string[]
  userID: string
  canEdit: boolean
  autoOpen?: boolean
  onSave: (amount: string, currency: string) => Promise<void>
}

export function LimitEditor({ spent, spentRub, limit, currency, defaultCurrency, currencies, userID, canEdit, autoOpen = false, onSave }: Props) {
  const [editing, setEditing] = useState(autoOpen)
  const [currencyState, setCurrencyState] = useState<LimitCurrencyState>(() => initialLimitCurrencyState(limit, currency, defaultCurrency, Boolean(userID)))
  const currencyRef = useRef(currencyState)
  const requestID = useRef(0)
  const inputRef = useRef<HTMLInputElement>(null)
  const [saving, setSaving] = useState(false)
  const updateCurrency = (next: LimitCurrencyState) => {
    currencyRef.current = next
    setCurrencyState(next)
  }
  const liftAboveKeyboard = (event: FocusEvent<HTMLInputElement>) => {
    const field = event.currentTarget
    if (field.getBoundingClientRect().bottom > window.innerHeight * 0.6) field.scrollIntoView({ block: 'center' })
  }
  const save = (amount: string) => {
    setSaving(true)
    onSave(amount, submittedLimitCurrency(amount, currencyRef.current)).then(() => setEditing(false), () => undefined).finally(() => setSaving(false))
  }
  const start = () => {
    const initial = initialLimitCurrencyState(limit, currency, defaultCurrency, Boolean(userID))
    const currentRequest = ++requestID.current
    if (inputRef.current) inputRef.current.value = limit ? String(limit) : ''
    updateCurrency(initial)
    setEditing(true)
    if (!initial.resolved && userID) {
      api.inputCurrency(userID).then(
        setting => {
          if (requestID.current === currentRequest) updateCurrency(applyLoadedInputCurrency(currencyRef.current, setting.currency))
        },
        () => {
          if (requestID.current === currentRequest) updateCurrency({ ...currencyRef.current, resolved: true })
        },
      )
    }
  }
  useEffect(() => {
    if (autoOpen) start()
  }, [])
  if (editing) {
    const code = currencyState.code
    return (
      <form className="ops-limit-form" onSubmit={event => { event.preventDefault(); const amount = inputRef.current?.value.trim() ?? ''; if (amount) save(amount) }}>
        <input ref={inputRef} defaultValue={limit ? String(limit) : ''} inputMode="decimal" placeholder="Лимит на месяц" aria-label={`Лимит на месяц в ${code}`} onFocus={liftAboveKeyboard} />
        <select aria-label="Валюта лимита" value={code} onChange={event => updateCurrency({ code: event.target.value, resolved: true, touched: true })}>
          {limitCurrencyOptions(code, currencies).map(item => <option key={item} value={item}>{item}</option>)}
        </select>
        <button type="submit" disabled={saving}>Сохранить</button>
        {limit > 0 && <button type="button" className="text danger" disabled={saving} onClick={() => save('0')}>Убрать</button>}
        <button type="button" className="text" onClick={() => setEditing(false)}>Отмена</button>
      </form>
    )
  }
  if (!limit) {
    return canEdit
      ? <button className="text ops-limit-add" onClick={start}>+ Лимит на месяц</button>
      : <span className="hint">Лимит можно поставить только себе.</span>
  }
  const limitCurrency = currency || 'RUB'
  const money = (amount: number) => formatLimitMoney(amount, limitCurrency)
  const left = limit - spent
  return (
    <div className="ops-limit">
      <div className="ops-limit-bar" role="progressbar" aria-valuemin={0} aria-valuemax={limit} aria-valuenow={spent}>
        <span className={left < 0 ? 'over' : ''} style={{ width: `${Math.min(100, (spent / limit) * 100)}%` }} />
      </div>
      <span className={left < 0 ? 'loss' : 'hint'}>
        {left >= 0 ? `Осталось ${money(left)} из ${money(limit)}` : `Лимит ${money(limit)} превышен на ${money(-left)}`}
        {limitCurrency !== 'RUB' && spentRub > 0 && ` · потрачено ≈ ${formatRubles(spentRub)}`}
      </span>
      {canEdit && <button className="text" onClick={start}>Изменить</button>}
    </div>
  )
}
