import { BudgetChart } from './BudgetChart'
import { NavigationIcon } from './BottomNavigation'
import { WorkspaceSection } from './WorkspaceSections'
import { useBudgetTotals } from './useMonthlyBudget'
import { formatMoney } from './Entries'
import type { Period } from './date'
import type { OperationSectionID } from './navigation'

type Props = {
  today: string
  userID: string
  period: Period
  currency: string
  revision: number
  open: boolean
  onToggle: (id: OperationSectionID) => void
}

export function BudgetSection({ today, userID, period, currency, revision, open, onToggle }: Props) {
  const { budget, loading, error } = useBudgetTotals(userID, period.from, period.to, revision, today, currency)
  return <WorkspaceSection group="operations" id="budget" title="Итоги" description={`Доходы минус расходы · ${currency}`} icon={<NavigationIcon name="operations" />} amount={budget ? <span className={budget.saved < 0 ? 'loss' : 'profit'}>{formatMoney(budget.saved, currency)}</span> : undefined} open={open} onToggle={onToggle}>
    {error && <p className="error">{error}</p>}
    {loading && !budget && <p role="status">Загрузка…</p>}
    {budget && <>
      <div className="cards budget-totals" aria-label="Доходы и расходы за выбранный период">
        <div className="card"><span>Получено</span><strong>{formatMoney(budget.income_amount, currency)}</strong></div>
        <div className="card"><span>Потрачено</span><strong>{formatMoney(budget.expense_amount, currency)}</strong></div>
      </div>
      {open && <BudgetChart userID={userID} budget={budget} />}
    </>}
  </WorkspaceSection>
}
