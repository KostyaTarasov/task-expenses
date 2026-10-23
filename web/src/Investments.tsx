import { useEffect, useMemo, useState } from 'react'
import { api } from './api'
import { AccountSelect } from './Accounts'
import { formatMoney } from './Entries'
import type { AccountBalance, Deposit, Portfolio, Position, User } from './types'

type Props = { users: User[] }

const payoutLabels: Record<Deposit['payout'], string> = {
  daily: 'ежедневно',
  monthly: 'ежемесячно',
  quarterly: 'ежеквартально',
  yearly: 'ежегодно',
  end: 'в конце срока',
}

export function Investments({ users }: Props) {
  const [userID, setUserID] = useState('')
  const [portfolio, setPortfolio] = useState<Portfolio>()
  const [deposits, setDeposits] = useState<Deposit[]>([])
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  const load = () => {
    setLoading(true)
    setError('')
    Promise.all([api.portfolio(userID), api.deposits(userID), api.accounts(userID)])
      .then(([portfolioResponse, depositResponse, accountResponse]) => {
        setPortfolio(portfolioResponse)
        setDeposits(depositResponse.items)
        setAccounts(accountResponse.items)
      })
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setLoading(false))
  }

  useEffect(load, [userID])

  const removeLot = (position: Position) => {
    const lot = position.lots[position.lots.length - 1]
    const hint = position.lots.length > 1 ? ` (последняя из ${position.lots.length} покупок)` : ''
    if (!window.confirm(`Удалить покупку ${position.ticker} от ${lot.bought_at}${hint}?`)) return
    api.removeHolding(lot.id).then(load).catch((cause: Error) => setError(cause.message))
  }

  const closeDeposit = (deposit: Deposit) => {
    if (!window.confirm(`Закрыть вклад «${deposit.bank || formatMoney(deposit.principal, deposit.currency)}» и вернуть его в свободные деньги?`)) return
    api.closeDeposit(deposit.id).then(load).catch((cause: Error) => setError(cause.message))
  }

  // Покупки одного актива переносятся на счёт все сразу.
  const movePosition = (position: Position, accountID: number) => {
    Promise.all(position.lots.map(lot => api.moveHolding(lot.id, accountID))).then(load).catch((cause: Error) => setError(cause.message))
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
          <h2>Крипта и акции</h2>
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

          <h2 className="section-title">Вклады</h2>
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
                      <td>{(deposit.rate_bp / 100).toLocaleString('ru-RU')}%</td>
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
                          : <button className="text danger" onClick={() => closeDeposit(deposit)}>Закрыть</button>}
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
        </>
      )}
    </>
  )
}

function formatPrice(value: number, currency: string) {
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency, maximumSignificantDigits: 8 }).format(value)
}

function formatProfit(profit: number, cost: number, currency: string) {
  const sign = profit > 0 ? '+' : ''
  const percent = cost ? ` (${sign}${((profit / cost) * 100).toFixed(1)}%)` : ''
  return `${sign}${formatMoney(profit, currency)}${percent}`
}
