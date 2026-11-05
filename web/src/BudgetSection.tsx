import { useEffect, useState } from 'react'
import { api, downloadMonth } from './api'
import { canShareFile, saveFile } from './download'
import { inTelegram } from './telegram'
import { BudgetChart } from './BudgetChart'
import { NavigationIcon } from './BottomNavigation'
import { WorkspaceSection } from './WorkspaceSections'
import { WorkspaceActions, WorkspaceToolbar } from './WorkspaceToolbar'
import { useMonthlyBudgetTotals } from './useMonthlyBudget'
import { OperationCurrencySelect } from './OperationCurrencySelect'
import { chartDay } from './date'
import { formatMoney } from './Entries'
import type { OperationSectionID } from './navigation'
import type { User } from './types'

type Props = {
  users: User[]
  today: string
  userID: string
  onUserChange: (userID: string) => void
  currency: string
  currencies: string[]
  onCurrencyChange: (currency: string) => void
  revision: number
  open: boolean
  onToggle: (id: OperationSectionID) => void
  onYear: (year: number) => void
  onAddToHome?: () => void
}

export function BudgetSection({ users, today, userID, onUserChange, currency, currencies, onCurrencyChange, revision, open, onToggle, onYear, onAddToHome }: Props) {
  const [month, setMonth] = useState(today.slice(0, 7))
  const { budget, loading, error, reload } = useMonthlyBudgetTotals(userID, month, revision, today, currency)
  const [exporting, setExporting] = useState(false)
  const [exportFile, setExportFile] = useState<{ month: string; file: File }>()
  const [exportHint, setExportHint] = useState('')
  const [exportError, setExportError] = useState('')
  const monthTitle = chartDay(`${month}-01`).toLocaleDateString('ru-RU', { month: 'long', year: 'numeric' })

  useEffect(() => {
    setExportFile(undefined)
    setExportHint('')
    setExportError('')
  }, [month])

  const exportMonth = async () => {
    if (exporting) return
    setExportError('')
    setExporting(true)
    try {
      if (inTelegram) {
        await api.sendMonthToTelegram(month)
        setExportHint('Файл отправлен в чат с ботом — откройте его там, чтобы сохранить или переслать.')
        return
      }
      if (exportFile?.month === month) {
        const result = await saveFile(exportFile.file)
        if (result === 'shared') setExportHint('Чтобы оставить файл на устройстве, выберите сохранение в системном меню.')
        return
      }
      const file = await downloadMonth(month)
      if (canShareFile(file)) {
        setExportFile({ month, file })
        setExportHint('Файл готов. Нажмите «Сохранить мой Excel», затем «Сохранить в Файлы» или выберите приложение.')
      } else {
        await saveFile(file)
        setExportHint('Если скачивание не началось, откройте панель в Safari или Chrome через меню браузера Telegram и повторите.')
      }
    } catch (cause) {
      setExportError(cause instanceof Error ? cause.message : 'Не удалось скачать Excel. Попробуйте ещё раз.')
    } finally {
      setExporting(false)
    }
  }

  return <WorkspaceSection group="operations" id="budget" title="Итоги месяца" description={`Доходы минус расходы · ${currency}`} icon={<NavigationIcon name="operations" />} amount={<span className="workspace-section-summary">{budget && <span className={budget.saved < 0 ? 'loss' : 'profit'}>{formatMoney(budget.saved, currency)}</span>}<span className="workspace-summary-period" title={monthTitle}>{month.split('-').reverse().join('.')}</span></span>} open={open} onToggle={onToggle}>
    <div aria-busy={exporting}>
      <WorkspaceToolbar label="Месяц и действия итогов">
        {users.length > 1 && <select className="chip-select" aria-label="Член семьи" value={userID} onChange={event => onUserChange(event.target.value)}>
          <option value="">Все члены семьи</option>
          {users.map(user => <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>)}
        </select>}
        <input className="workspace-month" aria-label="Месяц итогов" type="month" required value={month} disabled={exporting} onChange={event => event.target.value && setMonth(event.target.value)} />
        {open && <OperationCurrencySelect currency={currency} currencies={currencies} onChange={onCurrencyChange} />}
        <WorkspaceActions label="Действия итогов месяца">
          <button className="text" onClick={reload} disabled={loading}>Обновить</button>
          <button className="text" title="Таблица за выбранный месяц только с вашими записями; суммы в рублях" disabled={exporting} onClick={exportMonth}>{exporting ? 'Подготовка…' : exportFile?.month === month ? 'Сохранить мой Excel' : 'Скачать мой Excel'}</button>
          {month.slice(0, 4) >= '2000' && month.slice(0, 4) <= today.slice(0, 4) && <button className="text" onClick={() => onYear(Number(month.slice(0, 4)))}>Итоги {month.slice(0, 4)} года</button>}
          {onAddToHome && <button className="text" onClick={onAddToHome}>На экран «Домой»</button>}
        </WorkspaceActions>
      </WorkspaceToolbar>
      {(error || exportError) && <p className="error">{error || exportError}</p>}
      {exportHint && <p role="status">{exportHint}</p>}
      {loading && !budget && <p role="status">Загрузка…</p>}
      {budget && <>
        <div className="cards budget-totals" aria-label="Доходы и расходы за выбранный месяц">
          <div className="card"><span>Получено</span><strong>{formatMoney(budget.income_amount, currency)}</strong></div>
          <div className="card"><span>Потрачено</span><strong>{formatMoney(budget.expense_amount, currency)}</strong></div>
        </div>
        {open && <BudgetChart userID={userID} month={month} budget={budget} />}
      </>}
    </div>
  </WorkspaceSection>
}
