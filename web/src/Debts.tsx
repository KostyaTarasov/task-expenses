import { useRequestGuard } from './useRequestGuard'
import { useEffect, useMemo, useState } from 'react'
import { api } from './api'
import { AccountSelect } from './Accounts'
import { formatMoney } from './Entries'
import type { AccountBalance, Debt, DebtList, DebtStatus, User } from './types'

type Props = { users: User[]; today: string }

const statusLabels: Record<DebtStatus, string> = {
  personal: 'только у вас',
  pending: 'ждёт подтверждения',
  confirmed: 'подтверждён',
  rejected: 'отклонён',
}

export function Debts({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  const [closed, setClosed] = useState(false)
  const [list, setList] = useState<DebtList>()
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )
  const family = users.length > 1 && !userID

  const beginRequest = useRequestGuard(userID + ':' + closed)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    Promise.all([api.debts(userID, closed), api.accounts(userID)])
      .then(([debtResponse, accountResponse]) => {
        if (!current()) return
        setList(debtResponse)
        setAccounts(accountResponse.items)
      })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(load, [userID, closed])

  const move = (debt: Debt & { user_id: number }, accountID: number) => {
    api.moveDebt(debt.id, debt.user_id, accountID).then(load).catch((cause: Error) => setError(cause.message))
  }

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
        <label className="check">
          <input type="checkbox" checked={closed} onChange={event => setClosed(event.target.checked)} />
          Показывать возвращённые
        </label>
      </section>

      {error && <p className="error">{error}</p>}
      {list?.warning && <p className="error">{list.warning}</p>}
      {loading && !list ? <p>Загрузка…</p> : (
        <>
          <section className="cards">
            <div className="card">
              <span>Мне должны</span>
              <strong>{formatMoney(list?.owed_to_me_rub ?? 0)}</strong>
            </div>
            <div className="card">
              <span>Мои долги</span>
              <strong className={list?.i_owe_rub ? 'loss' : ''}>{formatMoney(list?.i_owe_rub ?? 0)}</strong>
            </div>
          </section>
          {!!list?.settlement_requests?.length && (
            <section>
              <h3>Запросы на взаимозачёт</h3>
              <p className="hint">Подтвердить или отклонить запрос можно в Telegram, в разделе «🤝 Долги».</p>
              <ul>
                {list.settlement_requests.map(request => (
                  <li key={`${request.user_id}-${request.id}`}>
                    {family && `${names.get(request.user_id) ?? request.user_id}: `}{request.kind === 'increase'
                      ? request.additional_amount === undefined
                        ? request.incoming
                          ? `${request.counterparty} предлагает увеличить существующий долг`
                          : `ваше предложение увеличить долг для ${request.counterparty} ожидает подтверждения`
                        : request.incoming
                          ? `${request.counterparty} предлагает добавить ${formatMoney(request.additional_amount, request.currency)} к существующему долгу`
                          : `ваше предложение добавить ${formatMoney(request.additional_amount, request.currency)} к долгу для ${request.counterparty} ожидает подтверждения`
                      : request.kind === 'balance' || request.residual_currency !== undefined
                        ? request.residual_amount === undefined || request.residual_amount === 0
                          ? `${request.counterparty} предлагает взаимозачёт без остатка`
                          : `${request.counterparty} предлагает взаимозачёт; после зачёта ${request.residual_direction === 'owed_to_me' ? 'вам должны' : 'вы должны'} ${formatMoney(request.residual_amount, request.residual_currency)}`
                      : request.incoming
                        ? `${request.counterparty} предлагает взаимозачёт`
                        : `ваше предложение для ${request.counterparty} ожидает подтверждения`}
                  </li>
                ))}
              </ul>
            </section>
          )}
          {!!list?.settlements?.length && !closed && (
            <section>
              <h3>Взаимозачёт по курсу ЦБ</h3>
              <p className="hint">Это ориентир. Предложить взаимозачёт и подтвердить его можно в Telegram. До подтверждения записи долгов не меняются; если останется сумма, она будет записана одним долгом в рублях.</p>
              <div className="table-wrap">
                <table className="compact wrap">
                  <tbody>
                    {list.settlements.map((settlement, index) => (
                      <tr key={`${settlement.user_id}-${settlement.counterparty}-${index}`}>
                        <td>
                          <strong>{settlement.counterparty}</strong>
                          {family && <small className="sub">{names.get(settlement.user_id) ?? settlement.user_id}</small>}
                          <small className="sub">мне должны {formatMoney(settlement.owed_to_me_rub)} · я должен {formatMoney(settlement.i_owe_rub)}</small>
                        </td>
                        <td className="num">
                          <strong>{settlement.net_rub === 0 ? '—' : formatMoney(Math.abs(settlement.net_rub))}</strong>
                          <small className="sub">{settlement.net_rub > 0 ? 'попросить перевести' : settlement.net_rub < 0 ? 'перевести' : 'перевод не нужен'}</small>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}
          {!list?.items.length && !list?.settlement_requests.length ? (
            <p className="empty">Долгов нет. Напишите боту, например: «дал Васе в долг 5000 до 15 ноября».</p>
          ) : (
            <div className="table-wrap">
              <table className="compact wrap">
                <tbody>
                  {list.items.map(debt => (
                    <tr key={`${debt.user_id}-${debt.id}`}>
                      <td>
                        <strong>{debt.counterparty}</strong>
                        {debt.account && debt.account !== debt.counterparty && <> <span className="tag">{debt.account}</span></>}
                        <small className="sub">{debt.direction === 'owed_to_me' ? 'мне должны' : 'мой долг'} · {statusLabels[debt.status]}</small>
                        <small className="sub"><span className="nowrap">{debt.lent_at}</span>{debt.due_at && <> · <span className={`nowrap${overdue(debt, today) ? ' loss' : ''}`}>до {debt.due_at}</span></>}</small>
                        {family && <small className="sub">{names.get(debt.user_id) ?? debt.user_id}</small>}
                        {debt.comment && <small className="sub">{debt.comment}</small>}
                        <small className="sub">
                          счёт: <AccountSelect accounts={accounts} userID={debt.user_id} value={debt.money_account_id ?? 0} onChange={id => move(debt, id)} />
                        </small>
                      </td>
                      <td className="num">
                        <strong>{formatMoney(debt.remaining, debt.currency)}</strong>
                        {debt.remaining_rub != null && debt.currency !== 'RUB' && <small className="sub">≈ {formatMoney(debt.remaining_rub)}</small>}
                        {debt.repaid > 0 && <small className="sub">вернули {formatMoney(debt.repaid, debt.currency)} из {formatMoney(debt.amount, debt.currency)}</small>}
                        {debt.awaiting_confirmation > 0 && <small className="sub">+{formatMoney(debt.awaiting_confirmation, debt.currency)} ждёт подтверждения</small>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="hint">
            Записывать, возвращать и отправлять долги второму человеку можно в боте: раздел «🤝 Долги». Счёт — откуда
            ушли или куда пришли деньги долга; возвраты идут через тот же счёт.
          </p>
        </>
      )}
    </>
  )
}

function overdue(debt: Debt, today: string) {
  return debt.due_at !== null && debt.remaining > 0 && debt.due_at < today
}
