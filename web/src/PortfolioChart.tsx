import { useEffect, useMemo, useState } from 'react'
import { api } from './api'
import { chartDay, chartPercent, Plot, RangeSwitch, useRange } from './Chart'
import { formatMoney, formatPrice } from './Entries'
import type { PortfolioHistory, Position } from './types'

type Option = { key: string; title: string; crypto: boolean }

export function PortfolioChart({ userID, positions }: { userID: string; positions: Position[] }) {
  const options = useMemo(() => {
    const list: Option[] = [{ key: '', title: 'Весь портфель', crypto: positions.every(p => p.asset_type === 'crypto') }]
    const crypto = positions.some(p => p.asset_type === 'crypto')
    const stocks = positions.some(p => p.asset_type === 'stock')
    if (crypto && stocks) list.push({ key: 'crypto:', title: 'Вся крипта', crypto: true }, { key: 'stock:', title: 'Все акции', crypto: false })
    const seen = new Set<string>()
    for (const p of positions) {
      const key = `${p.asset_type}:${p.ticker}`
      if (seen.has(key)) continue
      seen.add(key)
      list.push({ key, title: `${p.ticker} · ${p.asset_type === 'crypto' ? 'крипта' : 'акция'}`, crypto: p.asset_type === 'crypto' })
    }
    return list
  }, [positions])
  const [selection, setSelection] = useState('')
  const option = options.find(item => item.key === selection) ?? options[0]
  const [usd, setUSD] = useState(true)
  const currency = option.crypto && usd ? 'USD' : 'RUB'
  const [history, setHistory] = useState<PortfolioHistory>()
  const [error, setError] = useState('')
  const total = option.key === '' || option.key.endsWith(':')
  const { range, setRange, shown, active, setActive, selected } = useRange(history?.points, total)

  useEffect(() => {
    const [type = '', ticker = ''] = option.key.split(':')
    let current = true
    setError('')
    api.portfolioHistory(userID, type, ticker, currency)
      .then(response => { if (current) setHistory(response) })
      .catch((cause: Error) => { if (current) setError(cause.message) })
    return () => { current = false }
  }, [userID, option.key, currency])

  if (error) return <p className="error">{error}</p>
  if (!history) return <p>Загрузка графика…</p>

  const first = shown[0]
  const change = selected && first ? selected.value - first.value : 0
  const profit = selected ? selected.value - selected.invested : 0
  const signed = (value: number) => `${value >= 0 ? '+' : '−'}${formatMoney(Math.abs(value), currency)}`

  return (
    <section className="chart">
      <div className="chart-controls">
        <select value={option.key} onChange={event => setSelection(event.target.value)}>
          {options.map(item => <option key={item.key} value={item.key}>{item.title}</option>)}
        </select>
        {option.crypto && (
          <div className="segmented">
            <button className={usd ? 'active' : ''} onClick={() => setUSD(true)}>$</button>
            <button className={usd ? '' : 'active'} onClick={() => setUSD(false)}>₽</button>
          </div>
        )}
      </div>
      {history.warning && <p className="notice">{history.warning}</p>}
      {selected && (
        <>
          <div className="chart-head">
            <span className="hint">{chartDay(selected.date).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })}</span>
            <strong>{formatMoney(selected.value, currency)}</strong>
            {selected.price !== undefined && <span className="hint">1 {option.key.split(':')[1]} = {formatPrice(selected.price, currency)}</span>}
            <span className={change >= 0 ? 'profit' : 'loss'}>{signed(change)} {chartPercent(change, first.value)} за период</span>
            <span className="hint">
              Вложено {formatMoney(selected.invested, currency)} · <span className={profit >= 0 ? 'profit' : 'loss'}>{signed(profit)} {chartPercent(profit, selected.invested)}</span>
            </span>
          </div>
          <Plot
            series={[
              total ? { values: shown.map(p => p.value), className: 'chart-bar', bars: true } : { values: shown.map(p => p.value), className: 'chart-line', area: true, dot: true },
              { values: shown.map(p => p.invested), className: 'chart-dashed' },
            ]}
            active={active}
            onActive={setActive}
            legend={`${total ? '▮' : '—'} стоимость · - - вложено`}
            dates={shown.map(p => p.date)}
          />
        </>
      )}
      <RangeSwitch range={range} onChange={setRange} />
    </section>
  )
}
