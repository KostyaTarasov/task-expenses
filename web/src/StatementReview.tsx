import { useEffect, useId, useRef, useState } from 'react'
import { api } from './api'
import { BottomSheet, type Leave } from './BottomSheet'
import { TrashIcon } from './ReceiptIcons'
import { accountLabel, currencyCodes } from './format'
import { t } from './i18n.ts'
import type { AccountBalance, StatementDraftInputRow } from './types'

function matchingAccounts(accounts: AccountBalance[], currency: string) {
  const exact = accounts.filter(account => account.currency === currency)
  const equivalent = currency === 'USD' ? 'USDT' : currency === 'USDT' ? 'USD' : null
  return exact.length || !equivalent ? exact : accounts.filter(account => account.currency === equivalent)
}

export function StatementReview({ token, userID, onClose, onSaved }: { token: string; userID: string; onClose: () => void; onSaved: () => void }) {
  const rowPrefix = useId()
  const manualAccounts = useRef(new Set<number>())
  const [excluded, setExcluded] = useState<Set<number>>(() => new Set())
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
        manualAccounts.current.clear()
        setRows(draft.rows)
        setExcluded(new Set())
        setSkipped(draft.skipped)
        setSaved(draft.saved)
        setAccounts(accountResult.items.filter(account => String(account.user_id) === userID && !account.archived))
        setExpenseCategories(expenses.items)
        setIncomeCategories(incomes.items)
      })
      .catch(cause => { if (active) setError(cause instanceof Error ? cause.message : t('Не удалось загрузить черновик')) })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token, userID])

  const update = (index: number, patch: Partial<StatementDraftInputRow>) => setRows(current => current.map((row, i) => i === index ? { ...row, ...patch } : row))
  const included = rows.filter((_, index) => !excluded.has(index))
  const toggleRow = (index: number, exclude: boolean) => {
    setExcluded(current => {
      const next = new Set(current)
      if (exclude) next.add(index)
      else next.delete(index)
      return next
    })
    window.requestAnimationFrame(() => document.getElementById(`${rowPrefix}-action-${index}`)?.focus({ preventScroll: true }))
  }

  const save = async (leave: Leave) => {
    if (saving || saved || loading || !included.length) return
    setSaving(true)
    setError('')
    try {
      await api.saveStatementDraft(token, included, [...excluded])
      setSaved(true)
      onSaved()
      leave(onClose)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось сохранить'))
    } finally {
      setSaving(false)
    }
  }

  return <BottomSheet title={t(rows.length === 1 ? 'Проверьте операцию' : 'Проверьте операции')} className="statement-review statement-draft-sheet bulk-edit-session" onClose={onClose} closable={!saving} fitVisualViewport>
    {leave => <form className="statement-draft-form" onSubmit={event => { event.preventDefault(); void save(leave) }} aria-busy={saving}>
      <div className="statement-draft-scroll" data-sheet-scroll>
        {loading && <p role="status">{t('Загрузка…')}</p>}
        {error && !rows.length && <p className="error" role="alert">{error}</p>}
        {saved && <p role="status">{t('Операции сохранены')}</p>}
        {!saved && !loading && rows.length > 0 && <>
          <p className="hint">{t('Проверьте суммы и даты. До нажатия «Сохранить» ничего не записано.')}</p>
          {skipped > 0 && <p className="hint">{t('Пропущено строк: {n}', { n: skipped })}</p>}
          <div className="bulk-edit-list">
            {rows.map((row, index) => {
              const categories = row.kind === 'expense' ? expenseCategories : incomeCategories
              const candidates = matchingAccounts(accounts, row.currency)
              const selectedAccount = accounts.find(account => account.id === row.account_id)
              const differentCurrency = selectedAccount && selectedAccount.currency !== row.currency
              const warningID = `${rowPrefix}-currency-warning-${index}`
              const actionID = `${rowPrefix}-action-${index}`
              const titleID = `${rowPrefix}-title-${index}`
              if (excluded.has(index)) return <div className="statement-excluded" key={index}>
                <span>{t('Операция исключена')}</span>
                <button id={actionID} type="button" className="text" disabled={saving} onClick={() => toggleRow(index, false)}>{t('Вернуть')}</button>
              </div>
              return <fieldset className="bulk-edit-row" aria-labelledby={titleID} key={index} disabled={saving}>
                <div className="statement-row-heading">
                  <h3 id={titleID}>{row.kind === 'expense' ? t('Расход') : t('Доход')}</h3>
                  <button id={actionID} type="button" className="receipt-delete statement-exclude" aria-label={t('Исключить операцию {n}', { n: index + 1 })} title={t('Исключить из выписки')} onClick={() => toggleRow(index, true)}><TrashIcon /></button>
                </div>
                <div className="bulk-edit-fields statement-draft-fields">
                  <input className="statement-amount" aria-label={t('Сумма')} placeholder="0" required inputMode="decimal" value={row.amount} onChange={event => update(index, { amount: event.target.value })} />
                  <select className="statement-currency" aria-label={t('Валюта')} value={row.currency} onChange={event => {
                    const currency = event.target.value
                    if (manualAccounts.current.has(index)) {
                      update(index, { currency })
                      return
                    }
                    const choices = matchingAccounts(accounts, currency)
                    update(index, { currency, account_id: choices.length === 1 ? choices[0].id : undefined })
                  }}>{Array.from(new Set([row.currency, ...currencyCodes])).map(code => <option key={code} value={code}>{code}</option>)}</select>
                  <input className="statement-date" aria-label={t('Дата')} required type="date" value={row.date} onChange={event => update(index, { date: event.target.value })} />
                  <div className="statement-category">
                    <span aria-hidden="true">{t(row.category || 'Категория')}</span>
                    <select aria-label={t('Категория')} value={row.category} onChange={event => update(index, { category: event.target.value })}>{Array.from(new Set([row.category, ...categories])).map(category => <option key={category} value={category}>{t(category)}</option>)}</select>
                  </div>
                  {accounts.length > 1 && <select className="statement-account" aria-label={t('Счёт')} aria-describedby={differentCurrency ? warningID : undefined} required={candidates.length > 1} value={row.account_id ?? ''} onChange={event => {
                    if (event.target.value === '') {
                      manualAccounts.current.delete(index)
                      update(index, { account_id: undefined })
                    } else {
                      manualAccounts.current.add(index)
                      update(index, { account_id: Number(event.target.value) })
                    }
                  }}>
                    <option value="" disabled={candidates.length > 1}>{t(candidates.length > 1 ? 'Выберите счёт' : 'Автовыбор счёта')}</option>
                    {accounts.map(account => <option key={account.id} value={account.id}>{accountLabel(account)}</option>)}
                  </select>}
                  {differentCurrency && <p id={warningID} className="statement-account-warning" role="status">{t('Валюта счёта отличается. При сохранении сумма будет учтена в {currency}.', { currency: selectedAccount.currency })}</p>}
                  <input className="statement-comment" aria-label={t('Комментарий')} placeholder={t('Комментарий')} maxLength={250} value={row.comment} onChange={event => update(index, { comment: event.target.value })} />
                </div>
              </fieldset>
            })}
          </div>
        </>}
        {!saved && !loading && !error && !rows.length && <p className="hint">{t('Нет операций для сохранения')}</p>}
      </div>
      {!saved && !loading && rows.length > 0 && <div className="statement-draft-footer">
        {error && <p className="error" role="alert">{error}</p>}
        {!included.length && <p className="hint" role="status">{t('Нет операций для сохранения')}</p>}
        <button type="submit" disabled={saving || !included.length}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
      </div>}
    </form>}
  </BottomSheet>
}
