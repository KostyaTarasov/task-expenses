import { useEffect, useMemo, useState, type PointerEvent } from 'react'
import { chartDay } from './date'
import { hapticSelection } from './telegram'
import { chartKeyboardIndex } from './chartKeyboard'

export type Range = 7 | 30 | 365 | 0

const ranges: { days: Range; title: string }[] = [
  { days: 7, title: '1Н' },
  { days: 30, title: '1М' },
  { days: 365, title: '1Г' },
  { days: 0, title: 'ВСЕ' },
]
const width = 600
const height = 220
const maxBars = 40

export const periodTitles: Record<Range, string> = { 7: 'за неделю', 30: 'за месяц', 365: 'за год', 0: 'за всё время' }

export function Badge({ part, whole }: { part: number; whole: number }) {
  if (!whole) return null
  return <span className={`chart-badge ${part >= 0 ? 'profit' : 'loss'}`}>{part >= 0 ? '↑' : '↓'}{Math.abs((part / whole) * 100).toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}%</span>
}

export function useRange<T>(points: T[] | undefined, bars: boolean) {
  const [range, setRange] = useState<Range>(30)
  const [active, setActive] = useState<number | null>(null)
  const shown = useMemo(() => {
    const all = points ?? []
    const period = range ? all.slice(-range) : all
    if (!bars || period.length <= maxBars) return period
    const size = Math.ceil(period.length / maxBars)
    const buckets: T[] = []
    for (let end = period.length; end > 0; end -= size) buckets.unshift(period[end - 1])
    return buckets
  }, [points, range, bars])
  useEffect(() => setActive(null), [shown])
  return { range, setRange, shown, active, setActive, selected: shown[active ?? shown.length - 1] }
}

export function RangeSwitch({ range, onChange }: { range: Range; onChange: (range: Range) => void }) {
  return (
    <div className="segmented chart-ranges">
      {ranges.map(item => <button key={item.days} className={range === item.days ? 'active' : ''} onClick={() => onChange(item.days)}>{item.title}</button>)}
    </div>
  )
}

type Series = { values: number[]; className: string; bars?: boolean; area?: boolean; dot?: boolean }

export function Plot({ series, active, onActive, legend, dates, pointDescription }: { series: Series[]; active: number | null; onActive: (index: number | null) => void; legend: string; dates: string[]; pointDescription: (index: number) => string }) {
  const count = dates.length
  const bars = series.some(item => item.bars)
  const all = series.flatMap(item => item.values)
  const low = bars ? Math.min(0, ...all) : Math.min(...all)
  const high = bars ? Math.max(0, ...all) : Math.max(...all)
  const slot = width / Math.max(count, 1)
  const x = (i: number) => (bars ? i * slot + slot / 2 : count < 2 ? width / 2 : (i / (count - 1)) * width)
  const y = (v: number) => height - 6 - ((v - low) / (high - low || 1)) * (height - 12)
  const bar = Math.max(1, Math.min(slot * 0.7, 48))
  const line = (values: number[]) => values.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join('')
  const pick = (event: PointerEvent<SVGSVGElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const ratio = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
    const index = bars ? Math.min(count - 1, Math.floor(ratio * count)) : Math.round(ratio * (count - 1))
    if (index !== active) hapticSelection()
    onActive(index)
  }
  const moveByKeyboard = (key: string) => {
    const next = chartKeyboardIndex(active ?? count - 1, count, key)
    if (next === null) return
    onActive(next)
    if (next !== active) hapticSelection()
  }
  const dotted = series.find(item => item.dot)
  const point = active ?? count - 1
  const left = (x(point) / width) * 100
  const top = dotted ? (y(dotted.values[point]) / height) * 100 : 0
  const showDate = !!dotted || bars
  return (
    <>
      <div className="chart-frame">
        <svg
          className="chart-plot"
          viewBox={`0 0 ${width} ${height}`}
          preserveAspectRatio="none"
          role={count ? 'slider' : undefined}
          aria-label={count ? `График: ${legend}` : undefined}
          aria-valuemin={count ? 1 : undefined}
          aria-valuemax={count || undefined}
          aria-valuenow={count ? point + 1 : undefined}
          aria-valuetext={count ? pointDescription(point) : undefined}
          tabIndex={count ? 0 : undefined}
          onKeyDown={event => {
            const next = chartKeyboardIndex(active ?? count - 1, count, event.key)
            if (next === null) return
            event.preventDefault()
            moveByKeyboard(event.key)
          }}
          onPointerDown={event => { event.currentTarget.setPointerCapture(event.pointerId); pick(event) }}
          onPointerMove={pick}
          onPointerLeave={event => { if (event.pointerType === 'mouse') onActive(null) }}
        >
          {low < 0 && high > 0 && <line className="chart-zero" x1="0" y1={y(0).toFixed(1)} x2={width} y2={y(0).toFixed(1)} vectorEffect="non-scaling-stroke" />}
          {series.filter(item => item.area).map(item => <path key={`${item.className}-area`} className="chart-area" d={`${line(item.values)}L${x(count - 1)},${height}L${x(0)},${height}Z`} />)}
          {series.filter(item => item.bars).flatMap(item => item.values.map((v, i) => (
            <rect
              key={`${item.className}-${i}`}
              className={`${item.className}${v < 0 ? ' negative' : ''}${active !== null && active !== i ? ' dim' : ''}`}
              x={x(i) - bar / 2}
              y={Math.min(y(v), y(0))}
              width={bar}
              height={Math.max(1, Math.abs(y(0) - y(v)))}
            />
          )))}
          {series.filter(item => !item.bars).map(item => <path key={item.className} className={item.className} d={line(item.values)} vectorEffect="non-scaling-stroke" />)}
        </svg>
        {showDate && count > 0 && (
          <>
            {dotted && <span className="chart-dot" style={{ left: `${left}%`, top: `${top}%` }} />}
            <span className={`chart-dot-date${!dotted || top < 20 ? ' below' : ''}`} style={{ left: `${Math.min(85, Math.max(15, left))}%`, top: `${top}%` }}>
              {chartDay(dates[point]).toLocaleDateString('ru-RU', { day: 'numeric', month: 'short', year: 'numeric' })}
            </span>
          </>
        )}
      </div>
      <div className="chart-axis hint">
        <span>{count ? chartDay(dates[0]).toLocaleDateString('ru-RU') : ''}</span>
        <span>{legend}</span>
        <span>{count ? chartDay(dates[count - 1]).toLocaleDateString('ru-RU') : ''}</span>
      </div>
    </>
  )
}
