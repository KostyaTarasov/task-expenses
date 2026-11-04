import { Fragment, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api, HttpError, setFamilyView } from './api'
import { Debts } from './Debts'
import { Credits } from './Credits'
import { Accounts } from './Accounts'
import { Entries } from './Entries'
import { LimitWarnings } from './LimitWarnings'
import { Investments } from './Investments'
import { Overview } from './Overview'
import { Feedback } from './Feedback'
import { ReceiptRoute } from './SharedReceipt'
import { Receipts } from './Receipts'
import { localDateString } from './date'
import { useRequestGuard } from './useRequestGuard'
import { addToHomeScreen, inTelegram, loadSetting, saveSetting, setupTelegram, showBackButton, telegramInitData, watchHomeScreen } from './telegram'
import type { User, Viewer } from './types'
import './style.css'
import { setupAppUpdate } from './appUpdate'
import { onTelegramActivated } from './telegram'

setupAppUpdate(onTelegramActivated)

if (inTelegram) {
  const receipt = new URLSearchParams(window.location.search).get('receipt')
  window.history.replaceState(null, '', window.location.pathname + (receipt ? `#receipt=${encodeURIComponent(receipt)}` : ''))
  setupTelegram()
}

type Tab = 'overview' | 'operations' | 'accounts' | 'investments' | 'debts' | 'receipts' | 'credits' | 'feedback'

const tabs: { id: Tab; title: string }[] = [
  { id: 'overview', title: 'Обзор' },
  { id: 'operations', title: 'Операции' },
  { id: 'accounts', title: 'Счета' },
  { id: 'investments', title: 'Инвестиции и вклады' },
  { id: 'debts', title: 'Долги' },
  { id: 'receipts', title: 'Чеки' },
  { id: 'credits', title: 'Кредиты' },
  { id: 'feedback', title: 'Предложения' },
]

const groups: { title: string; tabs: Tab[] }[] = [
  { title: 'Обзор', tabs: ['overview'] },
  { title: 'Операции', tabs: ['operations'] },
  { title: 'Капитал', tabs: ['accounts', 'investments'] },
  { title: 'Долги', tabs: ['debts', 'receipts', 'credits'] },
  { title: 'Предложения', tabs: ['feedback'] },
]

