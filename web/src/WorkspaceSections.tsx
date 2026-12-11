import { t } from './i18n.ts'
import { isValidElement, useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode, type TouchEvent } from 'react'
import { NavigationIcon } from './BottomNavigation'
import { hapticSelection } from './telegram'

type SectionLink<ID extends string> = { id: ID; title: string; icon: ComponentProps<typeof NavigationIcon>['name'] }

const sectionMotion = 220

const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

export function useWorkspaceSections<ID extends string>(group: string, initialSection?: ID) {
  const [openSections, setOpenSections] = useState<ID[]>(() => initialSection ? [initialSection] : [])
  const scrollFrame = useRef<number>()
  const cancelScroll = useCallback(() => {
    if (scrollFrame.current !== undefined) cancelAnimationFrame(scrollFrame.current)
    scrollFrame.current = undefined
  }, [])
  useEffect(() => cancelScroll, [cancelScroll])
  const isOpen = useCallback((id: ID) => openSections.includes(id), [openSections])
  const toggleSection = useCallback((id: ID) => {
    cancelScroll()
    const opening = !openSections.includes(id)
    setOpenSections(current => opening ? [...current, id] : current.filter(item => item !== id))
  }, [openSections, cancelScroll])
  const showSection = useCallback((id: ID) => {
    cancelScroll()
    setOpenSections(current => current.includes(id) ? current : [...current, id])
    scrollFrame.current = requestAnimationFrame(() => {
      scrollFrame.current = undefined
      document.getElementById(`${group}-${id}`)?.scrollIntoView({ block: 'start', behavior: reducedMotion() ? 'auto' : 'smooth' })
    })
  }, [group, cancelScroll])
  return { isOpen, toggleSection, showSection }
}

export function WorkspaceShortcuts<ID extends string>({ group, items, isOpen, onSelect, label }: {
  group: string
  items: readonly SectionLink<ID>[]
  isOpen: (id: ID) => boolean
  onSelect: (id: ID) => void
  label: string
}) {
  const anchor = useRef<HTMLDivElement>(null)
  const nav = useRef<HTMLElement>(null)
  const [visible, setVisible] = useState(false)
  const [active, setActive] = useState<ID | null>(null)
  const [chosen, setChosen] = useState<ID | null>(null)
  const anyOpen = items.some(item => isOpen(item.id))
  const touch = useRef<{ x: number; y: number; time: number }>()
  const select = (id: ID) => {
    hapticSelection()
    setChosen(id)
    onSelect(id)
  }
  const touchStart = (event: TouchEvent<HTMLButtonElement>) => {
    const point = event.touches[0]
    touch.current = { x: point.clientX, y: point.clientY, time: event.timeStamp }
  }
  const touchEnd = (event: TouchEvent<HTMLButtonElement>, id: ID) => {
    const start = touch.current
    touch.current = undefined
    const point = event.changedTouches[0]
    if (!start || Math.hypot(point.clientX - start.x, point.clientY - start.y) > 10 || event.timeStamp - start.time > 600) return
    event.preventDefault()
    select(id)
  }

  useEffect(() => {
    if (!chosen) return
    const release = () => setChosen(null)
    window.addEventListener('touchstart', release, { passive: true })
    window.addEventListener('wheel', release, { passive: true })
    window.addEventListener('keydown', release)
    return () => {
      window.removeEventListener('touchstart', release)
      window.removeEventListener('wheel', release)
      window.removeEventListener('keydown', release)
    }
  }, [chosen])

  useLayoutEffect(() => {
    const slot = anchor.current
    if (!slot || !anyOpen) {
      setVisible(false)
      setActive(null)
      return
    }
    let frame = 0
    const update = () => {
      frame = 0
      const edge = parseFloat(getComputedStyle(slot).top) || 0
      const line = edge + (nav.current?.offsetHeight ?? 0)
      const first = document.getElementById(`${group}-${items[0].id}-title`)?.getBoundingClientRect()
      setVisible(!!first && first.bottom < edge)
      const atBottom = window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 2
      const visibleSections = items.filter(item => {
        const section = document.getElementById(`${group}-${item.id}`)?.getBoundingClientRect()
        return section && (atBottom ? section.top < window.innerHeight : section.top <= line && section.bottom > line)
      })
      setActive(visibleSections[visibleSections.length - 1]?.id ?? null)
    }
    const schedule = () => {
      if (!frame) frame = requestAnimationFrame(update)
    }
    const resize = new ResizeObserver(schedule)
    resize.observe(document.documentElement)
    window.addEventListener('scroll', schedule, { passive: true })
    window.addEventListener('resize', schedule)
    window.visualViewport?.addEventListener('resize', schedule)
    update()
    return () => {
      if (frame) cancelAnimationFrame(frame)
      resize.disconnect()
      window.removeEventListener('scroll', schedule)
      window.removeEventListener('resize', schedule)
      window.visualViewport?.removeEventListener('resize', schedule)
    }
  }, [group, items, anyOpen])

  useLayoutEffect(() => {
    const element = nav.current
    if (!element) return
    if (!visible && element.contains(document.activeElement)) document.getElementById(`${group}-${chosen ?? active ?? items[0].id}-title`)?.focus({ preventScroll: true })
    element.inert = !visible
  }, [group, items, chosen, active, visible])

  return <div className="workspace-shortcuts" ref={anchor}>
    <nav ref={nav} className="workspace-section-nav" data-visible={visible} aria-label={label}>
      {items.map(item => <button type="button" key={item.id} aria-expanded={isOpen(item.id)} aria-controls={`${group}-${item.id}-content`} className={(chosen ?? active) === item.id ? 'active' : ''} onTouchStart={touchStart} onTouchEnd={event => touchEnd(event, item.id)} onClick={() => select(item.id)}><NavigationIcon name={item.icon} /><span>{t(item.title)}</span></button>)}
    </nav>
  </div>
}

