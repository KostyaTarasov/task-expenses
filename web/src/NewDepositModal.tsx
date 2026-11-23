import { useState, type FormEvent } from 'react'
import { handleModalBackdropMouseDown, useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { api } from './api'
import { AccountSelect } from './Accounts'
import { formatMoney } from './format'
import type { AccountBalance, Deposit } from './types'

type NewDepositModalProps = {
  owner: number
  accounts: AccountBalance[]
  today: string
  onClose: () => void
  onSaved: (message: string) => void
}

type TermUnit = 'days' | 'weeks' | 'months' | 'years'

export function NewDepositModal({ owner: userID, accounts, today, onClose, onSaved }: NewDepositModalProps) {
  const dialog = useModalFocus(true, onClose)
  const [bank, setBank] = useState('')
  const [amount, setAmount] = useState('')
  const [rate, setRate] = useState('')
  const [term, setTerm] = useState('')
  const [termUnit, setTermUnit] = useState<TermUnit>('months')
  const [payout, setPayout] = useState<Deposit['payout']>('monthly')
  const [capitalization, setCapitalization] = useState(false)
  const [date, setDate] = useState(today)
  const [accountID, setAccountID] = useState(0)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const currency = accounts.find(account => account.id === accountID && account.user_id === userID)?.currency ?? 'RUB'

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (saving) return
    const length = Number(term)
    if (term && (!Number.isSafeInteger(length) || length < 1)) {
      setError('Введите целое положительное число для срока вклада.')
      return
    }
    const termDays = term && (termUnit === 'days' || termUnit === 'weeks')
      ? length * (termUnit === 'weeks' ? 7 : 1) : undefined
    const termMonths = term && (termUnit === 'months' || termUnit === 'years')
      ? length * (termUnit === 'years' ? 12 : 1) : undefined
    setSaving(true)
    setError('')
    try {
      const deposit = await api.createDeposit({ user_id: userID, bank, principal: amount, currency, rate, opened_at: date, term_months: termMonths, term_days: termDays, payout, capitalization, account_id: accountID })
      onSaved(`Вклад «${deposit.bank || 'Вклад'}» открыт: ${formatMoney(deposit.principal, deposit.currency)} под ${rate}%.`)
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="overlay" onMouseDown={event => handleModalBackdropMouseDown(event.target, event.currentTarget, onClose)}>
      <form className="modal" role="dialog" aria-modal="true" aria-label="Новый вклад" {...dialog} onSubmit={submit}>
        <ModalHeading title="Новый вклад" onClose={onClose} />
        <label>
          Банк
          <input value={bank} placeholder="Например, Альфа-Банк" onChange={event => setBank(event.target.value)} />
        </label>
        <label>
          Сумма, {currency}
          <input required inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />
        </label>
        <label>
          Ставка, %
          <input required inputMode="decimal" value={rate} onChange={event => setRate(event.target.value)} />
        </label>
        <div className="deposit-term-fields">
          <label>
            Срок
            <input inputMode="numeric" pattern="[0-9]*" placeholder="Без срока" value={term} onChange={event => {
              if (/^[0-9]*$/.test(event.target.value)) setTerm(event.target.value)
            }} />
          </label>
          <label>
            Единица срока
            <select value={termUnit} onChange={event => setTermUnit(event.target.value as TermUnit)}>
              <option value="days">Дни</option>
              <option value="weeks">Недели</option>
              <option value="months">Месяцы</option>
              <option value="years">Годы</option>
            </select>
          </label>
        </div>
        <label>
          Выплата процентов
          <select value={payout} onChange={event => setPayout(event.target.value as Deposit['payout'])}>
            <option value="monthly">Ежемесячно</option>
            <option value="daily">Ежедневно</option>
            <option value="quarterly">Ежеквартально</option>
            <option value="yearly">Ежегодно</option>
            <option value="end">В конце срока</option>
          </select>
        </label>
        <label className="check">
          <input type="checkbox" checked={capitalization} onChange={event => setCapitalization(event.target.checked)} />
          Проценты прибавляются к вкладу
        </label>
        <label>
          Дата открытия
          <input required type="date" max={today} value={date} onChange={event => setDate(event.target.value)} />
        </label>
        <label>
          Счёт, с которого внесены деньги
          <AccountSelect accounts={accounts} userID={userID} value={accountID} onChange={setAccountID} />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="actions">
          <button type="submit" disabled={saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
        </div>
      </form>
    </div>
  )
}