function App() {
  const [users, setUsers] = useState<User[]>([])
  const [today, setToday] = useState(() => localDateString(new Date()))
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  const [tab, setTab] = useState<Tab>('overview')
  const [operationsFocus, setOperationsFocus] = useState<{ year: number; userID: string } | null>(null)
  const [investmentUserID, setInvestmentUserID] = useState('')
  const [canAddToHome, setCanAddToHome] = useState(false)
  const [limitsRevision, setLimitsRevision] = useState(0)

  useEffect(() => {
    loadSetting('tab', value => {
      if (value === 'year') {
        setOperationsFocus({ year: Number(today.slice(0, 4)), userID: '' })
        setTab('operations')
        saveSetting('tab', 'operations')
        return
      }
      const id = value === 'calendar' ? 'overview' : value === 'expenses' || value === 'incomes' ? 'operations' : value
      const saved = tabs.find(item => item.id === id && item.id !== 'feedback')
      if (saved) {
        setTab(saved.id)
        if (value === 'calendar') saveSetting('tab', saved.id)
      }
    })
    watchHomeScreen(setCanAddToHome)
  }, [])

  const selectTab = (id: Tab) => {
    setOperationsFocus(null)
    setInvestmentUserID('')
    setTab(id)
    saveSetting('tab', id)
  }
  const openYear = (year: number, userID: string) => {
    setOperationsFocus({ year, userID })
    setTab('operations')
    saveSetting('tab', 'operations')
  }
  const openInvestments = (userID: string) => {
    selectTab('investments')
    setInvestmentUserID(userID)
    window.scrollTo(0, 0)
  }
  const section = groups.find(group => group.tabs.includes(tab)) ?? groups[0]

  const [viewer, setViewer] = useState<Viewer | null>(null)
  const [needLogin, setNeedLogin] = useState(false)
  const [receiptID, setReceiptID] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('receipt'))
  const [newFeedback, setNewFeedback] = useState<number | null>(null)
  const [family, setFamily] = useState(false)
  const beginUsersRequest = useRequestGuard(family ? 'family' : 'own')

  useEffect(() => {
    let active = true
    const refreshDate = () => {
      if (document.visibilityState !== 'visible') return
      api.meta().then(meta => { if (active) setToday(previous => meta.today > previous ? meta.today : previous) }).catch(() => undefined)
    }
    document.addEventListener('visibilitychange', refreshDate)
    const stopTelegram = onTelegramActivated(refreshDate)
    return () => {
      active = false
      document.removeEventListener('visibilitychange', refreshDate)
      stopTelegram?.()
    }
  }, [])

  const showFamily = (value: boolean) => {
    setInvestmentUserID('')
    setFamilyView(value)
    setFamily(value)
    if (!value) setUsers(current => current.filter(user => user.telegram_id === viewer?.user_id))
  }

  useEffect(() => {
    if (!viewer?.admin) return
    const current = beginUsersRequest()
    api.users()
      .then(response => { if (current()) setUsers(response.items) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
  }, [beginUsersRequest])

  const refreshFeedbackCount = useCallback(() => {
    api.feedback('new', 1, 0).then(response => setNewFeedback(response.total_count)).catch(() => setNewFeedback(null))
  }, [])

  useEffect(() => {
    const changed = () => setReceiptID(new URLSearchParams(window.location.hash.slice(1)).get('receipt'))
    window.addEventListener('hashchange', changed)
    return () => window.removeEventListener('hashchange', changed)
  }, [])

  useEffect(() => receiptID ? showBackButton(() => { window.location.hash = '' }) : undefined, [receiptID])

  useEffect(() => {
    if (viewer?.admin) refreshFeedbackCount()
    else setNewFeedback(null)
  }, [viewer?.admin, refreshFeedbackCount])

  useEffect(() => {
    ;(telegramInitData ? api.webAppLogin(telegramInitData) : Promise.resolve())
      .then(() => Promise.all([api.me(), api.users(), api.meta()]))
      .then(([me, userResponse, metaResponse]) => {
        setViewer(me)
        setUsers(userResponse.items)
        setToday(metaResponse.today)
      })
      .catch((cause: Error) => {
        if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
        else setError(cause.message)
      })
      .finally(() => setLoaded(true))
  }, [])

  const logout = () => {
    api.logout().finally(() => window.location.assign('/'))
  }

  if (needLogin) {
    const expired = new URLSearchParams(window.location.search).get('login') === 'expired'
    return (
      <main>
        <section className="login">
          <h1>Семейный бюджет</h1>
          {expired && <p className="error">Ссылка для входа устарела или уже использована.</p>}
          {new URLSearchParams(window.location.search).get('login') === 'telegram-unavailable' ? (
            <p className="error">Не удалось открыть Telegram-бота. Попробуйте позже.</p>
          ) : (
            <>
              <p>Сессия завершилась. Откройте бота — он пришлёт новую ссылку для входа в панель.</p>
              <a className="login-button" href={receiptID ? `/api/auth/telegram?receipt=${encodeURIComponent(receiptID)}` : '/api/auth/telegram'}>🌐 Открыть бота и получить ссылку</a>
            </>
          )}
        </section>
      </main>
    )
  }

  return (
    <main>
      <header>
        <div>
          <h1>Семейный бюджет</h1>
          <p>Расходы, доходы, счета, инвестиции, вклады, долги и кредиты в одном месте</p>
        </div>
        {viewer && (
          <div className="viewer">
            <span>{viewer.admin ? 'Администратор' : users.find(user => user.telegram_id === viewer.user_id)?.name}</span>
            {viewer.admin && viewer.user_id > 0 && (
              <div className="segmented" role="group" aria-label="Чьи данные показывать">
                <button className={family ? '' : 'active'} aria-pressed={!family} onClick={() => showFamily(false)}>Мои</button>
                <button className={family ? 'active' : ''} aria-pressed={family} onClick={() => showFamily(true)}>Вся семья</button>
              </div>
            )}
            {canAddToHome && <button className="text" onClick={addToHomeScreen}>📲 На экран «Домой»</button>}
            <button className="text" onClick={logout}>Выйти</button>
          </div>
        )}
      </header>

      {!receiptID && <nav className="tabs">
        {groups.filter(group => group.tabs[0] !== 'feedback' || viewer?.admin).map(group => (
          <button key={group.title} className={group === section ? 'active' : ''} onClick={() => selectTab(group.tabs[0])}>
            {group.title}
            {group.tabs[0] === 'feedback' && newFeedback !== null && newFeedback > 0 && <span className="new-feedback-count" aria-label={`Новых предложений: ${newFeedback}`}>{newFeedback}</span>}
          </button>
        ))}
      </nav>}
      {!receiptID && section.tabs.length > 1 && <nav className="segmented subtabs">
        {section.tabs.map(id => (
          <button key={id} className={tab === id ? 'active' : ''} onClick={() => selectTab(id)}>{tabs.find(item => item.id === id)?.title}</button>
        ))}
      </nav>}

      {error && <p className="error">{error}</p>}
      {viewer && !family && !receiptID && (tab === 'overview' || tab === 'operations') && <LimitWarnings key={viewer.user_id} revision={limitsRevision} />}
      {loaded && !receiptID && !users.length && (
        <p className="notice">Пока нет членов семьи. Отправьте первое сообщение боту или включите SEED_DEMO.</p>
      )}

      {receiptID && viewer && <ReceiptRoute key={receiptID} id={receiptID} />}
      {!receiptID && <Fragment key={family ? 'family' : 'own'}>
        {tab === 'overview' && <Overview users={users} today={today} onYear={openYear} onInvestments={openInvestments} />}
        {tab === 'operations' && <Entries users={users} today={today} viewerID={viewer?.user_id ?? 0} initialYear={operationsFocus?.year ?? null} initialUserID={operationsFocus?.userID ?? ''} onChanged={() => setLimitsRevision(value => value + 1)} />}
        {tab === 'accounts' && <Accounts users={users} today={today} />}
        {tab === 'investments' && <Investments users={users} today={today} initialUserID={investmentUserID} />}
        {tab === 'debts' && <Debts users={users} today={today} />}
        {tab === 'receipts' && <Receipts today={today} />}
        {tab === 'credits' && <Credits users={users} today={today} />}
        {tab === 'feedback' && viewer?.admin && <Feedback onChange={refreshFeedbackCount} />}
      </Fragment>}
    </main>
  )
}

createRoot(document.getElementById('root')!).render(<App />)
