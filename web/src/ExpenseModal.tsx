import { useState, type FormEvent } from 'react'
import { api } from './api'
import type { Category, Expense, ExpensePayload, User } from './types'

type Props = {
  users: User[]
  categories: Category[]
  expense: Expense | null
  today: string
  onClose: () => void
  onSaved: () => void
  onError: (message: string) => void
}

type FormValues = {
  user_id: string
  amount: string
  category: Category
  spent_at: string
  comment: string
}

const newForm = (today: string): FormValues => ({
  user_id: '',
  amount: '',
  category: 'еда',
  spent_at: today,
  comment: '',
})

export function ExpenseModal({ users, categories, expense, today, onClose, onSaved, onError }: Props) {
  const [form, setForm] = useState<FormValues>(() => (
    expense
      ? {
          user_id: String(expense.user_id),
          amount: String(expense.amount),
          category: expense.category,
          spent_at: expense.spent_at,
          comment: expense.comment,
        }
      : { ...newForm(today), user_id: users[0] ? String(users[0].telegram_id) : '' }
  ))

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const payload: ExpensePayload = {
      ...form,
      user_id: Number(form.user_id),
    }
    const request = expense
      ? api.updateExpense(expense.id, {
          amount: payload.amount,
          category: payload.category,
          spent_at: payload.spent_at,
          comment: payload.comment,
        })
      : api.createExpense(payload)

    request.then(onSaved).catch((cause: Error) => onError(cause.message))
  }

  return (
    <div className="overlay">
      <form className="modal" onSubmit={submit}>
        <h2>{expense ? 'Изменить трату' : 'Новая трата'}</h2>
        <label>
          Член семьи
          <select
            required
            disabled={!!expense}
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
          <select
            value={form.category}
            onChange={event => setForm({ ...form, category: event.target.value as Category })}
          >
            {categories.map(category => <option key={category}>{category}</option>)}
          </select>
        </label>
        <label>
          Дата
          <input
            required
            type="date"
            value={form.spent_at}
            onChange={event => setForm({ ...form, spent_at: event.target.value })}
          />
        </label>
        <label>
          Комментарий
          <input
            value={form.comment}
            onChange={event => setForm({ ...form, comment: event.target.value })}
          />
        </label>
        <div className="actions">
          <button className="text" type="button" onClick={onClose}>Отмена</button>
          <button type="submit">Сохранить</button>
        </div>
      </form>
    </div>
  )
}
