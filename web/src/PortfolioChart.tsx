import { useEffect, useMemo, useState } from 'react'
import { useRequestGuard } from './useRequestGuard'
import { api } from './api'
import { Badge, periodTitles, Plot, RangeSwitch, useRange } from './Chart'
import { chartDay } from './date'
import { formatMoney, formatPrice } from './Entries'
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
  const profit = selected ? selected.value - selected.invested + selected.realized : 0
  const sold = selected && first ? selected.sold - first.sold : 0
  const realized = selected && first ? selected.realized - first.realized : 0
  const bought = selected && first ? selected.invested - first.invested + sold - realized : 0
  const unrealized = selected && first ? selected.value - selected.invested - (first.value - first.invested) : 0
  const working = first ? first.value + Math.max(0, added) : 0
  const signed = (value: number, format = (amount: number) => formatMoney(amount, currency)) => `${value >= 0 ? '+' : '−'}${format(Math.abs(value))}`

  return (
    <section className="chart">
      {controls}
      {history.warning && <p className="notice">{history.warning}</p>}
      {selected && (
        <>
          <div className="chart-head">
            <span className="hint">
              {totals[option.key] ?? `Цена за 1 ${ticker}`} на {chartDay(selected.date).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })}
            </span>
            <strong>{show(metric(selected))}</strong>
            <span><Badge part={change} whole={base} /> <span className={change >= 0 ? 'profit' : 'loss'}>{signed(change, show)}</span> <span className="hint">{periodTitles[range]}</span></span>
            {!total && <span className="hint">У меня {formatMoney(selected.value, currency)}</span>}
            <span className="hint">
              Вложено {formatMoney(selected.invested, currency)} · <span className={profit >= 0 ? 'profit' : 'loss'}>{signed(profit)}</span> <Badge part={profit} whole={selected.invested} />
            </span>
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
      {selected && first && (
        <div className="breakdown">
          <p className="hint">Доходность {periodTitles[range]}</p>
          <table className="compact">
            <tbody>
              <tr><td>Докуплено<small className="sub">новые покупки</small></td><td className="num">{signed(bought)}</td></tr>
              <tr><td>Продано<small className="sub">получено от продаж</small></td><td className="num">{signed(-sold)}</td></tr>
              <tr>
                <td>Прибыль от продаж<small className="sub">закрытые сделки</small></td>
                <td className="num"><span className={realized >= 0 ? 'profit' : 'loss'}>{signed(realized)}</span><small className="sub"><Badge part={realized} whole={working} /></small></td>
              </tr>
              <tr>
                <td>Переоценка<small className="sub">рост или падение того, что держу</small></td>
                <td className="num"><span className={unrealized >= 0 ? 'profit' : 'loss'}>{signed(unrealized)}</span><small className="sub"><Badge part={unrealized} whole={working} /></small></td>
              </tr>
              <tr><td><strong>Итого доход</strong></td><td className="num"><strong className={realized + unrealized >= 0 ? 'profit' : 'loss'}>{signed(realized + unrealized)}</strong></td></tr>
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
