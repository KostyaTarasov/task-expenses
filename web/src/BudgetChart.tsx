import { useEffect, useState } from 'react'
import { api } from './api'
import { periodTitles, Plot, RangeSwitch, useRange } from './Chart'
import { chartDay } from './date'
import { formatMoney } from './Entries'
import type { BudgetHistory } from './types'

export function BudgetChart({ userID }: { userID: string }) {
  const [history, setHistory] = useState<BudgetHistory>()
  const [error, setError] = useState('')
  const { range, setRange, shown, active, setActive, selected } = useRange(history?.points, true)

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
            <span className="hint">Накоплено на {chartDay(selected.date).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })}</span>
            <strong className={selected.saved < 0 ? 'loss' : ''}>{formatMoney(selected.saved)}</strong>
            <span className={change >= 0 ? 'profit' : 'loss'}>{change >= 0 ? '+' : '−'}{formatMoney(Math.abs(change))} {periodTitles[range]}</span>
            <span className="hint">За день: <span className="profit">+{formatMoney(selected.income)}</span> · <span className="loss">−{formatMoney(selected.expense)}</span></span>
          </div>
          <Plot
            series={[{ values: shown.map(p => p.saved), className: 'chart-bar', bars: true }]}
            active={active}
            onActive={setActive}
            legend="накоплено = получено − потрачено"
            dates={shown.map(p => p.date)}
          />
        </>
      )}
      <RangeSwitch range={range} onChange={setRange} />
    </section>
  )
}
