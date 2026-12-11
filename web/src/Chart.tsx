import { locale, t } from './i18n.ts'
import { useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { chartDay } from './date'
import { hapticSelection } from './telegram'
import { chartKeyboardIndex } from './chartKeyboard'
import { markerPopoverStyle } from './chartMarkers'
import { chartPresetWindow, sameChartWindow, zoomChartWindow, type ChartWindow } from './chartZoom'
import { useChartTouch, type ChartZoom } from './useChartTouch'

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

export function useRange<T>(points: T[] | undefined, bars: boolean, zoomable = false) {
  const [range, setRange] = useState<Range>(30)
  const [active, setActive] = useState<number | null>(null)
  const [view, setView] = useState<{ points: T[] | undefined; range: Range; window: ChartWindow }>()
  const period = useMemo(() => points ?? [], [points])
  const preset = chartPresetWindow(period.length, range)
  const window = view?.points === points && view?.range === range ? view.window : preset
  const start = Math.round(window.start)
  const end = Math.round(window.end)
  const { shown, bucketStart } = useMemo(() => {
    const visible = start === 0 && end === period.length - 1 ? period : period.slice(start, end + 1)
    if (!bars || visible.length <= maxBars) return { shown: visible, bucketStart: undefined }
    const size = Math.ceil(visible.length / maxBars)
    const buckets: T[] = []
    for (let end = visible.length; end > 0; end -= size) buckets.unshift(visible[end - 1])
    return { shown: buckets, bucketStart: visible[0] }
  }, [period, bars, start, end])
  useEffect(() => setActive(null), [shown])
  const zoom: ChartZoom | undefined = zoomable && period.length > 2 ? {
    count: period.length,
    window,
    preset,
    setWindow: next => {
      setActive(null)
      setView({ points, range, window: next })
    },
  } : undefined
  return {
    range, setRange: (next: Range) => { setView(undefined); setActive(null); setRange(next) },
    shown, bucketStart, active, setActive, selected: shown[active ?? shown.length - 1],
    customRange: !sameChartWindow(window, preset),
    zoom,
  }
}

export function RangeSwitch({ range, onChange }: { range: Range | null; onChange: (range: Range) => void }) {
  return (
    <div className="segmented chart-ranges">
      {ranges.map(item => <button key={item.days} className={range === item.days ? 'active' : ''} aria-pressed={range === item.days} onClick={() => onChange(item.days)}>{t(item.title)}</button>)}
    </div>
  )
}

type Series = { values: number[]; className: string; bars?: boolean; area?: boolean; dot?: boolean }

export type PlotMarker = { id: string; index: number; kind: 'buy' | 'sell'; value?: number; label: string; active?: boolean; popover?: ReactNode; count?: number }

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
  zoom,
  legendLines,
  showControls = true,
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
  zoom?: ChartZoom
  legendLines?: [string, string]
  showControls?: boolean
}) {
  const plotRef = useRef<SVGSVGElement>(null)
  const touchingRef = useRef(false)
  const zoomable = !!zoom

  useEffect(() => {
    const svg = plotRef.current
    if (!svg || zoomable) return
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
  }, [zoomable])

  const count = dates.length
  const bars = series.some(item => item.bars)
  const all = series.flatMap(item => item.values)
  for (const marker of markers ?? []) if (marker.value !== undefined) all.push(marker.value)
  const low = bars ? Math.min(0, ...all) : Math.min(...all)
  const high = bars ? Math.max(0, ...all) : Math.max(...all)
  const slot = width / Math.max(count, 1)
  const x = (i: number) => (bars ? i * slot + slot / 2 : count < 2 ? width / 2 : (i / (count - 1)) * width)
  const y = (v: number) => height - 6 - ((v - low) / (high - low || 1)) * (height - 12)
  const bar = Math.max(1, Math.min(slot * 0.7, 48))
  const line = (values: number[]) => values.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join('')
  const pick = (clientX: number) => {
    const rect = plotRef.current?.getBoundingClientRect()
    if (!rect?.width || !count) return
    const ratio = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width))
    const index = bars ? Math.min(count - 1, Math.floor(ratio * count)) : Math.round(ratio * (count - 1))
    if (index !== active) hapticSelection()
    onActive(index)
  }
  useChartTouch(plotRef, zoom, pick)
  const acceptPointer = (event: PointerEvent<SVGSVGElement>) => !zoomable || event.pointerType !== 'touch'
  const canPan = !!zoom && Math.round(zoom.window.end - zoom.window.start) < zoom.count - 1
  const differentWindow = !!zoom && !!zoom.preset && !sameChartWindow(zoom.window, zoom.preset)
  const buttonZoom = (scale: number) => zoom?.setWindow(zoomChartWindow(zoom.count, zoom.window, 0.5, 0.5, scale))
  const buttonPan = (offset: number) => zoom?.setWindow(zoomChartWindow(zoom.count, zoom.window, 0.5, 0.5 + offset))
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

  const markerGroups = [...markersByIndex.entries()].flatMap(([index, items]) => {
    const groups = new Map<number | undefined, PlotMarker[]>()
    for (const marker of items) {
      const group = groups.get(marker.value)
      if (group) group.push(marker)
      else groups.set(marker.value, [marker])
    }
    return [...groups.entries()].map(([value, group]) => {
      const markerLeft = Math.min(97, Math.max(3, (x(index) / width) * 100))
      const pointTop = value !== undefined ? (y(value) / height) * 100 : 50
      const above = pointTop > 60
      const positionClass = bars ? 'is-bars' : 'is-price'
      const style = bars ? { left: `${markerLeft}%` } : { left: `${markerLeft}%`, top: `${pointTop}%` }
      return { group, markerLeft, pointTop, above, positionClass, style }
    })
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

  const dateBelow = !dotted || top < 20

  return (
    <>
      <div className="chart-frame">
        <svg
          ref={plotRef}
          className={zoomable ? "chart-plot zoomable" : "chart-plot"}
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
          onPointerDown={event => { if (acceptPointer(event)) { event.currentTarget.setPointerCapture(event.pointerId); pick(event.clientX) } }}
          onPointerMove={event => {
            if (!acceptPointer(event) || (markerSelected && event.pointerType === 'mouse' && event.buttons === 0)) return
            pick(event.clientX)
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
            {!activePopover && !legendLines && (
              <span
                className={`chart-dot-date${dateBelow ? ' below' : ''}`}
                style={{ left: `${Math.min(85, Math.max(15, left))}%`, top: `${top}%` }}
              >
                {chartDay(dates[point]).toLocaleDateString(locale(), { day: 'numeric', month: 'short', year: 'numeric' })}
              </span>
            )}
          </>
        )}
        {markerGroups.map(({ group, positionClass, style }) => (
          <div key={group[0].id} className={`chart-markers ${positionClass}`} style={style}>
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
      {legendLines && count > 0 ? <>
        <div className="chart-axis chart-date-axis hint">
          {[...new Set(count >= 5 ? [0, Math.floor((count - 1) / 2), count - 1] : [0, count - 1])].map((index, _, ticks) => (
            <time key={index} dateTime={dates[index]}
              style={index > 0 && index < count - 1 ? {left: `${x(index) / width * 100}%`} : undefined}
              className={ticks.length === 1 ? 'axis-only' : index === 0 ? 'axis-start' : index === count - 1 ? 'axis-end' : 'axis-middle'}>
              {chartDay(dates[index]).toLocaleDateString(locale(), {
                day: 'numeric', month: 'short', ...(dates[0].slice(0, 4) !== dates[count - 1].slice(0, 4) ? {year: '2-digit'} : {}),
              })}
            </time>
          ))}
        </div>
        {showControls && <div className="chart-key hint">
          <span className={bars ? 'key-bars' : 'key-price'}>{legendLines[0]}</span>
          <span className="key-average">{legendLines[1]}</span>
        </div>}
      </> : <div className="chart-axis hint">
        <span>{count ? chartDay(dates[0]).toLocaleDateString(locale()) : ''}</span>
        <span>{legend}</span>
        <span>{count ? chartDay(dates[count - 1]).toLocaleDateString(locale()) : ''}</span>
      </div>}
      {zoom && showControls && (
        <div className="chart-zoom-controls">
          {canPan && <>
            <button type="button" className="text" aria-label={t('Раньше')} disabled={zoom.window.start <= 0} onClick={() => buttonPan(0.5)}>←</button>
            <button type="button" className="text" aria-label={t('Позже')} disabled={zoom.window.end >= zoom.count - 1} onClick={() => buttonPan(-0.5)}>→</button>
          </>}
          <button type="button" className="text" aria-label={t('Приблизить график')} disabled={zoom.window.end - zoom.window.start <= 1} onClick={() => buttonZoom(2)}>＋</button>
          <button type="button" className="text" aria-label={t('Отдалить график')} disabled={!canPan} onClick={() => buttonZoom(0.5)}>−</button>
          {differentWindow && <button type="button" className="text" onClick={() => zoom.setWindow(zoom.preset!)}>{t('Сбросить зум')}</button>}
        </div>
      )}
    </>
  )
}
