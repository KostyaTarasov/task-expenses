import { useRequestGuard } from './useRequestGuard'
import { handleModalBackdropMouseDown, useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { api } from './api'
import { OperationKey } from './operationKey'
import { confirmAction } from './telegram'
import { AccountSelect } from './Accounts'
import { formatMoney, formatPrice } from './Entries'
import { PortfolioChart } from './PortfolioChart'
import { chartDay, daysBetween, relativeDay } from './date'
import { depositEventTitle, depositRubles, upcomingDepositEvents } from './depositDates'
import { SummaryPlaceholder, WorkspaceSection } from './WorkspaceSections'
import type { CapitalSectionID } from './navigation'
import { NavigationIcon } from './BottomNavigation'
import { portfolioSection } from './portfolioSection'
import type { AccountBalance, Deposit, DepositEventKind, Portfolio, Position, User } from './types'

type Props = {
  users: User[]
  today: string
  userID: string
  revision: number
  active: boolean
  onRefresh: () => void
  isOpen: (id: CapitalSectionID) => boolean
  onSectionToggle: (id: CapitalSectionID) => void
  onDepositsLoaded: (deposits: Deposit[]) => void
  requestedDeposit: Deposit | null
  onDepositOpened: () => void
  summariesVisible: boolean
  isSummarySettled: (source: string) => boolean
  onSummarySettled: (source: string) => void
}

const payoutLabels: Record<Deposit['payout'], string> = {
  daily: 'ежедневно',
  monthly: 'ежемесячно',
  quarterly: 'ежеквартально',
  yearly: 'ежегодно',
  end: 'в конце срока',
}

export function Investments({ users, today, userID, revision, active, onRefresh, isOpen, onSectionToggle, onDepositsLoaded, requestedDeposit, onDepositOpened, summariesVisible, isSummarySettled, onSummarySettled }: Props) {
  const [portfolio, setPortfolio] = useState<Portfolio>()
  const [deposits, setDeposits] = useState<Deposit[]>([])
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [loadErrors, setLoadErrors] = useState<{ portfolio?: string; deposits?: string; accounts?: string }>({})
  const [notice, setNotice] = useState('')
  const [editing, setEditing] = useState<Deposit>()
  const [editingPosition, setEditingPosition] = useState<Position>()
  const [adding, setAdding] = useState<{ kind: 'deposit' } | { kind: 'stock' | 'crypto'; ticker?: string; currency?: string; userID?: number }>()
  const [positionStatus, setPositionStatus] = useState<{ text: string; failed: boolean }>()
  const [chartSelection, setChartSelection] = useState<Partial<Record<'stock' | 'crypto', string | null>>>({})
  const positionDialog = useModalFocus(!!editingPosition, () => setEditingPosition(undefined))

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
    setLoadErrors({})
    const portfolioRequest = api.portfolio(userID)
      .then(portfolioResponse => {
        if (!current()) return
        setPortfolio(portfolioResponse)
      })
      .catch((cause: Error) => { if (current()) setLoadErrors(previous => ({ ...previous, portfolio: cause.message })) })
      .finally(() => { if (current()) onSummarySettled('portfolio') })
    const depositsRequest = api.deposits(userID)
      .then(depositResponse => {
        if (!current()) return
        const activeDeposits = depositResponse.items.filter(deposit => !deposit.closed_at).sort((a, b) => (a.maturity_at ?? '9999').localeCompare(b.maturity_at ?? '9999'))
        setDeposits(activeDeposits)
        setEditing(previous => previous && (activeDeposits.find(item => item.id === previous.id) ?? previous))
        onDepositsLoaded(activeDeposits)
      })
      .catch((cause: Error) => { if (current()) setLoadErrors(previous => ({ ...previous, deposits: cause.message })) })
      .finally(() => { if (current()) onSummarySettled('deposits') })
    const accountsRequest = api.accounts(userID)
      .then(accountResponse => {
        if (!current()) return
        setAccounts(accountResponse.items)
      })
      .catch((cause: Error) => { if (current()) setLoadErrors(previous => ({ ...previous, accounts: cause.message })) })
    Promise.allSettled([portfolioRequest, depositsRequest, accountsRequest]).then(() => { if (current()) setLoading(false) })
  }

  useEffect(() => {
    if (active) load()
  }, [active, userID, today, revision, onSummarySettled])

  useEffect(() => {
    if (!requestedDeposit) return
    setNotice('')
    setEditing(requestedDeposit)
    onDepositOpened()
  }, [requestedDeposit, onDepositOpened])

  const removeLot = async (position: Position) => {
    const lot = position.lots[position.lots.length - 1]
    const hint = position.lots.length > 1 ? ` (последняя из ${position.lots.length} покупок)` : ''
    if (!await confirmAction(`Удалить покупку ${position.ticker} от ${shownDate(lot.bought_at)}${hint}?`)) return
    api.removeHolding(lot.id).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  const removeSale = async (id: number) => {
    if (!await confirmAction('Удалить продажу? Деньги от неё уйдут из свободных, а проданное вернётся в портфель.')) return
    api.removeSale(id).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  const closeDeposit = async (deposit: Deposit) => {
    if (!await confirmAction(`Закрыть вклад «${deposit.bank || formatMoney(deposit.principal, deposit.currency)}» и вернуть его в свободные деньги?`)) return
    api.closeDeposit(deposit.id).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  const movePosition = (position: Position, accountID: number) => {
    setPositionStatus(undefined)
    api.moveHoldings(position.lots.map(lot => lot.id), accountID)
      .then(() => {
        setEditingPosition(current => current && { ...current, lots: current.lots.map(lot => ({ ...lot, account_id: accountID })) })
        setPositionStatus({ text: `Перенесено на счёт «${accounts.find(account => account.id === accountID)?.name ?? ''}».`, failed: false })
        onRefresh()
      })
      .catch((cause: Error) => setPositionStatus({ text: cause.message, failed: true }))
  }

  const positionAccount = (position: Position) => {
    const ids = new Set(position.lots.map(lot => lot.account_id ?? 0))
    return ids.size === 1 ? [...ids][0] : -1
  }

  const family = users.length > 1 && !userID
  const currentDeposits = userID ? deposits.filter(deposit => String(deposit.user_id) === userID) : deposits
  const depositEvents = upcomingDepositEvents(currentDeposits, today)
  const depositTotal = depositRubles(deposits)

  return (
    <>
      {error && <p className="error">{error}</p>}
      {loadErrors.portfolio && <p className="error" role="alert">Не удалось загрузить портфель: {loadErrors.portfolio} <button type="button" className="text" onClick={load}>Повторить</button></p>}
      {loadErrors.deposits && <p className="error" role="alert">Не удалось загрузить вклады: {loadErrors.deposits} <button type="button" className="text" onClick={load}>Повторить</button></p>}
      {loadErrors.accounts && <p className="error" role="alert">Не удалось загрузить счета: {loadErrors.accounts} <button type="button" className="text" onClick={load}>Повторить</button></p>}
      {portfolio?.warning && !portfolio.stale_prices && <p className="error">{portfolio.warning}</p>}
      <WorkspaceSection group="capital" id="deposits" title="Вклады" description="Сроки, проценты и накопительные счета" icon={<NavigationIcon name="credits" />} amount={!summariesVisible || !isSummarySettled('deposits') ? <SummaryPlaceholder /> : loadErrors.deposits ? '—' : deposits.length ? depositTotal !== undefined ? formatMoney(depositTotal) : '—' : formatMoney(0)} open={isOpen('deposits')} onToggle={onSectionToggle}>
      {loading && !portfolio && <p role="status">Загрузка…</p>}
      {depositEvents.length > 1 && <section className="deposit-events" aria-label="Ближайшие события по вкладам">
        <h2>Ближайшее по вкладам</h2>
        {depositEvents.map(event => <button type="button" className={`deposit-notice${event.days <= 1 ? ' urgent' : ''}`} key={`${event.deposit.id}-${event.kind}`} onClick={() => { setNotice(''); setEditing(event.deposit) }}>
          <span>
            <strong>{depositEventTitle(event)}</strong>
            <small>{event.deposit.bank || 'Вклад'} · {formatMoney(event.deposit.balance, event.deposit.currency)}{family && ` · ${names.get(event.deposit.user_id) ?? event.deposit.user_id}`}</small>
            <small>{shownDate(event.date)}</small>
          </span>
          <span aria-hidden="true">›</span>
        </button>)}
      </section>}
          <section>
            {!loadErrors.deposits && <p className="section-row"><button className="text section-add" disabled={!users.length} onClick={() => { setNotice(''); setAdding({ kind: 'deposit' }) }}>+ Вклад</button></p>}
            {!loading && !loadErrors.deposits && !deposits.length && <p className="empty">Вкладов пока нет. Нажмите «+ Вклад» или напишите боту: «открыл вклад 300к под 18% на 6 месяцев».</p>}
            {deposits.length > 0 && (
              ([['', deposits.filter(deposit => deposit.maturity_at)], ['Накопительные счета · снять можно в любой день', deposits.filter(deposit => !deposit.maturity_at)]] as const).map(([title, list]) => {
                return !!list.length && (
                  <div key={title || 'term'}>
                    {title && <p className="hint group-title deposit-group-title"><span>{title}</span></p>}
                    <ul className="deposit-list">
                      {list.map(deposit => <li key={deposit.id}><button type="button" className="deposit-row" onClick={() => { setNotice(''); setEditing(deposit) }}>
                        <span className="deposit-info"><strong className="capital-list-name">{deposit.bank || 'Вклад'}</strong><small className="capital-list-detail">{(deposit.current_rate_bp / 100).toLocaleString('ru-RU')}%</small><small className={`capital-list-detail deposit-term${deposit.maturity_at && daysBetween(today, deposit.maturity_at) <= 7 ? ' due' : ''}`}>{term(deposit, today)}</small>{family && <small className="capital-list-detail">{names.get(deposit.user_id) ?? deposit.user_id}</small>}</span>
                        <span className="deposit-amount"><strong className="capital-list-value">{formatMoney(deposit.balance, deposit.currency)}</strong>{deposit.expected_interest !== null && <small className="capital-list-detail profit">{signedMoney(deposit.expected_interest, deposit.currency)} за срок</small>}</span><span className="deposit-chevron" aria-hidden="true">›</span>
                      </button></li>)}
                    </ul>
                  </div>
                )})
            )}
          </section>
      </WorkspaceSection>
      {(['stock', 'crypto'] as const).map(type => {
        const { positions, closed, value } = portfolioSection(portfolio, type)
        const title = type === 'crypto' ? 'Крипта' : 'Акции'
        const amount = !summariesVisible || !isSummarySettled('portfolio')
          ? <SummaryPlaceholder />
          : portfolio && !portfolio.warning && value !== undefined ? formatMoney(value) : '—'
        const chartTicker = chartSelection[type]
        return <WorkspaceSection key={type} group="capital" id={type} title={title} description={type === 'crypto' ? 'Криптовалюта и доходность' : 'Акции и доходность'} icon={<NavigationIcon name="investments" />} amount={amount} open={isOpen(type)} onToggle={onSectionToggle}>
          {loading && !portfolio ? <p role="status">Загрузка…</p> : <>
            {!positions.length && !closed.length ? (<>
              <p className="section-row"><button className="text section-add" disabled={!users.length} onClick={() => { setNotice(''); setAdding({ kind: type }) }}>+ Покупка</button></p>
              <p className="empty">{type === 'crypto' ? 'Криптовалюты' : 'Акций'} пока нет.</p>
            </>
            ) : !!positions.length && (
              <>
                <div className="portfolio-chart-controls">
                  <button
                    type="button"
                    className={`portfolio-chart-total${chartTicker === null ? ' active' : ''}`}
                    aria-pressed={chartTicker === null}
                    onClick={() => setChartSelection(current => ({ ...current, [type]: current[type] === null ? undefined : null }))}
                  >
                    Весь портфель
                  </button>
                </div>
                {chartTicker === null && (
                  <PortfolioChart
                    userID={userID}
                    assetType={type}
                    ticker={null}
                  />
                )}
                <p className="section-row"><button className="text section-add" disabled={!users.length} onClick={() => { setNotice(''); setAdding({ kind: type }) }}>+ Покупка</button></p>
                <div className="portfolio-position-list">
                  {positions.map(position => {
                    const selected = chartTicker === position.ticker
                    return (
                      <div className="portfolio-position-item" key={`${position.user_id}-${position.asset_type}-${position.ticker}-${position.cost_currency}`}>
                        <button
                          type="button"
                          className={`portfolio-position-select${selected ? ' active' : ''}`}
                          aria-expanded={selected}
                          onClick={() => setChartSelection(current => ({ ...current, [type]: current[type] === position.ticker ? undefined : position.ticker }))}
                        >
                          <span className="portfolio-position-identity">
                            <strong className="capital-list-name">{position.ticker}</strong>
                            <small className="sub capital-list-detail" title={position.price_updated_at ? `цена обновлена ${new Date(position.price_updated_at).toLocaleString('ru-RU')}` : ''}>
                              {position.price === null ? '—' : formatPrice(position.price, position.cost_currency)}
                            </small>
                            {family && <small className="sub capital-list-detail">{names.get(position.user_id) ?? position.user_id}</small>}
                          </span>
                          <span className="portfolio-position-value">
                            <strong className="capital-list-value">{position.value === null ? '—' : formatMoney(position.value, position.cost_currency)}</strong>
                            {position.profit !== null && (
                              <small className={`sub capital-list-detail ${position.profit >= 0 ? 'profit' : 'loss'}`}>
                                {signedMoney(position.profit, position.cost_currency)}{!!position.cost && ` · ${signedPercent(position.profit, position.cost)}`}
                              </small>
                            )}
                          </span>
                          <span className="portfolio-position-chevron" aria-hidden="true">›</span>
                        </button>
                        {selected && (
                          <PortfolioChart
                            userID={userID}
                            assetType={type}
                            ticker={position.ticker}
                            onEdit={() => { setPositionStatus(undefined); setEditingPosition(position) }}
                          />
                        )}
                      </div>
                    )
                  })}
                </div>
              </>
            )}
            {!!closed.length && (
              <div>
                <h3 className="subgroup sold">
                  <span>Продано</span>
                  <span>прибыль от продаж</span>
                </h3>
                <div className="table-wrap">
                  <table className="compact">
                    <tbody>
                      {closed.map(position => (
                        <tr className="clickable" key={`${position.user_id}-${position.asset_type}-${position.ticker}-${position.cost_currency}`} onClick={() => { setPositionStatus(undefined); setEditingPosition(position) }}>
                          <td>
                            <button type="button" className="row-action" aria-label={`Открыть ${position.ticker}`} onClick={event => { event.stopPropagation(); { setPositionStatus(undefined); setEditingPosition(position) } }}>
                            <strong>{position.ticker}</strong>
                            {family && <small className="sub">{names.get(position.user_id) ?? position.user_id}</small>}
                            </button>
                          </td>
                          <td className="num">
                            <strong className={position.realized >= 0 ? 'profit' : 'loss'}>{signedMoney(position.realized, position.cost_currency)}</strong>
                          </td>
                          <td className="chevron">›</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            )}
          </>}
        </WorkspaceSection>
      })}
      {notice && <p className="notice-ok" role="status">{notice}</p>}
      {editingPosition && (
        <div className="overlay" onMouseDown={event => handleModalBackdropMouseDown(event.target, event.currentTarget, () => setEditingPosition(undefined))}>
          <div className="modal" role="dialog" aria-modal="true" aria-label={editingPosition.ticker} {...positionDialog}>
            <ModalHeading title={editingPosition.ticker} onClose={() => setEditingPosition(undefined)} />
            <Details rows={[
              ['Цена за 1 шт.', editingPosition.price === null ? '—' : formatPrice(editingPosition.price, editingPosition.cost_currency)],
              ['Количество', editingPosition.quantity.toLocaleString('ru-RU', { maximumFractionDigits: 8 })],
              ['Вложено', formatMoney(editingPosition.cost, editingPosition.cost_currency)],
              ['Стоимость', editingPosition.value === null ? '—' : formatMoney(editingPosition.value, editingPosition.cost_currency)],
              ...(editingPosition.cost_currency !== 'RUB' && editingPosition.value_rub !== null ? [['В рублях', formatMoney(editingPosition.value_rub, 'RUB')] as [string, string]] : []),
              ['Покупок', String(editingPosition.lots.length)],
              ...(editingPosition.sales.length ? [['Прибыль от продаж', signedMoney(editingPosition.realized, editingPosition.cost_currency)] as [string, string]] : []),
            ]} />
            <label>
              Счёт
              <AccountSelect accounts={accounts} userID={editingPosition.user_id} value={positionAccount(editingPosition)} onChange={id => movePosition(editingPosition, id)} />
            </label>
            {positionStatus && <p className={positionStatus.failed ? 'error' : 'hint'} role="status">{positionStatus.text}</p>}
            {editingPosition.quantity > 0 && (
              <SaleForm position={editingPosition} today={today} onSaved={() => { setEditingPosition(undefined); onRefresh() }} />
            )}
            {!!editingPosition.sales.length && (
              <details className="capital-secondary">
                <summary>Продажи · {editingPosition.sales.length}</summary>
                {editingPosition.sales.map(sale => (
                  <div className="actions" key={sale.id}>
                    <span>
                      {shownDate(sale.sold_at)} · {sale.quantity.toLocaleString('ru-RU', { maximumFractionDigits: 8 })} шт. за {formatMoney(sale.proceeds, sale.currency)} ·{' '}
                      <span className={sale.profit >= 0 ? 'profit' : 'loss'}>{signedMoney(sale.profit, sale.currency)}</span>
                    </span>
                    <button className="text danger" onClick={() => { setEditingPosition(undefined); removeSale(sale.id) }}>Удалить</button>
                  </div>
                ))}
              </details>
            )}
            <div className="actions">
              {!!editingPosition.lots.length && (
                <button className="text danger" onClick={() => { setEditingPosition(undefined); removeLot(editingPosition) }}>
                  {editingPosition.lots.length > 1 ? 'Удалить последнюю покупку' : 'Удалить'}
                </button>
              )}
              <button className="text" type="button" onClick={() => { setEditingPosition(undefined); setAdding({ kind: editingPosition.asset_type, ticker: editingPosition.ticker, currency: editingPosition.cost_currency, userID: editingPosition.user_id }) }}>＋ Докупить</button>
            </div>
          </div>
        </div>
      )}
      {adding && (adding.kind === 'deposit' ? (
        <NewDepositModal
          owner={userID ? Number(userID) : users[0]?.telegram_id ?? 0}
          users={!userID && users.length > 1 ? users : []}
          accounts={accounts}
          today={today}
          onClose={() => setAdding(undefined)}
          onSaved={message => { setAdding(undefined); setNotice(message); onRefresh() }}
        />
      ) : (
        <PurchaseModal
          type={adding.kind}
          ticker={adding.ticker}
          currency={adding.currency}
          owner={adding.userID ?? (userID ? Number(userID) : users[0]?.telegram_id ?? 0)}
          users={!adding.userID && !userID && users.length > 1 ? users : []}
          accounts={accounts}
          today={today}
          onClose={() => setAdding(undefined)}
          onSaved={message => { setAdding(undefined); setNotice(message); onRefresh() }}
        />
      ))}
      {editing && (
        <DepositModal
          deposit={editing}
          today={today}
          accounts={accounts}
          onCloseDeposit={() => { setEditing(undefined); closeDeposit(editing) }}
          onClose={() => setEditing(undefined)}
          onSaved={message => {
            setEditing(undefined)
            setNotice(message)
            onRefresh()
          }}
          onChanged={onRefresh}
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
  accounts: AccountBalance[]
  onCloseDeposit: () => void
  onClose: () => void
  onSaved: (message: string) => void
  onChanged: () => void
}

function DepositModal({ deposit, today, accounts, onCloseDeposit, onClose, onSaved, onChanged }: DepositModalProps) {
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
      setError('Для выплаты процентов в конце срока укажите дату окончания вклада.')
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
        messages.push('Название и выплата процентов сохранены.')
      }
      if (accountID !== (deposit.account_id ?? 0)) {
        await api.moveDeposit(deposit.id, accountID)
        messages.push('Вклад перенесён на другой счёт.')
      }
      if (action === 'correction') {
        const result = await api.depositBalance(deposit.id, { user_id: deposit.user_id, balance })
        messages.push(result.difference === 0
          ? 'Остаток вклада совпадает.'
          : `Остаток вклада «${title}»: ${formatMoney(result.after, result.currency)}, поправка ${result.difference > 0 ? '+' : '−'}${formatMoney(Math.abs(result.difference), result.currency)}.`)
      }
      if (action === 'prolong') {
        const created = await api.prolongDeposit(deposit.id, { rate, ...(termUnit === 'days' ? { term_days: Number(term) } : { term_months: Number(term) }) })
        messages.push(`Вклад «${title}» продлён: ${formatMoney(created.principal, created.currency)} под ${rate}%${created.maturity_at ? ` до ${shownDate(created.maturity_at)}` : ''}.`)
      }
      if (action && action !== 'correction' && action !== 'prolong') {
        const request = JSON.stringify([deposit.id, action, action === 'rate' ? undefined : amount, action === 'rate' ? rate : undefined, date])
        await api.depositOperation(deposit.id, { user_id: deposit.user_id, kind: action, amount: action === 'rate' ? undefined : amount, rate: action === 'rate' ? rate : undefined, happened_at: date, request_key: operation.current.getFor(request) })
        messages.push(action === 'rate'
          ? `Ставка вклада «${title}» с ${date}: ${rate}%.`
          : `Вклад «${title}»: ${operationLabels[action]} ${amount} ${deposit.currency} от ${date}.`)
      }
      onSaved(messages.join(' ') || 'Изменений нет.')
    } catch (cause) {
      setError((cause as Error).message)
      if (messages.length) onChanged()
    } finally {
      sending.current = false
      setSaving(false)
    }
  }

  const removeEvent = async (id: number) => {
    if (!await confirmAction('Удалить операцию по вкладу?')) return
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
      <form className="modal" role="dialog" aria-modal="true" aria-label={screen ? screen.title : `Вклад «${title}»`} {...dialog} onSubmit={submit}>
        <ModalHeading title={screen ? screen.title : `Вклад «${title}»`} back={!!screen} onClose={screen ? () => { setError(''); setAction(null) } : onClose} />
        {action === 'prolong' ? (
          <>
            <p className="hint">Вклад «{title}» · с процентами {formatMoney(deposit.payoff ?? deposit.balance, deposit.currency)}</p>
            <label>
              Новая ставка, %
              <input required inputMode="decimal" value={rate} onChange={event => setRate(event.target.value)} />
            </label>
            <label>
              Новый срок
              <span className="actions">
                <input required inputMode="numeric" value={term} onChange={event => setTerm(event.target.value)} />
                <select value={termUnit} onChange={event => setTermUnit(event.target.value as 'months' | 'days')}>
                  <option value="months">мес.</option>
                  <option value="days">дн.</option>
                </select>
              </span>
            </label>
            {deposit.maturity_at && <p className="hint">Сумма с процентами станет новым вкладом с {shownDate(deposit.maturity_at)}.</p>}
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button type="submit" disabled={saving}>{saving ? 'Сохранение…' : 'Продлить'}</button>
            </div>
          </>
        ) : screen ? (
          <>
            <p className="hint">Вклад «{title}» · сейчас {formatMoney(deposit.balance, deposit.currency)}</p>
            <label>
              {screen.field}, {action === 'rate' ? '%' : deposit.currency}
              {action === 'correction' && <input required inputMode="decimal" value={balance} onChange={event => setBalance(event.target.value)} />}
              {action === 'rate' && <input required inputMode="decimal" value={rate} onChange={event => setRate(event.target.value)} />}
              {(action === 'topup' || action === 'withdrawal') && <input required inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />}
            </label>
            {action === 'correction' && deposit.accrued_interest !== 0 && <p className="hint">Без процентов, которые ещё не зачислены ({formatMoney(deposit.accrued_interest, deposit.currency)})</p>}
            {screen.hint && <p className="hint">{screen.hint}</p>}
            {action !== 'correction' && (
              <label>
                {action === 'rate' ? 'С какой даты' : 'Когда'}
                <input required type="date" min={deposit.opened_at} max={today} value={date} onChange={event => setDate(event.target.value)} />
              </label>
            )}
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button type="submit" disabled={saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
            </div>
          </>
        ) : (
          <>
            {matured && deposit.maturity_at && (
              <div className="deposit-matured">
                <p>Срок закончился {shownDate(deposit.maturity_at)}. Что сделал банк?</p>
                <div className="deposit-actions">
                  <button type="button" onClick={onCloseDeposit}>💸 Деньги пришли на счёт</button>
                  <button type="button" onClick={() => open('prolong')}>🔁 Вклад продлён</button>
                </div>
              </div>
            )}
            <Details rows={[
              ['На вкладе', formatMoney(deposit.balance, deposit.currency)],
              ...(deposit.expected_interest !== null ? [['Доход за срок', formatMoney(deposit.expected_interest, deposit.currency)] as [string, string]] : []),
              ['Ставка', `${(deposit.current_rate_bp / 100).toLocaleString('ru-RU')}%`],
              ['Проценты', `${payoutLabels[deposit.payout]}${deposit.capitalization ? ', добавляются к вкладу' : ''}`],
              ['Срок', `${shownDate(deposit.opened_at)} — ${deposit.maturity_at ? shownDate(deposit.maturity_at) : 'бессрочно'}`],
              ...(deposit.paid_interest !== 0 ? [['Получено на счёт', formatMoney(deposit.paid_interest, deposit.currency)] as [string, string]] : []),
              ...(deposit.accrued_interest !== 0 ? [['Ещё не зачислено', formatMoney(deposit.accrued_interest, deposit.currency)] as [string, string]] : []),
              ...(deposit.next_payout_at && !deposit.matured ? [['Следующие проценты', shownDate(deposit.next_payout_at)] as [string, string]] : []),
              ...(deposit.currency !== 'RUB' && deposit.value_rub !== null ? [['С процентами в рублях', formatMoney(deposit.value_rub, 'RUB')] as [string, string]] : []),
            ]} />
            <div className="deposit-actions">
              {(['topup', 'withdrawal', 'rate', 'correction'] as const).map(item => (
                <button type="button" key={item} onClick={() => open(item)}>{depositScreens[item].button}</button>
              ))}
            </div>
            <label>
              Счёт
              <AccountSelect accounts={accounts} userID={deposit.user_id} value={accountID} onChange={setAccountID} />
            </label>
            {!!events.length && (
              <details className="capital-secondary">
                <summary>История операций · {events.length}</summary>
                {events.map(item => (
                  <div className="actions" key={item.id}>
                    <span>
                      {shownDate(item.happened_at)} · {operationLabels[item.kind]}{' '}
                      {item.kind === 'rate' ? `${item.rate_bp / 100}%` : item.kind === 'capitalize' || item.kind === 'pay_out' ? '' : formatMoney(item.amount, deposit.currency)}
                    </span>
                    <button className="text danger" type="button" aria-label={`Удалить операцию от ${shownDate(item.happened_at)}`} onClick={() => removeEvent(item.id)}>Удалить</button>
                  </div>
                ))}
              </details>
            )}
            <details className="capital-secondary">
              <summary>Название и выплата процентов</summary>
              <div className="modal-fields">
                <label>
                  Название вклада
                  <input value={bank} onChange={event => setBank(event.target.value)} placeholder="Например, Альфа-Банк" />
                </label>
                <label>
                  Выплата процентов
                  <select value={payout} onChange={event => setPayout(event.target.value as Deposit['payout'])}>
                    <option value="daily">Ежедневно</option>
                    <option value="monthly">Ежемесячно</option>
                    <option value="quarterly">Ежеквартально</option>
                    <option value="yearly">Ежегодно</option>
                    <option value="end">В конце срока</option>
                  </select>
                </label>
                {payout === 'end' && (
                  <label>
                    Дата окончания вклада
                    <input type="date" min={deposit.opened_at} value={maturityAt} onChange={event => setMaturityAt(event.target.value)} />
                  </label>
                )}
              </div>
            </details>
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button className="text danger" type="button" onClick={onCloseDeposit}>Закрыть вклад</button>
              <button type="submit" disabled={saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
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

function PurchaseModal({ type, ticker: fixedTicker, currency: fixedCurrency, owner, users, accounts, today, onClose, onSaved }: PurchaseModalProps) {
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

type NewDepositModalProps = {
  owner: number
  users: User[]
  accounts: AccountBalance[]
  today: string
  onClose: () => void
  onSaved: (message: string) => void
}

function NewDepositModal({ owner, users, accounts, today, onClose, onSaved }: NewDepositModalProps) {
  const dialog = useModalFocus(true, onClose)
  const [userID, setUserID] = useState(owner)
  const [bank, setBank] = useState('')
  const [amount, setAmount] = useState('')
  const [rate, setRate] = useState('')
  const [months, setMonths] = useState('')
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
    setSaving(true)
    setError('')
    try {
      const deposit = await api.createDeposit({ user_id: userID, bank, principal: amount, currency, rate, opened_at: date, term_months: months.trim() ? Number(months) : undefined, payout, capitalization, account_id: accountID })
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
        {users.length > 1 && (
          <label>
            Член семьи
            <select value={userID} onChange={event => { setUserID(Number(event.target.value)); setAccountID(0) }}>
              {users.map(user => <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>)}
            </select>
          </label>
        )}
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
        <label>
          Срок, мес.
          <input type="number" min="1" max="120" placeholder="без срока — накопительный счёт" value={months} onChange={event => setMonths(event.target.value)} />
        </label>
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

function SaleForm({ position, today, onSaved }: { position: Position; today: string; onSaved: () => void }) {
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
      <p className="hint">Продать</p>
      <label>
        Сколько продано, шт.
        <span className="actions">
          <input required inputMode="decimal" value={quantity} onChange={event => setQuantity(event.target.value)} />
          <button className="text" type="button" onClick={() => setQuantity(position.quantity.toLocaleString('en-US', { useGrouping: false, maximumFractionDigits: 8 }))}>Всё</button>
        </span>
      </label>
      <label>
        Получено, {position.cost_currency}
        <input inputMode="decimal" required={date !== today} placeholder={date === today ? 'по текущей цене' : ''} value={proceeds} onChange={event => setProceeds(event.target.value)} />
      </label>
      <label>
        Комиссия брокера или биржи, %
        <input inputMode="decimal" placeholder="0" value={fee} onChange={event => setFee(event.target.value)} />
      </label>
      <label>
        Дата продажи
        <input required type="date" max={today} value={date} onChange={event => setDate(event.target.value)} />
      </label>
      {error && <p className="error">{error}</p>}
      <button type="submit" disabled={busy}>Записать продажу</button>
    </form>
  )
}

function Details({ rows }: { rows: [string, string][] }) {
  return (
    <dl className="details">
      {rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
    </dl>
  )
}

const signedMoney = (value: number, currency: string) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${formatMoney(Math.abs(value), currency)}`

const signedPercent = (value: number, base: number) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${Math.abs((value / base) * 100).toFixed(1).replace('.', ',')}%`

const shownDate = (date: string) => chartDay(date).toLocaleDateString('ru-RU')

const term = (deposit: Deposit, today: string) => {
  if (!deposit.maturity_at) return 'без срока'
  const days = daysBetween(today, deposit.maturity_at)
  if (days <= 0) return `срок закончился ${shownDate(deposit.maturity_at)}`
  return `до ${shownDate(deposit.maturity_at)}\n${relativeDay(deposit.maturity_at, today)}`
}
