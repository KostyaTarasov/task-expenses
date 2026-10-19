export type Category = 'еда' | 'транспорт' | 'жильё' | 'развлечения' | 'здоровье' | 'покупки' | 'другое'
export type IncomeCategory = 'зарплата' | 'фриланс' | 'премия' | 'инвестиции' | 'подарок' | 'возврат' | 'крипта' | 'вклады' | 'другое'
export type User = { telegram_id: number; name: string }
export type Expense = {
  id: number
  user_id: number
  amount: number
  category: Category
  spent_at: string
  comment: string
}
export type Income = {
  id: number
  user_id: number
  amount: number
  category: IncomeCategory
  received_at: string
  comment: string
}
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
export type ExpenseList = { items: Expense[]; total_count: number; total_amount: number }
export type IncomeList = { items: Income[]; total_count: number; total_amount: number }
export type EntryList = { items: Entry[]; total_count: number; total_amount: number }
export type Summary = { income_amount: number; expense_amount: number; balance: number }
export type Filters = {
  user_id?: string
  category?: string
  from?: string
  to?: string
  limit?: string
  offset?: string
}
