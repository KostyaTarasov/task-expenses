import { entryAmount, entryDate, entryFields } from './entryPatch'
import { useRequestGuard } from './useRequestGuard'
import { useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent, type PointerEvent, type ReactNode } from 'react'
import { api } from './api'
import { Plot } from './Chart'
import { YearSummary } from './YearSummary'
import { BudgetSection } from './BudgetSection'
import { OperationCurrencySelect } from './OperationCurrencySelect'
import { OperationActions } from './OperationActions'
import { NavigationIcon } from './BottomNavigation'
import { SummaryPlaceholder, WorkspaceSection, WorkspaceShortcuts, useWorkspaceSections } from './WorkspaceSections'
import { WorkspaceToolbar } from './WorkspaceToolbar'
import { useSummaryReveal } from './useSummaryReveal'
import { categoryColor, categoryShade, otherColor } from './categoryColors'
import { allTimePeriod, capitalize, chartDay, comparablePeriod, periodAfterDateChange, periodAt, periodTitle, shiftPeriod, type Period, type Unit } from './date'
import { confirmAction, hapticSelection, loadSetting, saveSetting } from './telegram'
import { displayedOperationMoney, validDisplayCurrency } from './operationDisplay'
import type { AccountBalance, Entry, EntryKind, EntryList, Filters, OperationsReport, User } from './types'
import type { OperationSectionID } from './navigation'

const perPage = 30

