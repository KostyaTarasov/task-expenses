import { useCallback, useEffect, useRef, useState, type CSSProperties, type PointerEvent } from 'react'
import { primaryTabs, type PrimaryTab, type Tab } from './navigation'
import { hapticSelection } from './telegram'
import { t } from './i18n.ts'

const paths = {
  operations: 'M4 7h16m-4-4 4 4-4 4M20 17H4m4-4-4 4 4 4',
  finances: 'M20 7V5a2 2 0 0 0-2-2H6a3 3 0 0 0 0 6h14v12H6a3 3 0 0 1-3-3V6m17 7h-4v4h4m-3-2h.01',
  investments: 'M3 17 9 11l4 4 8-10m-6 0h6v6M3 21h18',
  settlements: 'M16 10a6 6 0 0 1-6 6H6l-4 3V9a6 6 0 0 1 6-6h2a6 6 0 0 1 6 6v1Zm3-3a6 6 0 0 1 3 5v10l-4-3h-3a6 6 0 0 1-4-1',
  debts: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2m20 0v-2a4 4 0 0 0-3-3.87M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8m8-7.87a4 4 0 0 1 0 7.75',
  receipts: 'M5 3h14v18l-3-2-4 2-4-2-3 2V3Zm4 5h6m-6 4h6',
  credits: 'M3 5h18v14H3V5Zm0 5h18M7 15h4',
  feedback: 'M9 18h6m-5 3h4M8 14a6 6 0 1 1 8 0c-1 1-1 2-1 2H9s0-1-1-2Z',
  expenses: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18ZM8 12h8',
  incomes: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18ZM8 12h8m-4-4v8',
  limits: 'M3 17a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v2a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Zm7-9h-4a1 1 0 0 0-1 1v4a1 1 0 0 0 1 1h4a1 1 0 0 0 1-1v-4a1 1 0 0 0-1-1Zm6 4h-4a1 1 0 0 0-1 1v4a1 1 0 0 0 1 1h4a1 1 0 0 0 1-1v-4a1 1 0 0 0-1-1Z',
  more: 'M4 12h.01M12 12h.01M20 12h.01',
  refresh: 'M20 11a8 8 0 1 0-2.34 6.66M20 4v7h-7',
} as const

const filledPaths: Partial<Record<keyof typeof paths, string>> = {
  operations: 'M15.12 2.12a1.25 1.25 0 0 1 1.76 0l4 4a1.25 1.25 0 0 1 0 1.76l-4 4a1.25 1.25 0 0 1-1.76-1.76l1.86-1.87H4a1.25 1.25 0 0 1 0-2.5h12.98l-1.86-1.87a1.25 1.25 0 0 1 0-1.76ZM8.88 12.12a1.25 1.25 0 0 1 0 1.76l-1.86 1.87H20a1.25 1.25 0 0 1 0 2.5H7.02l1.86 1.87a1.25 1.25 0 0 1-1.76 1.76l-4-4a1.25 1.25 0 0 1 0-1.76l4-4a1.25 1.25 0 0 1 1.76 0Z',
  finances: 'M5 3a3 3 0 0 0-3 3v12a3 3 0 0 0 3 3h15a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2H5a1 1 0 1 1 0-2h14V4a1 1 0 0 0-1-1H5Zm11 9a2 2 0 0 0 0 4h4v-4h-4Zm0 1a1 1 0 1 1 0 2 1 1 0 0 1 0-2Z',
  settlements: 'M8 2a7 7 0 0 0-7 7v11a1 1 0 0 0 1.6.8L6.33 18H10a7 7 0 0 0 7-7V9a7 7 0 0 0-7-7H8Zm11 5.3V11a9 9 0 0 1-7.22 8.82A6.97 6.97 0 0 0 16 21h2.67l2.73 1.8A1 1 0 0 0 23 22v-9a7 7 0 0 0-4-6.3Z',
}

export function NavigationIcon({ name, filled = false }: { name: keyof typeof paths; filled?: boolean }) {
  const solid = filled ? filledPaths[name] : undefined
  return <svg viewBox="0 0 24 24" fill={solid ? 'currentColor' : 'none'} stroke={solid ? 'none' : 'currentColor'} strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={solid ?? paths[name]} fillRule="evenodd" /></svg>
}

type NavigationGesture = {
  pointer: number
  bounds: DOMRect
  centers: number[]
  startX: number
  startY: number
  x: number
  y: number
  index: number
  dragging: boolean
}

