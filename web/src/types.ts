import type { Category, CreditResponse, Expense, Income, IncomeCategory } from './api-types'

export * from './api-types'
export type { CreditResponse }

export type SharedReceiptMode = 'equal' | 'items' | 'amounts' | 'manual'
export type SharedReceiptView = Omit<import('./api-types').ReceiptCollaborationView, 'mode' | 'state'> & {
  mode: SharedReceiptMode
  state: 'setup' | 'collecting' | 'review' | 'expired' | 'committed'
}

export type ReceiptListItem = Omit<SharedReceiptView, 'mode'> & { mode: SharedReceiptMode | '' }

export type ReceiptInputPayload = {
  place?: string
  category?: Category
  currency: string
  date: string
  total: string
  items: { id: string; name: string; original_name?: string; quantity?: number; amount: string }[]
  participants: string[]
  allocations: Record<string, number[]>
  service: ReceiptChargePayload
  tip: ReceiptChargePayload
  discount: { amount: string; included: boolean; method: 'equal' | 'proportional' }
  shares?: string[]
  account_id?: number
  needs_review: boolean
}
export type ReceiptChargePayload = {
  amount: string
  included: boolean
  method: 'proportional' | 'equal' | 'payer' | 'custom'
  custom?: string[]
}

export type Entry = Expense | Income
export type EntryKind = 'expenses' | 'incomes'
export type ExpensePayload = {
  user_id: number
  amount: string | number
  currency?: string
  category: Category
  spent_at: string
  comment: string
  account_id?: number
}
export type IncomePayload = {
  user_id: number
  amount: string | number
  currency?: string
  category: IncomeCategory
  received_at: string
  comment: string
  account_id?: number
}
export type AccountPayload = {
  user_id: number
  name: string
  currency: string
  opening_balance: string
  opened_at: string
  opening_untracked: boolean
}
export type TransferPayload = {
  idempotency_key?: string
  user_id: number
  from_account_id: number
  to_account_id: number
  amount: string
  received?: string
  rate?: string
  fee?: string
  made_at: string
  comment: string
}
export type PhotoUpload = { id: string }
export type InvestmentPhotoFields = { ticker: string; quantity: string; amount: string; date: string; comment: string; account_id?: number }
export type InvestmentPhotoDraft = InvestmentPhotoFields & {
  kind: 'buy' | 'sell'
  currency: string
  account_currency: string
  saved: boolean
  accounts: { id: number; name: string; currency: string }[]
}
export type PhotoUploadResult = { id: string; status: string; result: string; edit_token: string; currency?: string }
export type EntryList = { items: Entry[]; total_count: number; total_amount: number; display?: import('./api-types').OperationListDisplay | null }
export type Filters = {
  display_currency?: string
  user_id?: string
  category?: string
  from?: string
  to?: string
  query?: string
  limit?: string
  offset?: string
}

export type StatementDraftInputRow = Omit<import('./api-types').StatementDraftRow, 'amount'> & { amount: string | number }
