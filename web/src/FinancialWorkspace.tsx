import { t } from './i18n.ts'
import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { loadMarketSnapshot } from './marketSnapshot'
import { useRequestGuard } from './useRequestGuard'
import { Accounts } from './Accounts'
import { Investments } from './Investments'
import { Debts } from './Debts'
import { groupByPerson, summaryTotals } from './debtGroups'
import { Credits } from './Credits'
import { SectionAddButton } from './SectionAddButton'
import { Receipts } from './Receipts'
import { NavigationIcon } from './BottomNavigation'
import { SummaryPlaceholder, WorkspaceSection, WorkspaceShortcuts, useWorkspaceSections } from './WorkspaceSections'
import type { CapitalSectionID, SettlementSectionID } from './navigation'
import { WorkspaceToolbar } from './WorkspaceToolbar'
import { formatMoney } from './format'
import { daysBetween, relativeDay } from './date'
import { depositEventTitle, upcomingDepositEvents } from './depositDates'
import { useSummaryReveal } from './useSummaryReveal'
import type { AccountList, CreditResponse, DebtList, Deposit, NetWorth, ReceiptListItem, User } from './types'

type Props = { users: User[]; today: string; localToday: string }

const capitalSections = [
  { id: 'accounts', title: 'На счетах', icon: 'finances' },
  { id: 'deposits', title: 'Вклады', icon: 'credits' },
  { id: 'stock', title: 'Акции', icon: 'investments' },
  { id: 'crypto', title: 'Крипта', icon: 'investments' },
] as const
const capitalSummarySources = ['netWorth', 'accounts', 'portfolio', 'deposits']

