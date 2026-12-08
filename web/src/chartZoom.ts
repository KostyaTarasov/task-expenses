export type ChartWindow = { start: number; end: number }

export function chartPresetWindow(count: number, days: number): ChartWindow {
  return { start: days ? Math.max(0, count - days) : 0, end: Math.max(0, count - 1) }
}

export const sameChartWindow = (a: ChartWindow, b: ChartWindow) =>
  Math.round(a.start) === Math.round(b.start) && Math.round(a.end) === Math.round(b.end)

export function zoomChartWindow(
  count: number, window: ChartWindow, anchor: number, center: number, scale = 1,
): ChartWindow {
  const last = Math.max(0, count - 1)
  const span = window.end - window.start
  const size = Math.min(last, Math.max(1, span / scale))
  const start = Math.min(last - size, Math.max(0, window.start + span * anchor - size * center))
  return { start, end: start + size }
}

export const isZoomed = (window: ChartWindow, count: number) => window.end - window.start < count - 1
