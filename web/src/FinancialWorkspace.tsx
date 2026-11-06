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
import { formatMoney } from './Entries'
import { depositEventTitle, upcomingDepositEvents } from './depositDates'
import { useSummaryReveal } from './useSummaryReveal'
import type { AccountList, CreditResponse, DebtList, Deposit, NetWorth, SharedReceiptView, User } from './types'

type Props = { users: User[]; today: string }

function ScopeFilter({ users, userID, onChange, label }: { users: User[]; userID: string; onChange: (value: string) => void; label: string }) {
  if (users.length < 2) return null
  return <select className="workspace-scope" aria-label={label} title={label} value={userID} onChange={event => onChange(event.target.value)}><option value="">Вся семья</option>{users.map(user => <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>)}</select>
}

const capitalSections = [
  { id: 'accounts', title: 'Счета', icon: 'finances' },
  { id: 'deposits', title: 'Вклады', icon: 'credits' },
  { id: 'stock', title: 'Акции', icon: 'investments' },
  { id: 'crypto', title: 'Крипта', icon: 'investments' },
] as const
const capitalSummarySources = ['netWorth', 'accounts', 'portfolio', 'deposits']

export function Finances({ users, today, active }: Props & { active: boolean }) {
  const [userID, setUserID] = useState('')
  const [revision, setRevision] = useState(0)
  const { openSection, toggleSection, showSection, resetSections } = useWorkspaceSections<CapitalSectionID>('capital')
  const [accountAdd, setAccountAdd] = useState(0)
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
  const nextEvent = upcomingDepositEvents(deposits, today)[0]
  const changeUser = (id: string) => {
    setUserID(id)
    setAccounts(undefined)
    setWorth(undefined)
    setError('')
    setDeposits([])
    setRequestedDeposit(null)
    resetSections()
  }
  return (
    <section className="workspace section-workspace capital-workspace" aria-labelledby="page-title">
      <WorkspaceShortcuts group="capital" items={capitalSections} selected={openSection} onSelect={showSection} label="Разделы капитала" />
      <WorkspaceToolbar label="Капитал и выбор члена семьи">
        <div className="capital-total" aria-busy={worthLoading || undefined}>
          <span>Всего денег</span>
          {!summariesVisible || !summarySettled('netWorth') ? <strong key="pending"><SummaryPlaceholder /></strong> : <strong key="value">{worth && !worth.warning ? formatMoney(worth.total) : '—'}</strong>}
        </div>
        <ScopeFilter users={users} userID={userID} onChange={changeUser} label="Чей капитал" />
      </WorkspaceToolbar>
      {error && <p className="error">{error}</p>}
      {worth?.warning && <p className="error">{worth.warning}</p>}
      {nextEvent && <section className="capital-upcoming" aria-label="Ближайшее событие по вкладам">
        <button type="button" className={`deposit-notice${nextEvent.days <= 1 ? ' urgent' : ''}`} onClick={() => setRequestedDeposit(nextEvent.deposit)}>
          <span><strong>{depositEventTitle(nextEvent)}</strong><small>{nextEvent.deposit.bank || 'Вклад'} · {formatMoney(nextEvent.deposit.balance, nextEvent.deposit.currency)}{users.length > 1 && !userID && ` · ${users.find(user => user.telegram_id === nextEvent.deposit.user_id)?.name || nextEvent.deposit.user_id}`}</small></span><span aria-hidden="true">›</span>
        </button>
      </section>}
      <div className="workspace-sections" key={`sections-${userID}`}>
        <WorkspaceSection onAdd={users.length ? () => { showSection('accounts'); setAccountAdd(count => count + 1) } : undefined} addLabel="Новый счёт" group="capital" id="accounts" title="Счета" description="Карты, наличные и переводы" icon={<NavigationIcon name="finances" />} amount={!summariesVisible || !summarySettled('accounts') ? <SummaryPlaceholder /> : accounts && !accounts.warning ? formatMoney(accounts.total_rub) : '—'} open={openSection === 'accounts'} onToggle={toggleSection}>
          <Accounts users={users} today={today} userID={userID} revision={revision} screenActive={active} addRequest={accountAdd} onRefresh={refresh} onLoaded={setAccounts} onSummarySettled={settleAccountsSummary} />
        </WorkspaceSection>
        <Investments users={users} today={today} userID={userID} revision={revision} active={active} onRefresh={refresh} openSection={openSection} onSectionToggle={toggleSection} onDepositsLoaded={setDeposits} requestedDeposit={requestedDeposit} onDepositOpened={depositOpened} summariesVisible={summariesVisible} isSummarySettled={summarySettled} onSummarySettled={markSettled} />
      </div>
    </section>
  )
}

