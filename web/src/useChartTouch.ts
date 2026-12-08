import { useEffect, useRef, type RefObject } from 'react'
import { isZoomed, zoomChartWindow, type ChartWindow } from './chartZoom'

export type ChartZoom = {
  count: number
  window: ChartWindow
  setWindow: (window: ChartWindow) => void
}

type Gesture = { window: ChartWindow; x: number; y: number; distance?: number; moved: boolean }

export function useChartTouch(ref: RefObject<SVGSVGElement>, zoom: ChartZoom | undefined, pick: (clientX: number) => void) {
  const latest = useRef({ zoom, pick })
  latest.current = { zoom, pick }
  const enabled = !!zoom
  useEffect(() => {
    const svg = ref.current
    if (!svg || !enabled) return
    let gesture: Gesture | undefined
    const start = (event: TouchEvent, moved = false) => {
      const current = latest.current.zoom
      const first = event.touches[0], second = event.touches[1]
      if (!current || !first) return
      gesture = {
        window: current.window, x: second ? (first.clientX + second.clientX) / 2 : first.clientX,
        y: first.clientY, moved: moved || !!second,
        distance: second ? Math.max(1, Math.hypot(second.clientX - first.clientX, second.clientY - first.clientY)) : undefined,
      }
    }
    const onStart = (event: TouchEvent) => start(event)
    const onMove = (event: TouchEvent) => {
      const current = latest.current.zoom
      const first = event.touches[0], second = event.touches[1]
      if (!current || !first || !gesture || !event.cancelable) return
      const rect = svg.getBoundingClientRect()
      if (rect.width <= 0) return
      const ratio = (x: number) => (x - rect.left) / rect.width
      if (second && gesture.distance && current.count > 2) {
        event.preventDefault()
        const distance = Math.max(1, Math.hypot(second.clientX - first.clientX, second.clientY - first.clientY))
        current.setWindow(zoomChartWindow(current.count, gesture.window, ratio(gesture.x),
          ratio((first.clientX + second.clientX) / 2), distance / gesture.distance))
        return
      }
      if (second || gesture.distance) return
      const dx = first.clientX - gesture.x, dy = first.clientY - gesture.y
      if (!gesture.moved && (Math.abs(dx) < 6 || Math.abs(dx) < Math.abs(dy))) return
      gesture.moved = true
      event.preventDefault()
      if (isZoomed(gesture.window, current.count)) {
        current.setWindow(zoomChartWindow(current.count, gesture.window, ratio(gesture.x), ratio(first.clientX)))
      } else {
        latest.current.pick(first.clientX)
      }
    }
    const onEnd = (event: TouchEvent) => {
      if (event.touches.length > 0) {
        start(event, true)
        return
      }
      if (gesture && !gesture.moved && event.changedTouches[0]) latest.current.pick(event.changedTouches[0].clientX)
      gesture = undefined
    }
    const cancel = () => { gesture = undefined }
    svg.addEventListener('touchstart', onStart, { passive: true })
    svg.addEventListener('touchmove', onMove, { passive: false })
    svg.addEventListener('touchend', onEnd)
    svg.addEventListener('touchcancel', cancel)
    return () => {
      svg.removeEventListener('touchstart', onStart)
      svg.removeEventListener('touchmove', onMove)
      svg.removeEventListener('touchend', onEnd)
      svg.removeEventListener('touchcancel', cancel)
    }
  }, [enabled, ref])
}