type Props<ID extends string> = {
  group: string
  id: ID
  title: string
  description: string
  icon: ReactNode
  amount?: ReactNode
  headerAction?: ReactNode
  open: boolean
  onToggle: (id: ID) => void
  children: ReactNode
}

export function WorkspaceSection<ID extends string>({ group, id, title, description, icon, amount, headerAction, open, onToggle, children }: Props<ID>) {
  const sectionID = `${group}-${id}`
  const body = useRef<HTMLDivElement>(null)
  const [visible, setVisible] = useState(open)
  if (open && !visible) setVisible(true)
  const wasOpen = useRef(open)
  useLayoutEffect(() => {
    const element = body.current
    const changed = wasOpen.current !== open
    wasOpen.current = open
    if (!changed) return
    if (!element || reducedMotion()) {
      setVisible(open)
      return
    }
    const style = getComputedStyle(element)
    const full = { height: `${element.offsetHeight}px`, paddingTop: style.paddingTop, paddingBottom: style.paddingBottom }
    const none = { height: '0px', paddingTop: '0px', paddingBottom: '0px' }
    element.style.overflow = 'hidden'
    const animation = element.animate(open ? [none, full] : [full, none], { duration: sectionMotion, easing: 'cubic-bezier(.2, 0, 0, 1)', fill: open ? 'none' : 'forwards' })
    animation.onfinish = () => {
      if (open) element.style.overflow = ''
      else setVisible(false)
    }
    return () => {
      animation.cancel()
      element.style.overflow = ''
    }
  }, [open])
  const action = open ? headerAction : null
  return <section id={sectionID} className="workspace-panel workspace-section" aria-labelledby={`${sectionID}-title`}>
    <div className={`workspace-section-header${action ? ' has-action' : ''}`}>
      <h3 className="workspace-section-heading">
        <button type="button" className="workspace-section-trigger" id={`${sectionID}-title`} aria-expanded={open} aria-controls={`${sectionID}-content`} onClick={() => onToggle(id)}>
          <span className="workspace-icon">{icon}</span>
          <span className="workspace-section-text"><strong>{title}</strong><small>{description}</small></span>
          {amount !== undefined && <span className="workspace-section-amount" key={isValidElement(amount) && amount.type === SummaryPlaceholder ? 'pending' : 'value'}>{amount}</span>}
          <svg className="workspace-chevron" viewBox="0 0 20 20" aria-hidden="true"><path d="m5 7.5 5 5 5-5" /></svg>
        </button>
      </h3>
      {action}
    </div>
    <div className="workspace-section-body" id={`${sectionID}-content`} hidden={!visible} ref={body}>{children}</div>
  </section>
}

export function SummaryPlaceholder() {
  return <span className="workspace-summary-pending" role="img" aria-label={t('Загружается')} />
}
