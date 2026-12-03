import { t } from './i18n.ts'
import { useEffect, useState } from 'react'
import { receiptImage } from './api'

export function ReceiptPhoto({ id, compact = false }: { id: string; compact?: boolean }) {
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    let created = ''
    setError('')
    setUrl('')
    receiptImage(id, controller.signal).then(blob => {
      if (!blob || controller.signal.aborted) return
      created = URL.createObjectURL(blob)
      setUrl(created)
    }).catch((cause: unknown) => {
      if (controller.signal.aborted) return
      setError(cause instanceof Error ? cause.message : t('Не удалось загрузить фото чека'))
    })
    return () => {
      controller.abort()
      if (created) URL.revokeObjectURL(created)
    }
  }, [id, attempt])
  if (error) return <p className="error" role="alert">{t('Не удалось загрузить фото чека:')} {error} <button type="button" className="text" onClick={() => setAttempt(value => value + 1)}>{t('Повторить')}</button></p>
  if (!url) return null
  const photo = <a href={url} target="_blank" rel="noreferrer" aria-label={t('Открыть фото в полном размере')}><img src={url} alt={t('Фото чека')} loading="lazy" /></a>
  return compact ? <details className="receipt-photo receipt-photo-compact"><summary>{t('Сверить с фото')}</summary>{photo}</details> : <div className="receipt-photo">{photo}</div>
}
