export type Category = 'еда' | 'транспорт' | 'жильё' | 'развлечения' | 'здоровье' | 'покупки' | 'другое'
export type User = { telegram_id: number; name: string }
export type Expense = {
  id: number
  user_id: number
  amount: number
  category: Category
  spent_at: string
  comment: string
}
export type ExpensePayload = {
  user_id: number
  amount: string | number
  category: Category
  spent_at: string
  comment: string
}
export type ExpenseList = { items: Expense[]; total_count: number; total_amount: number }
export type Filters = {
  user_id?: string
  category?: string
  from?: string
  to?: string
  limit?: string
  offset?: string
}
