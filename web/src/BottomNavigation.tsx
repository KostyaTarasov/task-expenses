import type { CSSProperties } from 'react'
import { primaryTabs, type PrimaryTab, type Tab } from './navigation'

const paths = {
  overview: 'M3 10.5 12 3l9 7.5M5 9v11a1 1 0 0 0 1 1h4v-7h4v7h4a1 1 0 0 0 1-1V9',
  operations: 'M4 7h16m-4-4 4 4-4 4M20 17H4m4-4-4 4 4 4',
  finances: 'M20 7V5a2 2 0 0 0-2-2H6a3 3 0 0 0 0 6h14v12H6a3 3 0 0 1-3-3V6m17 7h-4v4h4m-3-2h.01',
  investments: 'M3 17 9 11l4 4 8-10m-6 0h6v6M3 21h18',
  settlements: 'M16 10a6 6 0 0 1-6 6H6l-4 3V9a6 6 0 0 1 6-6h2a6 6 0 0 1 6 6v1Zm3-3a6 6 0 0 1 3 5v10l-4-3h-3a6 6 0 0 1-4-1',
  debts: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2m20 0v-2a4 4 0 0 0-3-3.87M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8m8-7.87a4 4 0 0 1 0 7.75',
  receipts: 'M5 3h14v18l-3-2-4 2-4-2-3 2V3Zm4 5h6m-6 4h6',
  credits: 'M3 5h18v14H3V5Zm0 5h18M7 15h4',
  feedback: 'M9 18h6m-5 3h4M8 14a6 6 0 1 1 8 0c-1 1-1 2-1 2H9s0-1-1-2Z',
} as const

export function NavigationIcon({ name }: { name: keyof typeof paths }) {
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>
}

export function BottomNavigation({ tab, onSelect }: { tab: Tab; onSelect: (tab: PrimaryTab) => void }) {
  const index = primaryTabs.findIndex(item => item.id === tab)
  return (
    <nav className="bottom-nav" aria-label="Основные разделы" data-active={index >= 0} style={{ '--nav-index': Math.max(index, 0) } as CSSProperties}>
      <span className="bottom-nav-indicator" aria-hidden="true" />
      {primaryTabs.map(item => (
        <button type="button" key={item.id} className={tab === item.id ? 'active' : ''} aria-current={tab === item.id ? 'page' : undefined} onClick={() => onSelect(item.id)}>
          <NavigationIcon name={item.id} />
          <span>{item.title}</span>
        </button>
      ))}
    </nav>
  )
}
