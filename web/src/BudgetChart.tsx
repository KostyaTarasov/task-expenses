import { locale, t } from './i18n.ts'
import { useEffect, useState } from 'react'
import { api } from './api'
import { Plot, RangeSwitch, useRange } from './Chart'
import { chartDay } from './date'
import { formatMoney } from './format'
import type { BudgetTotals, BudgetHistory } from './types'

export function BudgetChart({ userID, budget, allTime }: { userID: string; budget: BudgetTotals; allTime: boolean }) {
  const currency = budget.currency
  const [history, setHistory] = useState<BudgetHistory>()
  const [error, setError] = useState('')
  const { range, setRange, shown, active, setActive, selected } = useRange(history?.points, true)

  useEffect(() => setRange(allTime ? 0 : 30), [allTime, setRange])

  useEffect(() => {
    let current = true
    setError('')
    setHistory(undefined)
    api.budgetHistory(userID, currency)
      .then(response => { if (current) setHistory(response) })
      .catch((cause: Error) => { if (current) setError(cause.message) })
    return () => { current = false }
  }, [userID, currency, budget])

  return (
    <section className="chart budget-chart" aria-label={t('Результат бюджета и график')}>
      <div className="budget-month-result">
        <div><span>{t('За выбранный период')}</span><small>{t('Доходы минус расходы по записанным операциям')}</small></div>
        <strong className={budget.saved < 0 ? 'loss' : 'profit'}>{formatMoney(budget.saved, currency)}</strong>
      </div>
      {error && <p className="error">{error}</p>}
      {!error && !history && <p role="status">{t('Загрузка графика…')}</p>}
      {!error && history && !history.points.length && <p className="hint">{t('График появится после первой операции.')}</p>}
      {!error && history && selected && (
        <>
          <div className="chart-head">
            <span className="hint">{t('С начала учёта на')} {chartDay(selected.date).toLocaleDateString(locale(), { day: 'numeric', month: 'long', year: 'numeric' })}</span>
            <strong className={selected.saved < 0 ? 'loss' : ''}>{formatMoney(selected.saved, currency)}</strong>
            <span className="hint">{t('За день:')} <span className="profit">+{formatMoney(selected.income, currency)}</span> · <span className="loss">−{formatMoney(selected.expense, currency)}</span></span>
          </div>
          <Plot
            series={[{ values: shown.map(p => p.saved), className: 'chart-bar', bars: true }]}
            active={active}
            onActive={setActive}
            legend={t('доходы − расходы с начала учёта')}
            dates={shown.map(p => p.date)}
            pointDescription={index => {
              const point = shown[index]
              return t('{date}: остаток {saved}, доход {income}, расход {expense}', { date: chartDay(point.date).toLocaleDateString(locale()), saved: formatMoney(point.saved, currency), income: formatMoney(point.income, currency), expense: formatMoney(point.expense, currency) })
            }}
          />
          <RangeSwitch range={range} onChange={setRange} />
        </>
      )}
    </section>
  )
}
