import { t } from './i18n.ts'
import type {
  Viewer,
  Account,
  AccountList,
  AccountPayload,
  Budget,
  BudgetHistory,
  BudgetTotals,
  Category,
  CreditResponse,
  DebtList,
  Deposit,
  DepositEventKind,
  DepositReconciliation,
  EditSessionResponse,
  Expense,
  ExpenseList,
  ExpensePayload,
  FeedbackList,
  ReceiptDraft,
  ReceiptInputPayload,
  ReceiptInvitationResult,
  ReceiptListItem,
  ReceiptPreview,
  ReceiptShare,
  ReceiptSharePreview,
  ReceiptResult,
  SharedReceiptMode,
  SharedReceiptView,
  Entry,
  EntryKind,
  Filters,
  Income,
  IncomeCategory,
  IncomeList,
  IncomePayload,
  InputCurrencyResponse,
  NetWorth,
  Opening,
  Portfolio,
  PortfolioHistory,
  Payout,
  PhotoUpload,
  PhotoUploadResult,
  Holding,
  OperationsReport,
  Summary,
  Reconciliation,
  TransferList,
  TransferPayload,
  TransferResult,
  User,
  YearReport,
} from './types'

type ApiError = { error?: { message?: string } }

function marketQuery(path: string, userID: string, cached: boolean) {
  const params = new URLSearchParams()
  if (userID) params.set('user_id', userID)
  if (cached) params.set('cached', '1')
  const query = params.toString()
  return query ? `${path}?${query}` : path
}

export class HttpError extends Error {
  constructor(message: string, readonly status: number) {
    super(message)
  }
}

let session = ''

const authHeaders = (): Record<string, string> => ({
  ...(session ? { Authorization: `Bearer ${session}` } : {}),
})

export async function receiptImage(id: string, signal?: AbortSignal): Promise<Blob | null> {
  const response = await fetch(`/api/receipts/${encodeURIComponent(id)}/image`, { headers: authHeaders(), signal })
  if (response.status === 404) return null
  if (!response.ok) throw new HttpError(`${t('Ошибка')} ${response.status}`, response.status)
  const blob = await response.blob()
  return blob.type.startsWith('image/') && blob.size > 0 ? blob : null
}

