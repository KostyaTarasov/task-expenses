import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api } from './api'
import { Entries } from './Entries'
import { Investments } from './Investments'
import { Overview } from './Overview'
import { localDateString } from './date'
import type { User } from './types'
import './style.css'

type Tab = 'overview' | 'expenses' | 'incomes' | 'investments'

const tabs: { id: Tab; title: string }[] = [
  { id: 'overview', title: 'Обзор' },
  { id: 'expenses', title: 'Расходы' },
  { id: 'incomes', title: 'Доходы' },
  { id: 'investments', title: 'Инвестиции и вклады' },
]

function App() {
  const [users, setUsers] = useState<User[]>([])
  const [today, setToday] = useState(() => localDateString(new Date()))
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  const [tab, setTab] = useState<Tab>('overview')

  useEffect(() => {
    Promise.all([api.users(), api.meta()])
      .then(([userResponse, metaResponse]) => {
        setUsers(userResponse.items)
        setToday(metaResponse.today)
      })
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setLoaded(true))
  }, [])

  return (
    <main>
      <header>
        <div>
          <h1>Семейный бюджет</h1>
          <p>Расходы, доходы, инвестиции и вклады в одном месте</p>
        </div>
      </header>

      <nav className="tabs">
        {tabs.map(item => (
          <button key={item.id} className={tab === item.id ? 'active' : ''} onClick={() => setTab(item.id)}>
            {item.title}
          </button>
        ))}
      </nav>

      {error && <p className="error">{error}</p>}
      {loaded && !users.length && (
        <p className="notice">Пока нет членов семьи. Отправьте первое сообщение боту или включите SEED_DEMO.</p>
      )}

      {tab === 'overview' && <Overview users={users} today={today} />}
      {(tab === 'expenses' || tab === 'incomes') && <Entries key={tab} kind={tab} users={users} today={today} />}
      {tab === 'investments' && <Investments users={users} />}
    </main>
  )
}

createRoot(document.getElementById('root')!).render(<App />)
