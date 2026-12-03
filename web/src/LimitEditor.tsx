import { t } from './i18n.ts'
import { useEffect, useRef, useState, type SyntheticEvent } from 'react'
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
  const liftAboveKeyboard = (event: SyntheticEvent<HTMLInputElement>) => {
    event.currentTarget.scrollIntoView({ block: 'start' })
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
        <input ref={inputRef} defaultValue={limit ? String(limit) : ''} inputMode="decimal" placeholder={t('Лимит на месяц')} aria-label={t('Лимит на месяц в {code}', { code })} onFocus={liftAboveKeyboard} onInput={liftAboveKeyboard} />
        <select aria-label={t('Валюта лимита')} value={code} onChange={event => updateCurrency({ code: event.target.value, resolved: true, touched: true })}>
          {limitCurrencyOptions(code, currencies).map(item => <option key={item} value={item}>{item}</option>)}
        </select>
        <button type="submit" disabled={saving}>{t('Сохранить')}</button>
        {limit > 0 && <button type="button" className="text danger" disabled={saving} onClick={() => save('0')}>{t('Убрать')}</button>}
        <button type="button" className="text" onClick={() => setEditing(false)}>{t('Отмена')}</button>
      </form>
    )
  }
  if (!limit) {
    return canEdit
      ? <button className="text ops-limit-add" onClick={start}>+ {t('Лимит на месяц')}</button>
      : <span className="hint">{t('Лимит можно поставить только себе.')}</span>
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
        {left >= 0 ? t('Осталось {left} из {limit}', { left: money(left), limit: money(limit) }) : t('Лимит {limit} превышен на {over}', { limit: money(limit), over: money(-left) })}
        {limitCurrency !== 'RUB' && spentRub > 0 && t(' · потрачено ≈ {amount}', { amount: formatRubles(spentRub) })}
      </span>
      {canEdit && <button className="text" onClick={start}>{t('Изменить')}</button>}
    </div>
  )
}
