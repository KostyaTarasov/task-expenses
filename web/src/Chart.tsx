import { locale, t } from './i18n.ts'
import { useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { chartDay } from './date'
import { hapticSelection } from './telegram'
import { chartKeyboardIndex } from './chartKeyboard'
import { markerPopoverStyle } from './chartMarkers'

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
  return <span className={`chart-badge ${part >= 0 ? 'profit' : 'loss'}`}>{part >= 0 ? '↑' : '↓'}{Math.abs((part / whole) * 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 })}%</span>
}

export function useRange<T>(points: T[] | undefined, bars: boolean) {
  const [range, setRange] = useState<Range>(30)
  const [active, setActive] = useState<number | null>(null)
  const { shown, bucketStart } = useMemo(() => {
    const all = points ?? []
    const period = range ? all.slice(-range) : all
    if (!bars || period.length <= maxBars) return { shown: period, bucketStart: undefined }
    const size = Math.ceil(period.length / maxBars)
    const buckets: T[] = []
    for (let end = period.length; end > 0; end -= size) buckets.unshift(period[end - 1])
    return { shown: buckets, bucketStart: period[0] }
  }, [points, range, bars])
  useEffect(() => setActive(null), [shown])
  return { range, setRange, shown, bucketStart, active, setActive, selected: shown[active ?? shown.length - 1] }
}

export function RangeSwitch({ range, onChange }: { range: Range; onChange: (range: Range) => void }) {
  return (
    <div className="segmented chart-ranges">
      {ranges.map(item => <button key={item.days} className={range === item.days ? 'active' : ''} onClick={() => onChange(item.days)}>{t(item.title)}</button>)}
    </div>
  )
}

type Series = { values: number[]; className: string; bars?: boolean; area?: boolean; dot?: boolean }

export type PlotMarker = { id: string; index: number; kind: 'buy' | 'sell'; label: string; active?: boolean; popover?: ReactNode; count?: number }

