import { useEffect, useMemo, useState, type PointerEvent } from 'react'
import { hapticSelection } from './telegram'

export type Range = 7 | 30 | 365 | 0

const ranges: { days: Range; title: string }[] = [
  { days: 7, title: '1Н' },
  { days: 30, title: '1М' },
  { days: 365, title: '1Г' },
  { days: 0, title: 'Всё' },
]
const width = 600
const height = 220
const maxBars = 40

export const chartDay = (date: string) => {
  const [year, month, dayOfMonth] = date.split('-').map(Number)
  return new Date(year, month - 1, dayOfMonth)
}

export const chartPercent = (part: number, whole: number) =>
  whole ? `${part >= 0 ? '+' : '−'}${Math.abs((part / whole) * 100).toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} %` : ''

export function useRange<T>(points: T[] | undefined) {
  const [range, setRange] = useState<Range>(30)
  const [active, setActive] = useState<number | null>(null)
  const shown = useMemo(() => {
    const all = points ?? []
    const period = range ? all.slice(-range) : all
    if (period.length <= maxBars) return period
    const size = Math.ceil(period.length / maxBars)
    const buckets: T[] = []
    for (let end = period.length; end > 0; end -= size) buckets.unshift(period[end - 1])
    return buckets
  }, [points, range])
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

type Series = { values: number[]; className: string; bars?: boolean }

export function Plot({ series, active, onActive, legend, from, to }: { series: Series[]; active: number | null; onActive: (index: number | null) => void; legend: string; from: string; to: string }) {
  const count = series[0]?.values.length ?? 0
  const all = series.flatMap(item => item.values)
  const low = Math.min(0, ...all)
  const high = Math.max(0, ...all)
  const slot = width / Math.max(count, 1)
  const x = (i: number) => i * slot + slot / 2
  const y = (v: number) => height - 4 - ((v - low) / (high - low || 1)) * (height - 8)
  const bar = Math.max(1, slot * 0.7)
  const line = (values: number[]) => values.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join('')
  const pick = (event: PointerEvent<SVGSVGElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const ratio = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
    const index = Math.min(count - 1, Math.floor(ratio * count))
    if (index !== active) hapticSelection()
    onActive(index)
  }
  return (
    <>
      <svg
        className="chart-plot"
        viewBox={`0 0 ${width} ${height}`}
        preserveAspectRatio="none"
        onPointerDown={event => { event.currentTarget.setPointerCapture(event.pointerId); pick(event) }}
        onPointerMove={pick}
        onPointerLeave={event => { if (event.pointerType === 'mouse') onActive(null) }}
      >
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
      <div className="chart-axis hint">
        <span>{chartDay(from).toLocaleDateString('ru-RU')}</span>
        <span>{legend}</span>
        <span>{chartDay(to).toLocaleDateString('ru-RU')}</span>
      </div>
    </>
  )
}
