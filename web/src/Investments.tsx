import { useRequestGuard } from './useRequestGuard'
import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { api } from './api'
import { confirmAction } from './telegram'
import { AccountSelect } from './Accounts'
import { formatMoney, formatPrice } from './Entries'
import { PortfolioChart } from './PortfolioChart'
import type { AccountBalance, Deposit, DepositEventKind, Portfolio, Position, User } from './types'

type Props = { users: User[]; today: string }

const payoutLabels: Record<Deposit['payout'], string> = {
  daily: 'ежедневно',
  monthly: 'ежемесячно',
  quarterly: 'ежеквартально',
  yearly: 'ежегодно',
  end: 'в конце срока',
}

export function Investments({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  const [portfolio, setPortfolio] = useState<Portfolio>()
  const [deposits, setDeposits] = useState<Deposit[]>([])
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [editing, setEditing] = useState<Deposit>()

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  const beginRequest = useRequestGuard(userID)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    Promise.all([api.portfolio(userID), api.deposits(userID), api.accounts(userID)])
      .then(([portfolioResponse, depositResponse, accountResponse]) => {
        if (!current()) return
        setPortfolio(portfolioResponse)
        setDeposits(depositResponse.items)
        setAccounts(accountResponse.items)
      })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(load, [userID])

  const removeLot = async (position: Position) => {
    const lot = position.lots[position.lots.length - 1]
    const hint = position.lots.length > 1 ? ` (последняя из ${position.lots.length} покупок)` : ''
    if (!await confirmAction(`Удалить покупку ${position.ticker} от ${lot.bought_at}${hint}?`)) return
    api.removeHolding(lot.id).then(load).catch((cause: Error) => setError(cause.message))
  }

  const closeDeposit = async (deposit: Deposit) => {
    if (!await confirmAction(`Закрыть вклад «${deposit.bank || formatMoney(deposit.principal, deposit.currency)}» и вернуть его в свободные деньги?`)) return
    api.closeDeposit(deposit.id).then(load).catch((cause: Error) => setError(cause.message))
  }

  // Покупки одного актива переносятся на счёт все сразу.
  const movePosition = (position: Position, accountID: number) => {
    api.moveHoldings(position.lots.map(lot => lot.id), accountID).then(load).catch((cause: Error) => setError(cause.message))
  }

  const moveDeposit = (deposit: Deposit, accountID: number) => {
    api.moveDeposit(deposit.id, accountID).then(load).catch((cause: Error) => setError(cause.message))
  }

  const positionAccount = (position: Position) => {
    const ids = new Set(position.lots.map(lot => lot.account_id ?? 0))
    return ids.size === 1 ? [...ids][0] : -1
  }

  const depositTotal = deposits.reduce((sum, deposit) => sum + (deposit.value_rub ?? 0), 0)

  return (
    <>
      <section className="filters">
        {users.length > 1 && (
          <label>
            Член семьи
            <select value={userID} onChange={event => setUserID(event.target.value)}>
              <option value="">Все</option>
              {users.map(user => (
                <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
              ))}
            </select>
          </label>
        )}
        <div className="actions">
          <button className="text" onClick={load} disabled={loading}>Обновить цены</button>
        </div>
      </section>

      {error && <p className="error">{error}</p>}
      {portfolio?.warning && <p className="error">{portfolio.warning}</p>}
      {loading && !portfolio ? <p>Загрузка…</p> : (
        <>
          <section className="group assets">
            <h2>Крипта и акции</h2>
            {!!portfolio?.positions.length && <PortfolioChart userID={userID} positions={portfolio.positions} />}
            {!portfolio?.positions.length ? (
              <p className="empty">Активов пока нет. Напишите боту, например: «купил эфира на 580 долларов».</p>
            ) : (
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Член семьи</th>
                      <th>Актив</th>
                      <th>Количество</th>
                      <th>Вложено</th>
                      <th>Цена</th>
                      <th>Стоимость</th>
                      <th>Прибыль</th>
                      <th>В рублях</th>
                      <th>Счёт</th>
                      <th></th>
                    </tr>
                  </thead>
                  <tbody>
                    {portfolio.positions.map(position => (
                      <tr key={`${position.user_id}-${position.asset_type}-${position.ticker}-${position.cost_currency}`}>
                        <td>{names.get(position.user_id) ?? position.user_id}</td>
                        <td>
                          <strong>{position.ticker}</strong>{' '}
                          <span className="tag">{position.asset_type === 'crypto' ? 'крипта' : 'акция'}</span>
                        </td>
                        <td>{position.quantity}</td>
                        <td>{formatMoney(position.cost, position.cost_currency)}</td>
                        <td title={position.price_updated_at ? `обновлено ${new Date(position.price_updated_at).toLocaleString('ru-RU')}` : ''}>
                          {position.price === null ? '—' : formatPrice(position.price, position.cost_currency)}
                        </td>
                        <td>{position.value === null ? '—' : formatMoney(position.value, position.cost_currency)}</td>
                        <td className={position.profit === null ? '' : position.profit >= 0 ? 'profit' : 'loss'}>
                          {position.profit === null ? '—' : formatProfit(position.profit, position.cost, position.cost_currency)}
                        </td>
                        <td>{position.value_rub === null ? '—' : formatMoney(position.value_rub, 'RUB')}</td>
                        <td>
                          <AccountSelect accounts={accounts} userID={position.user_id} value={positionAccount(position)} onChange={id => movePosition(position, id)} />
                        </td>
                        <td>
                          <button className="text danger" onClick={() => removeLot(position)}>Удалить</button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {!!portfolio?.positions.length && (
              <footer><strong>Стоимость портфеля: {formatMoney(portfolio.total_value_rub, 'RUB')}</strong></footer>
            )}
          </section>
          <section className="group deposits">
            <h2>Вклады</h2>
            {!deposits.length ? (
              <p className="empty">Вкладов пока нет. Напишите боту, например: «открыл вклад 300к под 18% на 6 месяцев, выплата ежемесячно».</p>
            ) : (
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Член семьи</th>
                      <th>Банк</th>
                      <th>Сумма</th>
                      <th>Ставка</th>
                      <th>Выплаты</th>
                      <th>Открыт</th>
                      <th>До</th>
                      <th>Выплачено</th>
                      <th>Начислено</th>
                      <th>След. выплата</th>
                      <th>Доход за срок</th>
                      <th>В рублях сейчас</th>
                      <th>Счёт</th>
                      <th></th>
                    </tr>
                  </thead>
                  <tbody>
                    {deposits.map(deposit => (
                      <tr key={deposit.id}>
                        <td>{names.get(deposit.user_id) ?? deposit.user_id}</td>
                        <td>{deposit.bank || '—'}</td>
                        <td>{formatMoney(deposit.balance, deposit.currency)}</td>
                        <td>{(deposit.current_rate_bp / 100).toLocaleString('ru-RU')}%</td>
                        <td>
                          {payoutLabels[deposit.payout]}
                          {deposit.capitalization && <> <span className="tag">капитализация</span></>}
                        </td>
                        <td>{deposit.opened_at}</td>
                        <td>{deposit.maturity_at ?? 'бессрочно'}</td>
                        <td>{formatMoney(deposit.paid_interest, deposit.currency)}</td>
                        <td>{formatMoney(deposit.accrued_interest, deposit.currency)}</td>
                        <td>{deposit.closed_at ?? (deposit.matured ? 'срок истёк' : deposit.next_payout_at ?? '—')}</td>
                        <td>{deposit.expected_interest === null ? '—' : formatMoney(deposit.expected_interest, deposit.currency)}</td>
                        <td>{deposit.value_rub === null ? '—' : formatMoney(deposit.value_rub, 'RUB')}</td>
                        <td>
                          <AccountSelect accounts={accounts} userID={deposit.user_id} value={deposit.account_id ?? 0} onChange={id => moveDeposit(deposit, id)} />
                        </td>
                        <td>
                          {deposit.closed_at
                            ? <span className="tag">закрыт</span>
                            : (
                              <>
                                <button className="text" onClick={() => { setNotice(''); setEditing(deposit) }}>Изменить</button>
                                <button className="text danger" onClick={() => closeDeposit(deposit)}>Закрыть</button>
                              </>
                            )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {!!deposits.length && (
              <footer><strong>На вкладах с начисленными процентами: {formatMoney(depositTotal, 'RUB')}</strong></footer>
            )}
          </section>
          {notice && <p className="notice-ok">{notice}</p>}
        </>
      )}
      {editing && (
        <DepositModal
          deposit={editing}
          today={today}
          onClose={() => {
            setEditing(undefined)
            load()
          }}
          onSaved={message => {
            setEditing(undefined)
            setNotice(message)
            load()
          }}
          onError={setError}
        />
      )}
    </>
  )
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
  onClose: () => void
  onSaved: (message: string) => void
  onError: (message: string) => void
}

// DepositModal меняет вклад с даты операции: пополнение и снятие двигают деньги со счёта вклада, новая
// ставка действует дальше, прошлые проценты не пересчитываются. Остаток просто подгоняется под банк.
function DepositModal({ deposit, today, onClose, onSaved, onError }: DepositModalProps) {
  const [kind, setKind] = useState<DepositEventKind>('correction')
  const [balance, setBalance] = useState(deposit.balance.toFixed(2))
  const [amount, setAmount] = useState('')
  const [rate, setRate] = useState(String(deposit.current_rate_bp / 100))
  const [date, setDate] = useState(today)
  const [events, setEvents] = useState(deposit.events)
  const title = deposit.bank || formatMoney(deposit.principal, deposit.currency)

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    try {
      if (kind === 'correction') {
        const result = await api.depositBalance(deposit.id, { user_id: deposit.user_id, balance })
        onSaved(result.difference === 0
          ? 'Остаток вклада совпадает, ничего не изменилось.'
          : `Остаток вклада «${title}»: ${formatMoney(result.after, result.currency)}, поправка ${result.difference > 0 ? '+' : '−'}${formatMoney(Math.abs(result.difference), result.currency)}.`)
        return
      }
      await api.depositOperation(deposit.id, { user_id: deposit.user_id, kind, amount: kind === 'rate' ? undefined : amount, rate: kind === 'rate' ? rate : undefined, happened_at: date })
      onSaved(kind === 'rate'
        ? `Ставка вклада «${title}» с ${date}: ${rate}%.`
        : `Вклад «${title}»: ${operationLabels[kind]} ${amount} ${deposit.currency} от ${date}.`)
    } catch (cause) {
      onError((cause as Error).message)
    }
  }

  const removeEvent = async (id: number) => {
    if (!await confirmAction('Удалить операцию по вкладу?')) return
    api.removeDepositOperation(id)
      .then(() => setEvents(events.filter(item => item.id !== id)))
      .catch((cause: Error) => onError(cause.message))
  }

  return (
    <div className="overlay">
      <form className="modal" onSubmit={submit}>
        <h2>Вклад «{title}»</h2>
        <div className="segmented">
          {(['correction', 'topup', 'withdrawal', 'rate'] as const).map(item => (
            <label className="check" key={item}>
              <input type="radio" checked={kind === item} onChange={() => setKind(item)} />
              {{ correction: 'Сейчас на вкладе', topup: 'Пополнил', withdrawal: 'Снял часть', rate: 'Банк сменил ставку' }[item]}
            </label>
          ))}
        </div>
        {kind === 'correction' && (
          <>
            <label>
              Сейчас на вкладе, {deposit.currency}
              <input required inputMode="decimal" value={balance} onChange={event => setBalance(event.target.value)} />
            </label>
            <p className="hint">
              Сумма вклада по данным банка, без начисленных, но ещё не выплаченных процентов. Поправится только стоимость
              вклада — деньги на счетах и бюджет не изменятся.
            </p>
          </>
        )}
        {(kind === 'topup' || kind === 'withdrawal') && (
          <>
            <label>
              Сумма, {deposit.currency}
              <input required inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />
            </label>
            <p className="hint">
              {kind === 'topup' ? 'Деньги спишутся' : 'Деньги придут'} на счёт вклада; проценты с этой даты считаются на новую сумму.
            </p>
          </>
        )}
        {kind === 'rate' && (
          <label>
            Новая ставка, %
            <input required inputMode="decimal" value={rate} onChange={event => setRate(event.target.value)} />
          </label>
        )}
        {kind !== 'correction' && (
          <label>
            С какой даты
            <input required type="date" min={deposit.opened_at} max={today} value={date} onChange={event => setDate(event.target.value)} />
          </label>
        )}
        {!!events.length && (
          <div>
            <p className="hint">Операции по вкладу</p>
            {events.map(item => (
              <div className="actions" key={item.id}>
                <span>
                  {item.happened_at} · {operationLabels[item.kind]}{' '}
                  {item.kind === 'rate' ? `${item.rate_bp / 100}%` : item.kind === 'capitalize' || item.kind === 'pay_out' ? '' : formatMoney(item.amount, deposit.currency)}
                </span>
                <button className="text danger" type="button" onClick={() => removeEvent(item.id)}>Удалить</button>
              </div>
            ))}
          </div>
        )}
        <div className="actions">
          <button className="text" type="button" onClick={onClose}>Отмена</button>
          <button type="submit">Сохранить</button>
        </div>
      </form>
    </div>
  )
}

function formatProfit(profit: number, cost: number, currency: string) {
  const sign = profit > 0 ? '+' : ''
  const percent = cost ? ` (${sign}${((profit / cost) * 100).toFixed(1)}%)` : ''
  return `${sign}${formatMoney(profit, currency)}${percent}`
}
