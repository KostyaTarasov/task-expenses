import { useEffect, useState } from 'react'
import { api, downloadMonth } from './api'
import { canShareFile, saveFile } from './download'
import { hapticSelection, inTelegram } from './telegram'
import { useRequestGuard } from './useRequestGuard'
import { periodAt, type Period } from './date'

type Props = {
  period: Period
  onAddToHome?: () => void
}

export function OperationActions({ period, onAddToHome }: Props) {
  const wholeMonth = periodAt('month', period.from)
  const month = period.from === wholeMonth.from && period.to === wholeMonth.to ? period.from.slice(0, 7) : null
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
        if (current()) setHint('Файл отправлен в чат с ботом — открой его там, чтобы сохранить или переслать.')
        return
      }
      if (exportFile?.month === month) {
        const result = await saveFile(exportFile.file)
        if (current() && result === 'shared') setHint('Чтобы оставить файл на устройстве, выбери сохранение в системном меню.')
        return
      }
      const file = await downloadMonth(month)
      if (!current()) return
      if (canShareFile(file)) {
        setExportFile({ month, file })
        setHint('Файл готов. Нажми «Сохранить Excel», затем выбери, куда сохранить файл.')
      } else {
        await saveFile(file)
        if (current()) setHint('Если скачивание не началось, открой панель в Safari или Chrome через меню браузера Telegram и повтори.')
      }
    } catch (cause) {
      if (current()) setError(cause instanceof Error ? cause.message : 'Не удалось скачать Excel. Попробуй ещё раз.')
    } finally {
      if (current()) setExporting(false)
    }
  }

  const home = onAddToHome && <button type="button" className="text workspace-secondary-action" onClick={onAddToHome}>На экран «Домой»</button>
  const excel = month && <button type="button" className="text workspace-secondary-action" aria-busy={exporting || undefined} title="Суммы в рублях" disabled={exporting} onClick={() => { hapticSelection(); if (!inTelegram) navigator.vibrate?.(12); void exportMonth() }}>{exporting ? 'Подготовка Excel…' : exportFile?.month === month ? 'Сохранить Excel' : 'Скачать Excel'}</button>
  return <>
    {home && excel ? <details className="workspace-extra">
      <summary>Ещё</summary>
      <div>{excel}{home}</div>
    </details> : excel || home}
    {error && <p className="error workspace-action-status">{error}</p>}
    {hint && <p className="hint workspace-action-status" role="status">{hint}</p>}
  </>
}
