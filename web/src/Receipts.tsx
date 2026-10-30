import { useEffect, useState } from 'react'
import { api } from './api'
import type { SharedReceiptView } from './types'

const states = { setup: 'подготовка', collecting: 'сбор ответов', review: 'проверка итога', committed: 'сохранён' }

export function Receipts({ today }: { today: string }) {
  const [items, setItems] = useState<SharedReceiptView[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.sharedReceipts().then(response => setItems(response.items)).catch((cause: Error) => setError(cause.message))
  }, [])

  const create = () => {
    setBusy(true)
    setError('')
    api.createReceipt({ currency: 'RUB', date: today, total: '0', participants: ['Я'], needs_review: true })
      .then(draft => { window.location.hash = `receipt=${encodeURIComponent(draft.id)}` })
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setBusy(false))
  }

  return <section className="section-title">
    <div className="actions"><h2>Чеки</h2><button disabled={busy} onClick={create}>Новый чек</button></div>
    <p className="hint">Чтобы бот сам прочитал позиции, отправьте ему фото чека и выберите «Разделить чек». «Новый чек» открывает ручной ввод.</p>
    {error && <p className="error">{error}</p>}
    {items && !items.length && <p className="empty">Незавершённых совместных чеков нет.</p>}
    {items && items.length > 0 && <ul className="receipt-result-list">{items.map(view => <li key={view.receipt_id}>
      <a href={`#receipt=${encodeURIComponent(view.receipt_id)}`}><strong>№{view.receipt_id.slice(-6)} · {view.input.date} · {view.total.toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} {view.input.currency}</strong></a>
      <p className="hint">Оплатил: {view.payer_name || 'плательщик'} · {states[view.state]}</p>
    </li>)}</ul>}
  </section>
}
