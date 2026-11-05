export const primaryTabs = [
  { id: 'finances', title: 'Капитал' },
  { id: 'operations', title: 'Операции' },
  { id: 'settlements', title: 'Долги' },
] as const

export type PrimaryTab = typeof primaryTabs[number]['id']
export type Tab = PrimaryTab | 'feedback'
export const defaultTab: PrimaryTab = 'operations'
export type CapitalSectionID = 'accounts' | 'deposits' | 'crypto' | 'stock'
export type SettlementSectionID = 'debts' | 'receipts' | 'credits'
export type OperationSectionID = 'expenses' | 'incomes' | 'budget'

export function restoreTab(value: string): PrimaryTab | null {
  if (value === 'accounts' || value === 'investments') return 'finances'
  if (value === 'debts' || value === 'receipts' || value === 'credits') return 'settlements'
  if (value === 'overview' || value === 'calendar') return 'operations'
  if (value === 'expenses' || value === 'incomes' || value === 'year') return 'operations'
  return primaryTabs.find(tab => tab.id === value)?.id ?? null
}
