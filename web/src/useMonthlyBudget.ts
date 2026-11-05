import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { periodAt } from './date'
import { useRequestGuard } from './useRequestGuard'

type Result<T> = { scope: string; budget?: T; loading: boolean; error?: string }

export function useMonthlyBudget(userID: string, month: string, revision: number, today: string) {
  const { from, to } = periodAt('month', `${month}-01`)
  return useBudgetQuery(userID, from, to, revision, today, 'RUB', api.budget)
}

export function useBudgetTotals(userID: string, from: string, to: string, revision: number, today: string, currency: string, enabled = true) {
  return useBudgetQuery(userID, from, to, revision, today, currency, api.budgetTotals, enabled)
}

function useBudgetQuery<T>(userID: string, from: string, to: string, revision: number, today: string, currency: string, load: (userID: string, from: string, to: string, currency: string) => Promise<T>, enabled = true) {
  const scope = JSON.stringify([userID, from, to, revision, today, currency])
  const [result, setResult] = useState<Result<T>>()
  const beginRequest = useRequestGuard(scope)
  const reload = useCallback(() => {
    if (!enabled) return
    const current = beginRequest()
    if (!current()) return
    setResult(previous => ({ scope, budget: previous?.scope === scope ? previous.budget : undefined, loading: true }))
    load(userID, from, to, currency)
      .then(budget => { if (current()) setResult({ scope, budget, loading: false }) })
      .catch((cause: Error) => { if (current()) setResult(previous => ({ scope, budget: previous?.scope === scope ? previous.budget : undefined, loading: false, error: cause.message })) })
  }, [beginRequest, scope, userID, from, to, currency, load, enabled])
  useEffect(reload, [reload])
  return {
    budget: result?.scope === scope ? result.budget : undefined,
    loading: result?.scope !== scope || result.loading,
    error: result?.scope === scope ? result.error : undefined,
    reload,
  }
}
