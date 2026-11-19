export const primaryTabs = [
  { id: 'operations', title: 'Операции' },
  { id: 'finances', title: 'Капитал' },
  { id: 'settlements', title: 'Долги' },
] as const

export type PrimaryTab = typeof primaryTabs[number]['id']
export type Tab = PrimaryTab | 'feedback'
export const defaultTab: PrimaryTab = 'finances'
export type CapitalSectionID = 'accounts' | 'deposits' | 'crypto' | 'stock'
export type SettlementSectionID = 'debts' | 'receipts' | 'credits'
export type OperationSectionID = 'expenses' | 'incomes' | 'budget' | 'limits'
