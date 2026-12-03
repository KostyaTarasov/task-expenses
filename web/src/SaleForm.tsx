import { t } from './i18n.ts'
import { useState, type FormEvent } from 'react'
import { api } from './api'
import type { Position } from './types'

export function SaleForm({ position, today, onSaved }: { position: Position; today: string; onSaved: () => void }) {
  const [quantity, setQuantity] = useState('')
  const [proceeds, setProceeds] = useState('')
  const [fee, setFee] = useState('')
  const [date, setDate] = useState(today)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await api.sellHolding({ user_id: position.user_id, asset_type: position.asset_type, ticker: position.ticker, currency: position.cost_currency, quantity, proceeds: proceeds || undefined, sold_at: date, fee_percent: fee.trim() || undefined })
      onSaved()
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="modal-fields sale-form" onSubmit={submit}>
      <p className="hint">{t('Продать')}</p>
      <label>
        {t('Сколько продано, шт.')}
        <span className="actions">
          <input required inputMode="decimal" value={quantity} onChange={event => setQuantity(event.target.value)} />
          <button className="text" type="button" onClick={() => setQuantity(position.quantity.toLocaleString('en-US', { useGrouping: false, maximumFractionDigits: 8 }))}>{t('Всё')}</button>
        </span>
      </label>
      <label>
        {t('Получено,')} {position.cost_currency}
        <input inputMode="decimal" required={date !== today} placeholder={date === today ? t('по текущей цене') : ''} value={proceeds} onChange={event => setProceeds(event.target.value)} />
      </label>
      <label>
        {t('Комиссия брокера или биржи, %')}
        <input inputMode="decimal" placeholder="0" value={fee} onChange={event => setFee(event.target.value)} />
      </label>
      <label>
        {t('Дата продажи')}
        <input required type="date" max={today} value={date} onChange={event => setDate(event.target.value)} />
      </label>
      {error && <p className="error">{error}</p>}
      <button type="submit" disabled={busy}>{t('Записать продажу')}</button>
    </form>
  )
}
