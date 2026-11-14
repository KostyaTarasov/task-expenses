import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api, HttpError } from './api'
import { BottomNavigation, NavigationIcon } from './BottomNavigation'
import { ReceiptRoute } from './SharedReceipt'
import { localDateString } from './date'
import { addToHomeScreen, closeTelegramApp, inTelegram, setupAppearance, setupTelegram, showBackButton, telegramClient, telegramInitData, watchHomeScreen } from './telegram'
import type { User, Viewer } from './types'
import './theme.css'
import './style.css'
import './navigation.css'
import { defaultTab, primaryTabs, type Tab } from './navigation'
import { setupAppUpdate } from './appUpdate'
import { loadInitialData } from './initialLoad'
import { onTelegramActivated } from './telegram'
import { canLeaveReceipt } from './receiptNavigation'

const Finances = lazy(() => import('./FinancialWorkspace').then(module => ({ default: module.Finances })))
const Settlements = lazy(() => import('./FinancialWorkspace').then(module => ({ default: module.Settlements })))
const Entries = lazy(() => import('./Entries').then(module => ({ default: module.Entries })))
const LimitWarnings = lazy(() => import('./LimitWarnings').then(module => ({ default: module.LimitWarnings })))
const Feedback = lazy(() => import('./Feedback').then(module => ({ default: module.Feedback })))

setupAppUpdate(onTelegramActivated)
setupAppearance()

const launchQuery = new URLSearchParams(window.location.search)
const requestedTab = launchQuery.get('tab')
const initialTab: Tab = requestedTab === 'operations' || requestedTab === 'finances' || requestedTab === 'settlements' ? requestedTab : defaultTab
const launchOperation = launchQuery.get('operation')?.match(/^([ei])([1-9][0-9]{0,18})$/)
const launchFragment = new URLSearchParams(window.location.hash.slice(1))
const launchReceipt = (launchQuery.get('receipt') ?? launchFragment.get('receipt'))?.match(/^[a-f0-9]{32}$/)?.[0] ?? null
const launchReceiptHash = launchReceipt ? `#receipt=${launchReceipt}` : ''

if (inTelegram) {
  window.history.replaceState(null, '', window.location.pathname + launchReceiptHash)
  setupTelegram()
} else if (launchReceipt && launchQuery.has('receipt')) {
  launchQuery.delete('receipt')
  const query = launchQuery.toString()
  window.history.replaceState(null, '', window.location.pathname + (query ? `?${query}` : '') + launchReceiptHash)
}

