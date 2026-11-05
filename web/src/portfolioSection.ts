import type { AssetType, Portfolio } from './types'

export function portfolioSection(portfolio: Portfolio | undefined, type: AssetType) {
  const positions = portfolio?.positions.filter(position => position.asset_type === type) ?? []
  const closed = portfolio?.closed.filter(position => position.asset_type === type) ?? []
  const value = positions.every(position => position.value_rub !== null)
    ? positions.reduce((sum, position) => sum + (position.value_rub ?? 0), 0)
    : undefined
  return { positions, closed, value }
}