type KindConfig = {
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

const maxSlices = 8
const other = ' other'
const noComment = 'Без комментария'
const units: { id: Unit | 'all'; title: string; full: string }[] = [
  { id: 'week', title: 'Нед', full: 'Неделя' },
  { id: 'month', title: 'Мес', full: 'Месяц' },
  { id: 'year', title: 'Год', full: 'Год' },
  { id: 'all', title: 'Всё', full: 'За всё время' },
]

type Slice = { key: string; label: string; amount: number; color: string }
type Chart = 'ring' | 'bars'

const rubles = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB', maximumFractionDigits: 0 })
const formatRubles = (value: number) => rubles.format(value)

function topSlices(items: { key: string; label: string; amount: number }[], color: (key: string, index: number) => string) {
  const top = items.length > maxSlices ? items.slice(0, maxSlices - 1) : items
  const rest = items.slice(top.length)
  const slices: Slice[] = top.map((item, index) => ({ ...item, color: color(item.key, index) }))
  if (rest.length) slices.push({ key: other, label: 'Остальное', amount: rest.reduce((sum, item) => sum + item.amount, 0), color: otherColor })
  return { slices, rest }
}

type Props = { users: User[]; today: string; viewerID: number; initialYear: number | null; initialSection: OperationSectionID | null; active: boolean; onChanged?: () => void; onAddToHome?: () => void }

type CurrencyScopes = Partial<Record<EntryKind, { scope: string; values: string[] }>>

export function Entries({ users, today, viewerID, initialYear, initialSection, active, onChanged, onAddToHome }: Props) {
  const [period, setPeriod] = useState<Period>(() => periodAt(initialYear ? 'year' : 'month', initialYear ? `${initialYear}-01-01` : today))
  const previousToday = useRef(today)
  const [userID, setUserID] = useState('')
  const [picking, setPicking] = useState(false)
  const [rangeFrom, setRangeFrom] = useState('')
  const [rangeTo, setRangeTo] = useState('')
  const [version, setVersion] = useState(0)
  const [filterReset, setFilterReset] = useState(0)
  const [currency, setCurrency] = useState('RUB')
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [accountsError, setAccountsError] = useState('')
  const [accountsRevision, setAccountsRevision] = useState(0)
  const [currencyScopes, setCurrencyScopes] = useState<CurrencyScopes>({})
  const currencyEdited = useRef(false)
  const currencySetting = viewerID > 0 ? `operations_currency_${viewerID}` : ''
  const { openSection, toggleSection, showSection } = useWorkspaceSections<OperationSectionID>('operations', initialYear ? 'expenses' : initialSection)
  const currencyScope = JSON.stringify([userID, period.from, period.to, currency, version])
  const summaryScope = JSON.stringify([userID, period.from, period.to, period.unit, today, currency, version])
  const { visible: summariesVisible, isSettled: summarySettled, markSettled } = useSummaryReveal(summaryScope, operationSummarySources)
  const refresh = useCallback(() => setVersion(value => value + 1), [])
  const registerCurrencies = useCallback((kind: EntryKind, scope: string, values: string[]) => {
    const valid = Array.from(new Set(values.filter(validDisplayCurrency))).sort()
    setCurrencyScopes(current => current[kind]?.scope === scope && current[kind]?.values.join(',') === valid.join(',') ? current : { ...current, [kind]: { scope, values: valid } })
  }, [])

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
  return <section className="workspace section-workspace operations-workspace" aria-labelledby="page-title">
    <WorkspaceShortcuts group="operations" items={operationSections} selected={openSection} onSelect={showSection} label="Разделы операций" />
    <WorkspaceToolbar label="Период, член семьи и валюта операций">
      <Chip active={changedPeriod} onClick={togglePicker} onClear={changedPeriod ? () => { setPicking(false); setPeriod(initial) } : undefined}>{periodTitle(period, today)} ▾</Chip>
      {users.length > 1 && <select className={`chip-select${userID ? ' active' : ''}`} aria-label="Член семьи" value={userID} onChange={event => { setAccounts([]); setAccountsError(''); setUserID(event.target.value) }}><option value="">Все члены семьи</option>{users.map(user => <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>)}</select>}
      <OperationCurrencySelect currency={currency} currencies={currencies} onChange={selectCurrency} />
      <OperationActions period={period} onAddToHome={onAddToHome} />
    </WorkspaceToolbar>
    {accountsError && <p className="error" role="alert">Не удалось загрузить счета: {accountsError} <button type="button" className="text" onClick={() => setAccountsRevision(value => value + 1)}>Повторить</button></p>}
    {picking && <section className="filters ops-range" aria-label="Выбор периода">
      <div className="segmented" role="group" aria-label="Быстрый период">
        {units.map(unit => <button key={unit.id} type="button" className={period.unit === unit.id ? 'active' : ''} aria-pressed={period.unit === unit.id} onClick={() => chooseUnit(unit.id)}>{unit.full}</button>)}
      </div>
      <label>Месяц<input className="workspace-month" aria-label="Месяц операций" type="month" min="2000-01" max={today.slice(0, 7)} value={period.unit === 'month' ? period.from.slice(0, 7) : ''} onChange={event => { if (event.target.value) { setPeriod(periodAt('month', `${event.target.value}-01`)); setPicking(false) } }} /></label>
      <label>Год<select aria-label="Год операций" value={period.unit === 'year' ? period.from.slice(0, 4) : ''} onChange={event => { if (event.target.value) { setPeriod(periodAt('year', `${event.target.value}-01-01`)); setPicking(false) } }}><option value="">Выберите год</option>{Array.from({ length: Number(today.slice(0, 4)) - 1999 }, (_, index) => String(Number(today.slice(0, 4)) - index)).map(year => <option key={year} value={year}>{year}</option>)}</select></label>
      <label>С даты<input type="date" min="2000-01-01" max={today} value={rangeFrom} onChange={event => setRangeFrom(event.target.value)} /></label>
      <label>По дату<input type="date" min="2000-01-01" max={today} value={rangeTo} onChange={event => setRangeTo(event.target.value)} /></label>
      <button type="button" disabled={!rangeFrom || !rangeTo || rangeFrom > rangeTo || rangeFrom < '2000-01-01' || rangeTo > today} onClick={() => { setPeriod({ unit: null, from: rangeFrom, to: rangeTo }); setPicking(false) }}>Показать диапазон</button>
    </section>}
    {openSection !== 'budget' && period.unit === 'year' && <YearSummary key={`${userID}:${period.from}:${currency}:${version}`} userID={userID} year={Number(period.from.slice(0, 4))} today={today} currency={currency} active={active} onMonth={openMonth} />}
    <div className="workspace-sections">
      {entrySections.map(item => <EntrySection key={item.id} kind={item.id} users={users} today={today} viewerID={viewerID} period={period} onMove={move} onUnitChange={chooseUnit} userID={userID} currency={currency} accounts={accounts} version={version} open={openSection === item.id} active={active} onToggle={toggleSection} onRefresh={refresh} onCurrencies={registerCurrencies} currencyScope={currencyScope} filterReset={filterReset} onChanged={onChanged} summariesVisible={summariesVisible} isSummarySettled={summarySettled} onSummarySettled={markSettled} />)}
      <BudgetSection key="budget" today={today} userID={userID} period={period} currency={currency} revision={version} active={active} open={openSection === 'budget'} onToggle={toggleSection} summariesVisible={summariesVisible} isSummarySettled={summarySettled('budget')} onSummarySettled={markSettled} />
    </div>
  </section>
}

const entrySections = [
  { id: 'expenses', title: 'Расходы', icon: 'expenses' },
  { id: 'incomes', title: 'Доходы', icon: 'incomes' },
] as const

const operationSections = [...entrySections, { id: 'budget', title: 'Итоги', icon: 'operations' }] as const
const operationSummarySources = ['expenses', 'incomes', 'budget']

type EntrySectionProps = {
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
}

function EntrySection({ users, today, viewerID, kind, period, userID, currency, accounts, version, open, active: screenActive, onToggle, onMove, onUnitChange, onRefresh, onCurrencies, currencyScope, filterReset, onChanged, summariesVisible, isSummarySettled, onSummarySettled }: EntrySectionProps) {
  const config = kinds[kind]
  const [categories, setCategories] = useState<string[]>([])
  const [category, setCategory] = useState('')
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  const [showOther, setShowOther] = useState(false)
  const [chart, setChart] = useState<Chart>('ring')
  const [activeBar, setActiveBar] = useState<number | null>(null)
  const [listState, setData] = useState<EntryList & { key: string }>()
  const [reportState, setReport] = useState<{ current: OperationsReport; previous?: OperationsReport; compared: Period | null; key: string }>()
  const [listError, setListError] = useState<{ key: string; message: string }>()
  const [reportError, setReportError] = useState<{ key: string; message: string }>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Entry | null>(null)
  const [modalOpen, setModalOpen] = useState(false)
  const listController = useRef<AbortController>()

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  useEffect(() => {
    setCategory('')
    setSearch('')
    setQuery('')
    setShowOther(false)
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
        if (response.display?.currency !== currency || response.items.some(entry => !entry.display)) throw new Error('Не удалось получить суммы в выбранной валюте. Повторите загрузку.')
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
        if (current.currency !== currency || previous && previous.currency !== currency) throw new Error('Не удалось получить итоги в выбранной валюте. Повторите загрузку.')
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
  const money = (value: number) => formatMoney(value, currency)

  const current = report?.current
  const shownTotal = current?.amount ?? 0
  const before = report?.previous?.amount ?? 0
  const change = before > 0 ? shownTotal - before : 0
  const limits = new Map((current?.limits ?? []).map(item => [item.category, item.amount]))
  const monthly = kind === 'expenses' && period.unit === 'month'
  const ownLimits = viewerID > 0 && (userID ? Number(userID) : users.length === 1 ? users[0].telegram_id : 0) === viewerID

  const { slices, rest } = category
    ? topSlices((current?.places ?? []).map(item => ({ key: item.place, label: item.place || noComment, amount: item.amount })), (_, index) => categoryShade(category, index))
    : topSlices((current?.categories ?? []).map(item => ({ key: item.category, label: capitalize(item.category), amount: item.amount })), key => categoryColor(key))
  const ringTotal = category ? shownTotal : current?.total ?? 0
  const selected = category ? search.trim().toLowerCase() : ''
  const activeSlice = !selected ? '' : slices.find(slice => slice.key.toLowerCase() === selected)?.key ?? (rest.some(item => item.key.toLowerCase() === selected) ? other : '')

  const choose = (key: string) => {
    hapticSelection()
    if (key === other) return setShowOther(value => !value)
    if (category) {
      if (key) setSearch(value => (value.trim().toLowerCase() === key.toLowerCase() ? '' : key))
      return
    }
    setShowOther(false)
    setCategory(key)
  }

  const clearCategory = () => {
    if (current?.places.some(item => item.place.toLowerCase() === selected)) setSearch('')
    setShowOther(false)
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

  const saveLimit = (amount: string) => api.setLimit(category, amount)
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

  const edit = (entry: Entry | null) => {
    setEditing(entry)
    setModalOpen(true)
  }

  const remove = async (entry: Entry) => {
    if (!await confirmAction(`Удалить ${config.one} «${entry.comment || entry.category}»?`)) return
    setModalOpen(false)
    config.remove(entry.id).then(() => { onRefresh(); if (kind === 'expenses') onChanged?.() }).catch((cause: Error) => setError(cause.message))
  }

  const series = current?.series ?? []
  const bar = activeBar === null ? undefined : series[activeBar]

  return (
    <>
      <WorkspaceSection group="operations" id={kind} title={config.title} description={kind === 'expenses' ? 'Покупки, категории и лимиты' : 'Поступления, источники и история'} icon={<NavigationIcon name={kind} />} amount={!summariesVisible || !isSummarySettled(kind) ? <SummaryPlaceholder /> : report ? money(report.current.total) : '—'} open={open} onToggle={onToggle}>
        <section className="ops-filters">
          <button className="text section-add" onClick={() => edit(null)} disabled={!users.length}>+ {capitalize(config.one)}</button>
          {category && <Chip active onClick={clearCategory} onClear={clearCategory}>{capitalize(category)}</Chip>}
          <input className="ops-search" type="search" placeholder="Поиск" aria-label="Поиск по комментарию" value={search} onChange={event => setSearch(event.target.value)} />
        </section>

        {error && <p className="error">{error}</p>}

        {(category || Math.abs(change) >= 0.01) && <section className="ops-head">
          <div className="ops-total">
            {category && <strong>{report ? money(shownTotal) : <SummaryPlaceholder />}</strong>}
            {report && Math.abs(change) >= 0.01 && (
              <span className={`chart-badge ${change > 0 === (kind === 'incomes') ? 'profit' : 'loss'}`}>
                {change > 0 ? '↑' : '↓'} {money(Math.abs(change))}
              </span>
            )}
          </div>
          <span className="hint">
            {category ? capitalize(category) : config.title}
            {report?.compared && Math.abs(change) >= 0.01 && ` · за ${periodTitle(report.compared, today).toLowerCase()} было ${money(before)}`}
          </span>
          {monthly && category && !automaticCategories.includes(category) && report && (
            <LimitEditor key={`${category}:${userID}`} spent={current?.rub_amount ?? 0} limit={limits.get(category) ?? 0} canEdit={ownLimits} onSave={saveLimit} />
          )}
        </section>}

        {reportError?.key === reportKey && <p className="error" role="alert">{reportError.message} <button className="text" onClick={() => onRefresh()}>Повторить</button></p>}
        {!report && reportError?.key !== reportKey && <p role="status">Загрузка итогов…</p>}
        {report && <section className={`ops-chart${chart === 'bars' ? ' wide' : ''}`}>
          <button className="text ops-arrow" aria-label="Предыдущий период" disabled={period.unit === 'all' || period.unit === 'year' && period.from.slice(0, 4) <= '2000'} onClick={() => move(-1)}>‹</button>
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
                  ? <><strong>{capitalize(category)}</strong><span>{current?.total ? `${Math.round((shownTotal / current.total) * 100)}% ${config.title.toLowerCase()}` : ''}</span></>
                  : <><strong>{periodTitle(period, today)}</strong><span>{config.title.toLowerCase()}</span></>}
              </div>
            </div>
          ) : (
            <div className="ops-bars" style={category ? { '--bar': categoryColor(category) } as CSSProperties : undefined}>
              <span className="hint">{bar ? `${bucketTitle(bar.date, current?.step ?? 'day', today)}: ${money(bar.amount)}` : 'Нажмите на столбик, чтобы увидеть сумму'}</span>
              {series.length > 0 && (
                <Plot
                  series={[{ values: series.map(item => item.amount), className: 'chart-bar', bars: true }]}
                  active={activeBar}
                  onActive={setActiveBar}
                  legend={`${current?.step === 'month' ? 'по месяцам' : 'по дням'} · ${currency}`}
                  dates={series.map(item => item.date)}
                  pointDescription={index => `${chartDay(series[index].date).toLocaleDateString('ru-RU')}: ${money(series[index].amount)} ${currency}`}
                />
              )}
            </div>
          )}
          <button className="text ops-arrow" aria-label="Следующий период" disabled={period.unit === 'all' || shiftPeriod(period, 1).from > today} onClick={() => move(1)}>›</button>
        </section>}

        <div className="ops-controls">
          <div className="segmented" role="group" aria-label="Период">
            {units.map(unit => (
              <button key={unit.id} className={period.unit === unit.id ? 'active' : ''} aria-pressed={period.unit === unit.id} disabled={unit.id === 'year' && period.to.slice(0, 4) < '2000'} onClick={() => onUnitChange(unit.id)}>
                {unit.title}
              </button>
            ))}
          </div>
          <div className="segmented" role="group" aria-label="Вид графика">
            <button className={chart === 'ring' ? 'active' : ''} aria-pressed={chart === 'ring'} aria-label="Кольцо" title="Кольцо" onClick={() => setChart('ring')}>
              <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true"><circle cx="10" cy="10" r="7" fill="none" stroke="currentColor" strokeWidth="3" /></svg>
            </button>
            <button className={chart === 'bars' ? 'active' : ''} aria-pressed={chart === 'bars'} aria-label="Столбики" title="Столбики" onClick={() => setChart('bars')}>
              <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true"><path d="M3 17V11M8 17V6M13 17V9M18 17V3" stroke="currentColor" strokeWidth="3" strokeLinecap="round" /></svg>
            </button>
          </div>
        </div>

        <div className="ops-legend">
          {slices.map(slice => (
            <LegendChip
              key={slice.key}
              color={slice.color}
              label={slice.label}
              amount={slice.amount}
              currency={currency}
              limit={currency === 'RUB' && !category && monthly ? limits.get(slice.key) : undefined}
              active={slice.key === activeSlice || slice.key === other && showOther}
              onClick={() => choose(slice.key)}
            />
          ))}
          {showOther && rest.map(item => (
            <LegendChip
              key={item.key}
              color={category ? otherColor : categoryColor(item.key)}
              label={item.label}
              amount={item.amount}
              currency={currency}
              limit={currency === 'RUB' && !category && monthly ? limits.get(item.key) : undefined}
              active={!!selected && item.key.toLowerCase() === selected}
              onClick={() => choose(item.key)}
            />
          ))}
        </div>

        {query && data && <p className="hint">Найдено: {data.total_count} на {money(data.display!.total)}</p>}
        {listError?.key === listKey && <p className="error" role="alert">{listError.message} <button className="text" onClick={() => load(0)}>Повторить</button></p>}
        {listError?.key === listKey && !data ? null : !data ? (
          <p role="status">Загрузка операций…</p>
        ) : !data?.items.length ? (
          <p className="empty">{automaticCategories.includes(category) ? 'Эти суммы бот считает сам: проценты — по условиям вкладов, прибыль и убыток — по продажам акций и крипты. Подробности — в «Капитал».' : config.empty}</p>
        ) : (
          <>
            {days.map(group => (
              <section key={group.date} className="ops-day">
                <h3>
                  <span>{dayTitle(group.date, today)}</span>
                  <span className="hint">Итого · {config.sign}{money(group.total)}</span>
                </h3>
                <ul className="ops-list">
                  {group.items.map(entry => (
                    <li key={entry.id}>
                      <Operation
                        entry={entry}
                        sign={config.sign}
                        income={kind === 'incomes'}
                        owner={users.length > 1 ? names.get(entry.user_id) ?? String(entry.user_id) : ''}
                        account={entry.account_id ? accountByID.get(entry.account_id) : undefined}
                        currency={currency}
                        onClick={() => edit(entry)}
                      />
                    </li>
                  ))}
                </ul>
              </section>
            ))}
            {data.items.length < data.total_count && (
              <button className="text ops-more" disabled={loading} onClick={() => load(data.items.length)}>
                {loading ? 'Загрузка…' : `Показать ещё ${Math.min(perPage, data.total_count - data.items.length)}`}
              </button>
            )}
          </>
        )}

      </WorkspaceSection>

      {modalOpen && (
        <EntryModal
          config={config}
          users={users}
          categories={categories}
          entry={editing}
          today={today}
          onClose={() => setModalOpen(false)}
          onSaved={() => {
            setModalOpen(false)
            onRefresh()
            if (kind === 'expenses') onChanged?.()
          }}
          onError={setError}
          onRemove={remove}
        />
      )}
    </>
  )
}

const dayTitle = (date: string, today: string) => date === today
  ? 'Сегодня'
  : chartDay(date).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', ...(date.slice(0, 4) === today.slice(0, 4) ? {} : { year: 'numeric' }) })

const bucketTitle = (date: string, step: string, today: string) => step === 'month'
  ? periodTitle(periodAt('month', date), today)
  : dayTitle(date, today)

function Chip({ active, onClick, onClear, children }: { active: boolean; onClick: () => void; onClear?: () => void; children: ReactNode }) {
  return (
    <span className={`chip${active ? ' active' : ''}`}>
      <button onClick={onClick}>{children}</button>
      {onClear && <button aria-label="Сбросить фильтр" onClick={onClear}>✕</button>}
    </span>
  )
}

function LegendChip({ color, label, amount, currency, limit, active, onClick }: { color: string; label: string; amount: number; currency: string; limit?: number; active: boolean; onClick: () => void }) {
  return (
    <button className={`legend-chip${active ? ' active' : ''}${limit && amount > limit ? ' over' : ''}`} aria-pressed={active} onClick={onClick}>
      <span className="legend-dot" style={{ background: color }} />
      <span className="legend-label">{label}</span>
      <strong>{formatMoney(amount, currency)}</strong>
      {!!limit && <small>из {formatRubles(limit)}</small>}
    </button>
  )
}

function LimitEditor({ spent, limit, canEdit, onSave }: { spent: number; limit: number; canEdit: boolean; onSave: (amount: string) => Promise<void> }) {
  const [editing, setEditing] = useState(false)
  const [value, setValue] = useState('')
  const [saving, setSaving] = useState(false)
  const save = (amount: string) => {
    setSaving(true)
    onSave(amount).then(() => setEditing(false), () => undefined).finally(() => setSaving(false))
  }
  if (editing) {
    return (
      <form className="ops-limit-form" onSubmit={event => { event.preventDefault(); save(value.trim() || '0') }}>
        <input inputMode="decimal" autoFocus placeholder="Лимит на месяц, ₽" aria-label="Лимит на месяц в рублях" value={value} onChange={event => setValue(event.target.value)} />
        <button type="submit" disabled={saving}>Сохранить</button>
        {limit > 0 && <button type="button" className="text danger" disabled={saving} onClick={() => save('0')}>Убрать</button>}
        <button type="button" className="text" onClick={() => setEditing(false)}>Отмена</button>
      </form>
    )
  }
  const start = () => {
    setValue(limit ? String(limit) : '')
    setEditing(true)
  }
  if (!limit) {
    return canEdit
      ? <button className="text ops-limit-add" onClick={start}>+ Лимит на месяц в ₽</button>
      : <span className="hint">Лимит можно поставить только себе.</span>
  }
  const left = limit - spent
  return (
    <div className="ops-limit">
      <div className="ops-limit-bar" role="progressbar" aria-valuemin={0} aria-valuemax={limit} aria-valuenow={spent}>
        <span className={left < 0 ? 'over' : ''} style={{ width: `${Math.min(100, (spent / limit) * 100)}%` }} />
      </div>
      <span className={left < 0 ? 'loss' : 'hint'}>
        {left >= 0 ? `Осталось ${formatRubles(left)} из ${formatRubles(limit)}` : `Лимит ${formatRubles(limit)} превышен на ${formatRubles(-left)}`}
      </span>
      {canEdit && <button className="text" onClick={start}>Изменить</button>}
    </div>
  )
}

const radius = 80
const circumference = 2 * Math.PI * radius

function Donut({ slices, total, active, onSelect, currency }: { slices: Slice[]; total: number; active: string; onSelect: (key: string) => void; currency: string }) {
  const gap = slices.length > 1 ? 2 : 0
  let start = 0
  return (
    <svg className="donut" viewBox="-125 -125 250 250" role="img" aria-label={slices.map(slice => `${slice.label}: ${formatMoney(slice.amount, currency)}`).join(', ') || 'Нет операций'}>
      {!slices.length && <circle className="donut-empty" r={radius} />}
      {slices.map(slice => {
        const share = total ? slice.amount / total : 0
        const length = share * circumference
        const angle = ((start + length / 2) / circumference) * 2 * Math.PI - Math.PI / 2
        const offset = start
        start += length
        return (
          <g key={slice.key} className={`donut-slice${active && active !== slice.key ? ' dim' : ''}`} onClick={() => onSelect(slice.key)}>
            <title>{`${slice.label}: ${formatMoney(slice.amount, currency)}`}</title>
            <circle r={radius} stroke={slice.color} strokeDasharray={`${Math.max(length - gap, 0.5)} ${circumference}`} strokeDashoffset={-offset} transform="rotate(-90)" />
            {slices.length > 1 && share >= 0.04 && <text x={Math.cos(angle) * (radius + 30)} y={Math.sin(angle) * (radius + 30)}>{Math.round(share * 100)}%</text>}
          </g>
        )
      })}
    </svg>
  )
}

type OperationProps = { entry: Entry; sign: string; income: boolean; owner: string; account?: AccountBalance; currency: string; onClick: () => void }

function Operation({ entry, sign, income, owner, account, currency, onClick }: OperationProps) {
  const { primary, secondary } = displayedOperationMoney(entry, currency)
  const content = (
    <>
      <span className="op-icon" style={{ background: categoryColor(entry.category) }} aria-hidden="true">{entry.category.charAt(0).toUpperCase()}</span>
      <span className="op-text">
        <strong>{entry.comment || capitalize(entry.category)}</strong>
        <small>{[entry.comment && capitalize(entry.category), owner].filter(Boolean).join(' · ')}</small>
      </span>
      <span className="op-sum">
        <strong className={income ? 'profit' : ''}>{sign}{formatMoney(primary.amount, primary.currency)}</strong>
        {secondary && <small>{secondary.approximate ? '≈ ' : ''}{formatMoney(secondary.amount, secondary.currency)}</small>}
        {entry.transfer_id ? <small>из перевода</small> : <EntryAccount entry={entry} account={account} shownMoney={secondary ? [primary, secondary] : [primary]} />}
      </span>
    </>
  )
  if (entry.transfer_id) return <div className="op" title="Курсовая разница меняется вместе с переводом во вкладке «Счета»">{content}</div>
  return <button className="op" onClick={onClick}>{content}</button>
}

type ModalProps = {
  config: KindConfig
  users: User[]
  categories: string[]
  entry: Entry | null
  today: string
  onClose: () => void
  onSaved: () => void
  onError: (message: string) => void
  onRemove: (entry: Entry) => void
}

function EntryAccount({ entry, account, shownMoney }: { entry: Entry; account?: AccountBalance; shownMoney: { amount: number; currency: string }[] }) {
  if (!entry.account_id || entry.account_amount == null) return null
  const currency = account?.currency
  return (
    <small className="entry-account">
      {currency && !shownMoney.some(money => money.currency === currency && money.amount === entry.account_amount) && `${formatMoney(entry.account_amount, currency)} · `}
      {account?.name ?? 'другой счёт'}
    </small>
  )
}

function EntryModal({ config, users, categories, entry, today, onClose, onSaved, onError, onRemove }: ModalProps) {
  const dialog = useModalFocus(true, onClose)
  const [form, setForm] = useState(() => (
    entry
      ? { user_id: String(entry.user_id), amount: entryAmount(entry), category: entry.category as string, date: entryDate(entry), comment: entry.comment, account_id: entry.account_id ?? 0 }
      : { user_id: users[0] ? String(users[0].telegram_id) : '', amount: '', category: config.defaultCategory, date: today, comment: '', account_id: 0 }
  ))
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [accountOwner, setAccountOwner] = useState('')
  const [accountError, setAccountError] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let active = true
    setAccountOwner('')
    setAccountError('')
    if (form.user_id) api.accounts(form.user_id).then(response => {
      if (active) { setAccounts(response.items); setAccountOwner(form.user_id) }
    }).catch(() => { if (active) setAccountError('Не удалось загрузить счета. Закройте форму и попробуйте ещё раз.') })
    return () => { active = false }
  }, [form.user_id])

  const options = accounts.filter(account => !account.archived || account.id === (entry?.account_id ?? 0))
  const amountAccountID = entry ? (entry.account_id ?? 0) : form.account_id
  const currency = amountAccountID === 0 ? 'RUB' : accounts.find(account => account.id === amountAccountID)?.currency
  const selectedCurrency = form.account_id === 0 ? 'RUB' : accounts.find(account => account.id === form.account_id)?.currency
  const ready = accountOwner === form.user_id && !!currency && !!selectedCurrency

  const changeAccount = (value: string) => setForm({ ...form, account_id: Number(value) })

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!ready || saving) return
    const fields = entryFields(form, entry, config.dateKey, currency!)
    if (entry && Object.keys(fields).length === 0) { onSaved(); return }
    setSaving(true)
    const request = entry
      ? config.update(entry.id, fields)
      : config.create({ ...fields, user_id: Number(form.user_id) })
    request.then(onSaved).catch((cause: Error) => onError(cause.message)).finally(() => setSaving(false))
  }

  return (
    <div className="overlay">
      <form className="modal" role="dialog" aria-modal="true" aria-label={entry ? `Изменить ${config.one}` : config.add} {...dialog} onSubmit={submit}>
        <ModalHeading title={entry ? `Изменить ${config.one}` : config.add} onClose={onClose} />
        {accountError && <p className="error">{accountError}</p>}
        {!ready && !accountError && <p>Загрузка счетов…</p>}
        <label>
          Член семьи
          <select
            required
            disabled={!!entry}
            value={form.user_id}
            onChange={event => setForm({ ...form, user_id: event.target.value, account_id: 0 })}
          >
            <option value="" disabled>Выберите</option>
            {users.map(user => (
              <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
            ))}
          </select>
        </label>
        {options.length > 1 && (
          <label>
            Счёт
            <select value={form.account_id} onChange={event => changeAccount(event.target.value)}>
              {options.map(account => <option key={account.id} value={account.id}>{accountLabel(account)}</option>)}
            </select>
          </label>
        )}
        <label>
          Сумма{currency && currency !== 'RUB' && `, ${currency}`}
          <input
            required
            inputMode="decimal"
            value={form.amount}
            onChange={event => setForm({ ...form, amount: event.target.value })}
            placeholder="350.00"
          />
        </label>
        {entry && ready && selectedCurrency !== currency && <p>Сумма указана в {currency}. При переносе на счёт в {selectedCurrency} она будет пересчитана по курсу на дату операции.</p>}
        <label>
          Категория
          <select value={form.category} onChange={event => setForm({ ...form, category: event.target.value })}>
            {categories.map(category => <option key={category}>{category}</option>)}
          </select>
        </label>
        <label>
          Дата
          <input required type="date" value={form.date} onChange={event => setForm({ ...form, date: event.target.value })} />
        </label>
        <label>
          Комментарий
          <input value={form.comment} onChange={event => setForm({ ...form, comment: event.target.value })} />
        </label>
        <div className="actions">
          {entry && <button className="text danger" type="button" onClick={() => onRemove(entry)}>Удалить</button>}
          <button type="submit" disabled={!ready || saving}>{saving ? 'Сохранение…' : 'Сохранить'}</button>
        </div>
      </form>
    </div>
  )
}

export const accountLabel = (account: Pick<AccountBalance, 'name' | 'currency'>) => `${account.name} · ${account.currency}`

export function formatPrice(value: number, currency: string) {
  const digits = Math.abs(value) >= 1 || !value ? { minimumFractionDigits: 2, maximumFractionDigits: 2 } : { minimumSignificantDigits: 2, maximumSignificantDigits: 3 }
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency, ...digits }).format(value)
}

const automaticCategories = ['проценты по вкладам', 'прибыль от продажи активов', 'убыток от продажи активов']

export function formatMoney(value: number, currency = 'RUB') {
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency }).format(value)
}
