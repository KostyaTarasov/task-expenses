import type { PortfolioPoint } from './types'

export function portfolioBreakdown(first: PortfolioPoint, selected: PortfolioPoint) {
  const sold = selected.sold - first.sold
  const realized = selected.realized - first.realized
  return {
    bought: selected.invested - first.invested + sold - realized,
    sold,
    realized,
    unrealized: selected.value - selected.invested - (first.value - first.invested),
    profit: selected.value - selected.invested + selected.realized,
    investedSinceStart: selected.invested + selected.sold - selected.realized,
  }
}
