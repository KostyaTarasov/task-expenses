import { useEffect, useMemo, useState } from 'react'
import { useRequestGuard } from './useRequestGuard'
import { api } from './api'
import { Badge, periodTitles, Plot, RangeSwitch, useRange } from './Chart'
import { chartDay } from './date'
import { formatMoney, formatPrice } from './Entries'
import { portfolioBreakdown } from './portfolioBreakdown'
import type { AssetType, PortfolioHistory, PortfolioPoint, Position } from './types'

type Option = { key: string; title: string; crypto: boolean }

const totals: Record<string, string> = { 'crypto:': 'Всего в крипте', 'stock:': 'Всего в акциях' }

export function PortfolioChart({ userID, positions, assetType }: { userID: string; positions: Position[]; assetType: AssetType }) {
  const options = useMemo(() => {
    const list: Option[] = [{ key: `${assetType}:`, title: assetType === 'crypto' ? 'Вся крипта' : 'Все акции', crypto: assetType === 'crypto' }]
    const seen = new Set<string>()
    for (const p of positions) {
      const key = `${p.asset_type}:${p.ticker}`
      if (seen.has(key)) continue
      seen.add(key)
      list.push({ key, title: p.ticker, crypto: p.asset_type === 'crypto' })
    }
    return list
  }, [positions, assetType])
  const [selection, setSelection] = useState(`${assetType}:`)
  const option = options.find(item => item.key === selection) ?? options[0]
  const [usd, setUSD] = useState(true)
  const currency = option.crypto && usd ? 'USD' : 'RUB'
  const requestKey = `${userID}:${option.key}:${currency}`
  const beginRequest = useRequestGuard(requestKey)
  const [result, setResult] = useState<{ key: string; history?: PortfolioHistory; error?: string }>()
  const history = result?.key === requestKey ? result.history : undefined
  const error = result?.key === requestKey ? result.error : undefined
  const total = option.key.endsWith(':')
  const { range, setRange, shown, active, setActive, selected } = useRange(history?.points, total)

  useEffect(() => {
    const [type = '', ticker = ''] = option.key.split(':')
    const current = beginRequest()
    api.portfolioHistory(userID, type, ticker, currency)
      .then(response => { if (current()) setResult({ key: requestKey, history: response }) })
      .catch((cause: Error) => { if (current()) setResult({ key: requestKey, error: cause.message }) })
  }, [beginRequest, userID, option.key, currency, requestKey])

  const controls = <div className="chart-controls">
    <select value={option.key} onChange={event => setSelection(event.target.value)}>
      <optgroup label="Сколько у меня денег">
        {options.filter(item => item.key in totals).map(item => <option key={item.key} value={item.key}>{item.title}</option>)}
      </optgroup>
      <optgroup label={assetType === 'crypto' ? 'Крипта · цена за 1 шт.' : 'Акции · цена за 1 шт.'}>
        {options.filter(item => !(item.key in totals)).map(item => <option key={item.key} value={item.key}>{item.title}</option>)}
      </optgroup>
    </select>
    {option.crypto && (
      <div className="segmented">
        <button className={usd ? 'active' : ''} onClick={() => setUSD(true)}>$</button>
        <button className={usd ? '' : 'active'} onClick={() => setUSD(false)}>₽</button>
      </div>
    )}
  </div>
  if (error || !history) return <section className="chart">{controls}<p className={error ? 'error' : undefined} role={error ? 'alert' : 'status'}>{error || 'Загрузка графика…'}</p></section>

  const first = shown[0]
  const ticker = option.key.split(':')[1]
  const metric = (point: PortfolioPoint) => (total ? point.value : point.price ?? 0)
  const show = (value: number) => (total ? formatMoney(value, currency) : formatPrice(value, currency))
  const gain = (point: PortfolioPoint) => (total ? point.value - point.invested + point.realized : metric(point))
  const change = selected && first ? gain(selected) - gain(first) : 0
  const added = selected && first ? selected.invested - first.invested - (selected.realized - first.realized) : 0
  const base = first ? metric(first) + (total ? Math.max(0, added) : 0) : 0
  const breakdown = selected && first ? portfolioBreakdown(first, selected) : null
  const returnTitle = total ? `Доходность ${periodTitles[range]}` : `Изменение цены ${periodTitles[range]}`
  const signed = (value: number, format = (amount: number) => formatMoney(amount, currency)) => `${value >= 0 ? '+' : '−'}${format(Math.abs(value))}`

  return (
    <section className="chart">
      {controls}
      {history.warning && <p className="notice">{history.warning}</p>}
      {selected && (
        <>
          <div className="chart-head">
            <span className="hint chart-head-label">
              {totals[option.key] ?? `Цена за 1 ${ticker}`} на {chartDay(selected.date).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })}
            </span>
            <strong className="chart-head-value">{show(metric(selected))}</strong>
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
              return `${chartDay(point.date).toLocaleDateString('ru-RU')}: ${totals[option.key] ?? `Цена ${ticker}`} ${show(metric(point))}`
            }}
          />
        </>
      )}
      <RangeSwitch range={range} onChange={setRange} />
      {breakdown && (
        <div className="portfolio-summary">
          <div className="portfolio-summary-row portfolio-summary-primary">
            <div className="portfolio-summary-label">
              <strong>{returnTitle}</strong>
              <small>{total ? 'с учётом прибыли от продаж' : `Цена за 1 ${ticker}`}</small>
            </div>
            <span className={`portfolio-summary-value ${change >= 0 ? 'profit' : 'loss'}`}>
              <strong>{signed(change, show)}</strong>
              <Badge part={change} whole={base} />
            </span>
          </div>
          {total ? <>
            <div className="portfolio-summary-row">
              <span>Вложено</span>
              <span className="portfolio-summary-number">{formatMoney(selected!.invested, currency)}</span>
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
          </> : <>
            <div className="portfolio-summary-row">
              <span>Стоимость позиции</span>
              <span className="portfolio-summary-number">{formatMoney(selected!.value, currency)}</span>
            </div>
            <div className="portfolio-summary-row">
              <span>Вложено</span>
              <span className="portfolio-summary-number">{formatMoney(selected!.invested, currency)}</span>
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
          </>}
        </div>
      )}
    </section>
  )
}
