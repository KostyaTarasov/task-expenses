import { useEffect, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { ModalHeading } from './ModalHeading'
import { handleModalBackdropMouseDown, useModalFocus } from './useModalFocus'

export type Leave = (done: () => void) => void

export function BottomSheet({ title, className, onClose, closable = true, showCloseButton = true, fitVisualViewport = false, children }: { title: string; className: string; onClose: () => void; closable?: boolean; showCloseButton?: boolean; fitVisualViewport?: boolean; children: (leave: Leave) => ReactNode }) {
  const [leaving, setLeaving] = useState<() => void>()
  const leave: Leave = done => {
    if (leaving) return
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) done()
    else setLeaving(() => done)
  }
  const close = () => { if (closable) leave(onClose) }
  const dialog = useModalFocus(true, close)
  const sheet = useRef<HTMLDivElement | null>(null)
  const overlay = useRef<HTMLDivElement | null>(null)
  const drag = useRef<{ id: number; startY: number; y: number; time: number; speed: number; moved: boolean }>()
  const dragged = useRef(false)
  const [scrollable, setScrollable] = useState(false)
  const scrollBody = (panel: HTMLDivElement | null) => panel?.querySelector<HTMLElement>('[data-sheet-scroll]') ?? panel
  const measure = () => {
    const body = scrollBody(sheet.current)
    setScrollable(Boolean(body && body.scrollHeight > body.clientHeight))
  }
  useEffect(measure)
  useEffect(() => {
    window.addEventListener('resize', measure)
    return () => window.removeEventListener('resize', measure)
  }, [])
  useEffect(() => {
    const viewport = window.visualViewport
    const layer = overlay.current
    if (!fitVisualViewport || !viewport || !layer) return
    let frame = 0
    const sync = () => {
      if (viewport.scale !== 1) {
        layer.style.removeProperty('--sheet-viewport-height')
        layer.style.removeProperty('--sheet-viewport-top')
        return
      }
      layer.style.setProperty('--sheet-viewport-height', `${viewport.height}px`)
      layer.style.setProperty('--sheet-viewport-top', `${viewport.offsetTop}px`)
      const field = document.activeElement
      const body = scrollBody(sheet.current)
      if (!(field instanceof HTMLElement) || !field.matches('input, textarea, select') || !body?.contains(field)) return
      const fieldRect = field.getBoundingClientRect()
      const panelRect = body.getBoundingClientRect()
      const above = fieldRect.top - Math.max(viewport.offsetTop, panelRect.top) - 8
      const below = fieldRect.bottom - Math.min(viewport.offsetTop + viewport.height, panelRect.bottom) + 8
      if (above < 0 || below > 0) body.scrollTop += above < 0 ? above : below
    }
    const schedule = () => {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(sync)
    }
    schedule()
    viewport.addEventListener('resize', schedule)
    viewport.addEventListener('scroll', schedule)
    return () => {
      cancelAnimationFrame(frame)
      viewport.removeEventListener('resize', schedule)
      viewport.removeEventListener('scroll', schedule)
    }
  }, [fitVisualViewport])
  const dragStart = (event: PointerEvent<HTMLDivElement>) => {
    const element = sheet.current
    if (leaving || !closable || !element || event.button > 0) return
    if ((event.target as Element).closest('input, select, textarea')) return
    if (scrollable && ((scrollBody(element)?.scrollTop ?? 0) > 0 || !(event.target as Element).closest('.sheet-grabber, .modal-heading'))) return
    drag.current = { id: event.pointerId, startY: event.clientY, y: event.clientY, time: event.timeStamp, speed: 0, moved: false }
  }
  const dragMove = (event: PointerEvent<HTMLDivElement>) => {
    const current = drag.current
    const element = sheet.current
    if (!current || current.id !== event.pointerId || !element?.parentElement) return
    const offset = Math.max(0, event.clientY - current.startY)
    if (!current.moved && offset < 8) return
    if (!current.moved) {
      current.moved = true
      element.setPointerCapture(event.pointerId)
      element.style.transition = 'none'
    }
    current.speed = (event.clientY - current.y) / Math.max(1, event.timeStamp - current.time)
    current.y = event.clientY
    current.time = event.timeStamp
    element.style.transform = `translateY(${offset}px)`
    element.parentElement.style.backgroundColor = `rgb(0 0 0 / ${(0.45 * Math.max(0, 1 - offset / element.offsetHeight)).toFixed(3)})`
  }
  const dragEnd = (event: PointerEvent<HTMLDivElement>) => {
    const current = drag.current
    const element = sheet.current
    drag.current = undefined
    if (!current?.moved || !element?.parentElement) return
    dragged.current = true
    const offset = Math.max(0, event.clientY - current.startY)
    if (event.type === 'pointerup' && (offset > element.offsetHeight / 4 || current.speed > 0.5)) {
      close()
      return
    }
    element.style.transition = 'transform .25s cubic-bezier(.32, .72, 0, 1)'
    element.style.transform = ''
    element.parentElement.style.backgroundColor = ''
  }
  return <div ref={overlay} className={`overlay bottom-sheet${fitVisualViewport ? ' fit-visual-viewport' : ''}${leaving ? ' is-leaving' : ''}`} onMouseDown={event => handleModalBackdropMouseDown(event.target, event.currentTarget, close)}>
    <div className={`modal ${className}${scrollable ? ' is-scrollable' : ''}`} role="dialog" aria-modal="true" aria-label={title} {...dialog} ref={element => { dialog.ref(element); sheet.current = element }}
      onAnimationEnd={event => { if (leaving && event.target === event.currentTarget) leaving() }}
      onPointerDown={dragStart} onPointerMove={dragMove} onPointerUp={dragEnd} onPointerCancel={dragEnd}
      onClickCapture={event => { if (!dragged.current) return; dragged.current = false; event.preventDefault(); event.stopPropagation() }}>
      <span className="sheet-grabber" aria-hidden="true" />
      <ModalHeading title={title} onClose={close} showCloseButton={showCloseButton} />
      {children(leave)}
    </div>
  </div>
}
