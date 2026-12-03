import { locale, t } from './i18n.ts'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { handleModalBackdropMouseDown, useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { api } from './api'
import { OperationKey } from './operationKey'
import { confirmAction } from './telegram'
import { AccountSelect } from './Accounts'
import { formatMoney } from './format'
import { shownDate } from './date'
import { Details } from './Details'
import type { AccountBalance, Deposit, DepositEventKind } from './types'

const payoutLabels: Record<Deposit['payout'], string> = {
  daily: 'ежедневно',
  monthly: 'ежемесячно',
  quarterly: 'ежеквартально',
  yearly: 'ежегодно',
  end: 'в конце срока',
}

const operationLabels: Record<DepositEventKind, string> = {
  topup: 'пополнение',
  withdrawal: 'снятие',
  rate: 'новая ставка',
  correction: 'поправка остатка',
  capitalize: 'проценты теперь прибавляются к вкладу',
  pay_out: 'проценты теперь выплачиваются на счёт',
}

type DepositModalProps = {
  deposit: Deposit
  today: string
  accounts: AccountBalance[]
  onCloseDeposit: () => void
  onClose: () => void
  onSaved: (message: string) => void
  onChanged: () => void
}

export function DepositModal({ deposit, today, accounts, onCloseDeposit, onClose, onSaved, onChanged }: DepositModalProps) {
  const dialog = useModalFocus(true, onClose)
  const sending = useRef(false)
  const operation = useRef(new OperationKey())
  const [saving, setSaving] = useState(false)
  const [action, setAction] = useState<DepositAction | null>(null)
  const [balance, setBalance] = useState(deposit.balance.toFixed(2))
  const [amount, setAmount] = useState('')
  const [rate, setRate] = useState(String(deposit.current_rate_bp / 100))
  const [date, setDate] = useState(today)
  const [events, setEvents] = useState(deposit.events)
  const [bank, setBank] = useState(deposit.bank)
  const [payout, setPayout] = useState(deposit.payout)
  const [maturityAt, setMaturityAt] = useState(deposit.maturity_at ?? '')
  const [accountID, setAccountID] = useState(deposit.account_id ?? 0)
  const [term, setTerm] = useState(String(deposit.term_days ?? deposit.term_months ?? ''))
  const [termUnit, setTermUnit] = useState<'months' | 'days'>(deposit.term_days ? 'days' : 'months')
  const [error, setError] = useState('')
  const matured = !!deposit.maturity_at && deposit.maturity_at <= today
  useEffect(() => setBalance(deposit.balance.toFixed(2)), [deposit.balance])
  useEffect(() => setEvents(deposit.events), [deposit.events])
  const title = deposit.bank || formatMoney(deposit.principal, deposit.currency)

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (sending.current) return
    if (payout === 'end' && !maturityAt) {
      setError(t('Для выплаты процентов в конце срока укажи дату окончания вклада.'))
      return
    }
    const settings: { bank?: string; payout?: Deposit['payout']; maturity_at?: string } = {}
    if (bank !== deposit.bank) settings.bank = bank
    if (payout !== deposit.payout) settings.payout = payout
    if (payout === 'end' && maturityAt !== (deposit.maturity_at ?? '')) settings.maturity_at = maturityAt
    const messages: string[] = []
    sending.current = true
    setSaving(true)
    setError('')
    try {
      if (Object.keys(settings).length) {
        await api.updateDeposit(deposit.id, settings)
        messages.push(t('Название и выплата процентов сохранены.'))
      }
      if (accountID !== (deposit.account_id ?? 0)) {
        await api.moveDeposit(deposit.id, accountID)
        messages.push(t('Вклад перенесён на другой счёт.'))
      }
      if (action === 'correction') {
        const result = await api.depositBalance(deposit.id, { user_id: deposit.user_id, balance })
        messages.push(result.difference === 0
          ? t('Остаток вклада совпадает.')
          : t('Остаток вклада «{title}»: {amount}, поправка {sign}{diff}.', { title, amount: formatMoney(result.after, result.currency), sign: result.difference > 0 ? '+' : '−', diff: formatMoney(Math.abs(result.difference), result.currency) }))
      }
      if (action === 'prolong') {
        const created = await api.prolongDeposit(deposit.id, { rate, ...(termUnit === 'days' ? { term_days: Number(term) } : { term_months: Number(term) }) })
        messages.push(t('Вклад «{title}» продлён: {amount} под {rate}%{until}.', { title, amount: formatMoney(created.principal, created.currency), rate, until: created.maturity_at ? ` ${t('до')} ${shownDate(created.maturity_at)}` : '' }))
      }
      if (action && action !== 'correction' && action !== 'prolong') {
        const request = JSON.stringify([deposit.id, action, action === 'rate' ? undefined : amount, action === 'rate' ? rate : undefined, date])
        await api.depositOperation(deposit.id, { user_id: deposit.user_id, kind: action, amount: action === 'rate' ? undefined : amount, rate: action === 'rate' ? rate : undefined, happened_at: date, request_key: operation.current.getFor(request) })
        messages.push(action === 'rate'
          ? t('Ставка вклада «{title}» с {date}: {rate}%.', { title, date, rate })
          : t('Вклад «{title}»: {action} {amount} {currency} от {date}.', { title, action: t(operationLabels[action]), amount, currency: deposit.currency, date }))
      }
      onSaved(messages.join(' ') || t('Изменений нет.'))
    } catch (cause) {
      setError((cause as Error).message)
      if (messages.length) onChanged()
    } finally {
      sending.current = false
      setSaving(false)
    }
  }

  const removeEvent = async (id: number) => {
    if (!await confirmAction(t('Удалить операцию по вкладу?'))) return
    api.removeDepositOperation(id)
      .then(() => {
        setEvents(events.filter(item => item.id !== id))
        onChanged()
      })
      .catch((cause: Error) => setError(cause.message))
  }

  const open = (next: DepositAction) => {
    setAmount('')
    setRate(String(deposit.current_rate_bp / 100))
    setBalance(deposit.balance.toFixed(2))
    setDate(today)
    setTerm(String(deposit.term_days ?? deposit.term_months ?? ''))
    setTermUnit(deposit.term_days ? 'days' : 'months')
    setError('')
    setAction(next)
  }

  const screen = action ? depositScreens[action] : undefined

  return (
    <div className="overlay" onMouseDown={event => handleModalBackdropMouseDown(event.target, event.currentTarget, onClose)}>
      <form className="modal" role="dialog" aria-modal="true" aria-label={screen ? t(screen.title) : t('Вклад «{title}»', { title })} {...dialog} onSubmit={submit}>
        <ModalHeading title={screen ? t(screen.title) : t('Вклад «{title}»', { title })} back={!!screen} onClose={screen ? () => { setError(''); setAction(null) } : onClose} />
        {action === 'prolong' ? (
          <>
            <p className="hint">{t('Вклад «{title}» · с процентами {amount}', { title, amount: formatMoney(deposit.payoff ?? deposit.balance, deposit.currency) })}</p>
            <label>
              {t('Новая ставка, %')}
              <input required inputMode="decimal" value={rate} onChange={event => setRate(event.target.value)} />
            </label>
            <label>
              {t('Новый срок')}
              <span className="actions">
                <input required inputMode="numeric" value={term} onChange={event => setTerm(event.target.value)} />
                <select value={termUnit} onChange={event => setTermUnit(event.target.value as 'months' | 'days')}>
                  <option value="months">{t('мес.')}</option>
                  <option value="days">{t('дн.')}</option>
                </select>
              </span>
            </label>
            {deposit.maturity_at && <p className="hint">{t('Сумма с процентами станет новым вкладом с {date}.', { date: shownDate(deposit.maturity_at) })}</p>}
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button type="submit" disabled={saving}>{saving ? t('Сохранение…') : t('Продлить')}</button>
            </div>
          </>
        ) : screen ? (
          <>
            <p className="hint">{t('Вклад «{title}» · сейчас {amount}', { title, amount: formatMoney(deposit.balance, deposit.currency) })}</p>
            <label>
              {t(screen.field)}, {action === 'rate' ? '%' : deposit.currency}
              {action === 'correction' && <input required inputMode="decimal" value={balance} onChange={event => setBalance(event.target.value)} />}
              {action === 'rate' && <input required inputMode="decimal" value={rate} onChange={event => setRate(event.target.value)} />}
              {(action === 'topup' || action === 'withdrawal') && <input required inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />}
            </label>
            {action === 'correction' && deposit.accrued_interest !== 0 && <p className="hint">{t('Без процентов, которые ещё не зачислены ({amount})', { amount: formatMoney(deposit.accrued_interest, deposit.currency) })}</p>}
            {screen.hint && <p className="hint">{t(screen.hint)}</p>}
            {action !== 'correction' && (
              <label>
                {action === 'rate' ? t('С какой даты') : t('Когда')}
                <input required type="date" min={deposit.opened_at} max={today} value={date} onChange={event => setDate(event.target.value)} />
              </label>
            )}
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button type="submit" disabled={saving}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
            </div>
          </>
        ) : (
          <>
            {matured && deposit.maturity_at && (
              <div className="deposit-matured">
                <p>{t('Срок закончился {date}. Что сделал банк?', { date: shownDate(deposit.maturity_at) })}</p>
                <div className="deposit-actions">
                  <button type="button" onClick={onCloseDeposit}>💸 {t('Деньги пришли на счёт')}</button>
                  <button type="button" onClick={() => open('prolong')}>🔁 {t('Вклад продлён')}</button>
                </div>
              </div>
            )}
            <Details rows={[
              [t('На вкладе'), formatMoney(deposit.balance, deposit.currency)],
              ...(deposit.expected_interest !== null ? [[t('Доход за срок'), formatMoney(deposit.expected_interest, deposit.currency)] as [string, string]] : []),
              [t('Ставка'), `${(deposit.current_rate_bp / 100).toLocaleString(locale())}%`],
              [t('Проценты'), `${t(payoutLabels[deposit.payout])}${deposit.capitalization ? `, ${t('добавляются к вкладу')}` : ''}`],
              [t('Срок'), `${shownDate(deposit.opened_at)} — ${deposit.maturity_at ? shownDate(deposit.maturity_at) : t('бессрочно')}`],
              ...(deposit.paid_interest !== 0 ? [[t('Получено на счёт'), formatMoney(deposit.paid_interest, deposit.currency)] as [string, string]] : []),
              ...(deposit.accrued_interest !== 0 ? [[t('Ещё не зачислено'), formatMoney(deposit.accrued_interest, deposit.currency)] as [string, string]] : []),
              ...(deposit.next_payout_at && !deposit.matured ? [[t('Следующие проценты'), shownDate(deposit.next_payout_at)] as [string, string]] : []),
              ...(deposit.currency !== 'RUB' && deposit.value_rub !== null ? [[t('С процентами в рублях'), formatMoney(deposit.value_rub, 'RUB')] as [string, string]] : []),
            ]} />
            <div className="deposit-actions">
              {(['topup', 'withdrawal', 'rate', 'correction'] as const).map(item => (
                <button type="button" key={item} onClick={() => open(item)}>{t(depositScreens[item].button)}</button>
              ))}
            </div>
            <label>
              {t('Счёт')}
              <AccountSelect accounts={accounts} userID={deposit.user_id} value={accountID} onChange={setAccountID} />
            </label>
            {!!events.length && (
              <details className="capital-secondary">
                <summary>{t('История операций')} · {events.length}</summary>
                {events.map(item => (
                  <div className="actions" key={item.id}>
                    <span>
                      {shownDate(item.happened_at)} · {operationLabels[item.kind]}{' '}
                      {item.kind === 'rate' ? `${item.rate_bp / 100}%` : item.kind === 'capitalize' || item.kind === 'pay_out' ? '' : formatMoney(item.amount, deposit.currency)}
                    </span>
                    <button className="text danger" type="button" aria-label={t('Удалить операцию от {date}', { date: shownDate(item.happened_at) })} onClick={() => removeEvent(item.id)}>{t('Удалить')}</button>
                  </div>
                ))}
              </details>
            )}
            <details className="capital-secondary">
              <summary>{t('Название и выплата процентов')}</summary>
              <div className="modal-fields">
                <label>
                  {t('Название вклада')}
                  <input value={bank} onChange={event => setBank(event.target.value)} placeholder={t('Например, Альфа-Банк')} />
                </label>
                <label>
                  {t('Выплата процентов')}
                  <select value={payout} onChange={event => setPayout(event.target.value as Deposit['payout'])}>
                    <option value="daily">{t('Ежедневно')}</option>
                    <option value="monthly">{t('Ежемесячно')}</option>
                    <option value="quarterly">{t('Ежеквартально')}</option>
                    <option value="yearly">{t('Ежегодно')}</option>
                    <option value="end">{t('В конце срока')}</option>
                  </select>
                </label>
                {payout === 'end' && (
                  <label>
                    {t('Дата окончания вклада')}
                    <input type="date" min={deposit.opened_at} value={maturityAt} onChange={event => setMaturityAt(event.target.value)} />
                  </label>
                )}
              </div>
            </details>
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button className="text danger" type="button" onClick={onCloseDeposit}>{t('Закрыть вклад')}</button>
              <button type="submit" disabled={saving}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
            </div>
          </>
        )}
      </form>
    </div>
  )
}

type DepositAction = 'topup' | 'withdrawal' | 'rate' | 'correction' | 'prolong'

const depositScreens: Record<DepositAction, { button: string; title: string; field: string; hint?: string }> = {
  topup: { button: '＋ Пополнить', title: 'Пополнение вклада', field: 'Сколько положили', hint: 'Деньги спишутся со счёта вклада, проценты с этой даты — на новую сумму.' },
  withdrawal: { button: '− Снять', title: 'Снятие со вклада', field: 'Сколько сняли', hint: 'Деньги придут на счёт вклада, проценты с этой даты — на новую сумму.' },
  rate: { button: '% Новая ставка', title: 'Новая ставка', field: 'Ставка' },
  correction: { button: '✎ Точная сумма', title: 'Точная сумма', field: 'Сколько сейчас на вкладе', hint: 'Если в банке сумма отличается от той, что здесь.' },
  prolong: { button: '🔁 Продлить', title: 'Продление вклада', field: 'Новая ставка' },
}
