import { useState, type FormEvent } from 'react'
import { handleModalBackdropMouseDown, useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { api } from './api'
import { AccountSelect } from './Accounts'
import { formatMoney } from './Entries'
import type { AccountBalance, User } from './types'

type PurchaseModalProps = {
  type: 'stock' | 'crypto'
  ticker?: string
  currency?: string
  owner: number
  users: User[]
  accounts: AccountBalance[]
  today: string
  onClose: () => void
  onSaved: (message: string) => void
}

export function PurchaseModal({ type, ticker: fixedTicker, currency: fixedCurrency, owner, users, accounts, today, onClose, onSaved }: PurchaseModalProps) {
  const dialog = useModalFocus(true, onClose)
  const [userID, setUserID] = useState(owner)
  const [ticker, setTicker] = useState(fixedTicker ?? '')
  const [quantity, setQuantity] = useState('')
  const [cost, setCost] = useState('')
  const [currency, setCurrency] = useState(fixedCurrency ?? (type === 'crypto' ? 'USD' : 'RUB'))
  const [date, setDate] = useState(today)
  const [fee, setFee] = useState('')
  const [accountID, setAccountID] = useState<number>()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const title = fixedTicker ? `Докупить ${fixedTicker}` : type === 'crypto' ? 'Покупка крипты' : 'Покупка акций'
  const shownAccount = accountID ?? accounts.find(account => account.user_id === userID && account.currency === currency && !account.archived)?.id ?? 0

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (saving) return
    setSaving(true)
    setError('')
    try {
      const holding = await api.createHolding({ user_id: userID, asset_type: type, ticker: ticker.trim().toUpperCase(), quantity: quantity.trim() || undefined, cost: cost.trim() || undefined, cost_currency: currency, bought_at: date, account_id: accountID, fee_percent: fee.trim() || undefined })
      onSaved(`Записана покупка ${holding.ticker}: ${holding.quantity.toLocaleString('ru-RU', { maximumFractionDigits: 8 })} шт. за ${formatMoney(holding.cost, holding.cost_currency)}.`)
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="overlay" onMouseDown={event => handleModalBackdropMouseDown(event.target, event.currentTarget, onClose)}>
      <form className="modal" role="dialog" aria-modal="true" aria-label={title} {...dialog} onSubmit={submit}>
        <ModalHeading title={title} onClose={onClose} />
        {users.length > 1 && (
          <label>
            Член семьи
            <select value={userID} onChange={event => { setUserID(Number(event.target.value)); setAccountID(undefined) }}>
              {users.map(user => <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>)}
            </select>
          </label>
        )}
        {!fixedTicker && (
          <label>
            Тикер
            <input required autoCapitalize="characters" placeholder={type === 'crypto' ? 'BTC' : 'SBER'} value={ticker} onChange={event => setTicker(event.target.value)} />
          </label>
        )}
        <label>
          Количество, шт.
          <input inputMode="decimal" placeholder="или по сумме" value={quantity} onChange={event => setQuantity(event.target.value)} />
        </label>
        <label>
          Сколько заплачено, {currency}
          <span className="actions">
            <input inputMode="decimal" placeholder="по текущей цене" value={cost} onChange={event => setCost(event.target.value)} />
            {type === 'crypto' && !fixedCurrency && (
              <select value={currency} onChange={event => { setCurrency(event.target.value); setAccountID(undefined) }}>
                <option value="USD">USD</option>
                <option value="RUB">RUB</option>
              </select>
            )}
          </span>
        </label>
        <label>
          Дата покупки
          <input required type="date" max={today} value={date} onChange={event => setDate(event.target.value)} />
        </label>
        <label>
          Комиссия брокера или биржи, %
          <input inputMode="decimal" placeholder="0" value={fee} onChange={event => setFee(event.target.value)} />
        </label>
        <label>
          Счёт, с которого заплачено
          <AccountSelect accounts={accounts} userID={userID} value={shownAccount} onChange={setAccountID} />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="actions">
          <button type="submit" disabled={saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
        </div>
      </form>
    </div>
  )
}
