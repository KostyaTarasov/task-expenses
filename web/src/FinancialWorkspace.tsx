import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { useRequestGuard } from './useRequestGuard'
import { Accounts } from './Accounts'
import { Investments } from './Investments'
import { Debts } from './Debts'
import { Credits } from './Credits'
import { Receipts } from './Receipts'
import { NavigationIcon } from './BottomNavigation'
import { SummaryPlaceholder, WorkspaceSection, WorkspaceShortcuts, useWorkspaceSections } from './WorkspaceSections'
import type { CapitalSectionID, SettlementSectionID } from './navigation'
import { WorkspaceToolbar } from './WorkspaceToolbar'
import { formatMoney } from './format'
import { daysBetween, relativeDay } from './date'
import { depositEventTitle, upcomingDepositEvents } from './depositDates'
import { useSummaryReveal } from './useSummaryReveal'
import type { AccountList, CreditResponse, DebtList, Deposit, NetWorth, SharedReceiptView, User } from './types'

type Props = { users: User[]; today: string; localToday: string }

const capitalSections = [
  { id: 'accounts', title: 'На счетах', icon: 'finances' },
  { id: 'deposits', title: 'Вклады', icon: 'credits' },
  { id: 'stock', title: 'Акции', icon: 'investments' },
  { id: 'crypto', title: 'Крипта', icon: 'investments' },
] as const
const capitalSummarySources = ['netWorth', 'accounts', 'portfolio', 'deposits']

