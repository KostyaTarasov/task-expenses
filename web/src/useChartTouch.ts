import { useEffect, useRef, type RefObject } from 'react'
import { bindChartTouch, type ChartZoom } from './chartTouch'

export type { ChartZoom } from './chartTouch'

export function useChartTouch(ref: RefObject<SVGSVGElement>, zoom: ChartZoom | undefined, pick: (clientX: number) => void) {
  const latest = useRef({ zoom, pick })
  latest.current = { zoom, pick }
  const enabled = !!zoom
  useEffect(() => {
    const svg = ref.current
    if (!svg || !enabled) return
    return bindChartTouch(svg, () => latest.current)
  }, [enabled, ref])
}
