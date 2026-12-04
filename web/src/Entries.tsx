import { locale, t } from './i18n.ts'
import { cleanEntryComment, entryDate, entryRateNote } from './entryPatch'
import { useRequestGuard } from './useRequestGuard'
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent, type ReactNode } from 'react'
import { api } from './api'
import { Plot } from './Chart'
import { YearSummary } from './YearSummary'
import { BudgetSection } from './BudgetSection'
import { LimitsSection } from './LimitsSection'
import { OperationCurrencySelect } from './OperationCurrencySelect'
import { OperationActions } from './OperationActions'
import { NavigationIcon } from './BottomNavigation'
import { SummaryPlaceholder, WorkspaceSection, WorkspaceShortcuts, useWorkspaceSections } from './WorkspaceSections'
import { WorkspaceToolbar } from './WorkspaceToolbar'
import { useSummaryReveal } from './useSummaryReveal'
import { categoryColor, categoryShade } from './categoryColors'
import { allTimePeriod, capitalize, chartDay, comparablePeriod, periodAfterDateChange, periodAt, periodTitle, shiftPeriod, type Period, type Unit } from './date'
import { confirmAction, hapticSelection, loadSetting, saveSetting } from './telegram'
import { displayedOperationMoney, validDisplayCurrency } from './operationDisplay'
import type { AccountBalance, Entry, EntryKind, EntryList, Filters, OperationsReport, ReportLimit, User } from './types'
import type { OperationSectionID } from './navigation'
import { formatMoney } from './format'
import { describeChipLimit } from './limits'
import { LimitEditor } from './LimitEditor'
import { Donut } from './Donut'
import { EntryModal } from './EntryModal'
import { BulkEditSession } from './BulkEditSession'
import { buildSubscriptionsSummary, loadSubscriptionEntries } from './subscriptionsSummary'

const perPage = 30

export type KindConfig = {
  dateKey: 'spent_at' | 'received_at'
  title: string
  sign: string
  one: string
  add: string
  empty: string
  defaultCategory: string
  categories: () => Promise<{ items: string[] }>
  list: (filters: Filters, signal?: AbortSignal) => Promise<EntryList>
  create: (payload: Record<string, unknown>) => Promise<unknown>
  update: (id: number, payload: Record<string, unknown>) => Promise<unknown>
  remove: (id: number) => Promise<void>
}

const kinds: Record<EntryKind, KindConfig> = {
  expenses: {
    dateKey: 'spent_at',
    title: 'Расходы',
    sign: '−',
    one: 'расход',
    add: 'Добавить расход',
    empty: 'По этому фильтру расходов нет.',
    defaultCategory: 'продукты',
    categories: api.categories,
    list: api.expenses,
    create: payload => api.createExpense(payload as never),
    update: (id, payload) => api.updateExpense(id, payload),
    remove: api.removeExpense,
  },
  incomes: {
    dateKey: 'received_at',
    title: 'Доходы',
    sign: '+',
    one: 'доход',
    add: 'Добавить доход',
    empty: 'По этому фильтру доходов нет.',
    defaultCategory: 'зарплата и премии',
    categories: api.incomeCategories,
    list: api.incomes,
    create: payload => api.createIncome(payload as never),
    update: (id, payload) => api.updateIncome(id, payload),
    remove: api.removeIncome,
  },
}

const noComment = 'Без комментария'
const units: { id: Unit | 'all'; title: string; full: string }[] = [
  { id: 'week', title: 'Нед', full: 'Неделя' },
  { id: 'month', title: 'Мес', full: 'Месяц' },
  { id: 'year', title: 'Год', full: 'Год' },
  { id: 'all', title: 'Всё', full: 'За всё время' },
]

export type Slice = { key: string; label: string; amount: number; color: string }
type Chart = 'ring' | 'bars'

function topSlices(items: { key: string; label: string; amount: number }[], color: (key: string, index: number) => string): Slice[] {
  return items.map((item, index) => ({ ...item, color: color(item.key, index) }))
}

type Props = { initialOperation?: RegExpMatchArray | null; initialEditSession?: string; initialLimits?: boolean; users: User[]; today: string; viewerID: number; active: boolean; onChanged?: () => void; onAddToHome?: () => void; addingExpense: boolean; setAddingExpense: (open: boolean) => void }

type CurrencyScopes = Partial<Record<EntryKind, { scope: string; values: string[] }>>

