// Сгенерировано командой make types из Go-моделей. Не редактировать вручную.
export type Category = 'продукты' | 'транспорт' | 'фастфуд и перекусы' | 'кафе и рестораны' | 'здоровье и аптека' | 'личное' | 'развлечения' | 'сигареты' | 'красота и уход' | 'связь и интернет' | 'подписки' | 'подарки' | 'одежда и обувь' | 'прочее и непредвиденное' | 'жильё и ЖКХ' | 'покупки и хотелки' | 'налоги' | 'техника' | 'путешествия' | 'автомобиль' | 'бизнес: закупка' | 'бизнес: реклама и услуги' | 'комиссии переводов' | 'кредиты' | 'корректировка остатка'
export type IncomeCategory = 'зарплата и премии' | 'подработка' | 'доход от бизнеса' | 'продажа вещей' | 'подарки и помощь' | 'кэшбэк и возвраты' | 'доход от инвестиций' | 'проценты по вкладам' | 'прочее' | 'корректировка остатка'
export type AssetType = 'crypto' | 'stock'
export type AssetCurrency = 'RUB' | 'USD'
export type Payout = 'daily' | 'monthly' | 'quarterly' | 'yearly' | 'end'
export type DepositEventKind = 'topup' | 'withdrawal' | 'rate' | 'correction' | 'capitalize' | 'pay_out'
export type DebtDirection = 'owed_to_me' | 'i_owe'
export type DebtStatus = 'personal' | 'pending' | 'confirmed' | 'rejected'
export type CreditPaymentStatus = 'pending' | 'sending' | 'sent' | 'paid' | 'failed'
export type CategoryLimitStatus = {
  category: Category
  limit: number
  currency: string
  spent: number
  spent_rub: number
  remaining: number
  level: number
}
export type CategoryLimitStatuses = {
  month: string
  items: CategoryLimitStatus[]
}
export type ReportLimit = {
  category: string
  amount: number
  currency: string
  spent: number
  spent_rub: number
}
export type OperationDisplay = {
  amount: number
  original_amount: number
  original_currency: string
}
export type OperationListDisplay = {
  currency: string
  total: number
  days: DateAmount[]
}
export type OperationSource = {
  amount: number
  currency: string
  rate: number
  date: string
}
export type User = {
  telegram_id: number
  name: string
  created_at: string
}
export type Viewer = {
  user_id: number
  admin: boolean
  language: string
}
export type FeedbackAttachment = {
  id: number
  content_type: string
  size: number
}
export type Feedback = {
  id: number
  user_id: number
  user_name: string
  text: string
  status: string
  created_at: string
  updated_at: string
  attachments: FeedbackAttachment[]
}
export type FeedbackList = {
  items: Feedback[]
  total_count: number
}
export type ReceiptItem = {
  id: string
  name: string
  original_name?: string
  quantity?: number
  amount: number
}
export type ReceiptCharge = {
  amount: number
  included: boolean
  method: string
  custom?: number[]
}
export type ReceiptDiscount = {
  amount: number
  included: boolean
  method?: string
}
export type ReceiptInput = {
  place?: string
  category?: Category
  currency: string
  date: string
  total: number
  items: ReceiptItem[]
  participants: string[]
  allocations: Record<string, number[]>
  service: ReceiptCharge
  tip: ReceiptCharge
  discount: ReceiptDiscount
  shares?: number[]
  account_id?: number | null
  needs_review: boolean
}
export type ReceiptShare = {
  name: string
  amount: number
  comment: string
}
export type ReceiptSharePreview = {
  amount: number
  revision: number
}
export type ReceiptPreview = {
  total: number
  shares: ReceiptShare[]
}
export type ReceiptDebt = {
  id: number
  settlement_request?: DebtSettlementRequest | null
  money_account_id: number | null
  status: DebtStatus
  direction: DebtDirection
  counterparty: string
  account?: string
  currency: string
  amount: number
  repaid: number
  awaiting_confirmation: number
  remaining: number
  remaining_rub?: number | null
  rub_estimate_date?: string | null
  lent_at: string
  due_at: string | null
  comment: string
  payments: DebtPayment[]
  created_at: string
  updated_at: string
  anonymized?: boolean
}
export type ReceiptResult = {
  expense?: Expense | null
  debts: ReceiptDebt[]
}
export type ReceiptDraft = {
  id: string
  input: ReceiptInput
  revision: number
  status: string
  expires_at: string
  result?: ReceiptResult | null
}
export type StatementDraftRow = {
  kind: string
  amount: number
  currency: string
  category: string
  date: string
  comment: string
  account_id?: number | null
}
export type StatementDraft = {
  rows: StatementDraftRow[]
  skipped: number
  saved: boolean
}
export type ReceiptParticipantView = {
  slot: number
  name: string
  status: string
  item_ids: string[]
  amount?: number | null
  comment?: string
  version: number
  expense_id?: number
  share_update_blocked?: boolean
  notified?: boolean
  invitation_delivery?: string
}
export type ReceiptCollaborationView = {
  payer_name: string
  receipt_id: string
  revision: number
  total: number
  mode: string
  state: string
  owner: boolean
  setup_issue?: string
  pending_invites: number
  self_slot: number
  self_version: number
  expires_at: string
  input: ReceiptInput
  participants: ReceiptParticipantView[]
}
export type ReceiptInvitationResult = {
  view: ReceiptCollaborationView
  sent: number
  failed: number
  forwarding_message_sent: boolean
}
export type Expense = {
  display?: OperationDisplay | null
  source?: OperationSource | null
  id: number
  user_id: number
  amount: number
  category: Category
  spent_at: string
  comment: string
  account_id: number | null
  account_amount: number | null
  transfer_id: number | null
  created_at: string
  updated_at: string
}
export type Income = {
  display?: OperationDisplay | null
  source?: OperationSource | null
  id: number
  user_id: number
  amount: number
  category: IncomeCategory
  received_at: string
  comment: string
  account_id: number | null
  account_amount: number | null
  transfer_id: number | null
  created_at: string
  updated_at: string
}
export type EditSessionResponse = {
  expenses: Expense[]
  incomes: Income[]
}
export type ExpenseList = {
  display?: OperationListDisplay | null
  items: Expense[]
  total_count: number
  total_amount: number
}
export type IncomeList = {
  display?: OperationListDisplay | null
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
  account_id: number | null
  created_at: string
  updated_at: string
}
export type HoldingSale = {
  id: number
  user_id: number
  asset_type: AssetType
  ticker: string
  quantity: number
  proceeds: number
  currency: AssetCurrency
  sold_at: string
  comment: string
  account_id: number | null
  created_at: string
  basis: number
  profit: number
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
  sales: HoldingSale[]
  realized: number
}
export type Portfolio = {
  coinmarketcap?: boolean
  positions: Position[]
  closed: Position[]
  total_value_rub: number
  warning?: string
  stale_prices?: boolean
}
export type PortfolioPoint = {
  date: string
  value: number
  invested: number
  price?: number
  realized: number
  sold: number
}
export type PortfolioHistory = {
  trade_prices?: Record<string, number>
  coinmarketcap?: boolean
  currency: AssetCurrency
  points: PortfolioPoint[]
  warning?: string
}
export type BudgetPoint = {
  date: string
  income: number
  expense: number
  saved: number
}
export type BudgetHistory = {
  currency: string
  points: BudgetPoint[]
}
export type BudgetTotals = {
  currency: string
  income_amount: number
  expense_amount: number
  saved: number
}
export type CategoryAmount = {
  category: string
  amount: number
}
export type MonthTotals = {
  month: string
  income: number
  expense: number
  saved: number
  incomes: CategoryAmount[]
  expenses: CategoryAmount[]
}
export type YearReport = {
  currency: string
  year: number
  income: number
  expense: number
  saved: number
  incomes: CategoryAmount[]
  expenses: CategoryAmount[]
  months: MonthTotals[]
}
export type PlaceAmount = {
  place: string
  amount: number
}
export type DateAmount = {
  date: string
  amount: number
}
export type OperationsReport = {
  currency: string
  currencies: string[]
  rub_amount: number
  total: number
  amount: number
  categories: CategoryAmount[]
  places: PlaceAmount[]
  limits: ReportLimit[]
  step: string
  series: DateAmount[]
}
export type DepositEvent = {
  id: number
  deposit_id: number
  kind: DepositEventKind
  amount: number
  rate_bp: number
  happened_at: string
  created_at: string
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
  term_days: number | null
  payout: Payout
  capitalization: boolean
  closed_at: string | null
  comment: string
  account_id: number | null
  balance: number
  paid_interest: number
  accrued_interest: number
  next_payout_at: string | null
  maturity_at: string | null
  expected_interest: number | null
  payoff: number | null
  matured: boolean
  deposited: number
  current_rate_bp: number
  events: DepositEvent[]
}
export type DepositReconciliation = {
  deposit_id: number
  bank: string
  currency: string
  before: number
  after: number
  difference: number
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
  invested_in_crypto: number
  invested_in_stocks: number
  invested_in_deposits: number
  deposit_returned: number
  deposit_paid_out: number
  assets_sold: number
  assets_result: number
  free_cash: number
  has_crypto: boolean
  has_stocks: boolean
  has_deposits: boolean
  warning?: string
}
export type NetWorth = {
  coinmarketcap?: boolean
  opening_cash: number
  income_amount: number
  expense_amount: number
  invested_in_assets: number
  invested_in_deposits: number
  deposit_returned: number
  deposit_paid_out: number
  assets_sold: number
  revaluation: number
  free_cash: number
  assets_value: number
  crypto_value: number
  stocks_value: number
  deposits_value: number
  debts_cash_shift: number
  debts_owed_to_me: number
  debts_i_owe: number
  total: number
  warning?: string
  stale_prices?: boolean
}
export type DebtPayment = {
  id: number
  debt_id: number
  amount: number
  currency: string
  confirmed: boolean
  paid_at: string
  comment: string
  created_at: string
}
export type DebtSettlement = {
  user_id: number
  counterparty: string
  owed_to_me_rub: number
  i_owe_rub: number
  net_rub: number
  can_propose: boolean
}
export type DebtSettlementRequest = {
  id: number
  kind: string
  counterparty: string
  net_rub: number
  additional_amount?: number
  additional_direction?: DebtDirection
  currency?: string
  residual_amount?: number
  residual_currency?: string
  residual_direction?: DebtDirection
  debt_count: number
  incoming: boolean
  status: string
  rate_date: string
  created_at: string
  comment?: string
}
export type DebtSettlementRequestResponse = {
  user_id: number
  id: number
  kind: string
  counterparty: string
  net_rub: number
  additional_amount?: number
  additional_direction?: DebtDirection
  currency?: string
  residual_amount?: number
  residual_currency?: string
  residual_direction?: DebtDirection
  debt_count: number
  incoming: boolean
  status: string
  rate_date: string
  created_at: string
  comment?: string
}
export type Debt = {
  user_id: number
  id: number
  settlement_request?: DebtSettlementRequest | null
  money_account_id: number | null
  status: DebtStatus
  direction: DebtDirection
  counterparty: string
  account?: string
  currency: string
  amount: number
  repaid: number
  awaiting_confirmation: number
  remaining: number
  remaining_rub?: number | null
  rub_estimate_date?: string | null
  lent_at: string
  due_at: string | null
  comment: string
  payments: DebtPayment[]
  created_at: string
  updated_at: string
  anonymized?: boolean
}
export type DebtList = {
  items: Debt[]
  settlements: DebtSettlement[]
  settlement_requests: DebtSettlementRequestResponse[]
  owed_to_me_rub: number
  i_owe_rub: number
  warning?: string
}
export type Account = {
  id: number
  user_id: number
  name: string
  currency: string
  opening_balance: number
  opening_untracked: boolean
  opened_at: string
  archived: boolean
  created_at: string
  savings_target?: number | null
}
export type AccountBalance = {
  id: number
  user_id: number
  name: string
  currency: string
  opening_balance: number
  opening_untracked: boolean
  opened_at: string
  archived: boolean
  created_at: string
  savings_target?: number | null
  balance: number
  booked_rub: number
  value_rub: number | null
}
export type AccountList = {
  items: AccountBalance[]
  total_rub: number
  warning?: string
}
export type InputCurrencyResponse = {
  currency: string
  account_id: number | null
  pending: boolean
}
export type Transfer = {
  id: number
  user_id: number
  from_account_id: number | null
  from_name: string
  from_currency: string
  to_account_id: number | null
  to_name: string
  to_currency: string
  amount: number
  fee: number
  received: number
  rate: number | null
  from_rub: number
  to_rub: number
  loss: number
  made_at: string
  comment: string
  created_at: string
}
export type TransferList = {
  items: Transfer[]
  total_count: number
}
export type TransferResult = {
  transfer: Transfer
  expense: Expense | null
  income: Income | null
}
export type Reconciliation = {
  account_id: number
  name: string
  currency: string
  before: number
  after: number
  difference: number
  expense: Expense | null
  income: Income | null
  opening_fixed: boolean
}
export type Credit = {
  id: number
  name: string
  amount: number
  due_day: number
  active: boolean
  created_at: string
  updated_at: string
}
export type CreditPayment = {
  id: number
  credit_id: number
  credit_name: string
  amount: number
  due_at: string
  period: string
  status: CreditPaymentStatus
  attempts: number
  created_at: string
  updated_at: string
}
export type CreditResponse = {
  user_id: number
  id: number
  name: string
  amount: number
  due_day: number
  active: boolean
  created_at: string
  updated_at: string
  next_due_at: string
}
