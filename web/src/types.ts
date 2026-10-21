export type Category =
  | 'продукты' | 'транспорт' | 'фастфуд и перекусы' | 'кафе и рестораны' | 'здоровье и аптека' | 'личное'
  | 'развлечения' | 'сигареты' | 'красота и уход' | 'связь и интернет' | 'подарки' | 'одежда и обувь'
  | 'прочее и непредвиденное' | 'жильё и ЖКХ' | 'покупки и хотелки' | 'налоги' | 'техника' | 'путешествия'
  | 'автомобиль' | 'бизнес: закупка' | 'бизнес: реклама и услуги'
export type IncomeCategory =
  | 'зарплата и премии' | 'подработка' | 'доход от бизнеса' | 'продажа вещей' | 'подарки и помощь'
  | 'кэшбэк и возвраты' | 'доход от инвестиций' | 'проценты по вкладам' | 'прочее'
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
export type AssetType = 'crypto' | 'stock'
export type AssetCurrency = 'RUB' | 'USD'
export type Holding = {
  id: number
  user_id: number
  asset_type: AssetType
  ticker: string
  quantity: number
  cost: number
  cost_currency: AssetCurrency
  bought_at: string
  comment: string
}
export type Position = {
  user_id: number
  asset_type: AssetType
  ticker: string
  quantity: number
  cost: number
  cost_currency: AssetCurrency
  cost_rub: number | null
  price: number | null
  value: number | null
  profit: number | null
  value_rub: number | null
  price_updated_at: string | null
  lots: Holding[]
}
export type Portfolio = { positions: Position[]; total_value_rub: number; warning?: string }
export type Deposit = {
  id: number
  user_id: number
  bank: string
  principal: number
  currency: string
  value_rub: number | null
  rate_bp: number
  opened_at: string
  term_months: number | null
  payout: 'daily' | 'monthly' | 'quarterly' | 'yearly' | 'end'
  capitalization: boolean
  comment: string
  balance: number
  paid_interest: number
  accrued_interest: number
  next_payout_at: string | null
  maturity_at: string | null
  expected_interest: number | null
  matured: boolean
}
export type Opening = { user_id: number; cash: number; started_at: string }
export type NetWorth = {
  opening_cash: number
  income_amount: number
  expense_amount: number
  invested_in_assets: number
  invested_in_deposits: number
  deposit_paid_out: number
  free_cash: number
  assets_value: number
  deposits_value: number
  total: number
  warning?: string
}
export type Budget = {
  income_amount: number
  expense_amount: number
  saved: number
  invested_in_assets: number
  invested_in_deposits: number
  deposit_paid_out: number
  free_cash: number
  warning?: string
}
export type Viewer = { user_id: number; admin: boolean }
