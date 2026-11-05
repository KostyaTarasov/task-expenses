import { useState } from 'react'
import { WorkspaceToolbar } from './WorkspaceToolbar'
import { useMonthlyBudget } from './useMonthlyBudget'
import { formatMoney } from './Entries'
import type { AssetType } from './types'

export function CapitalMonthlyInvested({ userID, today, revision, assetType }: { userID: string; today: string; revision: number; assetType: AssetType }) {
  const [month, setMonth] = useState(today.slice(0, 7))
  const { budget, loading, error, reload } = useMonthlyBudget(userID, month, revision, today)
  return <section className="capital-monthly" aria-label={`Вложения в ${assetType === 'crypto' ? 'крипту' : 'акции'} за месяц`}>
    <WorkspaceToolbar label="Период и сумма вложений">
      <strong>Вложено за месяц</strong>
      <input className="workspace-month" aria-label="Месяц вложений" type="month" required value={month} onChange={event => event.target.value && setMonth(event.target.value)} />
    </WorkspaceToolbar>
    {loading && !budget && <p role="status">Загрузка…</p>}
    {error && <p className="error">{error} <button className="text" onClick={reload}>Повторить</button></p>}
    {budget?.warning && <p className="error">{budget.warning}</p>}
    {budget && <div className="capital-monthly-value">
      <strong>{formatMoney(assetType === 'crypto' ? budget.invested_in_crypto : budget.invested_in_stocks)}</strong>
    </div>}
  </section>
}
