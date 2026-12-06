import { useEffect, useState } from 'react'
import { api } from './api'
import { BottomSheet } from './BottomSheet'
import { accountLabel, currencyCodes } from './format'
import { t } from './i18n.ts'
import type { AccountBalance, StatementDraftInputRow } from './types'

function matchingAccounts(accounts: AccountBalance[], currency: string) {
  const active = accounts.filter(account => !account.archived)
  const exact = active.filter(account => account.currency === currency)
  const equivalent = currency === 'USD' ? 'USDT' : currency === 'USDT' ? 'USD' : null
  return exact.length || !equivalent ? exact : active.filter(account => account.currency === equivalent)
}

export function StatementReview({ token, userID, onClose, onSaved }: { token: string; userID: string; onClose: () => void; onSaved: () => void }) {
  const [rows, setRows] = useState<StatementDraftInputRow[]>([])
  const [accounts, setAccounts] = useState<AccountBalance[]>([])
  const [expenseCategories, setExpenseCategories] = useState<string[]>([])
  const [incomeCategories, setIncomeCategories] = useState<string[]>([])
  const [skipped, setSkipped] = useState(0)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    Promise.all([api.statementDraft(token), api.accounts(userID), api.categories(), api.incomeCategories()])
      .then(([draft, accountResult, expenses, incomes]) => {
        if (!active) return
        setRows(draft.rows)
        setSkipped(draft.skipped)
        setSaved(draft.saved)
        setAccounts(accountResult.items.filter(account => String(account.user_id) === userID))
        setExpenseCategories(expenses.items)
        setIncomeCategories(incomes.items)
      })
      .catch(cause => { if (active) setError(cause instanceof Error ? cause.message : t('Не удалось загрузить черновик')) })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token, userID])

  const update = (index: number, patch: Partial<StatementDraftInputRow>) => setRows(current => current.map((row, i) => i === index ? { ...row, ...patch } : row))
  const needsAccount = rows.some(row => row.account_id == null && matchingAccounts(accounts, row.currency).length > 1)
  const save = async () => {
    if (saving || saved || loading || needsAccount || !rows.length) return
    setSaving(true)
    setError('')
    try {
      await api.saveStatementDraft(token, rows)
      setSaved(true)
      onSaved()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось сохранить'))
    } finally {
      setSaving(false)
    }
  }

  return <BottomSheet title={t(rows.length === 1 ? 'Проверьте операцию' : 'Проверьте операции')} className="statement-review bulk-edit-session" onClose={onClose} closable={!saving}>
    {leave => <>
      {loading && <p role="status">{t('Загрузка…')}</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {saved && <p role="status">{t('Операции сохранены')}</p>}
      {!saved && !loading && rows.length > 0 && <form onSubmit={event => { event.preventDefault(); void save() }} aria-busy={saving}>
        <p className="hint">{t('Проверьте суммы и даты. До нажатия «Сохранить» ничего не записано.')}</p>
        {skipped > 0 && <p className="hint">{t('Пропущено строк: {n}', { n: skipped })}</p>}
        <div className="bulk-edit-list">
          {rows.map((row, index) => {
            const categories = row.kind === 'expense' ? expenseCategories : incomeCategories
            const candidates = matchingAccounts(accounts, row.currency)
            return <fieldset className="bulk-edit-row" key={index} disabled={saving}>
              <legend>{row.kind === 'expense' ? t('Расход') : t('Доход')}</legend>
              <div className="bulk-edit-fields">
                <label>{t('Сумма')}<input required inputMode="decimal" value={row.amount} onChange={event => update(index, { amount: event.target.value })} /></label>
                <label>{t('Валюта')}<select value={row.currency} onChange={event => {
                  const currency = event.target.value
                  const choices = matchingAccounts(accounts, currency)
                  update(index, { currency, account_id: choices.length === 1 ? choices[0].id : undefined })
                }}>{Array.from(new Set([row.currency, ...currencyCodes])).map(code => <option key={code} value={code}>{code}</option>)}</select></label>
                <label>{t('Дата')}<input required type="date" value={row.date} onChange={event => update(index, { date: event.target.value })} /></label>
                <label>{t('Категория')}<select value={row.category} onChange={event => update(index, { category: event.target.value })}>{Array.from(new Set([row.category, ...categories])).map(category => <option key={category} value={category}>{t(category)}</option>)}</select></label>
                <label className="statement-comment">{t('Комментарий')}<input maxLength={250} value={row.comment} onChange={event => update(index, { comment: event.target.value })} /></label>
                {candidates.length > 1 && <label>{t('Счёт')}<select required value={row.account_id ?? ''} onChange={event => update(index, { account_id: event.target.value ? Number(event.target.value) : undefined })}>
                  <option value="">{t('Выберите счёт')}</option>
                  {candidates.map(account => <option key={account.id} value={account.id}>{accountLabel(account)}</option>)}
                </select></label>}
              </div>
            </fieldset>
          })}
          <div className="bulk-edit-actions">
            <button type="button" className="bulk-edit-close" disabled={saving} onClick={() => leave(onClose)}>{t('Закрыть')}</button>
            <button type="submit" disabled={saving || needsAccount}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
          </div>
        </div>
      </form>}
      {saved && <button type="button" onClick={() => leave(onClose)}>{t('Готово')}</button>}
    </>}
  </BottomSheet>
}
