import { locale, t } from './i18n.ts'
import { useRequestGuard } from './useRequestGuard'
import { useEffect, useMemo, useState } from 'react'
import { api } from './api'
import { AccountSelect } from './Accounts'
import { formatMoney } from './format'
import { showBackButton } from './telegram'
import { groupByPerson, overdue, personNetText, summaryTotals, type Person } from './debtGroups'
import { chartDay, daysBetween, relativeDay, shownDate } from './date'
import type { AccountBalance, Debt, DebtList, DebtStatus } from './types'

type Props = { today: string; userID: string; active?: boolean; onLoaded?: (list: DebtList) => void; onFailed?: () => void; onPersonOpen?: () => void }

const statusLabels: Record<DebtStatus, string> = {
  personal: 'только у тебя',
  pending: 'ждёт подтверждения',
  confirmed: 'подтверждён',
  rejected: 'отклонён',
}

export function Debts({ today, userID, active = true, onLoaded, onFailed, onPersonOpen }: Props) {
  const [closed, setClosed] = useState(false)
  const [list, setList] = useState<DebtList>()
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [debtError, setDebtError] = useState('')
  const [accountError, setAccountError] = useState('')

  const [selected, setSelected] = useState('')
  const openPerson = (key: string) => { setSelected(key); if (onPersonOpen) onPersonOpen(); else window.scrollTo(0, 0) }
  const people = useMemo(() => groupByPerson(list?.items ?? [], today), [list, today])
  const totals = summaryTotals(people)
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
      .catch((cause: Error) => { if (current()) { setDebtError(cause.message); onFailed?.() } })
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
          {t('Показывать возвращённые')}
        </label>
      </section>
      {error && <p className="error">{error}</p>}
      {debtError && <p className="error" role="alert">{debtError} <button type="button" className="text" onClick={load}>{t('Повторить')}</button></p>}
      {accountError && <p className="error" role="alert">{t('Не удалось загрузить счета:')} {accountError} <button type="button" className="text" onClick={load}>{t('Повторить')}</button></p>}
      {list?.warning && <p className="error">{list.warning}</p>}
      {loading && !list ? <p>{t('Загрузка…')}</p> : (
        list ? <>
          {!person && <section className="cards">
            <div className="card">
              <span>{t('Мне должны · оценка в ₽')}</span>
              <strong>{formatMoney(totals.owed)}</strong>
            </div>
            <div className="card">
              <span>{t('Мои долги · оценка в ₽')}</span>
              <strong className={totals.owe ? 'loss' : ''}>{formatMoney(totals.owe)}</strong>
            </div>
          </section>}
          {!!list?.settlement_requests?.length && (
            <section>
              <h3>{t('Запросы на взаимозачёт')}</h3>
              <p className="hint">{t('Подтвердить или отклонить запрос можно в Telegram, в разделе «🤝 Долги».')}</p>
              <ul>
                {list.settlement_requests.map(request => (
                  <li key={`${request.user_id}-${request.id}`}>
                    {request.kind === 'increase'
                      ? request.additional_amount === undefined
                        ? request.incoming
                          ? t('{name} предлагает увеличить существующий долг', { name: request.counterparty })
                          : t('твоё предложение увеличить долг для {name} ожидает подтверждения', { name: request.counterparty })
                        : request.incoming
                          ? t('{name} предлагает добавить {amount} к существующему долгу', { name: request.counterparty, amount: formatMoney(request.additional_amount, request.currency) })
                          : t('твоё предложение добавить {amount} к долгу для {name} ожидает подтверждения', { name: request.counterparty, amount: formatMoney(request.additional_amount, request.currency) })
                      : request.kind === 'balance' || request.residual_currency !== undefined
                        ? request.residual_amount === undefined || request.residual_amount === 0
                          ? t('{name} предлагает взаимозачёт без остатка', { name: request.counterparty })
                          : t('{name} предлагает взаимозачёт; после зачёта {who} {amount}', { name: request.counterparty, who: request.residual_direction === 'owed_to_me' ? t('тебе должны') : t('с тебя'), amount: formatMoney(request.residual_amount, request.residual_currency) })
                      : request.incoming
                        ? t('{name} предлагает взаимозачёт', { name: request.counterparty })
                        : t('твоё предложение для {name} ожидает подтверждения', { name: request.counterparty })}
                  </li>
                ))}
              </ul>
            </section>
          )}
          {!list?.items.length ? (
            <p className="empty">{t('Долгов нет. Напиши боту, например: «дал Васе в долг 5000 до 15 ноября».')}</p>
          ) : person ? (
            <section>
              <button className="text back page-back" onClick={() => setSelected('')}>← {t('Все люди')}</button>
              <h3 className="person-title">
                {person.name}
              </h3>
              <section className="cards">
                <div className="card">
                  <span>{person.net > 0 ? t('Должен мне · оценка в ₽') : person.net < 0 ? t('Я должен · оценка в ₽') : t('В расчёте')}</span>
                  <strong className={netClass(person)}>{personNetText(person, formatMoney)}</strong>
                  {person.owed > 0 && person.owe > 0 && <small>{t('мне должен')} {formatMoney(person.owed / 100)} · {t('я должен')} {formatMoney(person.owe / 100)}</small>}
                  {person.unknown && <small>{t('В итоге не учтены долги без курса')}</small>}
                </div>
              </section>
              {person.owed > 0 && person.owe > 0 && (
                <p className="hint">{t('Взаимозачёт по курсу ЦБ можно предложить в Telegram, в разделе «🤝 Долги». До подтверждения записи долгов не меняются; если останется сумма, она будет записана одним долгом в рублях.')}</p>
              )}
              <div className="table-wrap">
                <table className="compact wrap">
                  <tbody>
                    {person.debts.map(debt => (
                      <tr key={`${debt.user_id}-${debt.id}`}>
                        <td>
                          <strong>{debt.direction === 'owed_to_me' ? t('мне должен') : t('я должен')}</strong>
                          {debt.counterparty !== person.name && <> <span className="tag">{debt.counterparty}</span></>}
                          <small className="sub"><span className="nowrap">{debt.lent_at}</span>{debt.due_at && <> · <span className={overdue(debt, today) ? 'loss' : undefined}>{t('до')} {chartDay(debt.due_at).toLocaleDateString(locale())}{debt.remaining > 0 && ` · ${relativeDay(debt.due_at, today)}`}</span></>}</small>
                          {debt.status !== 'confirmed' && <small className="sub">{t(statusLabels[debt.status])}</small>}
                          {debt.comment && <small className="sub comment">{debt.comment}</small>}
                          <small className="sub">
                            {t('счёт:')} <AccountSelect accounts={accounts} userID={debt.user_id} value={debt.money_account_id ?? 0} onChange={id => move(debt, id)} />
                          </small>
                        </td>
                        <td className="num">
                          <strong className={debt.remaining === 0 ? '' : debt.direction === 'owed_to_me' ? 'profit' : 'loss'}>{debt.remaining === 0 ? t('возвращён') : formatMoney(debt.remaining, debt.currency)}</strong>
                          {debt.remaining > 0 && debt.remaining_rub != null && debt.currency !== 'RUB' && <small className="sub">
                            {t('Справочно ≈')} {formatMoney(debt.remaining_rub)}{debt.rub_estimate_date && <> · {t('на')} {shownDate(debt.rub_estimate_date)}</>}
                          </small>}
                          {debt.repaid > 0 && <small className="sub">{t('вернули')} {formatMoney(debt.repaid, debt.currency)} {t('из')} {formatMoney(debt.amount, debt.currency)}</small>}
                          {debt.awaiting_confirmation > 0 && <small className="sub">+{formatMoney(debt.awaiting_confirmation, debt.currency)} {t('ждёт подтверждения')}</small>}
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
                        <button type="button" className="row-action" aria-label={t('Открыть долги: {name}', { name: item.name })} onClick={event => { event.stopPropagation(); openPerson(item.key) }}>
                        <strong>{item.name}</strong>
                        {item.owed > 0 && item.owe > 0 && <small className="sub">{t('мне должен')} {formatMoney(item.owed / 100)} · {t('я должен')} {formatMoney(item.owe / 100)}</small>}
                        {!item.owed && !item.owe && <small className="sub">{debtCount(item.debts.length)}</small>}
                        {item.overdue > 0
                          ? <small className="sub loss">{t('просрочено:')} {item.overdue}</small>
                          : item.nextDue && <small className={`sub${daysBetween(today, item.nextDue) <= 7 ? ' due' : ''}`}>{t('Срок возврата')} {chartDay(item.nextDue).toLocaleDateString(locale())} · {relativeDay(item.nextDue, today)}</small>}
                        </button>
                      </td>
                      <td className="num">
                        <strong className={netClass(item)}>{personNetText(item, formatMoney)}</strong>
                        <small className="sub">{item.net > 0 ? t('должен мне · оценка в ₽') : item.net < 0 ? t('я должен · оценка в ₽') : t('в расчёте')}</small>
                        {(item.owed > 0 || item.owe > 0) && <small className="sub">{debtCount(item.debts.length)}</small>}
                      </td>
                      <td className="chevron">›</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </> : <p className="error" role="alert">{t('Список долгов недоступен.')}</p>
      )}
    </>
  )
}

function netClass(person: Person) {
  return person.net > 0 ? 'profit' : person.net < 0 ? 'loss' : ''
}

function debtCount(count: number) {
  const last = count % 10
  const word = count % 100 >= 11 && count % 100 <= 14 ? 'долгов' : last === 1 ? 'долг' : last >= 2 && last <= 4 ? 'долга' : 'долгов'
  return `${count} ${t(word)}`
}
