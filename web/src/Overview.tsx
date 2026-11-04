import { useRequestGuard } from './useRequestGuard'
import { useEffect, useState } from 'react'
import { api, downloadMonth } from './api'
import { canShareFile, saveFile } from './download'
import { inTelegram } from './telegram'
import { BudgetChart } from './BudgetChart'
import { WorkspaceActions, WorkspaceToolbar } from './WorkspaceToolbar'
import { formatMoney } from './Entries'
import type { Budget, User } from './types'

type Props = { users: User[]; today: string; onYear: (year: number, userID: string) => void }

function monthRange(month: string) {
  const [year, monthNumber] = month.split('-').map(Number)
  const lastDay = new Date(year, monthNumber, 0).getDate()
  return { from: `${month}-01`, to: `${month}-${String(lastDay).padStart(2, '0')}` }
}

export function Overview({ users, today, onYear }: Props) {
  const [userID, setUserID] = useState('')
  const [month, setMonth] = useState(today.slice(0, 7))
  const [budgetResponse, setBudgetResponse] = useState<{ scope: string; value: Budget }>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [exporting, setExporting] = useState(false)
  const [exportFile, setExportFile] = useState<{ month: string; file: File }>()
  const [exportHint, setExportHint] = useState('')

  useEffect(() => {
    setExportFile(undefined)
    setExportHint('')
  }, [month])

  const exportMonth = async () => {
    setError('')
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
        setExportHint('Файл готов. Нажмите «Сохранить Excel», затем «Сохранить в Файлы» или выберите приложение.')
      } else {
        await saveFile(file)
        setExportHint('Если скачивание не началось, откройте панель в Safari или Chrome через меню браузера Telegram и повторите.')
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось скачать Excel. Попробуйте ещё раз.')
    } finally {
      setExporting(false)
    }
  }

  const budgetScope = userID + ':' + month
  const budget = budgetResponse?.scope === budgetScope ? budgetResponse.value : undefined
  const beginRequest = useRequestGuard(budgetScope)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    const { from, to } = monthRange(month)
    api.budget(userID, from, to)
      .then(response => { if (current()) setBudgetResponse({ scope: budgetScope, value: response }) })
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(() => setMonth(today.slice(0, 7)), [today])
  useEffect(load, [userID, month, today])

  return (
    <section className="workspace overview-workspace" aria-labelledby="page-title" aria-busy={exporting}>
      <WorkspaceToolbar sticky label="Месяц и действия обзора">
        {users.length > 1 && (
          <select className="chip-select" aria-label="Член семьи" value={userID} onChange={event => setUserID(event.target.value)}>
            <option value="">Вся семья</option>
            {users.map(user => (
              <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
            ))}
          </select>
        )}
        <input className="overview-month" aria-label="Месяц бюджета" type="month" required value={month} disabled={exporting} onChange={event => event.target.value && setMonth(event.target.value)} />
        <WorkspaceActions label="Действия обзора">
          <button className="text" onClick={load} disabled={loading}>Обновить</button>
          <button
            className="text"
            title="Таблица за выбранный месяц только с вашими записями"
            disabled={exporting}
            onClick={exportMonth}
          >
            {exporting ? 'Подготовка…' : exportFile?.month === month ? 'Сохранить Excel' : 'Скачать Excel'}
          </button>
          {month.slice(0, 4) >= '2000' && month.slice(0, 4) <= today.slice(0, 4) && <button className="text" onClick={() => onYear(Number(month.slice(0, 4)), userID)}>Итоги {month.slice(0, 4)} года</button>}
        </WorkspaceActions>
      </WorkspaceToolbar>

      {error && <p className="error">{error}</p>}
      {exportHint && <p role="status">{exportHint}</p>}
      {budget?.warning && <p className="error">{budget.warning}</p>}
      {loading && !budget && <p>Загрузка…</p>}
      {budget && (
        <>
          <section className="cards overview-cards" aria-label="Бюджет за выбранный месяц">
            <div className="card">
              <span>Получено</span>
              <strong>{formatMoney(budget.income_amount)}</strong>
            </div>
            <div className="card">
              <span>Потрачено</span>
              <strong>{formatMoney(budget.expense_amount)}</strong>
            </div>
            <div className="card overview-invested">
              <span>Вложено за месяц</span>
              <strong>{formatMoney(budget.invested_in_assets + budget.invested_in_deposits)}</strong>
              <small>
                акции {formatMoney(budget.invested_in_stocks)}, крипта {formatMoney(budget.invested_in_crypto)}, вклады {formatMoney(budget.invested_in_deposits)}
                {budget.assets_sold > 0 && `; продано активов на ${formatMoney(budget.assets_sold)}`}
              </small>
            </div>
          </section>
          <BudgetChart userID={userID} month={month} budget={budget} />
        </>
      )}
    </section>
  )
}