export function Entries({ users, today, viewerID, active, onChanged, onAddToHome, initialOperation, initialEditSession, initialLimits, addingExpense, setAddingExpense }: Props) {
  const [period, setPeriod] = useState<Period>(() => periodAt('month', today))
  const previousToday = useRef(today)
  const userID = String(viewerID || '')
  const [picking, setPicking] = useState(false)
  const [rangeFrom, setRangeFrom] = useState('')
  const [rangeTo, setRangeTo] = useState('')
  const [version, setVersion] = useState(0)
  const [filterReset, setFilterReset] = useState(0)
  const [editSessionToken, setEditSessionToken] = useState<string | null>(initialEditSession ?? null)
  const [currency, setCurrency] = useState('RUB')
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [accountsError, setAccountsError] = useState('')
  const [accountsRevision, setAccountsRevision] = useState(0)
  const [currencyScopes, setCurrencyScopes] = useState<CurrencyScopes>({})
  const currencyEdited = useRef(false)
  const currencySetting = viewerID > 0 ? `operations_currency_${viewerID}` : ''
  const { isOpen, toggleSection, showSection } = useWorkspaceSections<OperationSectionID>('operations')
  const currencyScope = JSON.stringify([userID, period.from, period.to, currency, version])
  const summaryScope = JSON.stringify([userID, period.from, period.to, period.unit, today, currency, version])
  const { visible: summariesVisible, isSettled: summarySettled, markSettled } = useSummaryReveal(summaryScope, operationSummarySources)
  const refresh = useCallback(() => setVersion(value => value + 1), [])
  const registerCurrencies = useCallback((kind: EntryKind, scope: string, values: string[]) => {
    const valid = Array.from(new Set(values.filter(validDisplayCurrency))).sort()
    setCurrencyScopes(current => current[kind]?.scope === scope && current[kind]?.values.join(',') === valid.join(',') ? current : { ...current, [kind]: { scope, values: valid } })
  }, [])

  useEffect(() => {
    if (initialLimits) showSection('limits')
  }, [initialLimits, showSection])

  useEffect(() => {
    setPeriod(current => periodAfterDateChange(current, previousToday.current, today))
    previousToday.current = today
  }, [today])
  useEffect(() => {
    let active = true
    currencyEdited.current = false
    setCurrency('RUB')
    if (currencySetting) loadSetting(currencySetting, value => {
      if (active && !currencyEdited.current && validDisplayCurrency(value)) setCurrency(value)
    })
    return () => { active = false }
  }, [currencySetting])
  useEffect(() => {
    if (!active) return
    let isCurrent = true
    setAccountsError('')
    api.accounts(userID)
      .then(response => { if (isCurrent) setAccounts(response.items) })
      .catch((cause: Error) => { if (isCurrent) setAccountsError(cause.message) })
    return () => { isCurrent = false }
  }, [active, userID, accountsRevision])

  const accountCurrencies = useMemo(() => accounts.filter(account => !account.archived).map(account => account.currency), [accounts])
  const currencies = Array.from(new Set(['RUB', currency, ...accounts.map(account => account.currency), ...Object.values(currencyScopes).flatMap(item => item?.scope === currencyScope ? item.values : [])]))
    .filter(validDisplayCurrency).sort((a, b) => a === b ? 0 : a === 'RUB' ? -1 : b === 'RUB' ? 1 : a.localeCompare(b))
  const selectCurrency = (value: string) => {
    if (!validDisplayCurrency(value)) return
    currencyEdited.current = true
    setCurrency(value)
    if (currencySetting) saveSetting(currencySetting, value)
  }
  const initial = periodAt('month', today)
  const changedPeriod = period.from !== initial.from || period.to !== initial.to
  const move = (step: number) => {
    if (period.unit === 'all') return
    setPicking(false)
    const next = shiftPeriod(period, step)
    if (period.unit === 'year' && next.from < '2000-01-01') return
    setPeriod(next)
  }
  const chooseUnit = (unit: Unit | 'all') => {
    setPicking(false)
    setPeriod(unit === 'all' ? allTimePeriod(today) : periodAt(unit, period.to < today ? period.to : today))
  }
  const togglePicker = () => {
    setRangeFrom(period.from)
    setRangeTo(period.to < today ? period.to : today)
    setPicking(value => !value)
  }
  const openMonth = (month: string) => {
    setPicking(false)
    setFilterReset(value => value + 1)
    setPeriod(periodAt('month', month))
    showSection('expenses')
  }
  if (editSessionToken) {
    return <BulkEditSession
      token={editSessionToken}
      onClose={() => { setEditSessionToken(null); refresh(); onChanged?.() }}
      onChanged={() => { refresh(); onChanged?.() }}
    />
  }
  return <section className="workspace section-workspace operations-workspace" aria-labelledby="page-title">
    <WorkspaceShortcuts group="operations" items={operationSections} isOpen={isOpen} onSelect={showSection} label={t('Разделы операций')} />
    <WorkspaceToolbar label={t('Период и валюта операций')}>
      <Chip active={changedPeriod} onClick={togglePicker} onClear={changedPeriod ? () => { setPicking(false); setPeriod(initial) } : undefined}>{periodTitle(period, today)} ▾</Chip>
      <OperationCurrencySelect currency={currency} currencies={currencies} onChange={selectCurrency} />
      <OperationActions period={period} onAddToHome={onAddToHome} />
    </WorkspaceToolbar>
    {accountsError && <p className="error" role="alert">{t('Не удалось загрузить счета:')} {accountsError} <button type="button" className="text" onClick={() => setAccountsRevision(value => value + 1)}>{t('Повторить')}</button></p>}
    {picking && <section className="filters ops-range" aria-label={t('Выбор периода')}>
      <div className="segmented" role="group" aria-label={t('Быстрый период')}>
        {units.map(unit => <button key={unit.id} type="button" className={period.unit === unit.id ? 'active' : ''} aria-pressed={period.unit === unit.id} onClick={() => chooseUnit(unit.id)}>{t(unit.full)}</button>)}
      </div>
      <label>{t('Месяц')}<select className="workspace-month" aria-label={t('Месяц операций')} value={period.unit === 'month' ? period.from.slice(5, 7) : ''} onChange={event => { if (event.target.value) { const year = period.unit === 'month' ? period.from.slice(0, 4) : today.slice(0, 4); setPeriod(periodAt('month', `${year}-${event.target.value}-01`)); setPicking(false) } }}><option value="">{t('Месяц')}</option>{Array.from({ length: 12 }, (_, index) => { const n = String(index + 1).padStart(2, '0'); return <option key={n} value={n}>{new Date(Date.UTC(Number(today.slice(0, 4)), index)).toLocaleDateString(locale(), { month: 'long' })}</option> })}</select></label>
      <label>{t('Год')}<select aria-label={t('Год операций')} value={period.unit === 'year' ? period.from.slice(0, 4) : ''} onChange={event => { if (event.target.value) { setPeriod(periodAt('year', `${event.target.value}-01-01`)); setPicking(false) } }}><option value="">{t('Выбери год')}</option>{Array.from({ length: Number(today.slice(0, 4)) - 1999 }, (_, index) => String(Number(today.slice(0, 4)) - index)).map(year => <option key={year} value={year}>{year}</option>)}</select></label>
      <label>{t('С даты')}<input type="date" min="2000-01-01" max={today} value={rangeFrom} onChange={event => setRangeFrom(event.target.value)} /></label>
      <label>{t('По дату')}<input type="date" min="2000-01-01" max={today} value={rangeTo} onChange={event => setRangeTo(event.target.value)} /></label>
      <button type="button" disabled={!rangeFrom || !rangeTo || rangeFrom > rangeTo || rangeFrom < '2000-01-01' || rangeTo > today} onClick={() => { setPeriod({ unit: null, from: rangeFrom, to: rangeTo }); setPicking(false) }}>{t('Показать диапазон')}</button>
    </section>}
    {!isOpen('budget') && period.unit === 'year' && <YearSummary key={`${userID}:${period.from}:${currency}:${version}`} userID={userID} year={Number(period.from.slice(0, 4))} today={today} currency={currency} active={active} onMonth={openMonth} />}
    <div className="workspace-sections">
      {entrySections.map(item => <EntrySection key={item.id} kind={item.id} initialID={initialOperation?.[1] === (item.id === 'expenses' ? 'e' : 'i') ? initialOperation[2] : undefined} users={users} today={today} viewerID={viewerID} period={period} onMove={move} onUnitChange={chooseUnit} userID={userID} currency={currency} accounts={accounts} version={version} open={isOpen(item.id)} active={active} onToggle={toggleSection} onRefresh={refresh} onCurrencies={registerCurrencies} currencyScope={currencyScope} filterReset={filterReset} onChanged={onChanged} summariesVisible={summariesVisible} isSummarySettled={summarySettled} onSummarySettled={markSettled} addingExpense={addingExpense} setAddingExpense={setAddingExpense} />)}
      <BudgetSection key="budget" today={today} userID={userID} period={period} currency={currency} revision={version} active={active} open={isOpen('budget')} onToggle={toggleSection} summariesVisible={summariesVisible} isSummarySettled={summarySettled('budget')} onSummarySettled={markSettled} />
      <LimitsSection key="limits" userID={userID} currencies={accountCurrencies} open={isOpen('limits')} onToggle={toggleSection} onChanged={() => { refresh(); onChanged?.() }} />
    </div>
  </section>
}

