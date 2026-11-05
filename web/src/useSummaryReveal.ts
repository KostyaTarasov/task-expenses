import { useCallback, useEffect, useState } from 'react'

type SummaryState = { scope: string; settled: Set<string>; visible: boolean }

export function useSummaryReveal(scope: string, sources: readonly string[], delay = 400) {
  const [state, setState] = useState<SummaryState>({ scope, settled: new Set(), visible: false })

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setState(previous => previous.scope === scope
        ? { ...previous, visible: true }
        : { scope, settled: new Set(), visible: true })
    }, delay)
    return () => window.clearTimeout(timer)
  }, [scope, delay])

  const markSettled = useCallback((source: string) => {
    setState(previous => {
      const settled = previous.scope === scope ? new Set(previous.settled) : new Set<string>()
      settled.add(source)
      const visible = previous.scope === scope && previous.visible || sources.every(item => settled.has(item))
      return { scope, settled, visible }
    })
  }, [scope, sources])

  const isSettled = useCallback((source: string) => state.scope === scope && state.settled.has(source), [state, scope])
  const visible = state.scope === scope && state.visible

  return { visible, isSettled, markSettled }
}
