import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { api } from './api'
import type { Entry, EntryKind, EntryList, Filters, User } from './types'

const perPage = 10

type KindConfig = {
  dateKey: 'spent_at' | 'received_at'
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

const entryDate = (entry: Entry) => ('spent_at' in entry ? entry.spent_at : entry.received_at)

type Props = { kind: EntryKind; users: User[]; today: string }

export function Entries({ kind, users, today }: Props) {
  const config = kinds[kind]
  const [categories, setCategories] = useState<string[]>([])
  const [filters, setFilters] = useState<Filters>({ limit: String(perPage), offset: '0' })
  const [data, setData] = useState<EntryList>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Entry | null>(null)
  const [modalOpen, setModalOpen] = useState(false)

  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  const load = () => {
    setLoading(true)
    setError('')
    config.list(filters)
      .then(setData)
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setLoading(false))
  }

  useEffect(() => {
    config.categories().then(response => setCategories(response.items)).catch((cause: Error) => setError(cause.message))
  }, [kind])

  useEffect(load, [filters, kind])

  const changeFilter = (key: keyof Filters, value: string) => {
    setFilters(current => ({ ...current, [key]: value, offset: '0' }))
  }

  const remove = (entry: Entry) => {
    if (!window.confirm(`Удалить ${config.one} «${entry.comment || entry.category}»?`)) return
    config.remove(entry.id).then(load).catch((cause: Error) => setError(cause.message))
  }

  const offset = Number(filters.offset ?? 0)
  const page = Math.floor(offset / perPage) + 1
  const pages = Math.max(1, Math.ceil((data?.total_count ?? 0) / perPage))

  return (
    <>
      <section className="filters">
        {users.length > 1 && (
          <label>
            Член семьи
            <select value={filters.user_id ?? ''} onChange={event => changeFilter('user_id', event.target.value)}>
              <option value="">Все</option>
              {users.map(user => (
                <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
              ))}
            </select>
          </label>
        )}
        <label>
          С даты
          <input type="date" value={filters.from ?? ''} onChange={event => changeFilter('from', event.target.value)} />
        </label>
        <label>
          По дату
          <input type="date" value={filters.to ?? ''} onChange={event => changeFilter('to', event.target.value)} />
        </label>
        <label>
          Категория
          <select value={filters.category ?? ''} onChange={event => changeFilter('category', event.target.value)}>
            <option value="">Все</option>
            {categories.map(category => <option key={category}>{category}</option>)}
          </select>
        </label>
        <div className="actions push">
          <button
            onClick={() => {
              setEditing(null)
              setModalOpen(true)
            }}
            disabled={!users.length}
          >
            {config.add}
          </button>
        </div>
      </section>

      {error && <p className="error">{error}</p>}
      {loading ? (
        <p>Загрузка…</p>
      ) : !data?.items.length ? (
        <p className="empty">{config.empty}</p>
      ) : (
        <>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Дата</th>
                  <th>Член семьи</th>
                  <th>Категория</th>
                  <th>Сумма</th>
                  <th>Комментарий</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {data.items.map(entry => (
                  <tr key={entry.id}>
                    <td>{entryDate(entry)}</td>
                    <td>{names.get(entry.user_id) ?? entry.user_id}</td>
                    <td><span className="tag">{entry.category}</span></td>
                    <td>{formatMoney(entry.amount)}</td>
                    <td>{entry.comment || '—'}</td>
                    <td>
                      <button
                        className="text"
                        onClick={() => {
                          setEditing(entry)
                          setModalOpen(true)
                        }}
                      >
                        Изменить
                      </button>
                      <button className="text danger" onClick={() => remove(entry)}>Удалить</button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <footer>
            <strong>Итого: {formatMoney(data.total_amount)}</strong>
            <div>
              <button
                className="text"
                disabled={page <= 1}
                onClick={() => setFilters(current => ({ ...current, offset: String(Math.max(0, offset - perPage)) }))}
              >
                ← Назад
              </button>
              <span>Страница {page} из {pages}</span>
              <button
                className="text"
                disabled={page >= pages}
                onClick={() => setFilters(current => ({ ...current, offset: String(offset + perPage) }))}
              >
                Вперёд →
              </button>
            </div>
          </footer>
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
            load()
          }}
          onError={setError}
        />
      )}
    </>
  )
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
}

function EntryModal({ config, users, categories, entry, today, onClose, onSaved, onError }: ModalProps) {
  const [form, setForm] = useState(() => (
    entry
      ? { user_id: String(entry.user_id), amount: String(entry.amount), category: entry.category as string, date: entryDate(entry), comment: entry.comment }
      : { user_id: users[0] ? String(users[0].telegram_id) : '', amount: '', category: config.defaultCategory, date: today, comment: '' }
  ))

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const fields = { amount: form.amount, category: form.category, [config.dateKey]: form.date, comment: form.comment }
    const request = entry
      ? config.update(entry.id, fields)
      : config.create({ ...fields, user_id: Number(form.user_id) })
    request.then(onSaved).catch((cause: Error) => onError(cause.message))
  }

  return (
    <div className="overlay">
      <form className="modal" onSubmit={submit}>
        <h2>{entry ? `Изменить ${config.one}` : config.add}</h2>
        <label>
          Член семьи
          <select
            required
            disabled={!!entry}
            value={form.user_id}
            onChange={event => setForm({ ...form, user_id: event.target.value })}
          >
            <option value="" disabled>Выберите</option>
            {users.map(user => (
              <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
            ))}
          </select>
        </label>
        <label>
          Сумма
          <input
            required
            inputMode="decimal"
            value={form.amount}
            onChange={event => setForm({ ...form, amount: event.target.value })}
            placeholder="350.00"
          />
        </label>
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
          <button className="text" type="button" onClick={onClose}>Отмена</button>
          <button type="submit">Сохранить</button>
        </div>
      </form>
    </div>
  )
}

export function formatMoney(value: number, currency = 'RUB') {
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency }).format(value)
}