const settlementSections = [
  { id: 'debts', title: 'Долги', icon: 'debts' },
  { id: 'receipts', title: 'Чеки', icon: 'receipts' },
  { id: 'credits', title: 'Кредиты', icon: 'credits' },
] as const

export function Settlements({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  const [debts, setDebts] = useState<DebtList | null>()
  const [receipts, setReceipts] = useState<SharedReceiptView[] | null>()
  const [credits, setCredits] = useState<CreditResponse[] | null>()
  const { openSection, toggleSection, showSection, resetSections } = useWorkspaceSections<SettlementSectionID>('settlement')
  const changeUser = (id: string) => {
    setUserID(id)
    setDebts(undefined)
    setCredits(undefined)
    resetSections()
  }
  return (
    <section className="workspace section-workspace settlements-workspace" aria-labelledby="page-title">
      <WorkspaceShortcuts group="settlement" items={settlementSections} selected={openSection} onSelect={showSection} label="Разделы долгов" />
      {users.length > 1 && <WorkspaceToolbar label="Выбор члена семьи"><ScopeFilter users={users} userID={userID} onChange={changeUser} label="Долги и кредиты" /></WorkspaceToolbar>}
      <div className="workspace-sections">
        <WorkspaceSection group="settlement" id="debts" title="Долги" description="Мне должны и я должен" icon={<NavigationIcon name="debts" />} amount={debts === undefined ? <SummaryPlaceholder /> : debts && !debts.warning ? <span className="workspace-section-summary"><span className={debts.owed_to_me_rub > 0 ? 'profit' : undefined}>Мне {formatMoney(debts.owed_to_me_rub)}</span><span className={debts.i_owe_rub ? 'loss' : undefined}>Я {formatMoney(debts.i_owe_rub)}</span></span> : '—'} open={openSection === 'debts'} onToggle={toggleSection}>
          <Debts key={`debts-${userID}`} users={users} today={today} userID={userID} active={openSection === 'debts'} onLoaded={setDebts} onFailed={() => setDebts(null)} onPersonOpen={() => showSection('debts')} />
        </WorkspaceSection>
        <WorkspaceSection group="settlement" id="receipts" title="Чеки" description="Ваши совместные покупки и позиции" icon={<NavigationIcon name="receipts" />} amount={receipts === undefined ? <SummaryPlaceholder /> : receipts ? `В работе: ${receipts.length}` : '—'} open={openSection === 'receipts'} onToggle={toggleSection}>
          <Receipts today={today} onLoaded={setReceipts} onFailed={() => setReceipts(null)} />
        </WorkspaceSection>
        <WorkspaceSection group="settlement" id="credits" title="Кредиты" description="Графики платежей и напоминания" icon={<NavigationIcon name="credits" />} amount={credits === undefined ? <SummaryPlaceholder /> : credits ? `Активных: ${credits.filter(item => item.active).length}` : '—'} open={openSection === 'credits'} onToggle={toggleSection}>
          <Credits key={`credits-${userID}`} users={users} today={today} userID={userID} onLoaded={setCredits} onFailed={() => setCredits(null)} />
        </WorkspaceSection>
      </div>
    </section>
  )
}
