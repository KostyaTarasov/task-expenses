import { t } from './i18n.ts'
import { useEffect, useRef, useState } from 'react'
import { api, HttpError } from './api'
import { shownDate } from './date'
import { formatMoney } from './format'
import { loadReceiptList } from './receiptLoading'
import { OperationKey } from './operationKey'
import { TrashIcon } from './ReceiptIcons'
import { type ReceiptMode, receiptModes } from './receiptModes'
import { prepareReceiptPhoto } from './receiptPhotoUpload'
import { ReceiptModePicker } from './ReceiptSteps'
import type { ReceiptDraft, ReceiptListItem } from './types'

const states = { setup: 'Подготовка', collecting: 'Сбор долей', review: 'Проверка итога', expired: 'Приём ответов закрыт', committed: 'Доли зафиксированы' }

export function Receipts({ onLoaded, onFailed }: { onLoaded?: (items: ReceiptListItem[]) => void; onFailed?: () => void }) {
  const [items, setItems] = useState<ReceiptListItem[] | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [retry, setRetry] = useState(0)
  const [showClosed, setShowClosed] = useState(false)
  const [closed, setClosed] = useState<ReceiptListItem[] | null>(null)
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

  return <section aria-label={t('Твои совместные чеки')}>
    <p className="section-row"><button className="text section-add" onClick={() => { window.location.hash = "receipt=new" }}>+ {t('Чек')}</button></p>
    <p className="hint">{t('Фото чека можно выбрать в панели или прислать боту.')}</p>
    {loading && <p className="notice" role="status">{t('Загружаю чеки…')}</p>}
    {loadError && <p className="error">{loadError} <button type="button" className="text" onClick={() => setRetry(value => value + 1)}>{t('Повторить')}</button></p>}
    {items && !items.length && <p className="empty">{t('Незавершённых совместных чеков нет.')}</p>}
    {items && items.length > 0 && <ReceiptList items={items} />}
    <label className="check receipts-closed"><input type="checkbox" checked={showClosed} onChange={event => setShowClosed(event.target.checked)} />{t('Показать завершённые чеки')}</label>
    {showClosed && closedLoading && <p className="notice" role="status">{t('Загружаю завершённые чеки…')}</p>}
    {showClosed && closedError && <p className="error">{closedError} <button type="button" className="text" onClick={() => setClosedRetry(value => value + 1)}>{t('Повторить')}</button></p>}
    {showClosed && closed && !closed.length && <p className="empty">{t('Завершённых чеков пока нет.')}</p>}
    {showClosed && closed && closed.length > 0 && <><h3>{t('Завершённые')}</h3><ReceiptList items={closed} /></>}
  </section>
}

export function NewReceipt({ today, onCancel }: { today: string; onCancel: () => void }) {
  const [busy, setBusy] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState('')
  const [photoError, setPhotoError] = useState('')
  const creating = useRef(false)
  const draft = useRef<ReceiptDraft>()
  const photoInput = useRef<HTMLInputElement>(null)
  const photoRequest = useRef<AbortController>()
  const pendingPhoto = useRef<{ id: string; photo: Blob }>()
  useEffect(() => () => photoRequest.current?.abort(), [])

  const create = async (mode: ReceiptMode) => {
    if (creating.current) return
    creating.current = true
    pendingPhoto.current = undefined
    setBusy(true)
    setError('')
    setPhotoError('')
    try {
      const current = draft.current ?? await api.createReceipt({ currency: 'RUB', date: today, total: '0', participants: ['Я'], needs_review: true })
      draft.current = current
      try {
        await api.startSharedReceipt(current.id, current.revision, mode)
      } catch (cause) {
        if (!(cause instanceof HttpError) || (cause.status !== 409 && cause.status !== 400)) throw cause
        const existing = await api.sharedReceipt(current.id)
        if (!existing.owner || existing.state !== 'setup' || existing.mode !== mode) throw cause
      }
      window.location.hash = `receipt=${current.id}`
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось создать чек'))
    } finally {
      creating.current = false
      setBusy(false)
    }
  }

  const uploadPhoto = async (file?: File) => {
    if (creating.current) return
    creating.current = true
    const controller = new AbortController()
    photoRequest.current = controller
    setUploading(true)
    setError('')
    setPhotoError('')
    try {
      if (file) {
        pendingPhoto.current = undefined
        const photo = await prepareReceiptPhoto(file)
        const id = new OperationKey().get().replace(/-/g, '')
        pendingPhoto.current = { id, photo }
      }
      const pending = pendingPhoto.current
      if (!pending || controller.signal.aborted) return
      await api.uploadReceiptPhoto(pending.id, pending.photo, controller.signal)
      if (!controller.signal.aborted) {
        window.location.hash = `receipt=${pending.id}&receipt_photo=${pending.id}`
      }
    } catch (cause) {
      if (!controller.signal.aborted) setPhotoError(cause instanceof Error ? cause.message : t('Не удалось загрузить фото чека.'))
    } finally {
      creating.current = false
      if (!controller.signal.aborted) setUploading(false)
    }
  }

  return <section className="receipt-editor" style={{ minHeight: '100dvh' }}>
    <ReceiptModePicker busy={busy || uploading} onSelect={create}>
      <div className="receipt-photo-upload">
        <input ref={photoInput} type="file" accept="image/*" hidden onChange={event => {
          const file = event.currentTarget.files?.[0]
          event.currentTarget.value = ''
          if (file) void uploadPhoto(file)
        }} />
        <button type="button" className="wide" disabled={busy || uploading} onClick={() => photoInput.current?.click()}>{t('Добавить фото чека')}</button>
        {uploading && <p className="notice" role="status">{t('Загружаю фото чека…')}</p>}
        {photoError && <p className="error" role="alert">{photoError} {pendingPhoto.current && <button type="button" className="text" onClick={() => void uploadPhoto()}>{t('Повторить загрузку')}</button>}</p>}
      </div>
    </ReceiptModePicker>
    {error && <p className="error" role="alert">{error}</p>}
    <div className="receipt-dock">
      <div className="receipt-dock-actions">
        <div />
        <button type="button" className="receipt-delete" disabled={busy || uploading} aria-label={t('Отменить создание чека')} title={t('Отменить создание чека')} onClick={onCancel}><TrashIcon /></button>
      </div>
    </div>
  </section>
}

function ReceiptList({ items }: { items: ReceiptListItem[] }) {
  return <div className="table-wrap"><table className="compact wrap"><tbody>{items.map(view => {
    const href = `#receipt=${encodeURIComponent(view.receipt_id)}`
    return <tr key={view.receipt_id} className="clickable" onClick={() => { window.location.hash = href.slice(1) }}>
      <td>
        <a href={href} onClick={event => event.stopPropagation()}><strong>{t('Чек')} · {formatMoney(view.total, view.input.currency)} · {shownDate(view.input.date)}</strong></a>
        {(view.input.place || view.payer_name) && <small className="sub">{[view.input.place, view.payer_name && `${t('оплатил')} ${view.payer_name}`].filter(Boolean).join(' · ')}</small>}
        <small className="sub">{view.mode ? t(receiptModes[view.mode].label) : t('Черновик')} · {t(states[view.state])}</small>
      </td>
      <td className="chevron">›</td>
    </tr>
  })}</tbody></table></div>
}