const entrySections = [
  { id: 'expenses', title: 'Расходы', icon: 'expenses' },
  { id: 'incomes', title: 'Доходы', icon: 'incomes' },
] as const

const operationSections = [...entrySections, { id: 'budget', title: 'Итоги', icon: 'operations' }, { id: 'limits', title: 'Лимиты', icon: 'limits' }] as const
const operationSummarySources = ['expenses', 'incomes', 'budget']

type EntrySectionProps = {
  initialID?: string
  users: User[]
  today: string
  viewerID: number
  kind: EntryKind
  period: Period
  onMove: (step: number) => void
  onUnitChange: (unit: Unit | 'all') => void
  userID: string
  currency: string
  accounts: AccountBalance[]
  version: number
  open: boolean
  active: boolean
  onToggle: (kind: EntryKind) => void
  onRefresh: () => void
  onCurrencies: (kind: EntryKind, scope: string, values: string[]) => void
  currencyScope: string
  filterReset: number
  onChanged?: () => void
  summariesVisible: boolean
  isSummarySettled: (source: string) => boolean
  onSummarySettled: (source: string) => void
  addingExpense: boolean
  setAddingExpense: (open: boolean) => void
}

function EntrySection({ initialID, users, today, viewerID, kind, period, userID, currency, accounts, version, open, active: screenActive, onToggle, onMove, onUnitChange, onRefresh, onCurrencies, currencyScope, filterReset, onChanged, summariesVisible, isSummarySettled, onSummarySettled, addingExpense, setAddingExpense }: EntrySectionProps) {
  const config = kinds[kind]
  const [categories, setCategories] = useState<string[]>([])
  const [category, setCategory] = useState('')
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  const [chart, setChart] = useState<Chart>('ring')
  const [activeBar, setActiveBar] = useState<number | null>(null)
  const [legendExpanded, setLegendExpanded] = useState(false)
  const [listState, setData] = useState<EntryList & { key: string }>()
  const [reportState, setReport] = useState<{ current: OperationsReport; previous?: OperationsReport; compared: Period | null; key: string }>()
  useEffect(() => { setLegendExpanded(false) }, [reportState?.key])
  const [subscriptionState, setSubscriptionState] = useState<{ key: string; items: Entry[]; error?: string }>()
  const [subscriptionRetry, setSubscriptionRetry] = useState(0)
  const [listError, setListError] = useState<{ key: string; message: string }>()
  const [reportError, setReportError] = useState<{ key: string; message: string }>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Entry | null>()
  const listController = useRef<AbortController>()

  const [launchError, setLaunchError] = useState('')
  const openedInitial = useRef(false)
  useEffect(() => {
    if (!screenActive || !initialID || openedInitial.current) return
    if (addingExpense) {
      openedInitial.current = true
      return
    }
    const controller = new AbortController()
    api.operation(kind, initialID, controller.signal).then(entry => {
      if (controller.signal.aborted) return
      openedInitial.current = true
      if (entry.user_id !== viewerID) {
        setLaunchError(t('Эта операция недоступна.'))
        return
      }
      setEditing(entry)
    }).catch(() => {
      if (controller.signal.aborted) return
      openedInitial.current = true
      setLaunchError(t('Не удалось открыть операцию. Возможно, её уже удалили.'))
    })
    return () => controller.abort()
  }, [screenActive, initialID, kind, viewerID, addingExpense])

  useEffect(() => {
    setCategory('')
    setSearch('')
    setQuery('')
  }, [filterReset])

  useEffect(() => {
    const timer = setTimeout(() => setQuery(search.trim()), 300)
    return () => clearTimeout(timer)
  }, [search])

  const filters = { user_id: userID, category, from: period.from, to: period.to, query, display_currency: currency }
  const listKey = `${kind}:${version}:${JSON.stringify(filters)}`
  const reportKey = JSON.stringify([kind, userID, category, period.from, period.to, period.unit, today, version, currency])
  const data = listState?.key === listKey ? listState : undefined
  const report = reportState?.key === reportKey ? reportState : undefined
  const beginRequest = useRequestGuard(listKey)
  const load = (offset: number) => {
    const current = beginRequest()
    if (!current()) return
    listController.current?.abort()
    const controller = new AbortController()
    listController.current = controller
    setLoading(true)
    setError('')
    setListError(undefined)
    config.list({ ...filters, limit: String(perPage), offset: String(offset) }, controller.signal)
      .then(response => {
        if (!current()) return
        if (response.display?.currency !== currency || response.items.some(entry => !entry.display)) throw new Error(t('Не удалось получить суммы в выбранной валюте. Повтори загрузку.'))
        setData(previous => ({ ...response, key: listKey, items: offset && previous?.key === listKey ? [...previous.items, ...response.items] : response.items }))
      })
      .catch((cause: Error) => { if (current() && cause.name !== 'AbortError') setListError({ key: listKey, message: cause.message }) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(() => {
    if (screenActive && open) load(0)
    return () => listController.current?.abort()
  }, [screenActive, open, kind, version, userID, category, period.from, period.to, query, currency])

  useEffect(() => {
    if (!screenActive) return
    let active = true
    const controller = new AbortController()
    const compared = period.unit === 'all' ? null : comparablePeriod(period, today)
    setReportError(undefined)
    const requests = [api.operationsReport(kind, userID, period.from, period.to, category, currency, controller.signal)]
    if (compared) requests.push(api.operationsReport(kind, userID, compared.from, compared.to, category, currency, controller.signal))
    Promise.all(requests)
      .then(([current, previous]) => {
        if (!active) return
        if (current.currency !== currency || previous && previous.currency !== currency) throw new Error(t('Не удалось получить итоги в выбранной валюте. Повтори загрузку.'))
        setReport({ current, previous, compared, key: reportKey })
      })
      .catch((cause: Error) => { if (active) setReportError({ key: reportKey, message: cause.message }) })
      .finally(() => { if (active) onSummarySettled(kind) })
    return () => { active = false; controller.abort() }
  }, [screenActive, kind, userID, category, period.from, period.to, period.unit, today, version, currency, onSummarySettled])

  useEffect(() => setActiveBar(null), [report])

  useEffect(() => {
    let active = true
    config.categories().then(response => { if (active) setCategories(response.items) }).catch((cause: Error) => { if (active) setError(cause.message) })
    return () => { active = false }
  }, [kind])

  useEffect(() => {
    if (report) onCurrencies(kind, currencyScope, [...report.current.currencies, ...(report.previous?.currencies ?? [])])
  }, [report, kind, currencyScope, onCurrencies])

  const accountByID = useMemo(() => new Map(accounts.filter(account => account.id).map(account => [account.id, account])), [accounts])
  const accountCurrencies = useMemo(() => accounts.filter(account => !account.archived).map(account => account.currency), [accounts])
  const money = (value: number) => formatMoney(value, currency)

  const current = report?.current
  const shownTotal = current?.amount ?? 0
  const before = report?.previous?.amount ?? 0
  const change = before > 0 ? shownTotal - before : 0
  const limits = new Map((current?.limits ?? []).map(item => [item.category, item]))
  const monthly = kind === 'expenses' && period.unit === 'month'
  const chipLimit = (key: string) => !category && monthly ? limits.get(key) : undefined
  const ownLimits = viewerID > 0 && (userID ? Number(userID) : users.length === 1 ? users[0].telegram_id : 0) === viewerID

  const slices = category
    ? topSlices((current?.places ?? []).map(item => ({ key: item.place, label: item.place || t(noComment), amount: item.amount })), (_, index) => categoryShade(category, index))
    : topSlices((current?.categories ?? []).map(item => ({ key: item.category, label: capitalize(t(item.category)), amount: item.amount })), key => categoryColor(key))
  const ringTotal = category ? shownTotal : current?.total ?? 0
  const selected = category ? search.trim().toLowerCase() : ''
  const activeSlice = !selected ? '' : slices.find(slice => slice.key.toLowerCase() === selected)?.key ?? ''
  useEffect(() => {
    if (!activeSlice) return
    if (slices.findIndex(slice => slice.key === activeSlice) >= 5) setLegendExpanded(true)
  }, [activeSlice])

  const choose = (key: string) => {
    hapticSelection()
    if (category) {
      if (key) setSearch(value => (value.trim().toLowerCase() === key.toLowerCase() ? '' : key))
      return
    }
    setCategory(key)
  }

  const clearCategory = () => {
    if (current?.places.some(item => item.place.toLowerCase() === selected)) setSearch('')
    setCategory('')
  }

  const move = onMove

  const swipe = useRef<{ x: number; moved: boolean }>({ x: 0, moved: false })
  const swipeStart = (event: PointerEvent) => { swipe.current = { x: event.clientX, moved: false } }
  const swipeEnd = (event: PointerEvent) => {
    const distance = event.clientX - swipe.current.x
    if (Math.abs(distance) < 50 || period.unit === 'all') return
    swipe.current.moved = true
    if (distance > 0 || shiftPeriod(period, 1).from <= today) move(distance < 0 ? 1 : -1)
  }

  const saveLimit = (amount: string, currency: string) => api.setLimit(category, amount, currency)
    .then(() => { onRefresh(); onChanged?.() })
    .catch((cause: Error) => { setError(cause.message); throw cause })

  const days = useMemo(() => {
    const totals = new Map((data?.display?.days ?? []).map(day => [day.date, day.amount]))
    const groups: { date: string; total: number; items: Entry[] }[] = []
    for (const entry of data?.items ?? []) {
      const date = entryDate(entry)
      const last = groups[groups.length - 1]
      if (last?.date === date) {
        last.items.push(entry)
      } else groups.push({ date, total: totals.get(date) ?? 0, items: [entry] })
    }
    return groups
  }, [data])

  const creatingExpense = kind === 'expenses' && addingExpense
  const modalEntry = creatingExpense ? null : addingExpense ? undefined : editing
  const closeModal = () => {
    setEditing(undefined)
    if (creatingExpense) {
      setAddingExpense(false)
      requestAnimationFrame(() => document.getElementById('add-expense')?.focus({ preventScroll: true }))
    }
  }

  const remove = async (entry: Entry) => {
    if (!await confirmAction(t('Удалить {one} «{name}»?', { one: t(config.one), name: entry.comment || t(entry.category) }))) return
    setEditing(undefined)
    config.remove(entry.id).then(() => { onRefresh(); if (kind === 'expenses') onChanged?.() }).catch((cause: Error) => setError(cause.message))
  }

  const series = current?.series ?? []
  const bar = activeBar === null ? undefined : series[activeBar]
  const showSubscriptions = kind === 'expenses' && (!category || category === 'подписки')
  const hasSubscriptions = category === 'подписки' || (current?.categories ?? []).some(item => item.category === 'подписки' && item.amount > 0)
  const subscriptionKey = JSON.stringify([userID, period.from, period.to, currency, version, subscriptionRetry])
  const subscriptionData = subscriptionState?.key === subscriptionKey ? subscriptionState : undefined
  useEffect(() => {
    if (!screenActive || !open || !showSubscriptions || !hasSubscriptions) return
    const controller = new AbortController()
    loadSubscriptionEntries({ user_id: userID, from: period.from, to: period.to, display_currency: currency }, api.expenses, controller.signal)
      .then(items => {
        if (!controller.signal.aborted) setSubscriptionState({ key: subscriptionKey, items })
      })
      .catch((cause: Error) => {
        if (!controller.signal.aborted) setSubscriptionState({ key: subscriptionKey, items: [], error: cause.message })
      })
    return () => controller.abort()
  }, [screenActive, open, showSubscriptions, hasSubscriptions, subscriptionKey, userID, period.from, period.to, currency])
  const subscriptions = useMemo(
    () => (showSubscriptions
      ? buildSubscriptionsSummary(current?.categories ?? [], subscriptionData?.items ?? [], viewerID)
      : null),
    [showSubscriptions, current, subscriptionData, viewerID],
  )

  return (
    <>
      {launchError && <p className="error" role="alert">{launchError}</p>}
      <WorkspaceSection group="operations" id={kind} title={t(config.title)} description={kind === 'expenses' ? t('Покупки, категории и лимиты') : t('Поступления, источники и история')} icon={<NavigationIcon name={kind} />} amount={!summariesVisible || !isSummarySettled(kind) ? <SummaryPlaceholder /> : report ? money(report.current.total) : '—'} open={open} onToggle={onToggle}>
        <section className="ops-filters">
          {kind === 'incomes' && <button className="text section-add" onClick={() => setEditing(null)} disabled={!users.length}>+ {t('Доход')}</button>}
          {kind === 'expenses' && <button id="add-expense" className="text section-add" onClick={() => setAddingExpense(true)} disabled={!users.length}>+ {t('Расход')}</button>}
          {category && <Chip active onClick={clearCategory} onClear={clearCategory}>{capitalize(t(category))}</Chip>}
          <input className="ops-search" type="search" placeholder={t('Поиск')} aria-label={t('Поиск по комментарию')} value={search} onChange={event => setSearch(event.target.value)} />
        </section>

        {error && <p className="error">{error}</p>}

        {(category || Math.abs(change) >= 0.01) && <section className="ops-head">
          {category && <div className="ops-total"><strong>{report ? money(shownTotal) : <SummaryPlaceholder />}</strong></div>}
          {report?.compared && Math.abs(change) >= 0.01 ? (
            <span className="hint">
              {t('На')} <span className={`chart-badge ${change > 0 === (kind === 'incomes') ? 'profit' : 'loss'}`}>{change > 0 ? '↑' : '↓'} {money(Math.abs(change))}</span>
              {change > 0 ? t(' больше') : t(' меньше')}, {t('чем за')} {periodTitle(report.compared, today).toLowerCase()}
            </span>
          ) : <span className="hint">{category ? capitalize(t(category)) : t(config.title)}</span>}
          {monthly && category && !automaticCategories.includes(category) && report && (
            <LimitEditor key={`${category}:${userID}`} spent={limits.get(category)?.spent ?? 0} spentRub={limits.get(category)?.spent_rub ?? 0} limit={limits.get(category)?.amount ?? 0} currency={limits.get(category)?.currency ?? ''} currencies={accountCurrencies} userID={String(viewerID || '')} canEdit={ownLimits} onSave={saveLimit} />
          )}
        </section>}

        {reportError?.key === reportKey && <p className="error" role="alert">{reportError.message} <button className="text" onClick={() => onRefresh()}>{t('Повторить')}</button></p>}
        {!report && reportError?.key !== reportKey && <p role="status">{t('Загрузка итогов…')}</p>}
        {report && <section className={`ops-chart${chart === 'bars' ? ' wide' : ''}`}>
          <button className="text ops-arrow" aria-label={t('Предыдущий период')} disabled={period.unit === 'all' || period.unit === 'year' && period.from.slice(0, 4) <= '2000'} onClick={() => move(-1)}>‹</button>
          {chart === 'ring' ? (
            <div
              className="donut-wrap"
              onPointerDown={swipeStart}
              onPointerUp={swipeEnd}
              onClickCapture={event => { if (swipe.current.moved) { swipe.current.moved = false; event.stopPropagation() } }}
            >
              <Donut slices={slices} total={ringTotal} active={activeSlice} onSelect={choose} currency={currency} />
              <div className="donut-center">
                {category
                  ? <><strong>{capitalize(t(category))}</strong><span>{current?.total ? `${Math.round((shownTotal / current.total) * 100)}% ${t(config.title).toLowerCase()}` : ''}</span></>
                  : <><strong>{periodTitle(period, today)}</strong><span>{t(config.title).toLowerCase()}</span></>}
              </div>
            </div>
          ) : (
            <div className="ops-bars" style={category ? { '--bar': categoryColor(category) } as CSSProperties : undefined}>
              <span className="hint">{bar ? `${bucketTitle(bar.date, current?.step ?? 'day', today)}: ${money(bar.amount)}` : t('Нажми на столбик, чтобы увидеть сумму')}</span>
              {series.length > 0 && (
                <Plot
                  series={[{ values: series.map(item => item.amount), className: 'chart-bar', bars: true }]}
                  active={activeBar}
                  onActive={setActiveBar}
                  legend={`${current?.step === 'month' ? t('по месяцам') : t('по дням')} · ${currency}`}
                  dates={series.map(item => item.date)}
                  pointDescription={index => `${chartDay(series[index].date).toLocaleDateString(locale())}: ${money(series[index].amount)} ${currency}`}
                />
              )}
            </div>
          )}
          <button className="text ops-arrow" aria-label={t('Следующий период')} disabled={period.unit === 'all' || shiftPeriod(period, 1).from > today} onClick={() => move(1)}>›</button>
        </section>}

        <div className="ops-controls">
          <div className="segmented" role="group" aria-label={t('Период')}>
            {units.map(unit => (
              <button key={unit.id} className={period.unit === unit.id ? 'active' : ''} aria-pressed={period.unit === unit.id} disabled={unit.id === 'year' && period.to.slice(0, 4) < '2000'} onClick={() => onUnitChange(unit.id)}>
                {t(unit.title)}
              </button>
            ))}
          </div>
          <div className="segmented" role="group" aria-label={t('Вид графика')}>
            <button className={chart === 'ring' ? 'active' : ''} aria-pressed={chart === 'ring'} aria-label={t('Кольцо')} title={t('Кольцо')} onClick={() => setChart('ring')}>
              <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true"><circle cx="10" cy="10" r="7" fill="none" stroke="currentColor" strokeWidth="3" /></svg>
            </button>
            <button className={chart === 'bars' ? 'active' : ''} aria-pressed={chart === 'bars'} aria-label={t('Столбики')} title={t('Столбики')} onClick={() => setChart('bars')}>
              <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true"><path d="M3 17V11M8 17V6M13 17V9M18 17V3" stroke="currentColor" strokeWidth="3" strokeLinecap="round" /></svg>
            </button>
          </div>
        </div>

        <div className="ops-legend">
          {(legendExpanded || slices.length <= 5 ? slices : slices.slice(0, 5)).map(slice => (
            <LegendChip
              key={slice.key}
              color={slice.color}
              label={slice.label}
              amount={slice.amount}
              currency={currency}
              limit={chipLimit(slice.key)}
              active={slice.key === activeSlice}
              onClick={() => choose(slice.key)}
            />
          ))}
          {slices.length > 5 && (
            <button type="button" className="legend-chip legend-more" onClick={() => setLegendExpanded(value => !value)}>
              <span className="legend-dot" aria-hidden="true" />
              <span className="legend-label">{legendExpanded ? t('Свернуть') : t('Остальное ({n})', { n: slices.length - 5 })}</span>
            </button>
          )}
        </div>

        {subscriptions && (
          <details className="ops-months ops-subs" open={category === 'подписки'}>
            <summary>
              {t('Подписки за период')} · {money(subscriptions.totalAmount)}
              {subscriptions.sharePercent > 0 ? ` (${subscriptions.sharePercent}%)` : ''}
            </summary>
            <div className="ops-subs-body">
              <p className="hint">{t('Собрано по твоим записям в категории «подписки». Автоматического списания нет — нажми на сервис, чтобы проверить или повторить запись вручную.')}</p>
              {!subscriptionData ? <p role="status">{t('Загрузка подписок…')}</p> : subscriptionData.error ? (
                <p className="error" role="alert">{subscriptionData.error} <button className="text" onClick={() => setSubscriptionRetry(retry => retry + 1)}>{t('Повторить')}</button></p>
              ) : subscriptions.services.length > 0 ? (
                <div className="ops-month-list ops-subs-list">
                  {subscriptions.services.map(service => (
                    <button type="button" key={service.key} onClick={() => setEditing(service.latestEntry)}>
                      <span>
                        <strong>{service.title}</strong>
                        <small>
                          {t('Последняя запись')} {chartDay(service.lastDate).toLocaleDateString(locale())}
                          {service.count > 1 ? ` · ${t('записей:')} ${service.count}` : ''}
                        </small>
                      </span>
                      <span>
                        <small>{t('Повторить / изменить')}</small>
                        <strong>{money(service.lastAmount)}</strong>
                      </span>
                      <span aria-hidden="true">›</span>
                    </button>
                  ))}
                </div>
              ) : (
                <button type="button" className="text" onClick={() => choose('подписки')}>
                  {t('Показать записи категории «Подписки»')}
                </button>
              )}
            </div>
          </details>
        )}

        {query && data && <p className="hint">{t('Найдено:')} {data.total_count} {t('на')} {money(data.display!.total)}</p>}
        {listError?.key === listKey && <p className="error" role="alert">{listError.message} <button className="text" onClick={() => load(0)}>{t('Повторить')}</button></p>}
        {listError?.key === listKey && !data ? null : !data ? (
          <p role="status">{t('Загрузка операций…')}</p>
        ) : !data?.items.length ? (
          <p className="empty">{automaticCategories.includes(category) ? t('Эти суммы бот считает сам: проценты — по условиям вкладов, прибыль и убыток — по продажам акций и крипты. Подробности — в «Капитал».') : t(config.empty)}</p>
        ) : (
          <>
            {days.map(group => (
              <section key={group.date} className="ops-day">
                <h3>
                  <span>{dayTitle(group.date, today)}</span>
                  <span className="hint">{t('Итого')} · {config.sign}{money(group.total)}</span>
                </h3>
                <ul className="ops-list">
                  {group.items.map(entry => (
                    <li key={entry.id}>
                      <Operation
                        entry={entry}
                        sign={config.sign}
                        income={kind === 'incomes'}
                        account={entry.account_id ? accountByID.get(entry.account_id) : undefined}
                        currency={currency}
                        onClick={() => setEditing(entry)}
                      />
                    </li>
                  ))}
                </ul>
              </section>
            ))}
            {data.items.length < data.total_count && (
              <button className="text ops-more" disabled={loading} onClick={() => load(data.items.length)}>
                {loading ? t('Загрузка…') : t('Показать ещё {n}', { n: Math.min(perPage, data.total_count - data.items.length) })}
              </button>
            )}
          </>
        )}

      </WorkspaceSection>

      {screenActive && modalEntry !== undefined && (
        <EntryModal
          config={config}
          users={users}
          categories={categories}
          entry={modalEntry}
          recentEntries={data?.items ?? []}
          today={today}
          onClose={closeModal}
          onSaved={() => {
            closeModal()
            onRefresh()
            if (kind === 'expenses') onChanged?.()
          }}
          onRemove={remove}
        />
      )}
    </>
  )
}

const dayTitle = (date: string, today: string) => date === today
  ? t('Сегодня')
  : chartDay(date).toLocaleDateString(locale(), { day: 'numeric', month: 'long', ...(date.slice(0, 4) === today.slice(0, 4) ? {} : { year: 'numeric' }) })

const bucketTitle = (date: string, step: string, today: string) => step === 'month'
  ? periodTitle(periodAt('month', date), today)
  : dayTitle(date, today)

function Chip({ active, onClick, onClear, children }: { active: boolean; onClick: () => void; onClear?: () => void; children: ReactNode }) {
  return (
    <span className={`chip${active ? ' active' : ''}`}>
      <button onClick={onClick}>{children}</button>
      {onClear && <button aria-label={t('Сбросить фильтр')} onClick={onClear}>✕</button>}
    </span>
  )
}

function LegendChip({ color, label, amount, currency, limit, active, onClick }: { color: string; label: string; amount: number; currency: string; limit?: ReportLimit; active: boolean; onClick: () => void }) {
  const limitInfo = describeChipLimit(limit, currency)
  return (
    <button className={`legend-chip${active ? ' active' : ''}${limitInfo?.over ? ' over' : ''}`} aria-pressed={active} onClick={onClick}>
      <span className="legend-dot" style={{ background: color }} />
      <span className="legend-label">{label}</span>
      <strong>{formatMoney(amount, currency)}</strong>
      {limitInfo && <small>{limitInfo.text}</small>}
    </button>
  )
}

type OperationProps = { entry: Entry; sign: string; income: boolean; account?: AccountBalance; currency: string; onClick: () => void }

function Operation({ entry, sign, income, account, currency, onClick }: OperationProps) {
  const { primary, secondary } = displayedOperationMoney(entry, currency)
  const comment = cleanEntryComment(entry.comment)
  const details = [comment && capitalize(t(entry.category)), entryRateNote(entry)].filter(Boolean).join(' · ')
  const content = (
    <>
      <span className="op-icon" style={{ background: categoryColor(entry.category) }} aria-hidden="true">{t(entry.category).charAt(0).toUpperCase()}</span>
      <span className="op-text">
        <strong>{comment || capitalize(t(entry.category))}</strong>
        {details && <small>{details}</small>}
      </span>
      <span className="op-sum">
        <strong className={income ? 'profit' : ''}>{sign}{formatMoney(primary.amount, primary.currency)}</strong>
        {secondary && <small>{secondary.approximate ? '≈ ' : ''}{formatMoney(secondary.amount, secondary.currency)}</small>}
        {entry.transfer_id ? <small>{t('из перевода')}</small> : <EntryAccount entry={entry} account={account} shownMoney={secondary ? [primary, secondary] : [primary]} />}
      </span>
    </>
  )
  if (entry.transfer_id) return <div className="op" title={t('Курсовая разница меняется вместе с переводом во вкладке «Счета»')}>{content}</div>
  return <button className="op" onClick={onClick}>{content}</button>
}

function EntryAccount({ entry, account, shownMoney }: { entry: Entry; account?: AccountBalance; shownMoney: { amount: number; currency: string }[] }) {
  if (!entry.account_id || entry.account_amount == null) return null
  const currency = account?.currency
  return (
    <small className="entry-account">
      {currency && !shownMoney.some(money => money.currency === currency && money.amount === entry.account_amount) && `${formatMoney(entry.account_amount, currency)} · `}
      {account?.name ?? t('другой счёт')}
    </small>
  )
}

const automaticCategories = ['проценты по вкладам', 'прибыль от продажи активов', 'убыток от продажи активов']
