import { t } from './i18n.ts'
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
      setError(t('Введите целое положительное число для срока вклада.'))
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
      onSaved(t('Вклад «{name}» открыт: {amount} под {rate}%.', { name: deposit.bank || t('Вклад'), amount: formatMoney(deposit.principal, deposit.currency), rate }))
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="overlay" onMouseDown={event => handleModalBackdropMouseDown(event.target, event.currentTarget, onClose)}>
      <form className="modal" role="dialog" aria-modal="true" aria-label={t('Новый вклад')} {...dialog} onSubmit={submit}>
        <ModalHeading title={t('Новый вклад')} onClose={onClose} />
        <label>
          {t('Банк')}
          <input value={bank} placeholder={t('Например, Альфа-Банк')} onChange={event => setBank(event.target.value)} />
        </label>
        <label>
          {t('Сумма,')} {currency}
          <input required inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />
        </label>
        <label>
          {t('Ставка, %')}
          <input required inputMode="decimal" value={rate} onChange={event => setRate(event.target.value)} />
        </label>
        <div className="deposit-term-fields">
          <label>
            {t('Срок')}
            <input inputMode="numeric" pattern="[0-9]*" placeholder={t('Без срока')} value={term} onChange={event => {
              if (/^[0-9]*$/.test(event.target.value)) setTerm(event.target.value)
            }} />
          </label>
          <label>
            {t('Единица срока')}
            <select value={termUnit} onChange={event => setTermUnit(event.target.value as TermUnit)}>
              <option value="days">{t('Дни')}</option>
              <option value="weeks">{t('Недели')}</option>
              <option value="months">{t('Месяцы')}</option>
              <option value="years">{t('Годы')}</option>
            </select>
          </label>
        </div>
        <label>
          {t('Выплата процентов')}
          <select value={payout} onChange={event => setPayout(event.target.value as Deposit['payout'])}>
            <option value="monthly">{t('Ежемесячно')}</option>
            <option value="daily">{t('Ежедневно')}</option>
            <option value="quarterly">{t('Ежеквартально')}</option>
            <option value="yearly">{t('Ежегодно')}</option>
            <option value="end">{t('В конце срока')}</option>
          </select>
        </label>
        <label className="check">
          <input type="checkbox" checked={capitalization} onChange={event => setCapitalization(event.target.checked)} />
          {t('Проценты прибавляются к вкладу')}
        </label>
        <label>
          {t('Дата открытия')}
          <input required type="date" max={today} value={date} onChange={event => setDate(event.target.value)} />
        </label>
        <label>
          {t('Счёт, с которого внесены деньги')}
          <AccountSelect accounts={accounts} userID={userID} value={accountID} onChange={setAccountID} />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="actions">
          <button type="submit" disabled={saving}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
        </div>
      </form>
    </div>
  )
}
