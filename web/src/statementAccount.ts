import type { AccountBalance } from './types'

type StatementAccount = Pick<AccountBalance, 'id' | 'currency'>

export function statementAccountID(accounts: StatementAccount[], currency: string, selected?: number | null): number | undefined {
  if (selected != null && accounts.some(account => account.id === selected)) return selected
  if (accounts.length === 1) return accounts[0].id
  const exact = accounts.filter(account => account.currency === currency)
  const equivalent = currency === 'USD' ? 'USDT' : currency === 'USDT' ? 'USD' : null
  const candidates = exact.length || !equivalent ? exact : accounts.filter(account => account.currency === equivalent)
  if (candidates.length) return candidates.length === 1 ? candidates[0].id : undefined
  return accounts.find(account => account.id === 0)?.id
}
