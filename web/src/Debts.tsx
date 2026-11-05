import { useRequestGuard } from './useRequestGuard'
import { useEffect, useMemo, useState } from 'react'
import { api } from './api'
import { AccountSelect } from './Accounts'
import { formatMoney } from './Entries'
import { showBackButton } from './telegram'
import { groupByPerson, overdue, type Person } from './debtGroups'
import { chartDay, daysBetween, relativeDay } from './date'
import type { AccountBalance, Debt, DebtList, DebtStatus, User } from './types'

type Props = { users: User[]; today: string; userID: string; active?: boolean; onLoaded?: (list: DebtList) => void; onPersonOpen?: () => void }

const statusLabels: Record<DebtStatus, string> = {
  personal: 'только у вас',
  pending: 'ждёт подтверждения',
  confirmed: 'подтверждён',
  rejected: 'отклонён',
}

export function Debts({ users, today, userID, active = true, onLoaded, onPersonOpen }: Props) {
  const [closed, setClosed] = useState(false)
  const [list, setList] = useState<DebtList>()
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [debtError, setDebtError] = useState('')
  const [accountError, setAccountError] = useState('')

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )
  const family = users.length > 1 && !userID
  const [selected, setSelected] = useState('')
  const openPerson = (key: string) => { setSelected(key); if (onPersonOpen) onPersonOpen(); else window.scrollTo(0, 0) }
  const people = useMemo(() => groupByPerson(list?.items ?? [], today), [list, today])
  const person = people.find(item => item.key === selected)

  useEffect(() => setSelected(''), [userID])
  useEffect(() => person && active ? showBackButton(() => setSelected('')) : undefined, [!!person, active])

  const beginRequest = useRequestGuard(userID + ':' + closed)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    setDebtError('')
    setAccountError('')
    const debtRequest = api.debts(userID, closed)
      .then(debtResponse => {
        if (!current()) return
        setList(debtResponse)
        onLoaded?.(debtResponse)
      })
      .catch((cause: Error) => { if (current()) setDebtError(cause.message) })
    const accountRequest = api.accounts(userID)
      .then(accountResponse => {
        if (!current()) return
        setAccounts(accountResponse.items)
      })
      .catch((cause: Error) => { if (current()) setAccountError(cause.message) })
    Promise.allSettled([debtRequest, accountRequest]).then(() => { if (current()) setLoading(false) })
  }

  useEffect(load, [userID, closed])

  const move = (debt: Debt & { user_id: number }, accountID: number) => {
    api.moveDebt(debt.id, debt.user_id, accountID).then(load).catch((cause: Error) => setError(cause.message))
  }

  return (
    <>
      <section className="filters">
        <label className="check">
          <input type="checkbox" checked={closed} onChange={event => setClosed(event.target.checked)} />
          Показывать возвращённые
        </label>
      </section>

      {error && <p className="error">{error}</p>}
      {debtError && <p className="error" role="alert">{debtError} <button type="button" className="text" onClick={load}>Повторить</button></p>}
      {accountError && <p className="error" role="alert">Не удалось загрузить счета: {accountError} <button type="button" className="text" onClick={load}>Повторить</button></p>}
      {list?.warning && <p className="error">{list.warning}</p>}
      {loading && !list ? <p>Загрузка…</p> : (
        list ? <>
          {!person && <section className="cards">
            <div className="card">
              <span>Мне должны</span>
              <strong>{formatMoney(list?.owed_to_me_rub ?? 0)}</strong>
            </div>
            <div className="card">
              <span>Мои долги</span>
              <strong className={list?.i_owe_rub ? 'loss' : ''}>{formatMoney(list?.i_owe_rub ?? 0)}</strong>
            </div>
          </section>}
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
          {!list?.items.length ? (
            <p className="empty">Долгов нет. Напишите боту, например: «дал Васе в долг 5000 до 15 ноября».</p>
          ) : person ? (
            <section>
              <button className="text back" onClick={() => setSelected('')}>← Все люди</button>
              <h3 className="person-title">
                {person.name}
                {family && <small className="sub">{names.get(person.userID) ?? person.userID}</small>}
              </h3>
              <section className="cards">
                <div className="card">
                  <span>{person.net > 0 ? 'Итого должен мне' : person.net < 0 ? 'Итого я должен' : 'В расчёте'}</span>
                  <strong className={netClass(person)}>{netText(person)}</strong>
                  {person.owed > 0 && person.owe > 0 && <small>мне должен {formatMoney(person.owed / 100)} · я должен {formatMoney(person.owe / 100)}</small>}
                  {person.unknown && <small>В итоге не учтены долги без курса</small>}
                </div>
              </section>
              {person.owed > 0 && person.owe > 0 && (
                <p className="hint">Взаимозачёт по курсу ЦБ можно предложить в Telegram, в разделе «🤝 Долги». До подтверждения записи долгов не меняются; если останется сумма, она будет записана одним долгом в рублях.</p>
              )}
              <div className="table-wrap">
                <table className="compact wrap">
                  <tbody>
                    {person.debts.map(debt => (
                      <tr key={`${debt.user_id}-${debt.id}`}>
                        <td>
                          <strong>{debt.direction === 'owed_to_me' ? 'мне должен' : 'я должен'}</strong>
                          {debt.counterparty !== person.name && <> <span className="tag">{debt.counterparty}</span></>}
                          <small className="sub"><span className="nowrap">{debt.lent_at}</span>{debt.due_at && <> · <span className={overdue(debt, today) ? 'loss' : undefined}>до {chartDay(debt.due_at).toLocaleDateString('ru-RU')}{debt.remaining > 0 && ` · ${relativeDay(debt.due_at, today)}`}</span></>}</small>
                          {debt.status !== 'confirmed' && <small className="sub">{statusLabels[debt.status]}</small>}
                          {debt.comment && <small className="sub">{debt.comment}</small>}
                          <small className="sub">
                            счёт: <AccountSelect accounts={accounts} userID={debt.user_id} value={debt.money_account_id ?? 0} onChange={id => move(debt, id)} />
                          </small>
                        </td>
                        <td className="num">
                          <strong className={debt.remaining === 0 ? '' : debt.direction === 'owed_to_me' ? 'profit' : 'loss'}>{debt.remaining === 0 ? 'возвращён' : formatMoney(debt.remaining, debt.currency)}</strong>
                          {debt.remaining > 0 && debt.remaining_rub != null && debt.currency !== 'RUB' && <small className="sub nowrap">≈ {formatMoney(debt.remaining_rub)}</small>}
                          {debt.repaid > 0 && <small className="sub">вернули {formatMoney(debt.repaid, debt.currency)} из {formatMoney(debt.amount, debt.currency)}</small>}
                          {debt.awaiting_confirmation > 0 && <small className="sub">+{formatMoney(debt.awaiting_confirmation, debt.currency)} ждёт подтверждения</small>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          ) : (
            <div className="table-wrap">
              <table className="compact wrap">
                <tbody>
                  {people.map(item => (
                    <tr key={item.key} className="clickable" onClick={() => openPerson(item.key)}>
                      <td>
                        <button type="button" className="row-action" aria-label={`Открыть долги: ${item.name}`} onClick={event => { event.stopPropagation(); openPerson(item.key) }}>
                        <strong>{item.name}</strong>
                        {family && <small className="sub">{names.get(item.userID) ?? item.userID}</small>}
                        {item.owed > 0 && item.owe > 0 && <small className="sub">мне должен {formatMoney(item.owed / 100)} · я должен {formatMoney(item.owe / 100)}</small>}
                        {!item.owed && !item.owe && <small className="sub">{debtCount(item.debts.length)}</small>}
                        {item.overdue > 0
                          ? <small className="sub loss">просрочено: {item.overdue}</small>
                          : item.nextDue && <small className={`sub${daysBetween(today, item.nextDue) <= 7 ? ' due' : ''}`}>Срок возврата {chartDay(item.nextDue).toLocaleDateString('ru-RU')} · {relativeDay(item.nextDue, today)}</small>}
                        </button>
                      </td>
                      <td className="num">
                        <strong className={netClass(item)}>{netText(item)}</strong>
                        <small className="sub">{item.net > 0 ? 'должен мне' : item.net < 0 ? 'я должен' : 'в расчёте'}</small>
                        {(item.owed > 0 || item.owe > 0) && <small className="sub">{debtCount(item.debts.length)}</small>}
                      </td>
                      <td className="chevron">›</td>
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
        </> : <p className="error" role="alert">Список долгов недоступен.</p>
      )}
    </>
  )
}

function netText(person: Person) {
  return person.net === 0 ? '0 ₽' : formatMoney(Math.abs(person.net) / 100)
}

function netClass(person: Person) {
  return person.net > 0 ? 'profit' : person.net < 0 ? 'loss' : ''
}

function debtCount(count: number) {
  const last = count % 10
  const word = count % 100 >= 11 && count % 100 <= 14 ? 'долгов' : last === 1 ? 'долг' : last >= 2 && last <= 4 ? 'долга' : 'долгов'
  return `${count} ${word}`
}
