import { useEffect, useState } from 'react'
import { useRequestGuard } from './useRequestGuard'
import { api } from './api'
import { Badge, periodTitles, Plot, RangeSwitch, useRange } from './Chart'
import { chartDay } from './date'
import { formatMoney, formatPrice } from './Entries'
import { portfolioBreakdown } from './portfolioBreakdown'
import type { AssetType, PortfolioHistory, PortfolioPoint } from './types'

const totals: Record<string, string> = { 'crypto:': 'Всего в крипте', 'stock:': 'Всего в акциях' }

export function PortfolioChart({ userID, assetType, ticker, onSelectPortfolio }: { userID: string; assetType: AssetType; ticker?: string | null; onSelectPortfolio: () => void }) {
  const total = ticker === null
  const key = `${assetType}:${ticker ?? ''}`
  const [usd, setUSD] = useState(true)
  const currency = assetType === 'crypto' && usd ? 'USD' : 'RUB'
  const requestKey = `${userID}:${key}:${currency}`
  const beginRequest = useRequestGuard(requestKey)
  const [result, setResult] = useState<{ key: string; history?: PortfolioHistory; error?: string }>()
  const history = result?.key === requestKey ? result.history : undefined
  const error = result?.key === requestKey ? result.error : undefined
  const { range, setRange, shown, active, setActive, selected } = useRange(history?.points, total)

  useEffect(() => {
    if (ticker === undefined) return
    const current = beginRequest()
    api.portfolioHistory(userID, assetType, ticker ?? '', currency)
      .then(response => { if (current()) setResult({ key: requestKey, history: response }) })
      .catch((cause: Error) => { if (current()) setResult({ key: requestKey, error: cause.message }) })
  }, [beginRequest, userID, assetType, ticker, currency, requestKey])

  const portfolioButton = (
    <button
      type="button"
      className={`portfolio-chart-total${total ? ' active' : ''}`}
      aria-pressed={total}
      onClick={onSelectPortfolio}
    >
      Весь портфель
    </button>
  )
  if (ticker === undefined) return <div className="chart-controls portfolio-chart-controls">{portfolioButton}</div>

  const controls = <>
    {portfolioButton}
    {assetType === 'crypto' && (
      <div className="segmented">
        <button type="button" className={usd ? 'active' : ''} aria-pressed={usd} aria-label="Цены в долларах" onClick={() => setUSD(true)}>$</button>
        <button type="button" className={usd ? '' : 'active'} aria-pressed={!usd} aria-label="Цены в рублях" onClick={() => setUSD(false)}>₽</button>
      </div>
    )}
  </>
  if (error || !history) return <section className="chart"><div className="chart-controls">{controls}</div><p className={error ? 'error' : undefined} role={error ? 'alert' : 'status'}>{error || 'Загрузка графика…'}</p></section>

  const first = shown[0]
  const metric = (point: PortfolioPoint) => (total ? point.value : point.price ?? 0)
  const show = (value: number) => (total ? formatMoney(value, currency) : formatPrice(value, currency))
  const gain = (point: PortfolioPoint) => (total ? point.value - point.invested + point.realized : metric(point))
  const change = selected && first ? gain(selected) - gain(first) : 0
  const added = selected && first ? selected.invested - first.invested - (selected.realized - first.realized) : 0
  const base = first ? metric(first) + (total ? Math.max(0, added) : 0) : 0
  const breakdown = total && selected && first ? portfolioBreakdown(first, selected) : null
  const signed = (value: number, format = (amount: number) => formatMoney(amount, currency)) => `${value >= 0 ? '+' : '−'}${format(Math.abs(value))}`

  return (
    <section className="chart">
      <div className="chart-controls">{controls}</div>
      {history.warning && <p className="notice">{history.warning}</p>}
      {selected && (
        <>
          <div className="chart-head">
            <strong className="chart-head-value">{show(metric(selected))}</strong>
            <div className="chart-head-row">
              {total && <span>Доходность {periodTitles[range]}</span>}
              <span className={`chart-head-result ${change >= 0 ? 'profit' : 'loss'}`}>
                <strong className="chart-head-number">{signed(change, show)}</strong>
                {!total && <small className="chart-period">{periodTitles[range]}</small>}
                <Badge part={change} whole={base} />
              </span>
            </div>
          </div>
          <Plot
            series={[
              total ? { values: shown.map(p => p.value), className: 'chart-bar', bars: true } : { values: shown.map(metric), className: 'chart-line', area: true, dot: true },
              { values: shown.map(p => (total ? p.invested : p.value ? (p.invested * (p.price ?? 0)) / p.value : 0)), className: 'chart-dashed' },
            ]}
            active={active}
            onActive={setActive}
            legend={total ? '▮ стоимость · - - вложено' : '— цена · - - средняя покупка'}
            dates={shown.map(p => p.date)}
            pointDescription={index => {
              const point = shown[index]
              return `${chartDay(point.date).toLocaleDateString('ru-RU')}: ${totals[key] ?? `Цена ${ticker}`} ${show(metric(point))}`
            }}
          />
        </>
      )}
      <RangeSwitch range={range} onChange={setRange} />
      {breakdown && selected && (
        <div className="portfolio-summary">
          <div className="portfolio-summary-row">
            <span>Вложено</span>
            <span className="portfolio-summary-number">{formatMoney(selected.invested, currency)}</span>
          </div>
          <div className="portfolio-summary-row">
            <div className="portfolio-summary-label">
              <span>Результат с начала учёта</span>
              <small>включая прибыль от продаж</small>
            </div>
            <span className={`portfolio-summary-value ${breakdown.profit >= 0 ? 'profit' : 'loss'}`}>
              <strong>{signed(breakdown.profit)}</strong>
              <Badge part={breakdown.profit} whole={breakdown.investedSinceStart} />
            </span>
          </div>
          <div className="portfolio-breakdown">
            <p className="hint">Состав доходности за период</p>
            <table className="compact">
              <tbody>
                {!!breakdown.bought && <tr><td>Докуплено</td><td className="num">{signed(breakdown.bought)}</td></tr>}
                {!!breakdown.sold && <tr><td>Получено от продаж</td><td className="num">{formatMoney(breakdown.sold, currency)}</td></tr>}
                {!!breakdown.realized && <tr><td>Прибыль от продаж</td><td className={`num ${breakdown.realized >= 0 ? 'profit' : 'loss'}`}>{signed(breakdown.realized)}</td></tr>}
                {!!breakdown.unrealized && <tr><td>Изменение стоимости оставшихся активов</td><td className={`num ${breakdown.unrealized >= 0 ? 'profit' : 'loss'}`}>{signed(breakdown.unrealized)}</td></tr>}
                {!breakdown.bought && !breakdown.sold && !breakdown.realized && !breakdown.unrealized && <tr><td colSpan={2} className="hint">За этот период изменений нет.</td></tr>}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </section>
  )
}
