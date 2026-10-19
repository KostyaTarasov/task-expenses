import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api } from './api'
import { ExpenseFilters } from './ExpenseFilters'
import { ExpenseModal } from './ExpenseModal'
import { ExpenseTable } from './ExpenseTable'
import { localDateString } from './date'
import type { Category, Expense, ExpenseList, Filters, User } from './types'
import './style.css'

const perPage = 10

function App() {
  const [users, setUsers] = useState<User[]>([])
  const [categories, setCategories] = useState<Category[]>([])
  const [today, setToday] = useState(() => localDateString(new Date()))
  const [filters, setFilters] = useState<Filters>({ limit: String(perPage), offset: '0' })
  const [data, setData] = useState<ExpenseList>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Expense | null>(null)
  const [modalOpen, setModalOpen] = useState(false)

  const loadExpenses = () => {
    setLoading(true)
    setError('')
    api.expenses(filters)
      .then(setData)
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setLoading(false))
  }

  useEffect(() => {
    Promise.all([api.users(), api.categories(), api.meta()])
      .then(([userResponse, categoryResponse, metaResponse]) => {
        setUsers(userResponse.items)
        setCategories(categoryResponse.items)
        setToday(metaResponse.today)
      })
      .catch((cause: Error) => setError(cause.message))
  }, [])

  useEffect(loadExpenses, [filters])

  const changeFilter = (key: keyof Filters, value: string) => {
    setFilters(current => ({ ...current, [key]: value, offset: '0' }))
  }

  const openCreate = () => {
    setEditing(null)
    setModalOpen(true)
  }

  const openEdit = (expense: Expense) => {
    setEditing(expense)
    setModalOpen(true)
  }

  const offset = Number(filters.offset ?? 0)
  const page = Math.floor(offset / perPage) + 1
  const pages = Math.max(1, Math.ceil((data?.total_count ?? 0) / perPage))

  return (
    <main>
      <header>
        <div>
          <h1>Семейные расходы</h1>
          <p>Все траты в одном месте</p>
        </div>
        <button onClick={openCreate} disabled={!users.length}>Добавить трату</button>
      </header>

      {!users.length && !loading && (
        <p className="notice">Пока нет членов семьи. Отправьте первое сообщение боту или включите SEED_DEMO.</p>
      )}

      <ExpenseFilters
        users={users}
        categories={categories}
        filters={filters}
        onChange={changeFilter}
      />

      {error && <p className="error">{error}</p>}
      {loading ? (
        <p>Загрузка…</p>
      ) : !data?.items.length ? (
        <p className="empty">По этому фильтру трат нет.</p>
      ) : (
        <ExpenseTable
          users={users}
          data={data}
          page={page}
          pages={pages}
          onEdit={openEdit}
          onRemove={expense => removeExpense(expense, loadExpenses, setError)}
          onPageChange={direction => {
            setFilters(current => ({
              ...current,
              offset: String(Math.max(0, offset + direction * perPage)),
            }))
          }}
        />
      )}

      {modalOpen && (
        <ExpenseModal
          users={users}
          categories={categories}
          expense={editing}
          today={today}
          onClose={() => setModalOpen(false)}
          onSaved={() => {
            setModalOpen(false)
            loadExpenses()
          }}
          onError={message => setError(message)}
        />
      )}
    </main>
  )
}

function removeExpense(expense: Expense, onRemoved: () => void, onError: (message: string) => void) {
  if (!window.confirm(`Удалить трату «${expense.comment || expense.category}»?`)) return
  api.removeExpense(expense.id).then(onRemoved).catch((cause: Error) => onError(cause.message))
}

createRoot(document.getElementById('root')!).render(<App />)
