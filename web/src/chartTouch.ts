import { isZoomed, zoomChartWindow, type ChartWindow } from './chartZoom.ts'

export type ChartZoom = {
  count: number
  window: ChartWindow
  setWindow: (window: ChartWindow) => void
}

type TouchState = { zoom: ChartZoom | undefined; pick: (clientX: number) => void }
type Gesture = {
  window: ChartWindow
  x: number
  y: number
  distance: number
  mode: 'waiting' | 'price' | 'drag' | 'scroll' | 'pinch'
}

export function bindChartTouch(svg: SVGSVGElement, state: () => TouchState) {
  let gesture: Gesture | undefined
  let hold: ReturnType<typeof setTimeout> | undefined
  const clearHold = () => clearTimeout(hold)
  const start = (event: TouchEvent, continued = false) => {
    clearHold()
    const current = state().zoom
    const first = event.touches[0], second = event.touches[1]
    if (!current || !first) return
    gesture = {
      window: current.window, x: second ? (first.clientX + second.clientX) / 2 : first.clientX,
      y: first.clientY, mode: second ? 'pinch' : continued ? 'drag' : 'waiting',
      distance: second ? Math.max(1, Math.hypot(second.clientX - first.clientX, second.clientY - first.clientY)) : 0,
    }
    if (gesture.mode === 'waiting') hold = setTimeout(() => {
      if (gesture?.mode !== 'waiting') return
      gesture.mode = 'price'
      state().pick(gesture.x)
    }, 350)
  }
  const onStart = (event: TouchEvent) => start(event)
  const onMove = (event: TouchEvent) => {
    const current = state().zoom
    const first = event.touches[0], second = event.touches[1]
    if (!current || !first || !gesture || !event.cancelable) return
    const rect = svg.getBoundingClientRect()
    if (rect.width <= 0) return
    const ratio = (x: number) => (x - rect.left) / rect.width
    if (second && gesture.mode === 'pinch') {
      event.preventDefault()
      const distance = Math.max(1, Math.hypot(second.clientX - first.clientX, second.clientY - first.clientY))
      current.setWindow(zoomChartWindow(current.count, gesture.window, ratio(gesture.x),
        ratio((first.clientX + second.clientX) / 2), distance / gesture.distance))
      return
    }
    if (second || gesture.mode === 'pinch' || gesture.mode === 'scroll') return
    if (gesture.mode === 'waiting') {
      const dx = Math.abs(first.clientX - gesture.x), dy = Math.abs(first.clientY - gesture.y)
      if (Math.max(dx, dy) < 6) return
      clearHold()
      gesture.mode = dx >= dy ? 'drag' : 'scroll'
    }
    if (gesture.mode === 'price') {
      event.preventDefault()
      state().pick(first.clientX)
    } else if (gesture.mode === 'drag' && isZoomed(gesture.window, current.count)) {
      event.preventDefault()
      current.setWindow(zoomChartWindow(current.count, gesture.window, ratio(gesture.x), ratio(first.clientX)))
    }
  }
  const cancel = () => { clearHold(); gesture = undefined }
  const onEnd = (event: TouchEvent) => {
    if (event.touches.length > 0) {
      start(event, true)
      return
    }
    if (gesture?.mode === 'waiting' && event.changedTouches[0]) state().pick(event.changedTouches[0].clientX)
    cancel()
  }
  const onContext = (event: Event) => { if (gesture) event.preventDefault() }
  svg.addEventListener('touchstart', onStart, { passive: true })
  svg.addEventListener('touchmove', onMove, { passive: false })
  svg.addEventListener('touchend', onEnd)
  svg.addEventListener('touchcancel', cancel)
  svg.addEventListener('contextmenu', onContext)
  return () => {
    cancel()
    svg.removeEventListener('touchstart', onStart)
    svg.removeEventListener('touchmove', onMove)
    svg.removeEventListener('touchend', onEnd)
    svg.removeEventListener('touchcancel', cancel)
    svg.removeEventListener('contextmenu', onContext)
  }
}
