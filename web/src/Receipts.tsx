import { useEffect, useRef, useState } from 'react'
import { api, HttpError } from './api'
import { shownDate } from './date'
import { formatMoney } from './format'
import { loadReceiptList } from './receiptLoading'
import { receiptModes, type ReceiptMode } from './receiptModes'
import type { ReceiptDraft, SharedReceiptView } from './types'

const states = { setup: 'Подготовка', collecting: 'Сбор долей', review: 'Проверка итога', expired: 'Приём ответов закрыт', committed: 'Доли зафиксированы' }

export function Receipts({ today, onLoaded, onFailed }: { today: string; onLoaded?: (items: SharedReceiptView[]) => void; onFailed?: () => void }) {
  const [items, setItems] = useState<SharedReceiptView[] | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [retry, setRetry] = useState(0)
  const [busy, setBusy] = useState(false)
  const [choosing, setChoosing] = useState(false)
  const [mode, setMode] = useState<ReceiptMode | ''>('')
  const creating = useRef(false)
  const draft = useRef<ReceiptDraft>()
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

  const create = async () => {
    if (!mode || creating.current) return
    creating.current = true
    setBusy(true)
    setError('')
    try {
      const current = draft.current ?? await api.createReceipt({ currency: 'RUB', date: today, total: '0', participants: ['Я'], needs_review: true })
      draft.current = current
      if (mode !== 'manual') {
        try {
          await api.startSharedReceipt(current.id, current.revision, mode)
        } catch (cause) {
          if (!(cause instanceof HttpError) || cause.status !== 409) throw cause
          const existing = await api.sharedReceipt(current.id)
          if (!existing.owner || existing.state !== 'setup' || existing.mode !== mode) throw cause
        }
      }
      draft.current = undefined
      setChoosing(false)
      setMode('')
      window.location.hash = `receipt=${encodeURIComponent(current.id)}`
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось создать чек')
    } finally {
      creating.current = false
      setBusy(false)
    }
  }

  if (choosing) return <form onSubmit={event => { event.preventDefault(); void create() }} className="receipt-mode-picker">
    <fieldset disabled={busy} className="receipt-form">
      <legend>Как разделить чек?</legend>
      {(Object.keys(receiptModes) as ReceiptMode[]).map(key => <label className="check" key={key}>
        <input type="radio" name="receipt-split-mode" checked={mode === key} autoFocus={mode ? mode === key : key === 'equal'} onChange={() => setMode(key)} />
        <span><strong>{receiptModes[key].label}</strong><small className="hint">{receiptModes[key].hint}</small></span>
      </label>)}
    </fieldset>
    {error && <p className="error" role="alert">{error}</p>}
    <div className="receipt-actions">
      <button type="submit" disabled={busy || !mode}>{busy ? 'Открываю чек…' : 'Продолжить'}</button>
      <button type="button" className="text" disabled={busy} onClick={() => { setChoosing(false); setError('') }}>Отмена</button>
    </div>
  </form>

  return <section aria-label="Твои совместные чеки">
    <p className="section-row"><button className="text section-add" onClick={() => setChoosing(true)}>+ Чек</button></p>
    <p className="hint">Чтобы распознать позиции, пришли фото чека боту</p>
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
        <a href={href} onClick={event => event.stopPropagation()}><strong>Чек · {formatMoney(view.total, view.input.currency)} · {shownDate(view.input.date)}</strong></a>
        {(view.input.place || view.payer_name) && <small className="sub">{[view.input.place, view.payer_name && `оплатил ${view.payer_name}`].filter(Boolean).join(' · ')}</small>}
        <small className="sub">{receiptModes[view.mode].label} · {states[view.state]}</small>
      </td>
      <td className="chevron">›</td>
    </tr>
  })}</tbody></table></div>
}
