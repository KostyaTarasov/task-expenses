import { Fragment, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api, HttpError, setFamilyView } from './api'
import { BottomNavigation, NavigationIcon } from './BottomNavigation'
import { Finances, Settlements } from './FinancialWorkspace'
import { Entries } from './Entries'
import { LimitWarnings } from './LimitWarnings'
import { Feedback } from './Feedback'
import { ReceiptRoute } from './SharedReceipt'
import { localDateString } from './date'
import { useRequestGuard } from './useRequestGuard'
import { addToHomeScreen, inTelegram, loadSetting, saveSetting, setupAppearance, setupTelegram, showBackButton, telegramInitData, watchHomeScreen } from './telegram'
import type { User, Viewer } from './types'
import './theme.css'
import './style.css'
import './navigation.css'
import { defaultTab, primaryTabs, restoreTab, type OperationSectionID, type Tab } from './navigation'
import { setupAppUpdate } from './appUpdate'
import { loadInitialData } from './initialLoad'
import { onTelegramActivated } from './telegram'
import { canLeaveReceipt } from './receiptNavigation'

setupAppUpdate(onTelegramActivated)
setupAppearance()

if (inTelegram) {
  const receipt = new URLSearchParams(window.location.search).get('receipt')
  window.history.replaceState(null, '', window.location.pathname + (receipt ? `#receipt=${encodeURIComponent(receipt)}` : ''))
  setupTelegram()
}

function App() {
  const [users, setUsers] = useState<User[]>([])
  const [today, setToday] = useState(() => localDateString(new Date()))
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  const [tab, setTab] = useState<Tab>(defaultTab)
  const [visitedTabs, setVisitedTabs] = useState<Set<Tab>>(() => new Set([defaultTab]))
  const [operationsFocus, setOperationsFocus] = useState<{ year: number | null; section: OperationSectionID } | null>(null)
  const [canAddToHome, setCanAddToHome] = useState(false)
  const [limitsRevision, setLimitsRevision] = useState(0)

  useEffect(() => {
    loadSetting('tab', value => {
      if (value === 'year') {
        setOperationsFocus({ year: Number(today.slice(0, 4)), section: 'expenses' })
        setTab('operations')
        saveSetting('tab', 'operations')
        return
      }
      const saved = restoreTab(value)
      if (saved) {
        setVisitedTabs(current => new Set(current).add(saved))
        if (value === 'overview' || value === 'calendar') setOperationsFocus({ year: null, section: 'budget' })
        if (value === 'expenses' || value === 'incomes') setOperationsFocus({ year: null, section: value })
        setTab(saved)
        if (saved !== value) saveSetting('tab', saved)
      }
    })
    watchHomeScreen(setCanAddToHome)
  }, [])

  const selectTab = (id: Tab) => {
    if (window.location.hash && !receiptID) window.history.replaceState(null, '', window.location.pathname + window.location.search)
    if (id === tab) {
      window.scrollTo({ top: 0, behavior: 'auto' })
      return
    }
    setOperationsFocus(null)
    setVisitedTabs(current => current.has(id) ? current : new Set(current).add(id))
    setTab(id)
    if (id !== 'feedback') saveSetting('tab', id)
  }

  useEffect(() => { window.scrollTo({ top: 0, behavior: 'auto' }) }, [tab])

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
    const changed = () => {
      const next = new URLSearchParams(window.location.hash.slice(1)).get('receipt')
      if (receiptID && receiptID !== next && !canLeaveReceipt()) {
        window.history.pushState(null, '', `${window.location.pathname}${window.location.search}#receipt=${encodeURIComponent(receiptID)}`)
        return
      }
      setReceiptID(next)
      if (!next) selectTab('settlements')
    }
    window.addEventListener('hashchange', changed)
    return () => window.removeEventListener('hashchange', changed)
  }, [receiptID])

  const closeReceipt = () => {
    window.location.hash = ''
  }

  useEffect(() => receiptID ? showBackButton(closeReceipt) : undefined, [receiptID])

  useEffect(() => {
    if (viewer?.admin) refreshFeedbackCount()
    else setNewFeedback(null)
  }, [viewer?.admin, refreshFeedbackCount])

  useEffect(() => {
    loadInitialData(telegramInitData, api)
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
    <main className={`app-shell${receiptID ? '' : ' has-bottom-nav'}`}>
      <header className="app-header">
        <h1 id="page-title">{receiptID ? 'Чек' : tab === 'feedback' ? 'Предложения' : primaryTabs.find(item => item.id === tab)?.title}</h1>
        {viewer && (
          <div className="header-tools">
            {viewer.admin && viewer.user_id > 0 && (
              <select className="viewer-scope" aria-label="Чьи данные показывать" value={family ? 'family' : 'own'} onChange={event => showFamily(event.target.value === 'family')}><option value="own">Мои</option><option value="family">Вся семья</option></select>
            )}
            {viewer.admin && !receiptID && <button type="button" className={`text feedback-entry${tab === 'feedback' ? ' active' : ''}`} title="Предложения" aria-label={newFeedback ? `Предложения, новых: ${newFeedback}` : 'Предложения'} aria-pressed={tab === 'feedback'} onClick={() => selectTab('feedback')}>
              <NavigationIcon name="feedback" />
              {newFeedback !== null && newFeedback > 0 && <span className="new-feedback-count" aria-label={`Новых предложений: ${newFeedback}`}>{newFeedback}</span>}
            </button>}
          </div>
        )}
      </header>

      {error && <p className="error">{error}</p>}
      {!loaded && <p role="status">Загрузка…</p>}
      {viewer && !family && !receiptID && tab === 'operations' && <LimitWarnings key={viewer.user_id} revision={limitsRevision} />}
      {loaded && viewer && !receiptID && !users.length && (
        <p className="notice">Пока нет членов семьи. Отправьте первое сообщение боту или включите SEED_DEMO.</p>
      )}

      {receiptID && viewer && <><button type="button" className="text receipt-back page-back" onClick={closeReceipt}>← К долгам</button><ReceiptRoute key={receiptID} id={receiptID} /></>}
      {!receiptID && viewer && <Fragment key={family ? 'family' : 'own'}>
        {visitedTabs.has('operations') && <div hidden={tab !== 'operations'}><Entries key={operationsFocus ? `${operationsFocus.section}:${operationsFocus.year ?? ''}` : 'operations'} active={tab === 'operations'} users={users} today={today} viewerID={viewer?.user_id ?? 0} initialYear={operationsFocus?.year ?? null} initialSection={operationsFocus?.section ?? null} onChanged={() => setLimitsRevision(value => value + 1)} onAddToHome={canAddToHome ? addToHomeScreen : undefined} /></div>}
        {visitedTabs.has('finances') && <div hidden={tab !== 'finances'}><Finances active={tab === 'finances'} users={users} today={today} /></div>}
        {tab === 'settlements' && <Settlements users={users} today={today} />}
        {tab === 'feedback' && viewer?.admin && <Feedback onChange={refreshFeedbackCount} />}
      </Fragment>}
      {!receiptID && viewer && <BottomNavigation tab={tab} onSelect={selectTab} />}
    </main>
  )
}

createRoot(document.getElementById('root')!).render(<App />)
