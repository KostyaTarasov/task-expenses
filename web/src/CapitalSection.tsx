import type { ReactNode } from 'react'

export type CapitalSectionID = 'accounts' | 'deposits' | 'investments'

type Props = {
  id: CapitalSectionID
  title: string
  description: string
  icon: ReactNode
  amount?: string
  open: boolean
  onToggle: (id: CapitalSectionID) => void
  children: ReactNode
}

export function CapitalSection({ id, title, description, icon, amount, open, onToggle, children }: Props) {
  return <section id={`capital-${id}`} className="workspace-panel capital-section" aria-labelledby={`${id}-title`}>
    <h3 className="capital-section-heading">
      <button type="button" className="capital-section-trigger" id={`${id}-title`} aria-expanded={open} aria-controls={`${id}-content`} onClick={() => onToggle(id)}>
        <span className="workspace-icon">{icon}</span>
        <span className="capital-section-text"><strong>{title}</strong><small>{description}</small></span>
        {amount && <span className="capital-section-amount">{amount}</span>}
        <svg className="capital-chevron" viewBox="0 0 20 20" aria-hidden="true"><path d="m5 7.5 5 5 5-5" /></svg>
      </button>
    </h3>
    <div className="capital-section-body" id={`${id}-content`} hidden={!open}>{children}</div>
  </section>
}
