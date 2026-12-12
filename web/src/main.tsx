import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api, HttpError } from './api'
import { BottomNavigation, NavigationIcon } from './BottomNavigation'
import { ReceiptRoute } from './SharedReceipt'
import { NewReceipt } from './Receipts'
import { PhotoEntry } from './PhotoEntry'
import { StatementReview } from './StatementReview'
import { ReceiptInvitation } from './ReceiptInvitation'
import { localDateString } from './date'
import { addToHomeScreen, closeTelegramApp, inTelegram, setupAppearance, setupTelegram, showBackButton, telegramClient, telegramInitData, watchHomeScreen, panelToken } from './telegram'
import type { User, Viewer } from './types'
import './theme.css'
import './style.css'
import './navigation.css'
import { defaultTab, primaryTabs, type Tab } from './navigation'
import { setupAppUpdate } from './appUpdate'
import { loadInitialData } from './initialLoad'
import { onTelegramActivated } from './telegram'
import { canLeaveReceipt } from './receiptNavigation'
import { isSpendCatHost, language, setLanguage, t } from './i18n.ts'

const Finances = lazy(() => import('./FinancialWorkspace').then(module => ({ default: module.Finances })))
const Settlements = lazy(() => import('./FinancialWorkspace').then(module => ({ default: module.Settlements })))
const Entries = lazy(() => import('./Entries').then(module => ({ default: module.Entries })))
const LimitWarnings = lazy(() => import('./LimitWarnings').then(module => ({ default: module.LimitWarnings })))
const Feedback = lazy(() => import('./Feedback').then(module => ({ default: module.Feedback })))

setupAppUpdate(onTelegramActivated)
setupAppearance()
const spendCat = isSpendCatHost(window.location.hostname)
if (spendCat) {
  setLanguage('en')
  document.title = 'SpendCat'
}

const launchQuery = new URLSearchParams(window.location.search)
const requestedTab = launchQuery.get('tab')
const initialTab: Tab = requestedTab === 'operations' || requestedTab === 'finances' || requestedTab === 'settlements' ? requestedTab : defaultTab
const launchOperation = launchQuery.get('operation')?.match(/^([ei])([1-9][0-9]{0,18})$/)
const launchEditSession = launchQuery.get('edit-session')?.match(/^[a-f0-9]{32}$/)?.[0] ?? null
const launchStatementReview = launchQuery.get('statement-review')?.match(/^[a-f0-9]{32}$/)?.[0] ?? null
const launchLimits = launchQuery.get('limits') === '1'
const launchFragment = new URLSearchParams(window.location.hash.slice(1))
const launchInvitation = launchFragment.get('receipt_invite')
const launchPhoto = (launchQuery.get('receipt_photo') ?? launchFragment.get('receipt_photo'))?.match(/^[a-f0-9]{32}$/)?.[0]
const launchReceipt = launchPhoto ?? ((launchQuery.get('receipt') ?? launchFragment.get('receipt'))?.match(/^(?:[a-f0-9]{32}|new)$/)?.[0] ?? null)
const resumePeople = launchQuery.get('step') === 'people'
const launchReceiptHash = launchReceipt ? `#receipt=${launchReceipt}${launchPhoto ? `&receipt_photo=${launchPhoto}` : ''}` : ''

if (inTelegram) {
  const routeHash = launchInvitation ? `#${new URLSearchParams({ receipt_invite: launchInvitation })}` : launchReceiptHash
  window.history.replaceState(null, '', window.location.pathname + routeHash)
  setupTelegram()
} else if (launchReceipt && (launchQuery.has('receipt') || launchQuery.has('receipt_photo'))) {
  launchQuery.delete('receipt')
  launchQuery.delete('receipt_photo')
  const query = launchQuery.toString()
  window.history.replaceState(null, '', window.location.pathname + (query ? `?${query}` : '') + launchReceiptHash)
} else if (launchStatementReview) {
  launchQuery.delete('statement-review')
  const query = launchQuery.toString()
  window.history.replaceState(null, '', window.location.pathname + (query ? '?' + query : '') + window.location.hash)
}

