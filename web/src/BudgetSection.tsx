import { t } from './i18n.ts'
import { useEffect } from 'react'
import { BudgetChart } from './BudgetChart'
import { NavigationIcon } from './BottomNavigation'
import { SummaryPlaceholder, WorkspaceSection } from './WorkspaceSections'
import { useBudgetTotals } from './useMonthlyBudget'
import { formatMoney } from './format'
import type { Period } from './date'
import type { OperationSectionID } from './navigation'

type Props = {
  today: string
  userID: string
  period: Period
  currency: string
  revision: number
  active: boolean
  open: boolean
  onToggle: (id: OperationSectionID) => void
  summariesVisible: boolean
  isSummarySettled: boolean
  onSummarySettled: (source: string) => void
}

export function BudgetSection({ today, userID, period, currency, revision, active, open, onToggle, summariesVisible, isSummarySettled, onSummarySettled }: Props) {
  const { budget, loading, error } = useBudgetTotals(userID, period.from, period.to, revision, today, currency, active)
  useEffect(() => {
    if (!loading) onSummarySettled('budget')
  }, [loading, onSummarySettled])
  const amount = !summariesVisible || !isSummarySettled
    ? <SummaryPlaceholder />
    : budget ? <span className={budget.saved < 0 ? 'loss' : budget.saved > 0 ? 'profit' : undefined}>{formatMoney(budget.saved, currency)}</span> : '—'
  return <WorkspaceSection group="operations" id="budget" title={t('Итоги')} description={t('По записанным операциям · {currency}', { currency })} icon={<NavigationIcon name="operations" />} amount={amount} open={open} onToggle={onToggle}>
    {error && <p className="error">{error}</p>}
    {loading && !budget && <p role="status">{t('Загрузка…')}</p>}
    {budget && open && <BudgetChart userID={userID} budget={budget} allTime={period.unit === 'all'} />}
  </WorkspaceSection>
}
