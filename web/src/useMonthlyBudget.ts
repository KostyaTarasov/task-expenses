import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { periodAt } from './date'
import { useRequestGuard } from './useRequestGuard'

type Result<T> = { scope: string; budget?: T; loading: boolean; error?: string }

export function useMonthlyBudget(userID: string, month: string, revision: number, today: string) {
  return useMonthlyBudgetQuery(userID, month, revision, today, 'RUB', api.budget)
}

export function useMonthlyBudgetTotals(userID: string, month: string, revision: number, today: string, currency: string) {
  return useMonthlyBudgetQuery(userID, month, revision, today, currency, api.budgetTotals)
}

function useMonthlyBudgetQuery<T>(userID: string, month: string, revision: number, today: string, currency: string, load: (userID: string, from: string, to: string, currency: string) => Promise<T>) {
  const scope = JSON.stringify([userID, month, revision, today, currency])
  const [result, setResult] = useState<Result<T>>()
  const beginRequest = useRequestGuard(scope)
  const reload = useCallback(() => {
    const current = beginRequest()
    if (!current()) return
    setResult(previous => ({ scope, budget: previous?.scope === scope ? previous.budget : undefined, loading: true }))
    const { from, to } = periodAt('month', `${month}-01`)
    load(userID, from, to, currency)
      .then(budget => { if (current()) setResult({ scope, budget, loading: false }) })
      .catch((cause: Error) => { if (current()) setResult(previous => ({ scope, budget: previous?.scope === scope ? previous.budget : undefined, loading: false, error: cause.message })) })
  }, [beginRequest, scope, userID, month, currency, load])
  useEffect(reload, [reload])
  return {
    budget: result?.scope === scope ? result.budget : undefined,
    loading: result?.scope !== scope || result.loading,
    error: result?.scope === scope ? result.error : undefined,
    reload,
  }
}