function App() {
  const [users, setUsers] = useState<User[]>([])
  const [today, setToday] = useState(() => localDateString(new Date()))
  const [localToday, setLocalToday] = useState(today)
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  const [tab, setTab] = useState<Tab>(initialTab)
  const [visitedTabs, setVisitedTabs] = useState<Set<Tab>>(() => new Set([initialTab]))
  const [canAddToHome, setCanAddToHome] = useState(false)
  const [limitsRevision, setLimitsRevision] = useState(0)

  useEffect(() => {
    watchHomeScreen(setCanAddToHome)
  }, [])

  const selectTab = (id: Tab) => {
    if (window.location.hash && !receiptID) window.history.replaceState(null, '', window.location.pathname + window.location.search)
    if (id === tab) {
      window.scrollTo({ top: 0, behavior: 'auto' })
      return
    }
    setVisitedTabs(current => current.has(id) ? current : new Set(current).add(id))
    setTab(id)
  }

  useEffect(() => { window.scrollTo({ top: 0, behavior: 'auto' }) }, [tab])

  const [viewer, setViewer] = useState<Viewer | null>(null)
  const [needLogin, setNeedLogin] = useState(false)
  const [receiptID, setReceiptID] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('receipt'))
  const [newFeedback, setNewFeedback] = useState<number | null>(null)

  useEffect(() => {
    let active = true
    let midnightTimer: number
    const refreshLocalDate = () => {
      const now = new Date()
      const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
      setLocalToday(localDateString(now))
      window.clearTimeout(midnightTimer)
      midnightTimer = window.setTimeout(refreshLocalDate, midnight.getTime() - now.getTime())
    }
    const refreshDate = () => {
      if (document.visibilityState !== 'visible') return
      refreshLocalDate()
      api.meta().then(meta => { if (active) setToday(previous => meta.today > previous ? meta.today : previous) }).catch(() => undefined)
    }
    refreshLocalDate()
    document.addEventListener('visibilitychange', refreshDate)
    const stopTelegram = onTelegramActivated(refreshDate)
    return () => {
      active = false
      window.clearTimeout(midnightTimer)
      document.removeEventListener('visibilitychange', refreshDate)
      stopTelegram?.()
    }
  }, [])

  const refreshFeedbackCount = useCallback(() => {
    api.feedback('new', 1, 0).then(response => setNewFeedback(response.total_count)).catch(() => setNewFeedback(null))
  }, [])

  useEffect(() => {
    const changed = async () => {
      const hash = window.location.hash
      const next = new URLSearchParams(hash.slice(1)).get('receipt')
      if (receiptID && receiptID !== next) {
        const allowed = await canLeaveReceipt()
        if (hash !== window.location.hash) return
        if (!allowed) {
          window.history.pushState(null, '', `${window.location.pathname}${window.location.search}#receipt=${encodeURIComponent(receiptID)}`)
          return
        }
      }
      setReceiptID(next)
      if (!next) selectTab('settlements')
    }
    window.addEventListener('hashchange', changed)
    return () => window.removeEventListener('hashchange', changed)
  }, [receiptID])

  const closesApp = inTelegram && receiptID === launchReceipt ? closeTelegramApp : undefined
  const closeReceipt = async () => {
    if (closesApp) {
      if (await canLeaveReceipt()) closesApp()
    } else window.location.hash = ''
  }

  useEffect(() => receiptID ? showBackButton(closeReceipt) : undefined, [receiptID])

  useEffect(() => {
    if (viewer?.admin) refreshFeedbackCount()
    else setNewFeedback(null)
  }, [viewer?.admin, refreshFeedbackCount])

  useEffect(() => {
    loadInitialData(telegramInitData, api, telegramClient)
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

  if (needLogin) {
    const expired = new URLSearchParams(window.location.search).get('login') === 'expired'
    return (
      <main>
        <section className="login">
          <h1>Личный бюджет</h1>
          {expired && <p className="error">Ссылка для входа устарела или уже использована.</p>}
          {new URLSearchParams(window.location.search).get('login') === 'telegram-unavailable' ? (
            <p className="error">Не удалось открыть Telegram-бота. Попробуй позже.</p>
          ) : (
            <>
              <p>{receiptID ? 'Открой приглашение через Telegram-бота.' : 'Войди через Telegram-бота, чтобы открыть свои записи.'}</p>
              <a className="login-button" href={receiptID ? `/api/auth/telegram?receipt=${encodeURIComponent(receiptID)}` : '/api/auth/telegram'}>🌐 Открыть бота и получить ссылку</a>
            </>
          )}
          <p><a href="/privacy">Политика конфиденциальности</a></p>
        </section>
      </main>
    )
  }

  return (
    <main className={`app-shell${receiptID ? '' : ' has-bottom-nav'}`}>
      <header className="app-header">
        <h1 id="page-title">{receiptID ? 'Чек' : tab === 'feedback' ? 'Предложения' : primaryTabs.find(item => item.id === tab)?.title}</h1>
        {viewer && (
          <div className="header-tools">
            {viewer.admin && !receiptID && <button type="button" className={`text feedback-entry${tab === 'feedback' ? ' active' : ''}`} title="Предложения" aria-label={newFeedback ? `Предложения, новых: ${newFeedback}` : 'Предложения'} aria-pressed={tab === 'feedback'} onClick={() => selectTab('feedback')}>
              <NavigationIcon name="feedback" />
              {newFeedback !== null && newFeedback > 0 && <span className="new-feedback-count" aria-label={`Новых предложений: ${newFeedback}`}>{newFeedback}</span>}
            </button>}
          </div>
        )}
      </header>

      {error && <p className="error">{error}</p>}
      {!loaded && <p role="status">Загрузка…</p>}
      {loaded && viewer && !receiptID && !users.length && (
        <p className="notice">Пока нет данных. Отправь первое сообщение боту.</p>
      )}

      {receiptID && viewer && <><button type="button" className="text receipt-back page-back" onClick={closeReceipt}>{closesApp ? '← Закрыть чек' : '← К долгам'}</button><ReceiptRoute key={receiptID} id={receiptID} /></>}
      {!receiptID && viewer && <Suspense fallback={<p role="status">Загрузка…</p>}>
        {tab === 'operations' && <LimitWarnings key={viewer.user_id} revision={limitsRevision} />}
        {visitedTabs.has('operations') && <div hidden={tab !== 'operations'}><Entries initialOperation={launchOperation} active={tab === 'operations'} users={users} today={today} viewerID={viewer?.user_id ?? 0} onChanged={() => setLimitsRevision(value => value + 1)} onAddToHome={canAddToHome ? addToHomeScreen : undefined} /></div>}
        {visitedTabs.has('finances') && <div hidden={tab !== 'finances'}><Finances active={tab === 'finances'} users={users} today={today} localToday={localToday} /></div>}
        {tab === 'settlements' && <Settlements users={users} today={today} localToday={localToday} />}
        {tab === 'feedback' && viewer?.admin && <Feedback onChange={refreshFeedbackCount} />}
      </Suspense>}
      {!receiptID && viewer && <BottomNavigation tab={tab} onSelect={selectTab} />}
    </main>
  )
}

createRoot(document.getElementById('root')!).render(<App />)
