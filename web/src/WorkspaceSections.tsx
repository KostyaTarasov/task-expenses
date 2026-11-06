import { isValidElement, useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react'
import { NavigationIcon } from './BottomNavigation'

type SectionLink<ID extends string> = { id: ID; title: string; icon: ComponentProps<typeof NavigationIcon>['name'] }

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
      document.getElementById(`${group}-${id}`)?.scrollIntoView({ block: 'start', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    })
  }, [group])
  const anchor = useRef<{ id: ID; top: number }>()
  const toggleSection = useCallback((id: ID) => {
    cancelScroll()
    const top = document.getElementById(`${group}-${id}`)?.getBoundingClientRect().top
    anchor.current = top === undefined ? undefined : { id, top }
    setOpenSection(current => current === id ? null : id)
  }, [group, cancelScroll])
  useLayoutEffect(() => {
    const pending = anchor.current
    anchor.current = undefined
    const top = pending && document.getElementById(`${group}-${pending.id}`)?.getBoundingClientRect().top
    if (!pending || top === undefined) return
    if (top !== pending.top) window.scrollBy(0, top - pending.top)
    const section = openSection === pending.id ? document.getElementById(`${group}-${pending.id}`)?.getBoundingClientRect() : undefined
    if (section && (section.top < 0 || section.top > window.innerHeight * 0.4 && section.bottom > window.innerHeight)) reveal(pending.id)
  }, [openSection, group, reveal])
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
  return <section id={sectionID} className="workspace-panel workspace-section" aria-labelledby={`${sectionID}-title`}>
    <h3 className="workspace-section-heading">
      <button type="button" className="workspace-section-trigger" id={`${sectionID}-title`} aria-expanded={open} aria-controls={`${sectionID}-content`} onClick={() => onToggle(id)}>
        <span className="workspace-icon">{icon}</span>
        <span className="workspace-section-text"><strong>{title}</strong><small>{description}</small></span>
        {amount !== undefined && <span className="workspace-section-amount" key={isValidElement(amount) && amount.type === SummaryPlaceholder ? 'pending' : 'value'}>{amount}</span>}
        <svg className="workspace-chevron" viewBox="0 0 20 20" aria-hidden="true"><path d="m5 7.5 5 5 5-5" /></svg>
      </button>
    </h3>
    <div className="workspace-section-body" id={`${sectionID}-content`} hidden={!open}>{children}</div>
  </section>
}

export function SummaryPlaceholder() {
  return <span className="workspace-summary-pending" role="img" aria-label="Загружается" />
}
