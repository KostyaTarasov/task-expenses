import { useEffect, useMemo, useState, type PointerEvent } from 'react'
import { api } from './api'
import { formatMoney } from './Entries'
import type { PortfolioHistory, Position } from './types'

type Range = 7 | 30 | 365 | 0

const ranges: { days: Range; title: string }[] = [
  { days: 7, title: '1Н' },
  { days: 30, title: '1М' },
  { days: 365, title: '1Г' },
  { days: 0, title: 'Всё' },
]
const width = 600
const height = 220

type Option = { key: string; title: string; crypto: boolean }

const day = (date: string) => {
  const [year, month, dayOfMonth] = date.split('-').map(Number)
  return new Date(year, month - 1, dayOfMonth)
}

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
  const [range, setRange] = useState<Range>(30)
  const [active, setActive] = useState<number | null>(null)

  useEffect(() => {
    const [type = '', ticker = ''] = option.key.split(':')
    let current = true
    setError('')
    api.portfolioHistory(userID, type, ticker, currency)
      .then(response => { if (current) setHistory(response) })
      .catch((cause: Error) => { if (current) setError(cause.message) })
    return () => { current = false }
  }, [userID, option.key, currency])

  const points = useMemo(() => {
    const all = history?.points ?? []
    return range ? all.slice(-range - 1) : all
  }, [history, range])
  useEffect(() => setActive(null), [points])

  if (error) return <p className="error">{error}</p>
  if (!history) return <p>Загрузка графика…</p>

  const values = points.flatMap(point => [point.value, point.invested])
  const low = Math.min(...values)
  const high = Math.max(...values)
  const x = (i: number) => (points.length < 2 ? width / 2 : (i / (points.length - 1)) * width)
  const y = (v: number) => height - 8 - ((v - low) / (high - low || 1)) * (height - 16)
  const line = (pick: (p: (typeof points)[number]) => number) => points.map((p, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(pick(p)).toFixed(1)}`).join('')
  const selected = points[active ?? points.length - 1]
  const first = points[0]

  const pick = (event: PointerEvent<SVGSVGElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const ratio = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
    setActive(Math.round(ratio * (points.length - 1)))
  }

  const change = selected && first ? selected.value - first.value : 0
  const profit = selected ? selected.value - selected.invested : 0
  const percent = (part: number, whole: number) => (whole ? `${part >= 0 ? '+' : '−'}${Math.abs((part / whole) * 100).toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} %` : '')
  const signed = (value: number) => `${value >= 0 ? '+' : '−'}${formatMoney(Math.abs(value), currency)}`

  return (
    <section className="portfolio-chart">
      <div className="portfolio-chart-controls">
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
          <div className="portfolio-chart-head">
            <span className="hint">{day(selected.date).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })}</span>
            <strong>{formatMoney(selected.value, currency)}</strong>
            <span className={change >= 0 ? 'profit' : 'loss'}>{signed(change)} {percent(change, first.value)} за период</span>
            <span className="hint">
              Вложено {formatMoney(selected.invested, currency)} · <span className={profit >= 0 ? 'profit' : 'loss'}>{signed(profit)} {percent(profit, selected.invested)}</span>
            </span>
          </div>
          <svg
            className="portfolio-chart-plot"
            viewBox={`0 0 ${width} ${height}`}
            preserveAspectRatio="none"
            onPointerDown={event => { event.currentTarget.setPointerCapture(event.pointerId); pick(event) }}
            onPointerMove={pick}
            onPointerLeave={event => { if (event.pointerType === 'mouse') setActive(null) }}
          >
            <path className="portfolio-chart-area" d={`${line(p => p.value)}L${x(points.length - 1)},${height}L${x(0)},${height}Z`} />
            <path className="portfolio-chart-invested" d={line(p => p.invested)} vectorEffect="non-scaling-stroke" />
            <path className="portfolio-chart-value" d={line(p => p.value)} vectorEffect="non-scaling-stroke" />
            {active !== null && <line className="portfolio-chart-cursor" x1={x(active)} x2={x(active)} y1={0} y2={height} vectorEffect="non-scaling-stroke" />}
          </svg>
          <div className="portfolio-chart-axis hint">
            <span>{day(first.date).toLocaleDateString('ru-RU')}</span>
            <span>— стоимость · - - вложено</span>
            <span>{day(points[points.length - 1].date).toLocaleDateString('ru-RU')}</span>
          </div>
        </>
      )}
      <div className="segmented portfolio-chart-ranges">
        {ranges.map(item => <button key={item.days} className={range === item.days ? 'active' : ''} onClick={() => setRange(item.days)}>{item.title}</button>)}
      </div>
    </section>
  )
}
