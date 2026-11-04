import { useEffect, useState } from 'react'
import { api } from './api'
import type { SharedReceiptView } from './types'

const states = { setup: 'подготовка', collecting: 'сбор ответов', review: 'проверка итога', committed: 'сохранён' }

export function Receipts({ today, onLoaded }: { today: string; onLoaded?: (items: SharedReceiptView[]) => void }) {
  const [items, setItems] = useState<SharedReceiptView[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [showClosed, setShowClosed] = useState(false)
  const [closed, setClosed] = useState<SharedReceiptView[] | null>(null)

  useEffect(() => {
    let current = true
    api.sharedReceipts()
      .then(response => { if (current) { setItems(response.items); onLoaded?.(response.items) } })
      .catch((cause: Error) => { if (current) setError(cause.message) })
    return () => { current = false }
  }, [])

  useEffect(() => {
    if (!showClosed || closed) return
    api.closedReceipts().then(response => setClosed(response.items)).catch((cause: Error) => setError(cause.message))
  }, [showClosed, closed])

  const create = () => {
    setBusy(true)
    setError('')
    api.createReceipt({ currency: 'RUB', date: today, total: '0', participants: ['Я'], needs_review: true })
      .then(draft => { window.location.hash = `receipt=${encodeURIComponent(draft.id)}` })
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setBusy(false))
  }

  return <section aria-label="Ваши совместные чеки">
    <div className="filters"><div className="actions push"><button disabled={busy} onClick={create}>Новый чек</button></div></div>
    <p className="hint">Чтобы бот сам прочитал позиции, отправьте ему фото чека и выберите «Разделить чек». «Новый чек» открывает ручной ввод.</p>
    {error && <p className="error">{error}</p>}
    {items && !items.length && <p className="empty">Незавершённых совместных чеков нет.</p>}
    {items && items.length > 0 && <ReceiptList items={items} />}
    <label className="check receipts-closed"><input type="checkbox" checked={showClosed} onChange={event => setShowClosed(event.target.checked)} />Показать завершённые чеки</label>
    {showClosed && !closed && <p className="notice" role="status">Загружаю завершённые чеки…</p>}
    {showClosed && closed && !closed.length && <p className="empty">Завершённых чеков пока нет.</p>}
    {showClosed && closed && closed.length > 0 && <><h3>Завершённые</h3><ReceiptList items={closed} /></>}
  </section>
}

function ReceiptList({ items }: { items: SharedReceiptView[] }) {
  return <div className="table-wrap"><table className="compact wrap"><tbody>{items.map(view => {
    const href = `#receipt=${encodeURIComponent(view.receipt_id)}`
    return <tr key={view.receipt_id} className="clickable" onClick={() => { window.location.hash = href.slice(1) }}>
      <td>
        <a href={href} onClick={event => event.stopPropagation()}><strong>Чек №{view.receipt_id.slice(-6)}</strong></a>
        <small className="sub">{view.input.date}{view.payer_name ? ` · оплатил ${view.payer_name}` : ''}</small>
        <small className="sub">{states[view.state]}</small>
      </td>
      <td className="num"><strong>{view.total.toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} {view.input.currency}</strong></td>
      <td className="chevron">›</td>
    </tr>
  })}</tbody></table></div>
}
