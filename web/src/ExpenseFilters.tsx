import type { Category, Filters, User } from './types'

type Props = {
  users: User[]
  categories: Category[]
  filters: Filters
  onChange: (key: keyof Filters, value: string) => void
}

export function ExpenseFilters({ users, categories, filters, onChange }: Props) {
  return (
    <section className="filters">
      <label>
        Член семьи
        <select value={filters.user_id ?? ''} onChange={event => onChange('user_id', event.target.value)}>
          <option value="">Все</option>
          {users.map(user => (
            <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
          ))}
        </select>
      </label>
      <label>
        С даты
        <input type="date" value={filters.from ?? ''} onChange={event => onChange('from', event.target.value)} />
      </label>
      <label>
        По дату
        <input type="date" value={filters.to ?? ''} onChange={event => onChange('to', event.target.value)} />
      </label>
      <label>
        Категория
        <select value={filters.category ?? ''} onChange={event => onChange('category', event.target.value)}>
          <option value="">Все</option>
          {categories.map(category => <option key={category}>{category}</option>)}
        </select>
      </label>
    </section>
  )
}
