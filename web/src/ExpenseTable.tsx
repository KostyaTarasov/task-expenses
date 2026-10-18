import { useMemo } from 'react'
import type { Expense, ExpenseList, User } from './types'

type Props = {
  users: User[]
  data: ExpenseList
  page: number
  pages: number
  onEdit: (expense: Expense) => void
  onRemove: (expense: Expense) => void
  onPageChange: (direction: -1 | 1) => void
}

export function ExpenseTable({ users, data, page, pages, onEdit, onRemove, onPageChange }: Props) {
  const names = useMemo(
    () => new Map(users.map(user => [user.telegram_id, user.name || `Пользователь ${user.telegram_id}`])),
    [users],
  )

  return (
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
            {data.items.map(expense => (
              <tr key={expense.id}>
                <td>{expense.spent_at}</td>
                <td>{names.get(expense.user_id) ?? expense.user_id}</td>
                <td><span className="tag">{expense.category}</span></td>
                <td>{formatMoney(expense.amount)}</td>
                <td>{expense.comment || '—'}</td>
                <td>
                  <button className="text" onClick={() => onEdit(expense)}>Изменить</button>
                  <button className="text danger" onClick={() => onRemove(expense)}>Удалить</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <footer>
        <strong>Итого: {formatMoney(data.total_amount)}</strong>
        <div>
          <button className="text" disabled={page <= 1} onClick={() => onPageChange(-1)}>
            ← Назад
          </button>
          <span>Страница {page} из {pages}</span>
          <button className="text" disabled={page >= pages} onClick={() => onPageChange(1)}>
            Вперёд →
          </button>
        </div>
      </footer>
    </>
  )
}

function formatMoney(value: number) {
  return new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB' }).format(value)
}