export async function downloadMonth(month: string) {
  const response = await fetch(`/api/export?month=${encodeURIComponent(month)}`, { headers: authHeaders() })
  if (!response.ok) {
    const body: ApiError = await response.json().catch(() => ({}))
    throw new HttpError(body.error?.message ?? `${t('Ошибка')} ${response.status}`, response.status)
  }
  const blob = await response.blob()
  const type = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
  if (blob.type.split(';')[0] !== type || blob.size === 0) {
    throw new Error(t('Сервер не вернул Excel. Обнови панель и попробуй ещё раз.'))
  }
  return new File([blob], `budget-${month}.xlsx`, { type })
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const response = await fetch(`/api${path}`, {
    ...options,
    headers: { ...(options?.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }), ...authHeaders(), ...(options?.headers ?? {}) },
  })

  if (!response.ok) {
    const body: ApiError = await response.json().catch(() => ({}))
    throw new HttpError(body.error?.message ?? `${t('Ошибка')} ${response.status}`, response.status)
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

export const api = {
  limitStatuses: (signal?: AbortSignal) => request<import('./types').CategoryLimitStatuses>('/limits/status', { signal }),
  me: () => request<Viewer>('/auth/me'),
  sendMonthToTelegram: (month: string) => request<void>(`/export/telegram?month=${encodeURIComponent(month)}`, { method: 'POST' }),
  webAppLogin: (initData: string, client?: { version: string; platform: string; time_zone?: string }, panelToken?: string) =>
    request<{ session: string }>('/auth/webapp', { method: 'POST', body: JSON.stringify({ init_data: initData, panel_token: panelToken || '', ...client }) }).then(response => {
      session = response.session
    }),
  feedbackImage: async (feedbackID: number, imageID: number, signal: AbortSignal) => {
    const response = await fetch(`/api/feedback/${feedbackID}/attachments/${imageID}`, { headers: authHeaders(), signal })
    if (!response.ok) throw new HttpError(`${t('Ошибка')} ${response.status}`, response.status)
    return response.blob()
  },
  feedback: (status: string, limit: number, offset: number, signal?: AbortSignal) => {
    const params = new URLSearchParams({ limit: String(limit), offset: String(offset) })
    if (status) params.set('status', status)
    return request<FeedbackList>(`/feedback?${params.toString()}`, { signal })
  },
  updateFeedback: (id: number, status: 'new' | 'reviewed') => request<void>(`/feedback/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ status }),
  }),
  receiptTelegram: (id: string) => request<{ link: string }>(`/receipts/${encodeURIComponent(id)}/telegram`),
  prepareReceiptInvitation: (query: string, legacy = false) => request<string | undefined>('/receipts/forward', { method: 'POST', body: JSON.stringify({ query, legacy }) }),
  sharedReceipts: () => request<{ items: ReceiptListItem[] }>('/receipts'),
  closedReceipts: () => request<{ items: ReceiptListItem[] }>('/receipts?closed=1'),
  createReceipt: (input: { currency: string; date: string; total: string; participants: string[]; needs_review: boolean }) =>
    request<ReceiptDraft>('/receipts', { method: 'POST', body: JSON.stringify(input) }),
  uploadReceiptPhoto: (id: string, photo: Blob, signal: AbortSignal) =>
    request<void>(`/receipts/photo?id=${encodeURIComponent(id)}`, { method: 'POST', body: photo, signal, headers: { 'Content-Type': photo.type } }),
  uploadStatementPhoto: (photo: Blob, signal: AbortSignal, accountID?: number) =>
    request<PhotoUpload>(`/statements/photo${accountID === undefined ? '' : `?account_id=${accountID}`}`, { method: 'POST', body: photo, signal, headers: { 'Content-Type': photo.type } }),
  uploadInvestmentPhoto: (photo: Blob, signal: AbortSignal, accountID?: number) =>
    request<PhotoUpload>(`/investments/photo${accountID === undefined ? '' : `?account_id=${accountID}`}`, { method: 'POST', body: photo, signal, headers: { 'Content-Type': photo.type } }),
  uploadStatementPhotos: (photos: Blob[], signal: AbortSignal, accountID?: number) => {
    const form = new FormData()
    for (const photo of photos) form.append('images', photo)
    if (accountID !== undefined) form.append('account_id', String(accountID))
    return request<PhotoUpload>('/statements/photos', { method: 'POST', body: form, signal })
  },
  photoResult: (id: string, signal?: AbortSignal) => request<PhotoUploadResult>(`/photo-requests/${encodeURIComponent(id)}`, { signal }),
  statementResult: (id: string, signal?: AbortSignal) => request<PhotoUploadResult>(`/statement-batches/${encodeURIComponent(id)}`, { signal }),
  investmentPhotoDraft: (id: string) => request<import('./types').InvestmentPhotoDraft>(`/investment-photo-drafts/${encodeURIComponent(id)}`),
  deleteInvestmentPhotoDraft: (id: string) => request<void>(`/investment-photo-drafts/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  saveInvestmentPhotoDraft: (id: string, fields: import('./types').InvestmentPhotoFields) =>
    request<void>(`/investment-photo-drafts/${encodeURIComponent(id)}`, { method: 'POST', body: JSON.stringify(fields) }),
  statementDraft: (token: string) => request<import('./types').StatementDraft>(`/statement-drafts/${encodeURIComponent(token)}`),
  saveStatementDraft: (token: string, rows: import('./types').StatementDraftInputRow[], excluded: number[]) => request<void>(`/statement-drafts/${encodeURIComponent(token)}`, { method: 'POST', body: JSON.stringify({ rows, ...(excluded.length ? { excluded } : {}) }) }),
  receipt: (id: string, signal?: AbortSignal) => request<ReceiptDraft>(`/receipts/${encodeURIComponent(id)}`, { signal }),
  sharedReceipt: (id: string, signal?: AbortSignal) => request<SharedReceiptView>(`/receipts/${encodeURIComponent(id)}/collaboration`, { signal }),
  requestReceiptPhoto: (id: string, signal: AbortSignal) =>
    request<'' | 'ready' | 'manual' | 'failed'>(`/receipts/${id}/photo`, { method: 'POST', signal }),
  receiptRecentContacts: (id: string, signal: AbortSignal) =>
    request<{ items: { id: number; name: string; slot: number }[] }>(`/receipts/${id}/collaboration/contacts`, { signal }),
  changeReceiptContacts: (id: string, revision: number, change: { recent: number[] } | { remove: number }) =>
    request<SharedReceiptView>(`/receipts/${id}/collaboration/contacts`, { method: 'PATCH', body: JSON.stringify({ revision, ...change }) }),
  prepareReceiptContacts: (id: string) => request<string>(`/receipts/${encodeURIComponent(id)}/collaboration/contacts`, { method: 'POST' }),
  sendSharedReceiptInvitations: (id: string, revision: number) =>
    request<Omit<ReceiptInvitationResult, 'view'> & { view: SharedReceiptView }>('/receipts/' + encodeURIComponent(id) + '/collaboration/invitations', {
      method: 'POST', body: JSON.stringify({ revision, confirmed: true }),
    }),
  startSharedReceipt: (id: string, revision: number, mode: SharedReceiptMode) => request<SharedReceiptView>(`/receipts/${encodeURIComponent(id)}/collaboration/start`, {
    method: 'POST', body: JSON.stringify({ revision, mode }),
  }),
  changeSharedReceiptMode: (id: string, revision: number, mode: SharedReceiptMode, input: ReceiptInputPayload) =>
    request<SharedReceiptView>(`/receipts/${encodeURIComponent(id)}/collaboration`, {
      method: 'PATCH', body: JSON.stringify({ revision, mode, input }),
    }),
  previewSharedReceiptShare: (id: string, version: number, item_ids: string[], signal?: AbortSignal) => request<ReceiptSharePreview>(`/receipts/${encodeURIComponent(id)}/collaboration/preview`, {
    method: 'POST', body: JSON.stringify({ version, item_ids }), signal,
  }),
  submitSharedReceipt: (id: string, version: number, item_ids: string[], amount?: string, revision?: number) => request<SharedReceiptView>(`/receipts/${encodeURIComponent(id)}/collaboration/submit`, {
    method: 'POST', body: JSON.stringify({ version, item_ids, amount, revision }),
  }),
  saveSharedReceiptExpense: (id: string, category?: Category) => request<SharedReceiptView>(`/receipts/${encodeURIComponent(id)}/collaboration/expense`, {
    method: 'POST', body: JSON.stringify(category ? { category } : {}),
  }),
  previewFinishSharedReceipt: (id: string, revision: number) => request<ReceiptShare>(`/receipts/${encodeURIComponent(id)}/collaboration/finish/preview`, {
    method: 'POST', body: JSON.stringify({ revision }),
  }),
  finishSharedReceipt: (id: string, revision: number, withoutPending = false) => request<SharedReceiptView>(`/receipts/${encodeURIComponent(id)}/collaboration/finish`, {
    method: 'POST', body: JSON.stringify({ revision, without_pending: withoutPending }),
  }),
  cancelSharedReceipt: (id: string, revision: number) => request<void>(`/receipts/${encodeURIComponent(id)}/collaboration/cancel`, {
    method: 'POST', body: JSON.stringify({ revision }),
  }),
  saveReceipt: (id: string, revision: number, input: ReceiptInputPayload) => request<ReceiptDraft>(`/receipts/${encodeURIComponent(id)}`, {
    method: 'PUT', body: JSON.stringify({ revision, input }),
  }),
  deleteReceipt: (id: string, revision: number) => request<void>(`/receipts/${encodeURIComponent(id)}?revision=${revision}`, { method: 'DELETE' }),
  previewReceipt: (id: string, revision: number) => request<ReceiptPreview>(`/receipts/${encodeURIComponent(id)}/preview`, {
    method: 'POST', body: JSON.stringify({ revision }),
  }),
  commitReceipt: (id: string, revision: number) => request<ReceiptResult>(`/receipts/${encodeURIComponent(id)}/commit`, {
    method: 'POST', body: JSON.stringify({ revision, reviewed: true }),
  }),
  users: () => request<{ items: User[] }>('/users'),
  categories: () => request<{ items: Category[] }>('/categories'),
  incomeCategories: () => request<{ items: IncomeCategory[] }>('/income-categories'),
  meta: () => request<{ today: string }>('/meta'),
  summary: (filters: Filters) => {
    const params = new URLSearchParams(
      Object.entries(filters)
        .filter(([key, value]) => ['user_id', 'from', 'to'].includes(key) && value !== undefined && value !== '') as [string, string][],
    )
    return request<Summary>(`/summary?${params.toString()}`)
  },
  expenses: (filters: Filters, signal?: AbortSignal) => {
    const params = new URLSearchParams(
      Object.entries(filters).filter(([, value]) => value !== undefined && value !== '') as [string, string][],
    )
    return request<ExpenseList>(`/expenses?${params.toString()}`, { signal })
  },
  operation: (kind: EntryKind, id: string, signal?: AbortSignal) => request<Entry>(`/${kind}/${id}`, { signal }),
  createExpense: (data: ExpensePayload) => request<Expense>('/expenses', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  updateExpense: (id: number, data: Partial<Omit<ExpensePayload, 'user_id'>>) => request<Expense>(`/expenses/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(data),
  }),
  removeExpense: (id: number) => request<void>(`/expenses/${id}`, { method: 'DELETE' }),
  editSession: (token: string) => request<EditSessionResponse>(`/operations/edit-session?token=${encodeURIComponent(token)}`),
  removeEditSession: (token: string) => request<void>(`/operations/edit-session?token=${encodeURIComponent(token)}`, { method: 'DELETE' }),
  incomes: (filters: Filters, signal?: AbortSignal) => {
    const params = new URLSearchParams(
      Object.entries(filters).filter(([, value]) => value !== undefined && value !== '') as [string, string][],
    )
    return request<IncomeList>(`/incomes?${params.toString()}`, { signal })
  },
  createIncome: (data: IncomePayload) => request<Income>('/incomes', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  updateIncome: (id: number, data: Partial<Omit<IncomePayload, 'user_id'>>) => request<Income>(`/incomes/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(data),
  }),
  removeIncome: (id: number) => request<void>(`/incomes/${id}`, { method: 'DELETE' }),
  budget: (userID: string, from: string, to: string) => {
    const params = new URLSearchParams({ from, to })
    if (userID) params.set('user_id', userID)
    return request<Budget>(`/budget?${params.toString()}`)
  },
  budgetTotals: (userID: string, from: string, to: string, currency: string) => {
    const params = new URLSearchParams({ from, to, display_currency: currency })
    if (userID) params.set('user_id', userID)
    return request<BudgetTotals>(`/budget/totals?${params.toString()}`)
  },
  openings: (userID: string) => request<{ items: Opening[] }>(`/openings${userID ? `?user_id=${userID}` : ''}`),
  setOpening: (userID: number, data: { cash: string; started_at: string }) => request<Opening>(`/users/${userID}/opening`, {
    method: 'PUT',
    body: JSON.stringify(data),
  }),
  netWorth: (userID: string, cached = false) => request<NetWorth>(marketQuery('/net-worth', userID, cached)),
  budgetHistory: (userID: string, currency = 'RUB') => {
    const params = new URLSearchParams({ display_currency: currency })
    if (userID) params.set('user_id', userID)
    return request<BudgetHistory>(`/budget/history?${params.toString()}`)
  },
  operationsReport: (kind: EntryKind, userID: string, from: string, to: string, category: string, currency = 'RUB', signal?: AbortSignal) => {
    const params = new URLSearchParams({ kind, from, to, display_currency: currency })
    if (userID) params.set('user_id', userID)
    if (category) params.set('category', category)
    return request<OperationsReport>(`/report/operations?${params.toString()}`, { signal })
  },
  setLimit: (category: string, amount: string, currency = '') => request<void>('/limits', {
    method: 'PUT',
    body: JSON.stringify({ category, amount, currency }),
  }),
  yearReport: (userID: string, year: number, currency = 'RUB') => {
    const params = new URLSearchParams({ year: String(year), display_currency: currency })
    if (userID) params.set('user_id', userID)
    return request<YearReport>(`/report/year?${params.toString()}`)
  },
  portfolioHistory: (userID: string, type: string, ticker: string, currency: string) => {
    const params = new URLSearchParams({ currency })
    if (userID) params.set('user_id', userID)
    if (type) params.set('type', type)
    if (ticker) params.set('ticker', ticker)
    return request<PortfolioHistory>(`/portfolio/history?${params}`)
  },
  portfolio: (userID: string, cached = false) => request<Portfolio>(marketQuery('/portfolio', userID, cached)),
  removeHolding: (id: number) => request<void>(`/holdings/${id}`, { method: 'DELETE' }),
  createHolding: (data: { user_id: number; asset_type: string; ticker: string; quantity?: string; cost?: string; cost_currency: string; bought_at: string; account_id?: number; fee_percent?: string }) =>
    request<Holding>('/holdings', { method: 'POST', body: JSON.stringify(data) }),
  createDeposit: (data: { user_id: number; bank: string; principal: string; currency: string; rate: string; opened_at: string; term_months?: number; term_days?: number; payout: Payout; capitalization: boolean; account_id: number }) =>
    request<Deposit>('/deposits', { method: 'POST', body: JSON.stringify(data) }),
  sellHolding: (data: { user_id: number; asset_type: string; ticker: string; currency: string; quantity?: string; proceeds?: string; sold_at: string; fee_percent?: string }) =>
    request<unknown>('/holdings/sales', { method: 'POST', body: JSON.stringify(data) }),
  removeSale: (id: number) => request<void>(`/holding-sales/${id}`, { method: 'DELETE' }),
  deposits: (userID: string) => request<{ items: Deposit[] }>(`/deposits${userID ? `?user_id=${userID}` : ''}`),
  closeDeposit: (id: number) => request<void>(`/deposits/${id}/close`, { method: 'POST' }),
  prolongDeposit: (id: number, data: { rate: string; term_months?: number; term_days?: number }) =>
    request<Deposit>(`/deposits/${id}/prolong`, { method: 'POST', body: JSON.stringify(data) }),
  debts: (userID: string, closed: boolean) => {
    const params = new URLSearchParams()
    if (userID) params.set('user_id', userID)
    if (closed) params.set('closed', 'true')
    return request<DebtList>(`/debts?${params.toString()}`)
  },
  credits: (userID: string) => request<{ items: CreditResponse[] }>(`/credits${userID ? `?user_id=${userID}` : ''}`),
  createCredit: (data: { user_id: number; name: string; amount: string; due_day: number }) => request<CreditResponse>('/credits', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  updateCredit: (id: number, userID: number, data: { name?: string; amount?: string; due_day?: number; active?: boolean }) => request<CreditResponse>(`/credits/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ user_id: userID, ...data }),
  }),
  accounts: (userID: string) => request<AccountList>(`/accounts${userID ? `?user_id=${userID}` : ''}`),
  setSavingsGoal: (accountID: number, target: string) => request<void>('/accounts/savings-goal', {
    method: 'PUT',
    body: JSON.stringify({ account_id: accountID, target }),
  }),
  removeSavingsGoal: () => request<void>('/accounts/savings-goal', { method: 'DELETE' }),
  inputCurrency: (userID: string) => request<InputCurrencyResponse>(`/users/${userID}/input-currency`),
  setInputCurrency: (userID: string, currency: string) => request<void>(`/users/${userID}/input-currency`, {
    method: 'PUT',
    body: JSON.stringify({ currency }),
  }),
  setDefaultAccount: (userID: string, accountID: number) => request<void>(`/users/${userID}/input-currency`, {
    method: 'PUT',
    body: JSON.stringify({ account_id: accountID }),
  }),
  createAccount: (data: AccountPayload) => request<Account>('/accounts', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  updateAccount: (id: number, data: Partial<Omit<AccountPayload, 'user_id' | 'currency'>> & { archived?: boolean }) => request<Account>(`/accounts/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(data),
  }),
  removeAccount: (id: number) => request<void>(`/accounts/${id}`, { method: 'DELETE' }),
  transfers: (userID: string, offset = 0) => {
    const params = new URLSearchParams({ limit: '100', offset: String(offset) })
    if (userID) params.set('user_id', userID)
    return request<TransferList>(`/transfers?${params}`)
  },
  createTransfer: (data: TransferPayload) => request<TransferResult>('/transfers', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  removeTransfer: (id: number) => request<void>(`/transfers/${id}`, { method: 'DELETE' }),
  reconcile: (data: { user_id: number; account_id: number; balance: string; fix_opening: boolean }) => request<Reconciliation>('/accounts/reconcile', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  moveHoldings: (ids: number[], accountID: number) => request<void>('/holdings/move', { method: 'POST', body: JSON.stringify({ ids, account_id: accountID }) }),
  moveHolding: (id: number, accountID: number) => request<unknown>(`/holdings/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ account_id: accountID }),
  }),
  depositOperation: (id: number, data: { user_id: number; kind: DepositEventKind; amount?: string; rate?: string; happened_at: string; request_key?: string }) =>
    request<Deposit>(`/deposits/${id}/operations`, { method: 'POST', body: JSON.stringify(data) }),
  depositBalance: (id: number, data: { user_id: number; balance: string }) =>
    request<DepositReconciliation>(`/deposits/${id}/balance`, { method: 'POST', body: JSON.stringify(data) }),
  removeDepositOperation: (id: number) => request<void>(`/deposit-operations/${id}`, { method: 'DELETE' }),
  moveDeposit: (id: number, accountID: number) => request<void>(`/deposits/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ account_id: accountID }),
  }),
  updateDeposit: (id: number, data: { bank?: string; payout?: Payout; maturity_at?: string }) => request<void>(`/deposits/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(data),
  }),
  moveDebt: (id: number, userID: number, accountID: number) => request<unknown>(`/debts/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ user_id: userID, account_id: accountID }),
  }),
}
