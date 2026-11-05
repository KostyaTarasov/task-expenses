import { useEffect, useRef, type ReactNode } from 'react'
import { NavigationIcon } from './BottomNavigation'

export function WorkspaceToolbar({ children, label, sticky = false }: { children: ReactNode; label: string; sticky?: boolean }) {
  return <div className={`workspace-toolbar${sticky ? ' is-sticky' : ''}`} role="group" aria-label={label}>{children}</div>
}

export function WorkspaceActions({ children, label, busy = false }: { children: ReactNode; label: string; busy?: boolean }) {
  const menu = useRef<HTMLDetailsElement>(null)
  useEffect(() => {
    const outside = (event: PointerEvent) => {
      if (menu.current?.open && event.target instanceof Node && !menu.current.contains(event.target)) menu.current.open = false
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && menu.current?.open) {
        menu.current.open = false
        menu.current.querySelector('summary')?.focus()
      }
    }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', escape)
    return () => {
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('keydown', escape)
    }
  }, [])
  return <details ref={menu} className="workspace-actions" aria-busy={busy || undefined} onClick={event => {
    const button = event.target instanceof Element ? event.target.closest('button') : null
    if (button && !button.disabled && menu.current) menu.current.open = false
  }}>
    <summary aria-label={label} title={label}><NavigationIcon name="more" /></summary>
    <div className="workspace-actions-menu">{children}</div>
  </details>
}