export function Plot({
  series,
  active,
  onActive,
  legend,
  dates,
  pointDescription,
  markers,
  onMarkerClick,
  markerSelected,
}: {
  series: Series[]
  active: number | null
  onActive: (index: number | null) => void
  legend: string
  dates: string[]
  pointDescription: (index: number) => string
  markers?: PlotMarker[]
  onMarkerClick?: (marker: PlotMarker) => void
  markerSelected?: boolean
}) {
  const plotRef = useRef<SVGSVGElement>(null)
  const touchingRef = useRef(false)

  useEffect(() => {
    const svg = plotRef.current
    if (!svg) return
    const onTouchStart = () => { touchingRef.current = true }
    const onTouchMove = (event: globalThis.TouchEvent) => { if (touchingRef.current) event.preventDefault() }
    const onTouchEnd = () => { touchingRef.current = false }
    svg.addEventListener('touchstart', onTouchStart, { passive: true })
    svg.addEventListener('touchmove', onTouchMove, { passive: false })
    svg.addEventListener('touchend', onTouchEnd)
    svg.addEventListener('touchcancel', onTouchEnd)
    window.addEventListener('touchend', onTouchEnd)
    window.addEventListener('touchcancel', onTouchEnd)
    return () => {
      touchingRef.current = false
      svg.removeEventListener('touchstart', onTouchStart)
      svg.removeEventListener('touchmove', onTouchMove)
      svg.removeEventListener('touchend', onTouchEnd)
      svg.removeEventListener('touchcancel', onTouchEnd)
      window.removeEventListener('touchend', onTouchEnd)
      window.removeEventListener('touchcancel', onTouchEnd)
    }
  }, [])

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

  const markersByIndex = new Map<number, PlotMarker[]>()
  for (const marker of markers ?? []) {
    if (marker.index < 0 || marker.index >= count) continue
    const group = markersByIndex.get(marker.index)
    if (group) group.push(marker)
    else markersByIndex.set(marker.index, [marker])
  }

  const markerGroups = [...markersByIndex.entries()].map(([index, group]) => {
    const markerLeft = Math.min(97, Math.max(3, (x(index) / width) * 100))
    const pointTop = dotted ? (y(dotted.values[index]) / height) * 100 : 50
    const above = !bars && pointTop > (group.length > 1 ? 70 : 80)
    const positionClass = bars ? 'is-bars' : above ? 'is-above' : 'is-below'
    const style = bars ? { left: `${markerLeft}%` } : { left: `${markerLeft}%`, top: `${pointTop}%` }
    return { index, group, markerLeft, pointTop, above, positionClass, style }
  })

  let activePopover: { marker: PlotMarker; style: ReturnType<typeof markerPopoverStyle> } | undefined
  for (const item of markerGroups) {
    const groupIndex = item.group.findIndex(marker => marker.active && marker.popover)
    if (groupIndex >= 0) {
      activePopover = {
        marker: item.group[groupIndex],
        style: markerPopoverStyle({
          bars,
          leftPct: item.markerLeft,
          pointTopPct: item.pointTop,
          above: item.above,
          groupIndex,
          groupSize: item.group.length,
        }),
      }
      break
    }
  }

  const activeMarkers = markersByIndex.get(point) ?? []
  const dateBelow = !dotted || top < 20
  const activeMarkersAbove = !bars && !!dotted && activeMarkers.length > 0 && top > (activeMarkers.length > 1 ? 70 : 80)
  const activeMarkersBelow = !bars && !!dotted && activeMarkers.length > 0 && !activeMarkersAbove
  const dateOffset = dateBelow && activeMarkersBelow
    ? `translate(-50%, ${12 + activeMarkers.length * 20}px)`
    : !dateBelow && activeMarkersAbove
      ? `translate(-50%, calc(-100% - ${12 + activeMarkers.length * 20}px))`
      : undefined

  return (
    <>
      <div className="chart-frame">
        <svg
          ref={plotRef}
          className="chart-plot"
          viewBox={`0 0 ${width} ${height}`}
          preserveAspectRatio="none"
          role={count ? 'slider' : undefined}
          aria-label={count ? t('График: {legend}', { legend }) : undefined}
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
          onPointerMove={event => {
            if (markerSelected && event.pointerType === 'mouse' && event.buttons === 0) return
            pick(event)
          }}
          onPointerLeave={event => {
            if (markerSelected) return
            if (event.pointerType === 'mouse') onActive(null)
          }}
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
            {!activePopover && (
              <span
                className={`chart-dot-date${dateBelow ? ' below' : ''}`}
                style={{ left: `${Math.min(85, Math.max(15, left))}%`, top: `${top}%`, ...(dateOffset ? { transform: dateOffset } : {}) }}
              >
                {chartDay(dates[point]).toLocaleDateString(locale(), { day: 'numeric', month: 'short', year: 'numeric' })}
              </span>
            )}
          </>
        )}
        {markerGroups.map(({ index, group, positionClass, style }) => (
          <div key={index} className={`chart-markers ${positionClass}`} style={style}>
            {group.map(marker => (
              <button
                key={marker.id}
                type="button"
                className={`chart-marker ${marker.kind}${marker.active ? ' active' : ''}`}
                aria-label={marker.label}
                aria-pressed={marker.active}
                onClick={() => onMarkerClick?.(marker)}
              >
                {marker.kind === 'buy' ? 'B' : 'S'}{marker.count && marker.count > 1 ? `×${marker.count}` : ''}
              </button>
            ))}
          </div>
        ))}
        {activePopover && (
          <div
            className={`chart-marker-popover ${activePopover.marker.kind}`}
            role="status"
            style={activePopover.style}
            onPointerDown={event => event.stopPropagation()}
            onClick={() => onMarkerClick?.(activePopover.marker)}
          >
            {activePopover.marker.popover}
          </div>
        )}
      </div>
      <div className="chart-axis hint">
        <span>{count ? chartDay(dates[0]).toLocaleDateString(locale()) : ''}</span>
        <span>{legend}</span>
        <span>{count ? chartDay(dates[count - 1]).toLocaleDateString(locale()) : ''}</span>
      </div>
    </>
  )
}
