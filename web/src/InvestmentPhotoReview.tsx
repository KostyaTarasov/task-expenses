import { useEffect, useRef, useState } from 'react'
import { api } from './api'
import { BottomSheet } from './BottomSheet'
import { t } from './i18n.ts'
import type { InvestmentPhotoDraft, InvestmentPhotoFields } from './types'

export function InvestmentPhotoReview({ id, onClose, onSaved }: { id: string; onClose: () => void; onSaved: () => void }) {
  const [draft, setDraft] = useState<InvestmentPhotoDraft>()
  const [fields, setFields] = useState<InvestmentPhotoFields>()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const pendingSave = useRef(false)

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
  const save = async () => {
    if (!fields || needsAccount || pendingSave.current || draft?.saved) return
    pendingSave.current = true
    setSaving(true)
    setError('')
    try {
      await api.saveInvestmentPhotoDraft(id, fields)
      onSaved()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось сохранить'))
    } finally {
      pendingSave.current = false
      setSaving(false)
    }
  }

  return <BottomSheet title={t('Проверьте сделку')} className="statement-review bulk-edit-session" onClose={onClose} closable={!saving}>
    {leave => <>
      {!draft && !error && <p role="status">{t('Загрузка…')}</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {draft?.saved && <p role="status">{t('Сделка сохранена')}</p>}
      {draft && !draft.saved && fields && <form onSubmit={event => { event.preventDefault(); void save() }} aria-busy={saving}>
        <fieldset className="bulk-edit-row" disabled={saving}>
          <legend>{t(draft.kind === 'sell' ? 'Продажа' : 'Покупка')}</legend>
          <div className="bulk-edit-fields">
            <label>{t('Тикер')}<input required maxLength={15} value={fields.ticker} onChange={event => update({ ticker: event.target.value })} /></label>
            <label>{t('Количество')}<input required inputMode="decimal" maxLength={32} value={fields.quantity} onChange={event => update({ quantity: event.target.value })} /></label>
            <label>{t('Сумма')} · {draft.account_currency}<input required inputMode="decimal" maxLength={32} value={fields.amount} onChange={event => update({ amount: event.target.value })} /></label>
            <label>{t('Дата')}<input required type="date" value={fields.date} onChange={event => update({ date: event.target.value })} /></label>
            <label className="statement-comment">{t('Комментарий')}<input maxLength={250} value={fields.comment} onChange={event => update({ comment: event.target.value })} /></label>
            {draft.accounts.length > 1 && <label>{t('Счёт')}<select required value={fields.account_id ?? ''} onChange={event => update({ account_id: event.target.value === '' ? undefined : Number(event.target.value) })}>
              <option value="">{t('Выберите счёт')}</option>
              {draft.accounts.map(account => <option key={account.id} value={account.id}>{account.name} · {account.currency}</option>)}
            </select></label>}
          </div>
          {draft.accounts.length === 1 && <p className="hint">{t('Счёт')}: {draft.accounts[0].name}</p>}
          {draft.accounts.length === 0 && <p className="hint">{t('Подходящего счёта нет. Сделка сохранится на основной счёт.')}</p>}
        </fieldset>
        <div className="bulk-edit-actions">
          <button type="button" className="bulk-edit-close" disabled={saving} onClick={() => leave(onClose)}>{t('Закрыть')}</button>
          <button type="submit" disabled={saving || needsAccount}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
        </div>
      </form>}
    </>}
  </BottomSheet>
}
