import { useEffect, useState } from 'react'
import { receiptImage } from './api'

export function ReceiptPhoto({ id }: { id: string }) {
  const [url, setUrl] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    let created = ''
    receiptImage(id, controller.signal).then(blob => {
      if (!blob || controller.signal.aborted) return
      created = URL.createObjectURL(blob)
      setUrl(created)
    }).catch(() => undefined)
    return () => {
      controller.abort()
      if (created) URL.revokeObjectURL(created)
    }
  }, [id])
  if (!url) return null
  return <details className="receipt-photo">
    <summary>📷 Фото чека</summary>
    <a href={url} target="_blank" rel="noreferrer"><img src={url} alt="Фото чека" loading="lazy" /></a>
  </details>
}
