import { useEffect, useState } from 'react'
import { receiptImage } from './api'

export function ReceiptPhoto({ id }: { id: string }) {
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    let created = ''
    setError('')
    receiptImage(id, controller.signal).then(blob => {
      if (!blob || controller.signal.aborted) return
      created = URL.createObjectURL(blob)
      setUrl(created)
    }).catch((cause: unknown) => {
      if (controller.signal.aborted) return
      setError(cause instanceof Error ? cause.message : 'Не удалось загрузить фото чека')
    })
    return () => {
      controller.abort()
      if (created) URL.revokeObjectURL(created)
    }
  }, [id, attempt])
  if (error) return <p className="error" role="alert">Не удалось загрузить фото чека: {error} <button type="button" className="text" onClick={() => setAttempt(value => value + 1)}>Повторить</button></p>
  if (!url) return null
  return <details className="receipt-photo">
    <summary>📷 Фото чека</summary>
    <a href={url} target="_blank" rel="noreferrer"><img src={url} alt="Фото чека" loading="lazy" /></a>
  </details>
}
