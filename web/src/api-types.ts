// Сгенерировано командой make types из Go-моделей. Не редактировать вручную.
export type Category = 'продукты' | 'транспорт' | 'фастфуд и перекусы' | 'кафе и рестораны' | 'здоровье и аптека' | 'личное' | 'развлечения' | 'сигареты' | 'красота и уход' | 'связь и интернет' | 'подарки' | 'одежда и обувь' | 'прочее и непредвиденное' | 'жильё и ЖКХ' | 'покупки и хотелки' | 'налоги' | 'техника' | 'путешествия' | 'автомобиль' | 'бизнес: закупка' | 'бизнес: реклама и услуги'
export type IncomeCategory = 'зарплата и премии' | 'подработка' | 'доход от бизнеса' | 'продажа вещей' | 'подарки и помощь' | 'кэшбэк и возвраты' | 'доход от инвестиций' | 'проценты по вкладам' | 'прочее'
export type AssetType = 'crypto' | 'stock'
export type AssetCurrency = 'RUB' | 'USD'
export type Payout = 'daily' | 'monthly' | 'quarterly' | 'yearly' | 'end'
export type User = {
  telegram_id: number
  name: string
  created_at: string
}
export type Viewer = {
  user_id: number
  admin: boolean
}
export type Expense = {
  id: number
  user_id: number
  amount: number
  category: Category
  spent_at: string
  comment: string
  created_at: string
  updated_at: string
}
export type Income = {
  id: number
  user_id: number
  amount: number
  category: IncomeCategory
  received_at: string
  comment: string
  created_at: string
  updated_at: string
}
export type ExpenseList = {
  items: Expense[]
  total_count: number
  total_amount: number
}
export type IncomeList = {
  items: Income[]
  total_count: number
  total_amount: number
}
export type Summary = {
  income_amount: number
  expense_amount: number
  balance: number
}
export type Holding = {
  id: number
  user_id: number
  asset_type: AssetType
  ticker: string
  quantity: number
  cost: number
  cost_currency: AssetCurrency
  bought_at: string
  pre_start: boolean
  comment: string
  created_at: string
  updated_at: string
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
  price_rub: number | null
  value: number | null
  profit: number | null
  value_rub: number | null
  price_updated_at: string | null
  lots: Holding[]
}
export type Portfolio = {
  positions: Position[]
  total_value_rub: number
  warning?: string
}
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
  payout: Payout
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
export type Opening = {
  user_id: number
  cash: number
  started_at: string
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
export type NetWorth = {
  opening_cash: number
  income_amount: number
  expense_amount: number
  invested_in_assets: number
  invested_in_deposits: number
  deposit_paid_out: number
  free_cash: number
  assets_value: number
  crypto_value: number
  stocks_value: number
  deposits_value: number
  total: number
  warning?: string
}