function TelegramEntry({ expired = false }: { expired?: boolean }) {
  const unavailable = launchQuery.get('login') === 'telegram-unavailable'
  return (
    <main>
      <section className="login">
        <h1>{spendCat ? 'SpendCat' : 'ТратКот'}</h1>
        <p>{expired ? t('Сессия завершилась. Открой панель заново из чата с ботом.') : t('Панель открывается внутри Telegram.')}</p>
        {unavailable
          ? <p className="error">{t('Не удалось открыть бота. Попробуй позже.')}</p>
          : <a className="login-button" href="/api/auth/telegram">{t('Открыть бота в Telegram')}</a>}
        {!spendCat && <p><a href="/">{t('На главную')}</a></p>}
      </section>
    </main>
  )
}

function App({ initData }: { initData: string }) {
  const [users, setUsers] = useState<User[]>([])
  const [today, setToday] = useState(() => localDateString(new Date()))
  const [localToday, setLocalToday] = useState(today)
  const [loaded, setLoaded] = useState(false)
  const [editSession, setEditSession] = useState(launchEditSession)
  const [statementReview, setStatementReview] = useState(launchStatementReview)
  const [savedStatementReview, setSavedStatementReview] = useState<string>()
  const [investmentRevision, setInvestmentRevision] = useState(0)
  const [operationsRevision, setOperationsRevision] = useState(0)
  const [error, setError] = useState('')
  const [settlementSection, setSettlementSection] = useState<'receipts' | 'debts'>()
  const [tab, setTab] = useState<Tab>(initialTab)
  const [visitedTabs, setVisitedTabs] = useState<Set<Tab>>(() => new Set([initialTab]))
  const [canAddToHome, setCanAddToHome] = useState(false)
  const [limitsRevision, setLimitsRevision] = useState(0)
  const [lang, setLang] = useState(language())
  const [addingExpense, setAddingExpense] = useState(false)
  const refreshOperationData = useCallback(() => {
    setOperationsRevision(value => value + 1)
    setLimitsRevision(value => value + 1)
  }, [])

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
  const [receiptHash, setReceiptHash] = useState(window.location.hash)
  const receiptParams = new URLSearchParams(receiptHash.slice(1))
  const receiptID = receiptParams.get('receipt')
  const receiptPhoto = receiptID !== null && receiptParams.get('receipt_photo') === receiptID
  const [newFeedback, setNewFeedback] = useState<number | null>(null)
  const [excelTarget, setExcelTarget] = useState<HTMLDivElement | null>(null)

  useEffect(() => {
    let active = true
    let midnightTimer: number
    let lastActivation = -Infinity
    const refreshLocalDate = () => {
      const now = new Date()
      const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
      setLocalToday(localDateString(now))
      window.clearTimeout(midnightTimer)
      midnightTimer = window.setTimeout(refreshLocalDate, midnight.getTime() - now.getTime())
    }
    const refreshDate = () => {
      const now = performance.now()
      if (document.visibilityState !== 'visible' || now - lastActivation < 500) return
      lastActivation = now
      refreshLocalDate()
      refreshOperationData()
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
  }, [refreshOperationData])

  const refreshFeedbackCount = useCallback(() => {
    api.feedback('new', 1, 0).then(response => setNewFeedback(response.total_count)).catch(() => setNewFeedback(null))
  }, [])

  useEffect(() => {
    const changed = async () => {
      const hash = window.location.hash
      const params = new URLSearchParams(hash.slice(1))
      const next = params.get('receipt')
      if (receiptID && receiptID !== next) {
        const allowed = await canLeaveReceipt()
        if (hash !== window.location.hash) return
        if (!allowed) {
          window.history.pushState(null, '', window.location.pathname + window.location.search + receiptHash)
          return
        }
      }
      setReceiptHash(hash)
      if (!next && (receiptID || params.get('section') === 'debts')) {
        setSettlementSection(params.get('section') === 'debts' ? 'debts' : 'receipts')
        selectTab('settlements')
      }
    }
    window.addEventListener('hashchange', changed)
    return () => window.removeEventListener('hashchange', changed)
  }, [receiptID, receiptHash])

  const closesApp = inTelegram && (receiptID === launchReceipt || launchReceipt === 'new') ? closeTelegramApp : undefined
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
    loadInitialData(initData, api, telegramClient, panelToken)
      .then(([me, userResponse, metaResponse]) => {
        setLanguage(me.language)
        setLang(language())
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

  if (needLogin) return <TelegramEntry expired />

  return (
    <main key={lang} className={`app-shell${receiptID ? '' : ' has-bottom-nav'}`}>
      {!receiptID && <header className="app-header">
        <h1 id="page-title">{t(tab === 'feedback' ? 'Предложения' : primaryTabs.find(item => item.id === tab)?.title ?? '')}</h1>
        {viewer && (
          <div className="header-tools">
            {viewer.admin && tab === 'operations' && <button type="button" className="text feedback-entry" title={t('Предложения')} aria-label={newFeedback ? t('Предложения, новых: {n}', { n: newFeedback }) : t('Предложения')} onClick={() => selectTab('feedback')}>
              <NavigationIcon name="feedback" />
              {newFeedback !== null && newFeedback > 0 && <span className="new-feedback-count" aria-label={t('Новых предложений: {n}', { n: newFeedback })}>{newFeedback}</span>}
            </button>}
            {tab === 'operations' && <div className="header-excel" ref={setExcelTarget} />}
          </div>
        )}
      </header>}
      {!receiptID && viewer && <PhotoEntry userID={String(viewer.user_id)} onOpenOperations={token => { if (token) setEditSession(token); selectTab('operations') }} onReview={setStatementReview} savedReview={savedStatementReview} onClearSavedReview={() => setSavedStatementReview(undefined)} onOperationsSaved={refreshOperationData} onInvestmentSaved={() => setInvestmentRevision(value => value + 1)} />}

      {error && <p className="error">{error}</p>}
      {!loaded && <p role="status">{t('Загрузка…')}</p>}
      {loaded && viewer && !receiptID && !users.length && (
        <p className="notice">{t('Пока нет данных. Отправь первое сообщение боту.')}</p>
      )}

      {receiptID && viewer && <><button type="button" className="text receipt-back page-back" onClick={closeReceipt}>{closesApp ? t('← Закрыть чек') : t('← К чекам')}</button>{receiptID === 'new' ? <NewReceipt today={today} onCancel={closeReceipt} /> : <ReceiptRoute key={receiptID} id={receiptID} fromChat={Boolean(closesApp)} photo={receiptPhoto} resumePeople={receiptID === launchReceipt && resumePeople} />}</>}
      {!receiptID && viewer && <Suspense fallback={<p role="status">{t('Загрузка…')}</p>}>
        {tab === 'operations' && <LimitWarnings key={viewer.user_id} revision={limitsRevision} />}
        {visitedTabs.has('operations') && <div hidden={tab !== 'operations'}><Entries initialOperation={launchOperation} initialEditSession={editSession ?? undefined} initialLimits={launchLimits} operationsRevision={operationsRevision} active={tab === 'operations'} excelTarget={excelTarget} users={users} today={today} viewerID={viewer.user_id} onChanged={() => setLimitsRevision(value => value + 1)} onAddToHome={canAddToHome ? addToHomeScreen : undefined} addingExpense={addingExpense} setAddingExpense={setAddingExpense} /></div>}
        {visitedTabs.has('finances') && <div hidden={tab !== 'finances'}><Finances active={tab === 'finances'} investmentRevision={investmentRevision + operationsRevision} users={users} today={today} localToday={localToday} /></div>}
        {tab === 'settlements' && <Settlements initialSection={settlementSection} users={users} today={today} localToday={localToday} />}
        {tab === 'feedback' && viewer?.admin && <Feedback onChange={refreshFeedbackCount} />}
      </Suspense>}
      {!receiptID && viewer && statementReview && <StatementReview key={statementReview} token={statementReview} userID={String(viewer.user_id)} onClose={() => setStatementReview(null)} onSaved={() => { setSavedStatementReview(statementReview); refreshOperationData() }} />}
      {!receiptID && viewer && <BottomNavigation tab={tab} onSelect={selectTab} />}
    </main>
  )
}

const root = createRoot(document.getElementById('root')!)
if (launchInvitation && telegramInitData) root.render(<ReceiptInvitation query={launchInvitation} initData={telegramInitData} />)
else root.render((telegramInitData || panelToken) ? <App initData={telegramInitData || ''} /> : <TelegramEntry />)
