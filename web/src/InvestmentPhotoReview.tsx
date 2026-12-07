import { useEffect, useId, useRef, useState } from 'react'
import { api } from './api'
import { BottomSheet } from './BottomSheet'
import { t } from './i18n.ts'
import { TrashIcon } from './ReceiptIcons'
import { confirmAction } from './telegram'
import type { InvestmentPhotoDraft, InvestmentPhotoFields } from './types'

export function InvestmentPhotoReview({ id, onClose, onSaved, onDeleted }: { id: string; onClose: () => void; onSaved: () => void; onDeleted: () => void }) {
  const [draft, setDraft] = useState<InvestmentPhotoDraft>()
  const [fields, setFields] = useState<InvestmentPhotoFields>()
  const [operation, setOperation] = useState<'save' | 'delete'>()
  const busy = operation !== undefined
  const [error, setError] = useState('')
  const [accountAttempted, setAccountAttempted] = useState(false)
  const accountField = useRef<HTMLSelectElement>(null)
  const accountHint = useId()
  const pendingOperation = useRef(false)

  useEffect(() => {
    let active = true
    api.investmentPhotoDraft(id).then(result => {
      if (!active) return
      const { ticker, quantity, amount, date, comment, accounts } = result
      setDraft(result)
      setFields({ ticker, quantity, amount, date, comment, account_id: accounts.length === 1 ? accounts[0].id : undefined })
    }).catch((cause: Error) => { if (active) setError(cause.message) })
    return () => { active = false }
  }, [id])

  const update = (patch: Partial<InvestmentPhotoFields>) => setFields(current => current ? { ...current, ...patch } : current)
  const needsAccount = Boolean(draft && draft.accounts.length > 1 && fields?.account_id === undefined)
  const accountError = needsAccount && accountAttempted
  const revealAccount = () => {
    setAccountAttempted(true)
    const field = accountField.current
    if (!field) return
    const active = field.ownerDocument.activeElement
    if (active instanceof HTMLElement && active !== field && field.form?.contains(active)) active.blur()
    field.focus({ preventScroll: true })
    requestAnimationFrame(() => {
      if (field.ownerDocument.activeElement === field) field.scrollIntoView({ block: 'center', inline: 'nearest' })
    })
  }
  const save = async () => {
    if (!fields || pendingOperation.current || draft?.saved) return
    if (needsAccount) {
      revealAccount()
      return
    }
    pendingOperation.current = true
    setOperation('save')
    setError('')
    try {
      await api.saveInvestmentPhotoDraft(id, fields)
      onSaved()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось сохранить'))
    } finally {
      pendingOperation.current = false
      setOperation(undefined)
    }
  }

  const remove = async () => {
    if (!draft || draft.saved || pendingOperation.current) return
    pendingOperation.current = true
    try {
      if (!await confirmAction(t('Удалить черновик сделки?'))) return
      setOperation('delete')
      setError('')
      await api.deleteInvestmentPhotoDraft(id)
      onDeleted()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось удалить черновик'))
    } finally {
      pendingOperation.current = false
      setOperation(undefined)
    }
  }

  return <BottomSheet title={t('Проверьте сделку')} className="investment-review statement-review bulk-edit-session" onClose={onClose} closable={!busy} fitVisualViewport>
    {() => <>
      {!draft && !error && <p role="status">{t('Загрузка…')}</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {draft?.saved && <p role="status">{t('Сделка сохранена')}</p>}
      {draft && !draft.saved && fields && <form onSubmit={event => { event.preventDefault(); void save() }} aria-busy={busy}>
        <fieldset className="bulk-edit-row" disabled={busy}>
          <legend>{t(draft.kind === 'sell' ? 'Продажа' : 'Покупка')}</legend>
          <div className="bulk-edit-fields">
            <label>{t('Тикер')}<input required maxLength={15} value={fields.ticker} onChange={event => update({ ticker: event.target.value })} /></label>
            <label>{t('Количество')}<input required inputMode="decimal" maxLength={32} value={fields.quantity} onChange={event => update({ quantity: event.target.value })} /></label>
            <label>{t('Сумма')} · {draft.account_currency}<input required inputMode="decimal" maxLength={32} value={fields.amount} onChange={event => update({ amount: event.target.value })} /></label>
            <label>{t('Дата')}<input required type="date" value={fields.date} onChange={event => update({ date: event.target.value })} /></label>
            <label className="statement-comment">{t('Комментарий')}<textarea rows={2} maxLength={250} value={fields.comment} onChange={event => update({ comment: event.target.value })} /></label>
            {draft.accounts.length > 1 && <div className="investment-review-account">
              <label>{t('Счёт')}<select required ref={accountField} value={fields.account_id ?? ''}
                aria-describedby={needsAccount ? accountHint : undefined} aria-invalid={accountError || undefined}
                onInvalid={event => { event.preventDefault(); revealAccount() }}
                onChange={event => update({ account_id: event.target.value === '' ? undefined : Number(event.target.value) })}>
                <option value="">{t('Выберите счёт')}</option>
                {draft.accounts.map(account => <option key={account.id} value={account.id}>{account.name} · {account.currency}</option>)}
              </select></label>
              {needsAccount && <p id={accountHint} className={accountError ? 'error' : 'hint'} role={accountError ? 'alert' : undefined}>{t('Выберите счёт, чтобы сохранить сделку.')}</p>}
            </div>}
          </div>
          {draft.accounts.length === 1 && <p className="hint">{t('Счёт')}: {draft.accounts[0].name}</p>}
          {draft.accounts.length === 0 && <p className="hint">{t('Подходящего счёта нет. Сделка сохранится на основной счёт.')}</p>}
        </fieldset>
        <div className="receipt-dock-actions investment-review-actions">
          <button type="submit" className="receipt-primary" disabled={busy} onClick={event => {
            if (!needsAccount) return
            event.preventDefault()
            revealAccount()
          }}>{operation === 'save' ? t('Сохранение…') : t('Сохранить')}</button>
          <button type="button" className="receipt-delete" disabled={busy} aria-label={t('Удалить черновик сделки')} title={t('Удалить черновик сделки')} onClick={() => void remove()}><TrashIcon /></button>
        </div>
      </form>}
    </>}
  </BottomSheet>
}
