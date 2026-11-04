import { entryAmount, entryDate, entryFields } from './entryPatch'
import { useRequestGuard } from './useRequestGuard'
import { useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent, type PointerEvent, type ReactNode } from 'react'
import { api } from './api'
import { Plot } from './Chart'
import { YearSummary } from './YearSummary'
import { categoryColor, categoryShade, otherColor } from './categoryColors'
import { capitalize, chartDay, comparablePeriod, periodAt, periodTitle, shiftPeriod, type Period, type Unit } from './date'
import { confirmAction, hapticSelection } from './telegram'
import type { AccountBalance, Entry, EntryKind, EntryList, Filters, OperationsReport, User } from './types'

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
  list: (filters: Filters) => Promise<EntryList>
  create: (payload: Record<string, unknown>) => Promise<unknown>
  update: (id: number, payload: Record<string, unknown>) => Promise<unknown>
  remove: (id: number) => Promise<void>
}

const kinds: Record<EntryKind, KindConfig> = {
  expenses: {
    dateKey: 'spent_at',
    title: 'Траты',
    sign: '−',
    one: 'трату',
    add: 'Добавить трату',
    empty: 'По этому фильтру трат нет.',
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
const units: { id: Unit; title: string }[] = [{ id: 'week', title: 'Нед' }, { id: 'month', title: 'Мес' }, { id: 'year', title: 'Год' }]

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

type Props = { users: User[]; today: string; viewerID: number; initialYear: number | null; initialUserID: string }

export function Entries({ users, today, viewerID, initialYear, initialUserID }: Props) {
  const [kind, setKind] = useState<EntryKind>('expenses')
  const config = kinds[kind]
  const [categories, setCategories] = useState<string[]>([])
  const [period, setPeriod] = useState<Period>(() => periodAt(initialYear ? 'year' : 'month', initialYear ? `${initialYear}-01-01` : today))
  const [userID, setUserID] = useState(initialUserID)
  const [category, setCategory] = useState('')
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  const [picking, setPicking] = useState(false)
  const [showOther, setShowOther] = useState(false)
  const [chart, setChart] = useState<Chart>('ring')
  const [activeBar, setActiveBar] = useState<number | null>(null)
  const [version, setVersion] = useState(0)
  const [data, setData] = useState<EntryList>()
  const [report, setReport] = useState<{ current: OperationsReport; previous: OperationsReport; compared: Period }>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Entry | null>(null)
  const [modalOpen, setModalOpen] = useState(false)
  const [accounts, setAccounts] = useState<AccountBalance[]>([])

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  useEffect(() => setPeriod(periodAt(initialYear ? 'year' : 'month', initialYear ? `${initialYear}-01-01` : today)), [today, initialYear])

  useEffect(() => {
    const timer = setTimeout(() => setQuery(search.trim()), 300)
    return () => clearTimeout(timer)
  }, [search])

  const filters = { user_id: userID, category, from: period.from, to: period.to, query }
  const beginRequest = useRequestGuard(`${kind}:${version}:${JSON.stringify(filters)}`)
  const load = (offset: number) => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    config.list({ ...filters, limit: String(perPage), offset: String(offset) })
      .then(response => { if (current()) setData(previous => (offset && previous ? { ...response, items: [...previous.items, ...response.items] } : response)) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(() => load(0), [kind, version, userID, category, period.from, period.to, query])

  useEffect(() => {
    let active = true
    const compared = comparablePeriod(period, today)
    Promise.all([
      api.operationsReport(kind, userID, period.from, period.to, category),
      api.operationsReport(kind, userID, compared.from, compared.to, category),
    ])
      .then(([current, previous]) => { if (active) setReport({ current, previous, compared }) })
      .catch((cause: Error) => { if (active) setError(cause.message) })
    return () => { active = false }
  }, [kind, userID, category, period.from, period.to, today, version])

  useEffect(() => setActiveBar(null), [report])

  useEffect(() => {
    let active = true
    config.categories().then(response => { if (active) setCategories(response.items) }).catch((cause: Error) => { if (active) setError(cause.message) })
    return () => { active = false }
  }, [kind])

  useEffect(() => {
    let active = true
    setAccounts([])
    api.accounts(userID).then(response => { if (active) setAccounts(response.items) }).catch(() => { if (active) setAccounts([]) })
    return () => { active = false }
  }, [userID])

  const accountByID = useMemo(() => new Map(accounts.filter(account => account.id).map(account => [account.id, account])), [accounts])

  const current = report?.current
  const shownTotal = current?.amount ?? 0
  const before = report?.previous.amount ?? 0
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

  const initial = periodAt('month', today)
  const changedPeriod = period.from !== initial.from || period.to !== initial.to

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

  const switchKind = (next: EntryKind) => {
    if (next === kind) return
    setKind(next)
    setCategory('')
    setSearch('')
    setShowOther(false)
    setData(undefined)
    setReport(undefined)
  }

  const move = (step: number) => {
    setPicking(false)
    const next = shiftPeriod(period, step)
    if (period.unit === 'year' && next.from < '2000-01-01') return
    setPeriod(next)
  }

  const openMonth = (month: string) => {
    setPicking(false)
    setCategory('')
    setSearch('')
    setQuery('')
    setShowOther(false)
    setPeriod(periodAt('month', month))
    requestAnimationFrame(() => window.scrollTo({ top: 0, behavior: 'smooth' }))
  }

  const swipe = useRef<{ x: number; moved: boolean }>({ x: 0, moved: false })
  const swipeStart = (event: PointerEvent) => { swipe.current = { x: event.clientX, moved: false } }
  const swipeEnd = (event: PointerEvent) => {
    const distance = event.clientX - swipe.current.x
    if (Math.abs(distance) < 50) return
    swipe.current.moved = true
    if (distance > 0 || shiftPeriod(period, 1).from <= today) move(distance < 0 ? 1 : -1)
  }

  const saveLimit = (amount: string) => api.setLimit(category, amount)
    .then(() => setVersion(value => value + 1))
    .catch((cause: Error) => { setError(cause.message); throw cause })

  const days = useMemo(() => {
    const groups: { date: string; total: number; items: Entry[] }[] = []
    for (const entry of data?.items ?? []) {
      const date = entryDate(entry)
      const last = groups[groups.length - 1]
      if (last?.date === date) {
        last.items.push(entry)
        last.total += entry.amount
      } else groups.push({ date, total: entry.amount, items: [entry] })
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
    config.remove(entry.id).then(() => setVersion(value => value + 1)).catch((cause: Error) => setError(cause.message))
  }

  const series = current?.series ?? []
  const bar = activeBar === null ? undefined : series[activeBar]

  return (
    <>
      <section className="ops-filters">
        <Chip active={changedPeriod} onClick={() => setPicking(value => !value)} onClear={changedPeriod ? () => { setPicking(false); setPeriod(initial) } : undefined}>
          {periodTitle(period, today)} ▾
        </Chip>
        {category && <Chip active onClick={clearCategory} onClear={clearCategory}>{capitalize(category)}</Chip>}
        {users.length > 1 && (
          <select className={`chip-select${userID ? ' active' : ''}`} aria-label="Член семьи" value={userID} onChange={event => setUserID(event.target.value)}>
            <option value="">Все члены семьи</option>
            {users.map(user => (
              <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
            ))}
          </select>
        )}
        <input className="ops-search" type="search" placeholder="Поиск" aria-label="Поиск по комментарию" value={search} onChange={event => setSearch(event.target.value)} />
        <button className="ops-add" onClick={() => edit(null)} disabled={!users.length}>{config.add}</button>
      </section>

      {picking && (
        <section className="filters ops-range">
          <label>
            С даты
            <input type="date" value={period.from} max={period.to} onChange={event => event.target.value && setPeriod({ unit: null, from: event.target.value, to: period.to })} />
          </label>
          <label>
            По дату
            <input type="date" value={period.to} min={period.from} onChange={event => event.target.value && setPeriod({ unit: null, from: period.from, to: event.target.value })} />
          </label>
        </section>
      )}

      {error && <p className="error">{error}</p>}

      {period.unit === 'year' && !category && <YearSummary key={`${userID}:${period.from}:${version}`} userID={userID} year={Number(period.from.slice(0, 4))} today={today} onMonth={openMonth} />}

      <div className="segmented ops-kind" role="group" aria-label="Траты или доходы">
        {(['expenses', 'incomes'] as const).map(item => (
          <button key={item} className={kind === item ? 'active' : ''} aria-pressed={kind === item} onClick={() => switchKind(item)}>{kinds[item].title}</button>
        ))}
      </div>

      <section className="ops-head">
        <div className="ops-total">
          <strong>{report ? formatMoney(shownTotal) : '…'}</strong>
          {report && Math.abs(change) >= 0.01 && (
            <span className={`chart-badge ${change > 0 === (kind === 'incomes') ? 'profit' : 'loss'}`}>
              {change > 0 ? '↑' : '↓'} {formatRubles(Math.abs(change))}
            </span>
          )}
        </div>
        <span className="hint">
          {category ? capitalize(category) : config.title}
          {report && Math.abs(change) >= 0.01 && ` · за ${periodTitle(report.compared, today).toLowerCase()} было ${formatRubles(before)}`}
        </span>
        {monthly && category && report && (
          <LimitEditor key={`${category}:${userID}`} spent={shownTotal} limit={limits.get(category) ?? 0} canEdit={ownLimits} onSave={saveLimit} />
        )}
      </section>

      <section className={`ops-chart${chart === 'bars' ? ' wide' : ''}`}>
        <button className="text ops-arrow" aria-label="Предыдущий период" disabled={period.unit === 'year' && period.from.slice(0, 4) <= '2000'} onClick={() => move(-1)}>‹</button>
        {chart === 'ring' ? (
          <div
            className="donut-wrap"
            onPointerDown={swipeStart}
            onPointerUp={swipeEnd}
            onClickCapture={event => { if (swipe.current.moved) { swipe.current.moved = false; event.stopPropagation() } }}
          >
            <Donut slices={slices} total={ringTotal} active={activeSlice} onSelect={choose} />
            <div className="donut-center">
              {category
                ? <><strong>{capitalize(category)}</strong><span>{current?.total ? `${Math.round((shownTotal / current.total) * 100)}% ${config.title.toLowerCase()}` : ''}</span></>
                : <><strong>{periodTitle(period, today)}</strong><span>{config.title.toLowerCase()}</span></>}
            </div>
          </div>
        ) : (
          <div className="ops-bars" style={category ? { '--bar': categoryColor(category) } as CSSProperties : undefined}>
            <span className="hint">{bar ? `${bucketTitle(bar.date, current?.step ?? 'day', today)}: ${formatMoney(bar.amount)}` : 'Нажмите на столбик, чтобы увидеть сумму'}</span>
            {series.length > 0 && (
              <Plot
                series={[{ values: series.map(item => item.amount), className: 'chart-bar', bars: true }]}
                active={activeBar}
                onActive={setActiveBar}
                legend={current?.step === 'month' ? 'по месяцам' : 'по дням'}
                dates={series.map(item => item.date)}
              />
            )}
          </div>
        )}
        <button className="text ops-arrow" aria-label="Следующий период" disabled={shiftPeriod(period, 1).from > today} onClick={() => move(1)}>›</button>
      </section>

      <div className="ops-controls">
        <div className="segmented" role="group" aria-label="Период">
          {units.map(unit => (
            <button key={unit.id} className={period.unit === unit.id ? 'active' : ''} aria-pressed={period.unit === unit.id} disabled={unit.id === 'year' && period.to.slice(0, 4) < '2000'} onClick={() => { setPicking(false); setPeriod(periodAt(unit.id, period.to < today ? period.to : today)) }}>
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
            limit={!category && monthly ? limits.get(slice.key) : undefined}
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
            limit={!category && monthly ? limits.get(item.key) : undefined}
            active={!!selected && item.key.toLowerCase() === selected}
            onClick={() => choose(item.key)}
          />
        ))}
      </div>

      {query && data && <p className="hint">Найдено: {data.total_count} на {formatMoney(data.total_amount)}</p>}
      {loading && !data ? (
        <p>Загрузка…</p>
      ) : !data?.items.length ? (
        <p className="empty">{config.empty}</p>
      ) : (
        <>
          {days.map(group => (
            <section key={group.date} className="ops-day">
              <h3>
                <span>{dayTitle(group.date, today)}</span>
                <span className="hint">{config.sign}{formatMoney(group.total)}</span>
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
            setVersion(value => value + 1)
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

function LegendChip({ color, label, amount, limit, active, onClick }: { color: string; label: string; amount: number; limit?: number; active: boolean; onClick: () => void }) {
  return (
    <button className={`legend-chip${active ? ' active' : ''}${limit && amount > limit ? ' over' : ''}`} aria-pressed={active} onClick={onClick}>
      <span className="legend-dot" style={{ background: color }} />
      <span className="legend-label">{label}</span>
      <strong>{formatRubles(amount)}</strong>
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
        <input inputMode="decimal" autoFocus placeholder="Лимит на месяц, ₽" aria-label="Лимит на месяц" value={value} onChange={event => setValue(event.target.value)} />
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
      ? <button className="text ops-limit-add" onClick={start}>+ Лимит на месяц</button>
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

function Donut({ slices, total, active, onSelect }: { slices: Slice[]; total: number; active: string; onSelect: (key: string) => void }) {
  const gap = slices.length > 1 ? 2 : 0
  let start = 0
  return (
    <svg className="donut" viewBox="-125 -125 250 250" role="img" aria-label={slices.map(slice => `${slice.label}: ${formatRubles(slice.amount)}`).join(', ') || 'Нет операций'}>
      {!slices.length && <circle className="donut-empty" r={radius} />}
      {slices.map(slice => {
        const share = total ? slice.amount / total : 0
        const length = share * circumference
        const angle = ((start + length / 2) / circumference) * 2 * Math.PI - Math.PI / 2
        const offset = start
        start += length
        return (
          <g key={slice.key} className={`donut-slice${active && active !== slice.key ? ' dim' : ''}`} onClick={() => onSelect(slice.key)}>
            <title>{`${slice.label}: ${formatRubles(slice.amount)}`}</title>
            <circle r={radius} stroke={slice.color} strokeDasharray={`${Math.max(length - gap, 0.5)} ${circumference}`} strokeDashoffset={-offset} transform="rotate(-90)" />
            {slices.length > 1 && share >= 0.04 && <text x={Math.cos(angle) * (radius + 30)} y={Math.sin(angle) * (radius + 30)}>{Math.round(share * 100)}%</text>}
          </g>
        )
      })}
    </svg>
  )
}

type OperationProps = { entry: Entry; sign: string; income: boolean; owner: string; account?: AccountBalance; onClick: () => void }

function Operation({ entry, sign, income, owner, account, onClick }: OperationProps) {
  const content = (
    <>
      <span className="op-icon" style={{ background: categoryColor(entry.category) }} aria-hidden="true">{entry.category.charAt(0).toUpperCase()}</span>
      <span className="op-text">
        <strong>{entry.comment || capitalize(entry.category)}</strong>
        <small>{[entry.comment && capitalize(entry.category), owner].filter(Boolean).join(' · ')}</small>
      </span>
      <span className="op-sum">
        <strong className={income ? 'profit' : ''}>{sign}{formatMoney(entry.amount)}</strong>
        {entry.transfer_id ? <small>из перевода</small> : <EntryAccount entry={entry} account={account} />}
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

function EntryAccount({ entry, account }: { entry: Entry; account?: AccountBalance }) {
  if (!entry.account_id || entry.account_amount === null) return null
  const currency = account?.currency
  return (
    <small className="entry-account">
      {currency && currency !== 'RUB' && `${formatMoney(entry.account_amount, currency)} · `}
      {account?.name ?? 'другой счёт'}
    </small>
  )
}

function EntryModal({ config, users, categories, entry, today, onClose, onSaved, onError, onRemove }: ModalProps) {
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
      <form className="modal" onSubmit={submit}>
        <h2>{entry ? `Изменить ${config.one}` : config.add}</h2>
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
          <button className="text" type="button" onClick={onClose}>Отмена</button>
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

export function formatMoney(value: number, currency = 'RUB') {
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency }).format(value)
}
