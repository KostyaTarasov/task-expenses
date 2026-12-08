import { isZoomed, zoomChartWindow, type ChartWindow } from './chartZoom.ts'

export type ChartZoom = {
  count: number
  window: ChartWindow
  preset?: ChartWindow
  setWindow: (window: ChartWindow) => void
}

type TouchState = { zoom: ChartZoom | undefined; pick: (clientX: number) => void }
type Gesture = {
  window: ChartWindow
  x: number
  y: number
  distance: number
  startedAt: number
  mode: 'waiting' | 'price' | 'drag' | 'scroll' | 'pinch'
}

export function bindChartTouch(svg: SVGSVGElement, state: () => TouchState) {
  let gesture: Gesture | undefined
  let armed: ChartWindow | undefined
  const start = (event: TouchEvent, continued = false) => {
    const current = state().zoom
    const first = event.touches[0], second = event.touches[1]
    if (!current || !first) return
    if (second || continued || armed?.start !== current.window.start || armed?.end !== current.window.end) armed = undefined
    gesture = {
      window: current.window, x: second ? (first.clientX + second.clientX) / 2 : first.clientX,
      y: first.clientY, startedAt: event.timeStamp, mode: second ? 'pinch' : continued ? 'drag' : 'waiting',
      distance: second ? Math.max(1, Math.hypot(second.clientX - first.clientX, second.clientY - first.clientY)) : 0,
    }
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
      gesture.mode = dx < dy ? 'scroll' : armed ? 'price' : 'drag'
      armed = undefined
    }
    if (gesture.mode === 'price') {
      event.preventDefault()
      state().pick(first.clientX)
    } else if (gesture.mode === 'drag' && isZoomed(gesture.window, current.count)) {
      event.preventDefault()
      current.setWindow(zoomChartWindow(current.count, gesture.window, ratio(gesture.x), ratio(first.clientX)))
    }
  }
  const cancel = () => { armed = undefined; gesture = undefined }
  const onEnd = (event: TouchEvent) => {
    if (event.touches.length > 0) {
      start(event, true)
      return
    }
    if (gesture?.mode === 'waiting' && event.timeStamp - gesture.startedAt < 350 && event.changedTouches[0]) {
      armed = gesture.window
      state().pick(event.changedTouches[0].clientX)
    }
    gesture = undefined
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
