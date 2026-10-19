import type {
  Category,
  Expense,
  ExpenseList,
  ExpensePayload,
  Filters,
  Income,
  IncomeCategory,
  IncomeList,
  IncomePayload,
  Summary,
  User,
} from './types'

type ApiError = { error?: { message?: string } }

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const response = await fetch(`/api${path}`, {
    headers: { 'Content-Type': 'application/json', ...(options?.headers ?? {}) },
    ...options,
  })

  if (!response.ok) {
    const body: ApiError = await response.json().catch(() => ({}))
    throw new Error(body.error?.message ?? `Ошибка ${response.status}`)
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

export const api = {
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
  expenses: (filters: Filters) => {
    const params = new URLSearchParams(
      Object.entries(filters).filter(([, value]) => value !== undefined && value !== '') as [string, string][],
    )
    return request<ExpenseList>(`/expenses?${params.toString()}`)
  },
  createExpense: (data: ExpensePayload) => request<Expense>('/expenses', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  updateExpense: (id: number, data: Partial<Omit<ExpensePayload, 'user_id'>>) => request<Expense>(`/expenses/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(data),
  }),
  removeExpense: (id: number) => request<void>(`/expenses/${id}`, { method: 'DELETE' }),
  incomes: (filters: Filters) => {
    const params = new URLSearchParams(
      Object.entries(filters).filter(([, value]) => value !== undefined && value !== '') as [string, string][],
    )
    return request<IncomeList>(`/incomes?${params.toString()}`)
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
}
