import { useCallback, useState } from 'react'
import { Accounts } from './Accounts'
import { Investments } from './Investments'
import { Debts } from './Debts'
import { Credits } from './Credits'
import { Receipts } from './Receipts'
import { NavigationIcon } from './BottomNavigation'
import type { User } from './types'

type Props = { users: User[]; today: string }

function ScopeFilter({ users, userID, onChange, label }: { users: User[]; userID: string; onChange: (value: string) => void; label: string }) {
  if (users.length < 2) return null
  return <label className="workspace-scope">{label}<select value={userID} onChange={event => onChange(event.target.value)}><option value="">Вся семья</option>{users.map(user => <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>)}</select></label>
}

export function Finances({ users, today, initialUserID }: Props & { initialUserID: string }) {
  const [userID, setUserID] = useState(initialUserID)
  const [revision, setRevision] = useState(0)
  const refresh = useCallback(() => setRevision(value => value + 1), [])
  return (
    <section className="workspace" aria-labelledby="finances-title">
      <div className="workspace-heading">
        <div><span className="workspace-eyebrow">Деньги и сбережения</span><h2 id="finances-title">Капитал</h2><p>Счета, инвестиции и вклады — всё перед глазами.</p></div>
        <ScopeFilter users={users} userID={userID} onChange={setUserID} label="Чей капитал" />
      </div>
      <div className="finance-grid" key={userID}>
        <section className="workspace-panel" aria-labelledby="accounts-title">
          <div className="workspace-panel-heading"><span className="workspace-icon"><NavigationIcon name="finances" /></span><div><h3 id="accounts-title">Счета</h3><p>Карты, наличные, переводы и обмен</p></div></div>
          <Accounts users={users} today={today} userID={userID} revision={revision} onRefresh={refresh} />
        </section>
        <section className="workspace-panel" aria-labelledby="investments-title">
          <div className="workspace-panel-heading"><span className="workspace-icon"><NavigationIcon name="investments" /></span><div><h3 id="investments-title">Инвестиции и вклады</h3><p>Портфель, доходность и сбережения</p></div></div>
          <Investments users={users} today={today} userID={userID} revision={revision} onRefresh={refresh} />
        </section>
      </div>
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
