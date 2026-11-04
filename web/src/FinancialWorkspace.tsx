import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { useRequestGuard } from './useRequestGuard'
import { Accounts } from './Accounts'
import { Investments } from './Investments'
import { Debts } from './Debts'
import { Credits } from './Credits'
import { Receipts } from './Receipts'
import { NavigationIcon } from './BottomNavigation'
import { CapitalSection, type CapitalSectionID } from './CapitalSection'
import { CapitalAccounting } from './CapitalAccounting'
import { formatMoney } from './Entries'
import { depositEventTitle, upcomingDepositEvents } from './depositDates'
import type { AccountList, Deposit, NetWorth, User } from './types'

type Props = { users: User[]; today: string }

function ScopeFilter({ users, userID, onChange, label }: { users: User[]; userID: string; onChange: (value: string) => void; label: string }) {
  if (users.length < 2) return null
  return <label className="workspace-scope">{label}<select value={userID} onChange={event => onChange(event.target.value)}><option value="">Вся семья</option>{users.map(user => <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>)}</select></label>
}

const capitalSections = [
  { id: 'accounts', title: 'Счета', icon: 'finances' },
  { id: 'deposits', title: 'Вклады', icon: 'credits' },
  { id: 'investments', title: 'Инвестиции', icon: 'investments' },
] as const

export function Finances({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  const [revision, setRevision] = useState(0)
  const [openSection, setOpenSection] = useState<CapitalSectionID | null>(null)
  const [accounts, setAccounts] = useState<AccountList>()
  const [worth, setWorth] = useState<NetWorth>()
  const [error, setError] = useState('')
  const [deposits, setDeposits] = useState<Deposit[]>([])
  const [requestedDeposit, setRequestedDeposit] = useState<Deposit | null>(null)
  const refresh = useCallback(() => setRevision(value => value + 1), [])
  const depositOpened = useCallback(() => setRequestedDeposit(null), [])
  const beginRequest = useRequestGuard(userID)
  useEffect(() => {
    const current = beginRequest()
    setError('')
    api.netWorth(userID)
      .then(response => { if (current()) setWorth(response) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
  }, [beginRequest, revision, today])
  const nextEvent = upcomingDepositEvents(deposits, today)[0]
  const toggleSection = (id: CapitalSectionID) => setOpenSection(current => current === id ? null : id)
  const showSection = (id: CapitalSectionID) => {
    setOpenSection(id)
    requestAnimationFrame(() => document.getElementById(`capital-${id}`)?.scrollIntoView({ block: 'start', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' }))
  }
  const changeUser = (id: string) => {
    setUserID(id)
    setAccounts(undefined)
    setWorth(undefined)
    setError('')
    setDeposits([])
    setRequestedDeposit(null)
    setOpenSection(null)
  }
  return (
    <section className="workspace capital-workspace" aria-labelledby="finances-title">
      <div className="workspace-heading">
        <div className="capital-title">
          <h2 id="finances-title">Капитал</h2>
          {worth && !worth.warning && <div className="capital-total"><span>Всего денег</span><strong>{formatMoney(worth.total)}</strong></div>}
        </div>
        <ScopeFilter users={users} userID={userID} onChange={changeUser} label="Чей капитал" />
      </div>
      {error && <p className="error">{error}</p>}
      {worth?.warning && <p className="error">{worth.warning}</p>}
      {nextEvent && <section className="capital-upcoming" aria-label="Ближайшее событие по вкладам">
        <button type="button" className={`deposit-notice${nextEvent.days <= 1 ? ' urgent' : ''}`} onClick={() => setRequestedDeposit(nextEvent.deposit)}>
          <span><strong>{depositEventTitle(nextEvent)}</strong><small>{nextEvent.deposit.bank || 'Вклад'} · {formatMoney(nextEvent.deposit.balance, nextEvent.deposit.currency)}{users.length > 1 && !userID && ` · ${users.find(user => user.telegram_id === nextEvent.deposit.user_id)?.name || nextEvent.deposit.user_id}`}</small></span><span aria-hidden="true">›</span>
        </button>
      </section>}
      <nav className="capital-shortcuts" aria-label="Разделы капитала">
        {capitalSections.map(item => <button type="button" key={item.id} aria-expanded={openSection === item.id} aria-controls={`${item.id}-content`} className={openSection === item.id ? 'active' : ''} onClick={() => showSection(item.id)}><NavigationIcon name={item.icon} /><span>{item.title}</span></button>)}
      </nav>
      <div className="capital-sections" key={`sections-${userID}`}>
        <CapitalSection id="accounts" title="Счета" description="Карты, наличные и переводы" icon={<NavigationIcon name="finances" />} amount={accounts && !accounts.warning ? formatMoney(accounts.total_rub) : undefined} open={openSection === 'accounts'} onToggle={toggleSection}>
          <Accounts users={users} today={today} userID={userID} revision={revision} onRefresh={refresh} onLoaded={setAccounts} />
        </CapitalSection>
        <Investments users={users} today={today} userID={userID} revision={revision} onRefresh={refresh} openSection={openSection} onSectionToggle={toggleSection} onDepositsLoaded={setDeposits} requestedDeposit={requestedDeposit} onDepositOpened={depositOpened} />
      </div>
      {worth && <CapitalAccounting key={`accounting-${userID}`} worth={worth} userID={userID} users={users} today={today} onRefresh={refresh} onError={setError} />}
    </section>
  )
}

const settlementSections = [
  { id: 'debts', title: 'Долги', description: 'Мне должны и я должен' },
  { id: 'receipts', title: 'Чеки', description: 'Совместные покупки' },
  { id: 'credits', title: 'Кредиты', description: 'Графики платежей' },
] as const

export function Settlements({ users, today }: Props) {
  const [userID, setUserID] = useState('')
  return (
    <section className="workspace" aria-labelledby="settlements-title">
      <div className="workspace-heading">
        <div><span className="workspace-eyebrow">Люди и обязательства</span><h2 id="settlements-title">Долги</h2><p>Долги, совместные чеки и кредиты в одном месте.</p></div>
        <ScopeFilter users={users} userID={userID} onChange={setUserID} label="Долги и кредиты" />
      </div>
      <nav className="workspace-shortcuts" aria-label="Перейти к блоку долгов, чеков или кредитов">
        {settlementSections.map(item => <a key={item.id} href={`#settlement-${item.id}`}><span className="workspace-icon"><NavigationIcon name={item.id} /></span><span><strong>{item.title}</strong><small>{item.description}</small></span><span className="workspace-shortcut-arrow" aria-hidden="true">↗</span></a>)}
      </nav>
      <div className="settlements-grid">
        <section id="settlement-debts" className="workspace-panel" aria-labelledby="debts-title" key={`debts-${userID}`}>
          <div className="workspace-panel-heading"><span className="workspace-icon"><NavigationIcon name="debts" /></span><div><h3 id="debts-title">Долги людям</h3><p>Кто, кому и сколько должен</p></div></div>
          <Debts users={users} today={today} userID={userID} />
        </section>
        <div className="workspace-stack">
          <section id="settlement-receipts" className="workspace-panel" aria-label="Чеки">
            <Receipts today={today} />
          </section>
          <section id="settlement-credits" className="workspace-panel" aria-labelledby="credits-title" key={`credits-${userID}`}>
            <div className="workspace-panel-heading"><span className="workspace-icon"><NavigationIcon name="credits" /></span><div><h3 id="credits-title">Кредиты</h3><p>Платежи банкам и напоминания</p></div></div>
            <Credits users={users} today={today} userID={userID} />
          </section>
        </div>
      </div>
    </section>
  )
}