export function Finances({ users, today, localToday, active, investmentRevision = 0 }: Props & { active: boolean; investmentRevision?: number }) {
  const userID = String(users[0]?.telegram_id ?? '')
  const [localRevision, setRevision] = useState(0)
  const [quoteRevision, setQuoteRevision] = useState(0)
  const revision = localRevision + investmentRevision
  const { isOpen, toggleSection, showSection } = useWorkspaceSections<CapitalSectionID>('capital')
  const [accounts, setAccounts] = useState<AccountList>()
  const [worth, setWorth] = useState<NetWorth>()
  const [worthLoading, setWorthLoading] = useState(true)
  const [error, setError] = useState('')
  const [deposits, setDeposits] = useState<Deposit[]>([])
  const [requestedDeposit, setRequestedDeposit] = useState<Deposit | null>(null)
  const summaryScope = `${userID}:${revision}:${today}`
  const { visible: summariesVisible, isSettled: summarySettled, markSettled } = useSummaryReveal(summaryScope, capitalSummarySources)
  const settleAccountsSummary = useCallback(() => markSettled('accounts'), [markSettled])
  const refresh = useCallback(() => setRevision(value => value + 1), [])
  const refreshQuotes = () => setQuoteRevision(value => value + 1)
  const depositOpened = useCallback(() => setRequestedDeposit(null), [])
  const beginRequest = useRequestGuard(userID)
  useEffect(() => {
    if (!active) return
    const current = beginRequest()
    setError('')
    setWorthLoading(true)
    loadMarketSnapshot(cached => api.netWorth(userID, cached), snapshot => {
      if (!current()) return false
      setWorth(snapshot)
      markSettled('netWorth')
      return true
    })
      .then(response => { if (current()) setWorth(response) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => {
        if (current()) {
          setWorthLoading(false)
          markSettled('netWorth')
        }
      })
  }, [active, beginRequest, markSettled, revision, quoteRevision, today])
  const nextEvent = upcomingDepositEvents(deposits, localToday)[0]
  return (
    <section className="workspace section-workspace capital-workspace" aria-labelledby="page-title">
      <WorkspaceShortcuts group="capital" items={capitalSections} isOpen={isOpen} onSelect={showSection} label={t('Разделы капитала')} />
      <WorkspaceToolbar label={t('Капитал')}>
        <div className="capital-total" aria-busy={worthLoading || undefined}>
          <span>{t('Итого')}</span>
          {!summarySettled('netWorth') ? <strong key="pending"><SummaryPlaceholder /></strong> : <strong key="value">{worth && !worth.warning && !error ? formatMoney(worth.total) : '—'}</strong>}
          <span className="capital-total-detail">{t('Счета, вклады и инвестиции с учётом долгов')}</span>
        </div>
      </WorkspaceToolbar>
      {error && <p className="error">{error}</p>}
      {worth?.warning && <p className="error">{worth.warning}</p>}
      {worth?.stale_prices && <p className="hint">{t('Часть котировок ещё не обновилась. Пока показаны сохранённые цены.')} <button type="button" className="text" onClick={refreshQuotes} disabled={worthLoading}>{t('Повторить')}</button></p>}
      {nextEvent && <section className="capital-upcoming" aria-label={t('Ближайшее событие по вкладам')}>
        <button type="button" className={`deposit-notice${nextEvent.days <= 1 ? ' urgent' : ''}`} onClick={() => setRequestedDeposit(nextEvent.deposit)}>
          <span><strong>{depositEventTitle(nextEvent)}</strong><small>{nextEvent.deposit.bank || t('Вклад')} · {formatMoney(nextEvent.deposit.balance, nextEvent.deposit.currency)}</small></span><span aria-hidden="true">›</span>
        </button>
      </section>}
      <div className="workspace-sections" key={`sections-${userID}`}>
        <WorkspaceSection group="capital" id="accounts" title={t('На счетах')} description={t('Карты, наличные и переводы')} icon={<NavigationIcon name="finances" />} amount={!summariesVisible || !summarySettled('accounts') ? <SummaryPlaceholder /> : accounts && !accounts.warning ? formatMoney(accounts.total_rub) : '—'} open={isOpen('accounts')} onToggle={toggleSection}>
          <Accounts users={users} today={today} userID={userID} revision={revision} screenActive={active} onRefresh={refresh} onLoaded={setAccounts} onSummarySettled={settleAccountsSummary} />
        </WorkspaceSection>
        <Investments users={users} today={today} localToday={localToday} userID={userID} revision={revision} quoteRevision={quoteRevision} active={active} onRefresh={refresh} isOpen={isOpen} onSectionToggle={toggleSection} onDepositsLoaded={setDeposits} requestedDeposit={requestedDeposit} onDepositOpened={depositOpened} summariesVisible={summariesVisible} isSummarySettled={summarySettled} onSummarySettled={markSettled} />
      </div>
    </section>
  )
}

const settlementSections = [
  { id: 'debts', title: 'Долги', icon: 'debts' },
  { id: 'receipts', title: 'Чеки', icon: 'receipts' },
  { id: 'credits', title: 'Кредиты', icon: 'credits' },
] as const

export function Settlements({ users, today, localToday, initialSection }: Props & { initialSection?: SettlementSectionID }) {
  const userID = String(users[0]?.telegram_id ?? '')
  const [debts, setDebts] = useState<DebtList | null>()
  const [receipts, setReceipts] = useState<ReceiptListItem[] | null>()
  const [credits, setCredits] = useState<CreditResponse[] | null>()
  const { isOpen, toggleSection, showSection } = useWorkspaceSections<SettlementSectionID>('settlement', initialSection)
  const activeCredits = credits?.filter(item => item.active) ?? []
  const nextPayment = activeCredits.map(item => item.next_due_at).filter(date => date >= localToday).sort()[0]
  const paymentHint = nextPayment && daysBetween(localToday, nextPayment) <= 7 ? <span className="due">{t('Платёж')} {relativeDay(nextPayment, localToday)}</span> : undefined
  const debtTotals = debts ? summaryTotals(groupByPerson(debts.items, localToday)) : undefined
  return (
    <section className="workspace section-workspace settlements-workspace" aria-labelledby="page-title">
      <WorkspaceShortcuts group="settlement" items={settlementSections} isOpen={isOpen} onSelect={showSection} label={t('Разделы долгов')} />
      <div className="workspace-sections">
        <WorkspaceSection group="settlement" id="debts" title={t('Долги')} description={t('Мне должны и я должен')} icon={<NavigationIcon name="debts" />} amount={debts === undefined ? <SummaryPlaceholder /> : debts && !debts.warning ? <span className="workspace-section-summary"><span className={debtTotals?.owed ? 'profit' : undefined}>{t('Мне')} {formatMoney(debtTotals?.owed ?? 0)}</span><span className={debtTotals?.owe ? 'loss' : undefined}>{t('Я')} {formatMoney(debtTotals?.owe ?? 0)}</span></span> : '—'} open={isOpen('debts')} onToggle={toggleSection}>
          <Debts key={`debts-${userID}`} today={localToday} userID={userID} active={isOpen('debts')} onLoaded={setDebts} onFailed={() => setDebts(null)} onPersonOpen={() => showSection('debts')} />
        </WorkspaceSection>
        <WorkspaceSection group="settlement" id="receipts" title={t('Чеки')} description={t('Разделение покупок')} icon={<NavigationIcon name="receipts" />} amount={receipts === undefined ? <SummaryPlaceholder /> : receipts ? t('В работе: {n}', { n: receipts.length }) : '—'} open={isOpen('receipts')} onToggle={toggleSection} headerAction={<SectionAddButton label={t('Создать чек')} onClick={() => { window.location.hash = 'receipt=new' }} />}>
          <Receipts onLoaded={setReceipts} onFailed={() => setReceipts(null)} />
        </WorkspaceSection>
        <Credits key={`credits-${userID}`} users={users} today={today} localToday={localToday} userID={userID} open={isOpen('credits')} onToggle={toggleSection} amount={credits === undefined ? <SummaryPlaceholder /> : credits ? paymentHint || t('Активных: {n}', { n: activeCredits.length }) : '—'} onLoaded={setCredits} onFailed={() => setCredits(null)} />
      </div>
    </section>
  )
}
