import { useEffect, useState } from 'react'
import { api, downloadMonth } from './api'
import { canShareFile, saveFile } from './download'
import { inTelegram } from './telegram'
import { WorkspaceActions } from './WorkspaceToolbar'
import { useRequestGuard } from './useRequestGuard'
import { periodAt, type Period } from './date'

type Props = {
  period: Period
  today: string
  onRefresh: () => void
  onYear: (year: number) => void
  onAddToHome?: () => void
}

export function OperationActions({ period, today, onRefresh, onYear, onAddToHome }: Props) {
  const wholeMonth = periodAt('month', period.from)
  const month = period.from === wholeMonth.from && period.to === wholeMonth.to ? period.from.slice(0, 7) : null
  const year = period.from.slice(0, 4)
  const [exporting, setExporting] = useState(false)
  const [exportFile, setExportFile] = useState<{ month: string; file: File }>()
  const [hint, setHint] = useState('')
  const [error, setError] = useState('')
  const beginExport = useRequestGuard(`${period.from}:${period.to}`)

  useEffect(() => {
    setExporting(false)
    setExportFile(undefined)
    setHint('')
    setError('')
  }, [period.from, period.to])

  const exportMonth = async () => {
    if (!month || exporting) return
    const current = beginExport()
    if (!current()) return
    setError('')
    setHint('')
    setExporting(true)
    try {
      if (inTelegram) {
        await api.sendMonthToTelegram(month)
        if (current()) setHint('Файл отправлен в чат с ботом — откройте его там, чтобы сохранить или переслать.')
        return
      }
      if (exportFile?.month === month) {
        const result = await saveFile(exportFile.file)
        if (current() && result === 'shared') setHint('Чтобы оставить файл на устройстве, выберите сохранение в системном меню.')
        return
      }
      const file = await downloadMonth(month)
      if (!current()) return
      if (canShareFile(file)) {
        setExportFile({ month, file })
        setHint('Файл готов. Нажмите «Сохранить мой Excel», затем «Сохранить в Файлы» или выберите приложение.')
      } else {
        await saveFile(file)
        if (current()) setHint('Если скачивание не началось, откройте панель в Safari или Chrome через меню браузера Telegram и повторите.')
      }
    } catch (cause) {
      if (current()) setError(cause instanceof Error ? cause.message : 'Не удалось скачать Excel. Попробуйте ещё раз.')
    } finally {
      if (current()) setExporting(false)
    }
  }

  return <>
    <WorkspaceActions label="Действия операций" busy={exporting}>
      <button className="text" onClick={onRefresh}>Обновить</button>
      {month && <button className="text" title="Таблица за выбранный месяц только с вашими записями; суммы в рублях" disabled={exporting} onClick={exportMonth}>{exporting ? 'Подготовка…' : exportFile?.month === month ? 'Сохранить мой Excel' : 'Скачать мой Excel'}</button>}
      {period.unit !== 'year' && period.unit !== 'all' && year >= '2000' && year <= today.slice(0, 4) && <button className="text" onClick={() => onYear(Number(year))}>Итоги {year} года</button>}
      {onAddToHome && <button className="text" onClick={onAddToHome}>На экран «Домой»</button>}
    </WorkspaceActions>
    {error && <p className="error workspace-action-status">{error}</p>}
    {hint && <p className="hint workspace-action-status" role="status">{hint}</p>}
  </>
}
