import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import { periodAt } from './date'
import { useRequestGuard } from './useRequestGuard'
import type { Budget } from './types'

type Result = { scope: string; budget?: Budget; loading: boolean; error?: string }

export function useMonthlyBudget(userID: string, month: string, revision: number, today: string) {
  const scope = JSON.stringify([userID, month, revision, today])
  const [result, setResult] = useState<Result>()
  const beginRequest = useRequestGuard(scope)
  const reload = useCallback(() => {
    const current = beginRequest()
    if (!current()) return
    setResult(previous => ({ scope, budget: previous?.scope === scope ? previous.budget : undefined, loading: true }))
    const { from, to } = periodAt('month', `${month}-01`)
    api.budget(userID, from, to)
      .then(budget => { if (current()) setResult({ scope, budget, loading: false }) })
      .catch((cause: Error) => { if (current()) setResult(previous => ({ scope, budget: previous?.scope === scope ? previous.budget : undefined, loading: false, error: cause.message })) })
  }, [beginRequest, scope, userID, month])
  useEffect(reload, [reload])
  return {
    budget: result?.scope === scope ? result.budget : undefined,
    loading: result?.scope !== scope || result.loading,
    error: result?.scope === scope ? result.error : undefined,
    reload,
  }
}
