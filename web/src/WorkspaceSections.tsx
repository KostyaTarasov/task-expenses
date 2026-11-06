import { isValidElement, useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react'
import { NavigationIcon } from './BottomNavigation'

type SectionLink<ID extends string> = { id: ID; title: string; icon: ComponentProps<typeof NavigationIcon>['name'] }

const sectionMotion = 220

const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

export function useWorkspaceSections<ID extends string>(group: string, initialSection: ID | null = null) {
  const [openSection, setOpenSection] = useState<ID | null>(initialSection)
  const scrollFrame = useRef<number>()
  const cancelScroll = useCallback(() => {
    if (scrollFrame.current !== undefined) cancelAnimationFrame(scrollFrame.current)
    scrollFrame.current = undefined
  }, [])
  useEffect(() => cancelScroll, [cancelScroll])
  const reveal = useCallback((id: ID) => {
    scrollFrame.current = requestAnimationFrame(() => {
      scrollFrame.current = undefined
      document.getElementById(`${group}-${id}`)?.scrollIntoView({ block: 'start', behavior: reducedMotion() ? 'auto' : 'smooth' })
    })
  }, [group])
  const current = useRef(openSection)
  current.current = openSection
  const toggleSection = useCallback((id: ID) => {
    cancelScroll()
    const opening = current.current !== id
    const target = document.getElementById(`${group}-${id}`)?.getBoundingClientRect().top
    setOpenSection(opening ? id : null)
    if (target === undefined) return
    const until = performance.now() + sectionMotion + 40
    const follow = () => {
      const section = document.getElementById(`${group}-${id}`)?.getBoundingClientRect()
      if (section && Math.abs(section.top - target) > 0.5) window.scrollBy(0, section.top - target)
      if (performance.now() < until) {
        scrollFrame.current = requestAnimationFrame(follow)
        return
      }
      scrollFrame.current = undefined
      const settled = document.getElementById(`${group}-${id}`)?.getBoundingClientRect()
      if (opening && settled && (settled.top < 0 || settled.top > window.innerHeight * 0.4 && settled.bottom > window.innerHeight)) reveal(id)
    }
    scrollFrame.current = requestAnimationFrame(follow)
  }, [group, cancelScroll, reveal])
  const showSection = useCallback((id: ID) => {
    cancelScroll()
    setOpenSection(id)
    reveal(id)
  }, [cancelScroll, reveal])
  const resetSections = useCallback(() => {
    cancelScroll()
    setOpenSection(null)
  }, [cancelScroll])
  return { openSection, toggleSection, showSection, resetSections }
}

export function WorkspaceShortcuts<ID extends string>({ group, items, selected, onSelect, label }: {
  group: string
  items: readonly SectionLink<ID>[]
  selected: ID | null
  onSelect: (id: ID) => void
  label: string
}) {
  const anchor = useRef<HTMLDivElement>(null)
  const nav = useRef<HTMLElement>(null)
  const [visible, setVisible] = useState(false)
  const targetID = selected

  useLayoutEffect(() => {
    const slot = anchor.current
    const heading = targetID ? document.getElementById(`${group}-${targetID}-title`)?.closest('.workspace-section-heading') : null
    if (!slot || !heading) {
      setVisible(false)
      return
    }
    let observer: IntersectionObserver | undefined
    let edge = NaN
    const refresh = () => {
      const nextEdge = parseFloat(getComputedStyle(slot).top) || 0
      if (nextEdge !== edge) {
        edge = nextEdge
        observer?.disconnect()
        observer = new IntersectionObserver(([entry]) => {
          setVisible(!entry.isIntersecting && entry.boundingClientRect.bottom < edge)
        }, { rootMargin: `${-edge}px 0px 0px 0px`, threshold: 0 })
        observer.observe(heading)
      }
      setVisible(heading.getBoundingClientRect().bottom < edge)
    }
    const resize = new ResizeObserver(refresh)
    resize.observe(heading)
    resize.observe(document.documentElement)
    window.addEventListener('resize', refresh)
    window.visualViewport?.addEventListener('resize', refresh)
    refresh()
    return () => {
      observer?.disconnect()
      resize.disconnect()
      window.removeEventListener('resize', refresh)
      window.visualViewport?.removeEventListener('resize', refresh)
    }
  }, [group, targetID])

  useLayoutEffect(() => {
    const element = nav.current
    if (!element) return
    if (!visible && element.contains(document.activeElement)) document.getElementById(`${group}-${targetID}-title`)?.focus({ preventScroll: true })
    element.inert = !visible
  }, [group, targetID, visible])

  return <div className="workspace-shortcuts" ref={anchor}>
    <nav ref={nav} className="workspace-section-nav" data-visible={visible} aria-label={label}>
      {items.map(item => <button type="button" key={item.id} aria-expanded={selected === item.id} aria-controls={`${group}-${item.id}-content`} className={selected === item.id ? 'active' : ''} onClick={() => onSelect(item.id)}><NavigationIcon name={item.icon} /><span>{item.title}</span></button>)}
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
  open: boolean
  onToggle: (id: ID) => void
  children: ReactNode
}

export function WorkspaceSection<ID extends string>({ group, id, title, description, icon, amount, open, onToggle, children }: Props<ID>) {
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
  return <section id={sectionID} className="workspace-panel workspace-section" aria-labelledby={`${sectionID}-title`}>
    <h3 className="workspace-section-heading">
      <button type="button" className="workspace-section-trigger" id={`${sectionID}-title`} aria-expanded={open} aria-controls={`${sectionID}-content`} onClick={() => onToggle(id)}>
        <span className="workspace-icon">{icon}</span>
        <span className="workspace-section-text"><strong>{title}</strong><small>{description}</small></span>
        {amount !== undefined && <span className="workspace-section-amount" key={isValidElement(amount) && amount.type === SummaryPlaceholder ? 'pending' : 'value'}>{amount}</span>}
        <svg className="workspace-chevron" viewBox="0 0 20 20" aria-hidden="true"><path d="m5 7.5 5 5 5-5" /></svg>
      </button>
    </h3>
    <div className="workspace-section-body" id={`${sectionID}-content`} hidden={!visible} ref={body}>{children}</div>
  </section>
}

export function SummaryPlaceholder() {
  return <span className="workspace-summary-pending" role="img" aria-label="Загружается" />
}
