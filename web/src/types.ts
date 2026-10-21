import type { Category, Expense, Income, IncomeCategory } from './api-types'

export * from './api-types'

export type Entry = Expense | Income
export type EntryKind = 'expenses' | 'incomes'
export type ExpensePayload = {
  user_id: number
  amount: string | number
  category: Category
  spent_at: string
  comment: string
}
export type IncomePayload = {
  user_id: number
  amount: string | number
  category: IncomeCategory
  received_at: string
  comment: string
}
export type EntryList = { items: Entry[]; total_count: number; total_amount: number }
export type Filters = {
  user_id?: string
  category?: string
  from?: string
  to?: string
  limit?: string
  offset?: string
}
