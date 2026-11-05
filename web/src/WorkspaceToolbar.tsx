import type { ReactNode } from 'react'

export function WorkspaceToolbar({ children, label, sticky = false }: { children: ReactNode; label: string; sticky?: boolean }) {
  return <div className={`workspace-toolbar${sticky ? ' is-sticky' : ''}`} role="group" aria-label={label}>{children}</div>
}
