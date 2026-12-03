import { t } from './i18n.ts'
import { useEffect, useRef, useState } from 'react'
import { api, downloadMonth } from './api'
import { prepareReceiptPhoto } from './receiptPhotoUpload'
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
  const [uploading, setUploading] = useState(false)
  const [exportFile, setExportFile] = useState<{ month: string; file: File }>()
  const fileInputRef = useRef<HTMLInputElement>(null)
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
        if (current()) setHint(t('Файл отправлен в чат с ботом — открой его там, чтобы сохранить или переслать.'))
        return
      }
      if (exportFile?.month === month) {
        const result = await saveFile(exportFile.file)
        if (current() && result === 'shared') setHint(t('Чтобы оставить файл на устройстве, выбери сохранение в системном меню.'))
        return
      }
      const file = await downloadMonth(month)
      if (!current()) return
      if (canShareFile(file)) {
        setExportFile({ month, file })
        setHint(t('Файл готов. Нажми значок Excel, затем выбери, куда сохранить файл.'))
      } else {
        await saveFile(file)
        if (current()) setHint(t('Если скачивание не началось, открой панель в Safari или Chrome через меню браузера Telegram и повтори.'))
      }
    } catch (cause) {
      if (current()) setError(cause instanceof Error ? cause.message : t('Не удалось скачать Excel. Попробуй ещё раз.'))
    } finally {
      if (current()) setExporting(false)
    }
  }

  const uploadStatementFiles = async (files: FileList | null) => {
    if (!files || files.length === 0 || uploading) return
    setUploading(true)
    setError('')
    setHint('')
    try {
      const photos: Blob[] = []
      for (const file of Array.from(files)) {
        if (!file.type.startsWith('image/')) {
          setError(t('Можно загружать только изображения из галереи.'))
          continue
        }
        photos.push(await prepareReceiptPhoto(file))
      }
      if (photos.length > 0) {
        const controller = new AbortController()
        await api.uploadStatementPhotos(photos, controller.signal)
        setHint(photos.length === 1 ? t('Фото отправлено. Обработка может занять несколько минут; результат появится в чате с ботом.') : t('Отправлено фото: {n}. Обработка может занять несколько минут; результат появится в чате с ботом.', { n: photos.length }))
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось загрузить фото выписки.'))
    } finally {
      setUploading(false)
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const home = onAddToHome && <button type="button" className="workspace-icon-button workspace-home-button" aria-label={t('На экран «Домой»')} title={t('На экран «Домой»')} onClick={onAddToHome}><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m3 10 9-7 9 7M5 9v12h14V9M9 21v-7h6v7" /></svg></button>
  const statement = <button type="button" className={`workspace-icon-button workspace-statement-button${uploading ? ' is-exporting' : ''}`} aria-label={uploading ? t('Скрин истории банка — загрузка') : t('Скрин истории банка')} title={t('Расходы и доходы из истории банка по фото')} disabled={uploading} onClick={() => { hapticSelection(); if (!inTelegram) navigator.vibrate?.(12); fileInputRef.current?.click() }}><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><rect x="3" y="3" width="18" height="18" rx="2" /><circle cx="8.5" cy="8.5" r="1.5" /><path d="M12 19.5v-8m0 0-3 3m3-3 3 3" /></svg><span className="workspace-statement-label">{t('Скрин истории')}<br />{t('банка')}</span></button>
  const excel = month && <button type="button" className={`workspace-excel-button${exporting ? ' is-exporting' : ''}`} aria-label={exporting ? t('Подготовка Excel') : exportFile?.month === month ? t('Сохранить файл Excel') : t('Скачать Excel')} aria-busy={exporting || undefined} title={t('Excel за выбранный месяц; суммы в рублях')} disabled={exporting} onClick={() => { hapticSelection(); if (!inTelegram) navigator.vibrate?.(12); void exportMonth() }}><svg viewBox="0 0 32 32" aria-hidden="true"><path d="M8 2h15l7 7v19a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z" fill="#217346" /><path d="M23 2v7h7" fill="#185c37" /><path d="M18 11h8v3h-8zm0 5h8v3h-8zm0 5h8v3h-8zm0 5h8v2h-8z" fill="#fff" opacity=".9" /><path d="M3 9h15v15H3a2 2 0 0 1-2-2V11a2 2 0 0 1 2-2Z" fill="#185c37" /><path d="m5 13 3 3.5L5 20m5-7 3 7m0-7-3 7" fill="none" stroke="#fff" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" /></svg></button>
  return <>
    {(home || statement || excel) && <div className="workspace-toolbar-actions">{home}{statement}{excel}<input ref={fileInputRef} type="file" accept="image/jpeg,image/png,image/heic,image/heif,image/webp" multiple style={{ display: 'none' }} onChange={event => { void uploadStatementFiles(event.target.files) }} /></div>}
    {error && <p className="error workspace-action-status">{error}</p>}
    {hint && <p className="hint workspace-action-status" role="status">{hint}</p>}
  </>
}
