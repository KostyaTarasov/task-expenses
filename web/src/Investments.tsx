import { locale, t } from './i18n.ts'
import { useRequestGuard } from './useRequestGuard'
import { handleModalBackdropMouseDown, useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { useEffect, useState } from 'react'
import { SectionAddButton } from './SectionAddButton'
import { api } from './api'
import { loadMarketSnapshot } from './marketSnapshot'
import { confirmAction } from './telegram'
import { AccountSelect } from './Accounts'
import { accountLabel, formatMoney, formatPrice } from './format'
import { PortfolioChart } from './PortfolioChart'
import { daysBetween, relativeDay, shownDate } from './date'
import { depositEventTitle, depositRubles, upcomingDepositEvents } from './depositDates'
import { SummaryPlaceholder, WorkspaceSection } from './WorkspaceSections'
import type { CapitalSectionID } from './navigation'
import { NavigationIcon } from './BottomNavigation'
import { portfolioSection } from './portfolioSection'
import type { AccountBalance, Deposit, Portfolio, Position, User } from './types'
import { DepositModal } from './DepositModal'
import { PurchaseModal } from './PurchaseModal'
import { NewDepositModal } from './NewDepositModal'
import { SaleForm } from './SaleForm'
import { Details } from './Details'

type Props = {
  users: User[]
  today: string
  localToday: string
  userID: string
  revision: number
  quoteRevision: number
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

export function Investments({ users, today, localToday, userID, revision, quoteRevision, active, onRefresh, isOpen, onSectionToggle, onDepositsLoaded, requestedDeposit, onDepositOpened, summariesVisible, isSummarySettled, onSummarySettled }: Props) {
  const [portfolio, setPortfolio] = useState<Portfolio>()
  const [deposits, setDeposits] = useState<Deposit[]>([])
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [portfolioLoading, setPortfolioLoading] = useState(true)
  const [depositsLoading, setDepositsLoading] = useState(true)
  const [error, setError] = useState('')
  const [loadErrors, setLoadErrors] = useState<{ portfolio?: string; deposits?: string; accounts?: string }>({})
  const [notice, setNotice] = useState('')
  const [editing, setEditing] = useState<Deposit>()
  const [editingPosition, setEditingPosition] = useState<Position>()
  const [adding, setAdding] = useState<{ kind: 'deposit' } | { kind: 'stock' | 'crypto'; ticker?: string; currency?: string; userID?: number }>()
  const [positionStatus, setPositionStatus] = useState<{ text: string; failed: boolean }>()
  const [chartSelection, setChartSelection] = useState<Partial<Record<'stock' | 'crypto', string | null>>>({})
  const positionDialog = useModalFocus(!!editingPosition, () => setEditingPosition(undefined))

  const beginPortfolioRequest = useRequestGuard(userID)
  const loadPortfolio = () => {
    const current = beginPortfolioRequest()
    if (!current()) return
    setPortfolioLoading(true)
    setLoadErrors(previous => ({ ...previous, portfolio: undefined }))
    loadMarketSnapshot(cached => api.portfolio(userID, cached), snapshot => {
      if (!current()) return false
      setPortfolio(snapshot)
      onSummarySettled('portfolio')
      return true
    })
      .then(response => { if (current()) setPortfolio(response) })
      .catch((cause: Error) => { if (current()) setLoadErrors(previous => ({ ...previous, portfolio: cause.message })) })
      .finally(() => {
        if (!current()) return
        setPortfolioLoading(false)
        onSummarySettled('portfolio')
      })
  }

  const beginRequest = useRequestGuard(userID)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setDepositsLoading(true)
    setError('')
    setLoadErrors(previous => ({ ...previous, deposits: undefined, accounts: undefined }))
    api.deposits(userID)
      .then(depositResponse => {
        if (!current()) return
        const activeDeposits = depositResponse.items.filter(deposit => !deposit.closed_at).sort((a, b) => (a.maturity_at ?? '9999').localeCompare(b.maturity_at ?? '9999'))
        setDeposits(activeDeposits)
        setEditing(previous => previous && (activeDeposits.find(item => item.id === previous.id) ?? previous))
        onDepositsLoaded(activeDeposits)
      })
      .catch((cause: Error) => { if (current()) setLoadErrors(previous => ({ ...previous, deposits: cause.message })) })
      .finally(() => {
        if (!current()) return
        setDepositsLoading(false)
        onSummarySettled('deposits')
      })
    api.accounts(userID)
      .then(accountResponse => {
        if (!current()) return
        setAccounts(accountResponse.items)
      })
      .catch((cause: Error) => { if (current()) setLoadErrors(previous => ({ ...previous, accounts: cause.message })) })
  }

  useEffect(() => {
    if (active) load()
  }, [active, userID, today, revision, onSummarySettled])

  useEffect(() => {
    if (active) loadPortfolio()
  }, [active, userID, today, revision, quoteRevision, onSummarySettled])

  useEffect(() => {
    if (!requestedDeposit) return
    setNotice('')
    setEditing(requestedDeposit)
    onDepositOpened()
  }, [requestedDeposit, onDepositOpened])

  const removeLot = async (position: Position) => {
    const lot = position.lots[position.lots.length - 1]
    const hint = position.lots.length > 1 ? ` (${t('последняя из {n} покупок', { n: position.lots.length })})` : ''
    if (!await confirmAction(t('Удалить покупку {ticker} от {date}{hint}?', { ticker: position.ticker, date: shownDate(lot.bought_at), hint }))) return
    api.removeHolding(lot.id).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  const removeSale = async (id: number) => {
    if (!await confirmAction(t('Удалить продажу? Деньги от неё уйдут из свободных, а проданное вернётся в портфель.'))) return
    api.removeSale(id).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  const closeDeposit = async (deposit: Deposit) => {
    const accountID = deposit.account_id ?? 0
    const account = accounts.find(item => item.id === accountID && item.user_id === deposit.user_id)
    const destination = account ? accountLabel(account) : accountID === 0 ? t('Основной · RUB') : t('не удалось загрузить')
    const currency = account?.currency ?? (accountID === 0 ? 'RUB' : '')
    const rateHint = currency && currency !== deposit.currency ? '\n' + t('Для зачисления на счёт в другой валюте нужен курс на дату закрытия.') : ''
    if (!await confirmAction(t('Закрыть вклад «{name}»?\nПривязанный счёт: {dest}{hint}', { name: deposit.bank || formatMoney(deposit.principal, deposit.currency), dest: destination, hint: rateHint }))) return
    api.closeDeposit(deposit.id).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  const movePosition = (position: Position, accountID: number) => {
    setPositionStatus(undefined)
    api.moveHoldings(position.lots.map(lot => lot.id), accountID)
      .then(() => {
        setEditingPosition(current => current && { ...current, lots: current.lots.map(lot => ({ ...lot, account_id: accountID })) })
        setPositionStatus({ text: t('Перенесено на счёт «{name}».', { name: accounts.find(account => account.id === accountID)?.name ?? '' }), failed: false })
        onRefresh()
      })
      .catch((cause: Error) => setPositionStatus({ text: cause.message, failed: true }))
  }

  const positionAccount = (position: Position) => {
    const ids = new Set(position.lots.map(lot => lot.account_id ?? 0))
    return ids.size === 1 ? [...ids][0] : -1
  }

  const currentDeposits = userID ? deposits.filter(deposit => String(deposit.user_id) === userID) : deposits
  const depositEvents = upcomingDepositEvents(currentDeposits, localToday)
  const depositTotal = depositRubles(deposits)
  const depositSummary = !summariesVisible || !isSummarySettled('deposits') ? <SummaryPlaceholder />
    : loadErrors.deposits || depositTotal === undefined ? '—' : deposits.length ? formatMoney(depositTotal) : <small className="hint">{t('Пока нет')}</small>

  return (
    <>
      {error && <p className="error">{error}</p>}
      {loadErrors.deposits && <p className="error" role="alert">{t('Не удалось загрузить вклады:')} {loadErrors.deposits} <button type="button" className="text" onClick={load}>{t('Повторить')}</button></p>}
      {loadErrors.accounts && <p className="error" role="alert">{t('Не удалось загрузить счета:')} {loadErrors.accounts} <button type="button" className="text" onClick={load}>{t('Повторить')}</button></p>}
      <WorkspaceSection group="capital" id="deposits" title={t('Вклады')} description={t('Сроки, проценты и накопительные счета')} icon={<NavigationIcon name="credits" />} amount={depositSummary} headerAction={!loadErrors.deposits && <SectionAddButton label={t('Добавить вклад')} disabled={!users.length} onClick={() => { setNotice(''); setAdding({ kind: 'deposit' }) }} />} open={isOpen('deposits')} onToggle={onSectionToggle}>
      {depositsLoading && !deposits.length && <p role="status">{t('Загрузка…')}</p>}
      {depositEvents.length > 1 && <section className="deposit-events" aria-label={t('Ближайшие события по вкладам')}>
        <h2>{t('Ближайшее по вкладам')}</h2>
        {depositEvents.map(event => <button type="button" className={`deposit-notice${event.days <= 1 ? ' urgent' : ''}`} key={`${event.deposit.id}-${event.kind}`} onClick={() => { setNotice(''); setEditing(event.deposit) }}>
          <span>
            <strong>{depositEventTitle(event)}</strong>
            <small>{event.deposit.bank || t('Вклад')} · {formatMoney(event.deposit.balance, event.deposit.currency)}</small>
            <small>{shownDate(event.date)}</small>
          </span>
          <span aria-hidden="true">›</span>
        </button>)}
      </section>}
          <section>
            {deposits.length > 0 && (
              ([['', deposits.filter(deposit => deposit.maturity_at)], [t('Накопительные счета · снять можно в любой день'), deposits.filter(deposit => !deposit.maturity_at)]] as const).map(([title, list]) => {
                return !!list.length && (
                  <div key={title || 'term'}>
                    {title && <p className="hint group-title deposit-group-title"><span>{title}</span></p>}
                    <ul className="deposit-list">
                      {list.map(deposit => <li key={deposit.id}><button type="button" className="deposit-row" onClick={() => { setNotice(''); setEditing(deposit) }}>
                        <span className="deposit-info"><strong className="capital-list-name">{deposit.bank || t('Вклад')}</strong><small className="capital-list-detail">{(deposit.current_rate_bp / 100).toLocaleString(locale())}%</small><small className={`capital-list-detail deposit-term${deposit.maturity_at && daysBetween(localToday, deposit.maturity_at) <= 7 ? ' due' : ''}`}>{term(deposit, localToday)}</small></span>
                        <span className="deposit-amount"><strong className="capital-list-value">{formatMoney(deposit.balance, deposit.currency)}</strong>{deposit.expected_interest !== null && <small className="capital-list-detail profit">{signedMoney(deposit.expected_interest, deposit.currency)} {t('за срок')}</small>}</span><span className="deposit-chevron" aria-hidden="true">›</span>
                      </button></li>)}
                    </ul>
                  </div>
                )})
            )}
          </section>
      </WorkspaceSection>
      {(['stock', 'crypto'] as const).map(type => {
        const { positions, closed, value } = portfolioSection(portfolio, type)
        const allPositions = [...positions, ...closed]
        const allLots = allPositions.flatMap(position => position.lots)
        const allSales = allPositions.flatMap(position => position.sales)
        const title = type === 'crypto' ? t('Крипта') : t('Акции')
        const cryptoIconExt = (ticker: string) => ticker === 'PEPE' ? '.jpeg' : '.png'
        const iconDirectory = type === 'crypto' ? '/crypto-icons' : '/stock-icons'
        const amount = !isSummarySettled('portfolio')
          ? <SummaryPlaceholder />
          : !portfolio || loadErrors.portfolio || portfolio.warning || value === undefined ? '—'
            : positions.length || closed.length ? formatMoney(value) : <small className="hint">{t('Пока нет')}</small>
        const chartTicker = chartSelection[type]
        const addPurchase = <SectionAddButton label={t(type === 'crypto' ? 'Покупка крипты' : 'Покупка акций')} disabled={!users.length} onClick={() => { setNotice(''); setAdding({ kind: type }) }} />
        return <WorkspaceSection key={type} group="capital" id={type} title={title} description={type === 'crypto' ? t('Криптовалюта и доходность') : t('Акции и доходность')} icon={<NavigationIcon name="investments" />} amount={amount} headerAction={!positions.length && !loadErrors.portfolio && (!portfolioLoading || portfolio) ? addPurchase : undefined} open={isOpen(type)} onToggle={onSectionToggle}>
          {loadErrors.portfolio && <p className="error" role="alert">{t('Не удалось загрузить портфель:')} {loadErrors.portfolio} <button type="button" className="text" onClick={loadPortfolio}>{t('Повторить')}</button></p>}
          {portfolio?.warning && !portfolio.stale_prices && <p className="error">{portfolio.warning}</p>}
          {portfolioLoading && !portfolio ? <p role="status">{t('Загрузка…')}</p> : <>
            {!!positions.length && (
              <>
                <div className="portfolio-chart-controls">
                  <button
                    type="button"
                    className={`portfolio-chart-total${chartTicker === null ? ' active' : ''}`}
                    aria-pressed={chartTicker === null}
                    onClick={() => setChartSelection(current => ({ ...current, [type]: current[type] === null ? undefined : null }))}
                  >
                    {t('Весь портфель')}
                    <span className="portfolio-position-chevron" aria-hidden="true">›</span>
                  </button>
                  {addPurchase}
                </div>
                {chartTicker === null && (
                  <PortfolioChart
                    userID={userID}
                    assetType={type}
                    ticker={null}
                    lots={allLots}
                    sales={allSales}
                  />
                )}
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
                            <div className="portfolio-position-label">
                              <span className="portfolio-position-icon-frame">
                                <img src={`${iconDirectory}/${position.ticker}${type === 'crypto' ? cryptoIconExt(position.ticker) : '.png'}`} alt="" className="portfolio-position-icon" onError={(event) => {
                                  const fallback = `${iconDirectory}/default-icon.png`
                                  if (event.currentTarget.getAttribute('src') !== fallback) event.currentTarget.src = fallback
                                }} />
                              </span>
                              <strong className="capital-list-name">{position.ticker}</strong>
                            </div>
                            <small className="sub capital-list-detail" title={position.price_updated_at ? t('цена обновлена {date}', { date: new Date(position.price_updated_at).toLocaleString(locale()) }) : ''}>
                              {position.price === null ? '—' : formatPrice(position.price, position.cost_currency)}
                            </small>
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
                            lots={position.lots}
                            sales={position.sales}
                            onEdit={() => { setPositionStatus(undefined); setEditingPosition(position) }}
                          />
                        )}
                      </div>
                    )
                  })}
                </div>
                {type === 'crypto' && portfolio?.coinmarketcap && (
                  <a className="portfolio-price-source" href="https://coinmarketcap.com/" target="_blank" rel="noreferrer">Data provided by CoinMarketCap.com</a>
                )}
              </>
            )}
            {!!closed.length && (
              <div>
                <h3 className="subgroup sold">
                  <span>{t('Продано')}</span>
                  <span>{t('прибыль от продаж')}</span>
                </h3>
                <div className="table-wrap">
                  <table className="compact">
                    <tbody>
                      {closed.map(position => (
                        <tr className="clickable" key={`${position.user_id}-${position.asset_type}-${position.ticker}-${position.cost_currency}`} onClick={() => { setPositionStatus(undefined); setEditingPosition(position) }}>
                          <td>
                            <button type="button" className="row-action" aria-label={t('Открыть {ticker}', { ticker: position.ticker })} onClick={event => { event.stopPropagation(); { setPositionStatus(undefined); setEditingPosition(position) } }}>
                            <strong>{position.ticker}</strong>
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
              [t('Цена за 1 шт.'), editingPosition.price === null ? '—' : formatPrice(editingPosition.price, editingPosition.cost_currency)],
              [t('Количество'), editingPosition.quantity.toLocaleString(locale(), { maximumFractionDigits: 8 })],
              [t('Вложено'), formatMoney(editingPosition.cost, editingPosition.cost_currency)],
              [t('Стоимость'), editingPosition.value === null ? '—' : formatMoney(editingPosition.value, editingPosition.cost_currency)],
              ...(editingPosition.cost_currency !== 'RUB' && editingPosition.value_rub !== null ? [[t('В рублях'), formatMoney(editingPosition.value_rub, 'RUB')] as [string, string]] : []),
              [t('Покупок'), String(editingPosition.lots.length)],
              ...(editingPosition.sales.length ? [[t('Прибыль от продаж'), signedMoney(editingPosition.realized, editingPosition.cost_currency)] as [string, string]] : []),
            ]} />
            <label>
              {t('Счёт')}
              <AccountSelect accounts={accounts} userID={editingPosition.user_id} value={positionAccount(editingPosition)} onChange={id => movePosition(editingPosition, id)} />
            </label>
            {positionStatus && <p className={positionStatus.failed ? 'error' : 'hint'} role="status">{positionStatus.text}</p>}
            {editingPosition.quantity > 0 && (
              <SaleForm position={editingPosition} today={today} onSaved={() => { setEditingPosition(undefined); onRefresh() }} />
            )}
            {!!editingPosition.sales.length && (
              <details className="capital-secondary">
                <summary>{t('Продажи')} · {editingPosition.sales.length}</summary>
                {editingPosition.sales.map(sale => (
                  <div className="actions" key={sale.id}>
                    <span>
                      {shownDate(sale.sold_at)} · {sale.quantity.toLocaleString(locale(), { maximumFractionDigits: 8 })} {t('шт. за')} {formatMoney(sale.proceeds, sale.currency)} ·{' '}
                      <span className={sale.profit >= 0 ? 'profit' : 'loss'}>{signedMoney(sale.profit, sale.currency)}</span>
                    </span>
                    <button className="text danger" onClick={() => { setEditingPosition(undefined); removeSale(sale.id) }}>{t('Удалить')}</button>
                  </div>
                ))}
              </details>
            )}
            <div className="actions">
              {!!editingPosition.lots.length && (
                <button className="text danger" onClick={() => { setEditingPosition(undefined); removeLot(editingPosition) }}>
                  {editingPosition.lots.length > 1 ? t('Удалить последнюю покупку') : t('Удалить')}
                </button>
              )}
              <button className="text" type="button" onClick={() => { setEditingPosition(undefined); setAdding({ kind: editingPosition.asset_type, ticker: editingPosition.ticker, currency: editingPosition.cost_currency, userID: editingPosition.user_id }) }}>＋ {t('Докупить')}</button>
            </div>
          </div>
        </div>
      )}
      {adding && (adding.kind === 'deposit' ? (
        <NewDepositModal
          owner={userID ? Number(userID) : users[0]?.telegram_id ?? 0}
          accounts={accounts}
          today={today}
          onClose={() => setAdding(undefined)}
          onSaved={message => { setAdding(undefined); setNotice(message); if (!isOpen('deposits')) onSectionToggle('deposits'); onRefresh() }}
        />
      ) : (
        <PurchaseModal
          type={adding.kind}
          ticker={adding.ticker}
          currency={adding.currency}
          owner={adding.userID ?? (userID ? Number(userID) : users[0]?.telegram_id ?? 0)}
          accounts={accounts}
          today={today}
          onClose={() => setAdding(undefined)}
          onSaved={message => { setAdding(undefined); setNotice(message); if (!isOpen(adding.kind)) onSectionToggle(adding.kind); onRefresh() }}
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

const signedMoney = (value: number, currency: string) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${formatMoney(Math.abs(value), currency)}`

const signedPercent = (value: number, base: number) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${Math.abs((value / base) * 100).toFixed(1).replace('.', ',')}%`

const term = (deposit: Deposit, today: string) => {
  if (!deposit.maturity_at) return t('без срока')
  const days = daysBetween(today, deposit.maturity_at)
  if (days <= 0) return t('срок закончился {date}', { date: shownDate(deposit.maturity_at) })
  return `${t('до')} ${shownDate(deposit.maturity_at)}\n${relativeDay(deposit.maturity_at, today)}`
}