export function Finances({ users, today, localToday, active, onFirstExpense }: Props & { active: boolean; onFirstExpense: () => void }) {
  const userID = String(users[0]?.telegram_id ?? '')
  const [revision, setRevision] = useState(0)
  const [noOperations, setNoOperations] = useState(false)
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
  const depositOpened = useCallback(() => setRequestedDeposit(null), [])
  const beginRequest = useRequestGuard(userID)
  useEffect(() => {
    setNoOperations(false)
    if (!active || !userID) return
    const controller = new AbortController()
    const filters = { user_id: userID, limit: '1' }
    Promise.all([api.expenses(filters, controller.signal), api.incomes(filters, controller.signal)])
      .then(([expenses, incomes]) => {
        if (!controller.signal.aborted) setNoOperations(expenses.total_count === 0 && incomes.total_count === 0)
      })
      .catch(() => {})
    return () => controller.abort()
  }, [active, userID])

  useEffect(() => {
    if (!active) return
    const current = beginRequest()
    setError('')
    setWorthLoading(true)
    api.netWorth(userID)
      .then(response => { if (current()) setWorth(response) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => {
        if (current()) {
          setWorthLoading(false)
          markSettled('netWorth')
        }
      })
  }, [active, beginRequest, markSettled, revision, today])
  const nextEvent = upcomingDepositEvents(deposits, localToday)[0]
  return (
    <section className="workspace section-workspace capital-workspace" aria-labelledby="page-title">
      <WorkspaceShortcuts group="capital" items={capitalSections} isOpen={isOpen} onSelect={showSection} label="Разделы капитала" />
      <WorkspaceToolbar label="Капитал">
        <div className="capital-total" aria-busy={worthLoading || undefined}>
          <span>Итого</span>
          {!summariesVisible || !summarySettled('netWorth') ? <strong key="pending"><SummaryPlaceholder /></strong> : <strong key="value">{worth && !worth.warning && !error ? formatMoney(worth.total) : '—'}</strong>}
          <span className="capital-total-detail">Счета, вклады и инвестиции с учётом долгов</span>
        </div>
      </WorkspaceToolbar>
      {noOperations && <div className="workspace-toolbar"><button type="button" className="workspace-main-action" onClick={onFirstExpense}>Добавить первый расход</button></div>}
      {error && <p className="error">{error}</p>}
      {worth?.warning && <p className="error">{worth.warning}{worth.stale_prices && <> <button type="button" className="text" onClick={refresh} disabled={worthLoading}>Повторить</button></>}</p>}
      {nextEvent && <section className="capital-upcoming" aria-label="Ближайшее событие по вкладам">
        <button type="button" className={`deposit-notice${nextEvent.days <= 1 ? ' urgent' : ''}`} onClick={() => setRequestedDeposit(nextEvent.deposit)}>
          <span><strong>{depositEventTitle(nextEvent)}</strong><small>{nextEvent.deposit.bank || 'Вклад'} · {formatMoney(nextEvent.deposit.balance, nextEvent.deposit.currency)}</small></span><span aria-hidden="true">›</span>
        </button>
      </section>}
      <div className="workspace-sections" key={`sections-${userID}`}>
        <WorkspaceSection group="capital" id="accounts" title="На счетах" description="Карты, наличные и переводы" icon={<NavigationIcon name="finances" />} amount={!summariesVisible || !summarySettled('accounts') ? <SummaryPlaceholder /> : accounts && !accounts.warning ? formatMoney(accounts.total_rub) : '—'} open={isOpen('accounts')} onToggle={toggleSection}>
          <Accounts users={users} today={today} userID={userID} revision={revision} screenActive={active} onRefresh={refresh} onLoaded={setAccounts} onSummarySettled={settleAccountsSummary} />
        </WorkspaceSection>
        <Investments users={users} today={today} localToday={localToday} userID={userID} revision={revision} active={active} onRefresh={refresh} isOpen={isOpen} onSectionToggle={toggleSection} onDepositsLoaded={setDeposits} requestedDeposit={requestedDeposit} onDepositOpened={depositOpened} summariesVisible={summariesVisible} isSummarySettled={summarySettled} onSummarySettled={markSettled} />
      </div>
    </section>
  )
}

const settlementSections = [
  { id: 'debts', title: 'Долги', icon: 'debts' },
  { id: 'receipts', title: 'Чеки', icon: 'receipts' },
  { id: 'credits', title: 'Кредиты', icon: 'credits' },
] as const

export function Settlements({ users, today, localToday }: Props) {
  const userID = String(users[0]?.telegram_id ?? '')
  const [debts, setDebts] = useState<DebtList | null>()
  const [receipts, setReceipts] = useState<SharedReceiptView[] | null>()
  const [credits, setCredits] = useState<CreditResponse[] | null>()
  const { isOpen, toggleSection, showSection } = useWorkspaceSections<SettlementSectionID>('settlement')
  const activeCredits = credits?.filter(item => item.active) ?? []
  const nextPayment = activeCredits.map(item => item.next_due_at).filter(date => date >= localToday).sort()[0]
  const paymentHint = nextPayment && daysBetween(localToday, nextPayment) <= 7 ? <span className="due">Платёж {relativeDay(nextPayment, localToday)}</span> : undefined
  return (
    <section className="workspace section-workspace settlements-workspace" aria-labelledby="page-title">
      <WorkspaceShortcuts group="settlement" items={settlementSections} isOpen={isOpen} onSelect={showSection} label="Разделы долгов" />
      <div className="workspace-sections">
        <WorkspaceSection group="settlement" id="debts" title="Долги" description="Мне должны и я должен" icon={<NavigationIcon name="debts" />} amount={debts === undefined ? <SummaryPlaceholder /> : debts && !debts.warning ? <span className="workspace-section-summary"><span className={debts.owed_to_me_rub > 0 ? 'profit' : undefined}>Мне {formatMoney(debts.owed_to_me_rub)}</span><span className={debts.i_owe_rub ? 'loss' : undefined}>Я {formatMoney(debts.i_owe_rub)}</span></span> : '—'} open={isOpen('debts')} onToggle={toggleSection}>
          <Debts key={`debts-${userID}`} today={localToday} userID={userID} active={isOpen('debts')} onLoaded={setDebts} onFailed={() => setDebts(null)} onPersonOpen={() => showSection('debts')} />
        </WorkspaceSection>
        <WorkspaceSection group="settlement" id="receipts" title="Совместные чеки" description="Твои совместные покупки и позиции" icon={<NavigationIcon name="receipts" />} amount={receipts === undefined ? <SummaryPlaceholder /> : receipts ? `В работе: ${receipts.length}` : '—'} open={isOpen('receipts')} onToggle={toggleSection}>
          <Receipts today={today} onLoaded={setReceipts} onFailed={() => setReceipts(null)} />
        </WorkspaceSection>
        <WorkspaceSection group="settlement" id="credits" title="Кредиты" description="Графики платежей и напоминания" icon={<NavigationIcon name="credits" />} amount={credits === undefined ? <SummaryPlaceholder /> : credits ? paymentHint || `Активных: ${activeCredits.length}` : '—'} open={isOpen('credits')} onToggle={toggleSection}>
          <Credits key={`credits-${userID}`} users={users} today={today} localToday={localToday} userID={userID} onLoaded={setCredits} onFailed={() => setCredits(null)} />
        </WorkspaceSection>
      </div>
    </section>
  )
}
