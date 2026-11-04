export const primaryTabs = [
  { id: 'overview', title: 'Обзор' },
  { id: 'operations', title: 'Операции' },
  { id: 'finances', title: 'Капитал' },
  { id: 'settlements', title: 'Долги' },
] as const

export type PrimaryTab = typeof primaryTabs[number]['id']
export type Tab = PrimaryTab | 'feedback'
export type CapitalSectionID = 'accounts' | 'deposits' | 'investments'
export type SettlementSectionID = 'debts' | 'receipts' | 'credits'

export function restoreTab(value: string): PrimaryTab | null {
  if (value === 'accounts' || value === 'investments') return 'finances'
  if (value === 'debts' || value === 'receipts' || value === 'credits') return 'settlements'
  if (value === 'calendar') return 'overview'
  if (value === 'expenses' || value === 'incomes' || value === 'year') return 'operations'
  return primaryTabs.find(tab => tab.id === value)?.id ?? null
}
