import type { Category, Expense, ExpenseList, ExpensePayload, Filters, User } from './types'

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
  meta: () => request<{ today: string }>('/meta'),
  expenses: (filters: Filters) => {
    const params = new URLSearchParams(
      Object.entries(filters).filter(([, value]) => value !== undefined && value !== '') as [string, string][],
    )
    return request<ExpenseList>(`/expenses?${params.toString()}`)
  },
  create: (data: ExpensePayload) => request<Expense>('/expenses', {
    method: 'POST',
    body: JSON.stringify(data),
  }),
  update: (id: number, data: Partial<Omit<ExpensePayload, 'user_id'>>) => request<Expense>(`/expenses/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(data),
  }),
  remove: (id: number) => request<void>(`/expenses/${id}`, { method: 'DELETE' }),
}