export function BottomNavigation({ tab, onSelect }: { tab: Tab; onSelect: (tab: PrimaryTab) => void }) {
  const nav = useRef<HTMLElement>(null)
  const gesture = useRef<NavigationGesture | null>(null)
  const holdTimer = useRef<ReturnType<typeof setTimeout>>()
  const suppressClick = useRef(false)
  const [preview, setPreview] = useState<number | null>(null)
  const index = primaryTabs.findIndex(item => item.id === tab)

  const stopGesture = useCallback(() => {
    clearTimeout(holdTimer.current)
    const current = gesture.current
    gesture.current = null
    setPreview(null)
    if (current && nav.current?.hasPointerCapture(current.pointer)) nav.current.releasePointerCapture(current.pointer)
  }, [])

  useEffect(() => {
    const cancel = () => {
      if (gesture.current) suppressClick.current = true
      stopGesture()
    }
    window.addEventListener('blur', cancel)
    window.addEventListener('resize', cancel)
    document.addEventListener('visibilitychange', cancel)
    return () => {
      window.removeEventListener('blur', cancel)
      window.removeEventListener('resize', cancel)
      document.removeEventListener('visibilitychange', cancel)
      stopGesture()
    }
  }, [stopGesture])

  useEffect(stopGesture, [tab, stopGesture])

  function moveBubble(current: NavigationGesture) {
    const first = current.centers[0]
    const last = current.centers[current.centers.length - 1]
    const x = Math.max(first, Math.min(last, current.x - current.bounds.left))
    const next = current.centers.reduce((best, center, candidate) => Math.abs(center - x) < Math.abs(current.centers[best] - x) ? candidate : best, 0)
    const stretch = 1 + Math.min(Math.abs(x - current.centers[next]) / (current.centers[1] - first), .5) * .24
    const y = Math.max(-5, Math.min(5, (current.y - current.bounds.top - current.bounds.height / 2) * .14))
    nav.current?.style.setProperty('--bubble-x', `${x}px`)
    nav.current?.style.setProperty('--bubble-y', `${y}px`)
    nav.current?.style.setProperty('--bubble-stretch', String(stretch))
    if (current.index !== next) {
      current.index = next
      if (current.dragging) {
        setPreview(next)
        hapticSelection()
      }
    }
  }

  function startDragging(current: NavigationGesture) {
    if (gesture.current !== current || current.dragging) return
    clearTimeout(holdTimer.current)
    current.dragging = true
    moveBubble(current)
    setPreview(current.index)
    hapticSelection()
  }

  function pointerDown(event: PointerEvent<HTMLElement>) {
    if (!event.isPrimary || event.button !== 0 || gesture.current) return
    suppressClick.current = false
    const bounds = event.currentTarget.getBoundingClientRect()
    const centers = Array.from(event.currentTarget.querySelectorAll('button'), button => {
      const rect = button.getBoundingClientRect()
      return rect.left + rect.width / 2 - bounds.left
    })
    const current: NavigationGesture = {
      pointer: event.pointerId, bounds, centers, startX: event.clientX, startY: event.clientY,
      x: event.clientX, y: event.clientY, index: 0, dragging: false,
    }
    gesture.current = current
    moveBubble(current)
    event.currentTarget.setPointerCapture(event.pointerId)
    holdTimer.current = setTimeout(() => startDragging(current), 180)
  }

  function pointerMove(event: PointerEvent<HTMLElement>) {
    const current = gesture.current
    if (!current || current.pointer !== event.pointerId) return
    current.x = event.clientX
    current.y = event.clientY
    if (Math.hypot(current.x - current.startX, current.y - current.startY) >= 7) startDragging(current)
    if (current.dragging) moveBubble(current)
  }

  function pointerUp(event: PointerEvent<HTMLElement>) {
    const current = gesture.current
    if (!current || current.pointer !== event.pointerId) return
    current.x = event.clientX
    current.y = event.clientY
    moveBubble(current)
    const { left, right, top, bottom } = current.bounds
    const inside = current.x >= left - 24 && current.x <= right + 24 && current.y >= top - 32 && current.y <= bottom + 24
    suppressClick.current = true
    stopGesture()
    if (inside) onSelect(primaryTabs[current.index].id)
  }

  return (
    <nav ref={nav} className="bottom-nav" aria-label={t('Основные разделы')} data-active={preview !== null || index >= 0} data-dragging={preview !== null} style={{ '--nav-index': preview ?? Math.max(index, 0), '--nav-count': primaryTabs.length } as CSSProperties}
      onPointerDown={pointerDown} onPointerMove={pointerMove} onPointerUp={pointerUp}
      onPointerCancel={event => {
        if (gesture.current?.pointer !== event.pointerId) return
        suppressClick.current = true
        stopGesture()
      }} onLostPointerCapture={event => {
        if (gesture.current?.pointer === event.pointerId) stopGesture()
      }}
      onKeyDown={event => {
        if (event.key === 'Escape' && gesture.current) {
          suppressClick.current = true
          stopGesture()
        }
      }}
      onContextMenu={event => event.preventDefault()}
      onClickCapture={event => {
        if (suppressClick.current && event.detail > 0) {
          event.preventDefault()
          event.stopPropagation()
          suppressClick.current = false
        }
      }}>
      <span className="bottom-nav-indicator" aria-hidden="true" />
      <span className="bottom-nav-bubble" aria-hidden="true" />
      {primaryTabs.map((item, candidate) => (
        <button type="button" key={item.id} className={(preview ?? index) === candidate ? 'active' : ''} aria-current={tab === item.id ? 'page' : undefined} onClick={() => onSelect(item.id)}>
          <NavigationIcon name={item.id} filled={(preview ?? index) === candidate} />
          <span>{t(item.title)}</span>
        </button>
      ))}
    </nav>
  )
}
