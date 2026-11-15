import { useEffect, useState } from 'react'
import { api } from './api'
import { loadReceiptList } from './receiptLoading'
import type { SharedReceiptView } from './types'

const states = { setup: 'подготовка', collecting: 'сбор ответов', review: 'проверка итога', expired: 'приём ответов закрыт', committed: 'сохранён' }

export function Receipts({ today, onLoaded, onFailed }: { today: string; onLoaded?: (items: SharedReceiptView[]) => void; onFailed?: () => void }) {
  const [items, setItems] = useState<SharedReceiptView[] | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [retry, setRetry] = useState(0)
  const [busy, setBusy] = useState(false)
  const [showClosed, setShowClosed] = useState(false)
  const [closed, setClosed] = useState<SharedReceiptView[] | null>(null)
  const [closedLoading, setClosedLoading] = useState(false)
  const [closedError, setClosedError] = useState('')
  const [closedRetry, setClosedRetry] = useState(0)

  useEffect(() => {
    let current = true
    void loadReceiptList(api.sharedReceipts, () => current, items => { setItems(items); onLoaded?.(items) }, message => { setLoadError(message); if (message) onFailed?.() }, setLoading)
    return () => { current = false }
  }, [retry])

  useEffect(() => {
    if (!showClosed || closed) return
    let current = true
    void loadReceiptList(api.closedReceipts, () => current, setClosed, setClosedError, setClosedLoading)
    return () => { current = false }
  }, [showClosed, closed, closedRetry])

  const create = () => {
    setBusy(true)
    setError('')
    api.createReceipt({ currency: 'RUB', date: today, total: '0', participants: ['Я'], needs_review: true })
      .then(draft => { window.location.hash = `receipt=${encodeURIComponent(draft.id)}` })
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setBusy(false))
  }

  return <section aria-label="Твои совместные чеки">
    <p className="section-row"><button className="text section-add" disabled={busy} onClick={create}>+ Чек</button></p>
    <p className="hint">Отправь боту фото и выбери «Разделить чек» для распознавания позиций. «+ Чек» — ручной ввод.</p>
    {error && <p className="error">{error}</p>}
    {loading && <p className="notice" role="status">Загружаю чеки…</p>}
    {loadError && <p className="error">{loadError} <button type="button" className="text" onClick={() => setRetry(value => value + 1)}>Повторить</button></p>}
    {items && !items.length && <p className="empty">Незавершённых совместных чеков нет.</p>}
    {items && items.length > 0 && <ReceiptList items={items} />}
    <label className="check receipts-closed"><input type="checkbox" checked={showClosed} onChange={event => setShowClosed(event.target.checked)} />Показать завершённые чеки</label>
    {showClosed && closedLoading && <p className="notice" role="status">Загружаю завершённые чеки…</p>}
    {showClosed && closedError && <p className="error">{closedError} <button type="button" className="text" onClick={() => setClosedRetry(value => value + 1)}>Повторить</button></p>}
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
