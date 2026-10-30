import { useEffect, useState } from 'react'
import { api } from './api'
import { chartDay, Plot, RangeSwitch, useRange } from './Chart'
import { formatMoney } from './Entries'
import type { BudgetHistory } from './types'

export function BudgetChart({ userID }: { userID: string }) {
  const [history, setHistory] = useState<BudgetHistory>()
  const [error, setError] = useState('')
  const { range, setRange, shown, active, setActive, selected } = useRange(history?.points)

  useEffect(() => {
    let current = true
    setError('')
    api.budgetHistory(userID)
      .then(response => { if (current) setHistory(response) })
      .catch((cause: Error) => { if (current) setError(cause.message) })
    return () => { current = false }
  }, [userID])

  if (error) return <p className="error">{error}</p>
  if (!history) return <p>Загрузка графика…</p>
  if (!history.points.length) return null

  const first = shown[0]
  const change = selected && first ? selected.saved - first.saved : 0

  return (
    <section className="chart">
      {selected && (
        <>
          <div className="chart-head">
            <span className="hint">{chartDay(selected.date).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })}</span>
            <strong className={selected.saved < 0 ? 'loss' : ''}>{formatMoney(selected.saved)}</strong>
            <span className="hint">накоплено с начала учёта · <span className={change >= 0 ? 'profit' : 'loss'}>{change >= 0 ? '+' : '−'}{formatMoney(Math.abs(change))} за период</span></span>
            <span className="hint">В этот день: получено {formatMoney(selected.income)}, потрачено {formatMoney(selected.expense)}</span>
          </div>
          <Plot
            series={[{ values: shown.map(p => p.saved), className: 'chart-line', area: true }]}
            active={active}
            onActive={setActive}
            legend="накоплено = получено − потрачено"
            from={first.date}
            to={shown[shown.length - 1].date}
          />
        </>
      )}
      <RangeSwitch range={range} onChange={setRange} />
    </section>
  )
}
