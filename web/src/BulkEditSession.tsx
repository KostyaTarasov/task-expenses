import { t } from './i18n.ts'
import { useEffect, useState } from 'react'
import { api } from './api'
import { currencyCodes } from './format'
import { cleanEntryComment, entryAmount, entryCurrency, entryDate, entryFields, entryRateNote } from './entryPatch'
import type { Entry } from './types'

type RowKind = 'expense' | 'income'
type Row = {
  key: string
  kind: RowKind
  id: number
  amount: string
  currency: string
  category: string
  date: string
  comment: string
  original: Entry
  saving: boolean
  error: string
}

export function BulkEditSession({ token, onClose, onChanged }: { token: string; onClose: () => void; onChanged?: () => void }) {
  const [rows, setRows] = useState<Row[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [savingAll, setSavingAll] = useState(false)
  const [expenseCategories, setExpenseCategories] = useState<string[]>([])
  const [incomeCategories, setIncomeCategories] = useState<string[]>([])

  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    api.editSession(token)
      .then(data => {
        if (!active) return
        setRows([
          ...(data.expenses ?? []).map(entry => row('expense', entry)),
          ...(data.incomes ?? []).map(entry => row('income', entry)),
        ])
      })
      .catch((cause: Error) => { if (active) setError(cause.message || t('Не удалось загрузить список операций')) })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token])

  useEffect(() => {
    let active = true
    Promise.all([api.categories(), api.incomeCategories()])
      .then(([expenses, incomes]) => {
        if (!active) return
        setExpenseCategories(expenses.items)
        setIncomeCategories(incomes.items)
      })
      .catch(() => undefined)
    return () => { active = false }
  }, [])

  useEffect(() => () => { api.removeEditSession(token).catch(() => undefined) }, [token])

  const setRow = (key: string, patch: Partial<Row>) => setRows(current => current.map(item => item.key === key ? { ...item, ...patch } : item))

  const fieldsFor = (item: Row) => {
    const dateKey = item.kind === 'expense' ? 'spent_at' : 'received_at'
    return entryFields({
      amount: item.amount,
      category: item.category,
      date: item.date,
      comment: item.comment,
      account_id: item.original.account_id ?? 0,
      currency: item.currency,
    }, item.original, dateKey, entryCurrency(item.original))
  }
  const changedCount = rows.filter(item => Object.keys(fieldsFor(item)).length > 0).length

  const saveRow = async (item: Row): Promise<boolean> => {
    const fields = fieldsFor(item)
    if (Object.keys(fields).length === 0) return true
    setRow(item.key, { saving: true, error: '' })
    try {
      const saved = item.kind === 'expense'
        ? await api.updateExpense(item.id, fields as never)
        : await api.updateIncome(item.id, fields as never)
      setRow(item.key, {
        original: saved,
        amount: entryAmount(saved),
        currency: entryCurrency(saved),
        category: saved.category,
        date: entryDate(saved),
        comment: saved.comment,
        saving: false,
        error: '',
      })
      return true
    } catch (cause) {
      setRow(item.key, { saving: false, error: cause instanceof Error ? cause.message : t('Не удалось сохранить') })
      return false
    }
  }

  const removeRow = async (item: Row) => {
    setRow(item.key, { saving: true, error: '' })
    try {
      if (item.kind === 'expense') await api.removeExpense(item.id)
      else await api.removeIncome(item.id)
      setRows(current => current.filter(row => row.key !== item.key))
      onChanged?.()
    } catch (cause) {
      setRow(item.key, { saving: false, error: cause instanceof Error ? cause.message : t('Не удалось удалить') })
    }
  }

  const saveAll = async () => {
    const pending = rows.filter(item => Object.keys(fieldsFor(item)).length > 0)
    if (pending.length === 0) return
    setSavingAll(true)
    let saved = false
    try {
      for (const item of pending) if (await saveRow(item)) saved = true
    } finally {
      setSavingAll(false)
      if (saved) onChanged?.()
    }
  }

  return <section className="workspace section-workspace bulk-edit-session" aria-labelledby="page-title">
    <h1 id="page-title">{t('Проверьте операции')}</h1>
    <p>{t('Сверьте распознанные суммы, категории, даты и комментарии. Исправления сохраняются одной кнопкой.')}</p>
    {error && <p className="error" role="alert">{error}</p>}
    {loading && <p>{t('Загрузка…')}</p>}
    {!loading && rows.length === 0 && !error && <p>{t('Нет операций в списке.')}</p>}
    {!loading && rows.length > 0 && <form onSubmit={event => { event.preventDefault(); void saveAll() }} aria-busy={savingAll}>
      <div className="bulk-edit-list">
        {rows.map(item => {
          const categories = item.kind === 'expense' ? expenseCategories : incomeCategories
          const options = categories.includes(item.category) ? categories : [item.category, ...categories]
          const changed = Object.keys(fieldsFor(item)).length > 0
          const rateNote = entryRateNote(item.original)
          return <div className="bulk-edit-row" data-changed={changed ? 'true' : 'false'} key={item.key}>
            <div className="bulk-edit-row-heading">
              <span className="bulk-edit-kind">{item.kind === 'expense' ? t('Расход') : t('Доход')}</span>
              {changed && <span className="bulk-edit-changed">{t('Изменено')}</span>}
            </div>
            <div className="bulk-edit-fields">
              <label className="bulk-amount-currency">{t('Сумма и валюта')}<span className="bulk-amount-currency-controls"><input aria-label={t('Сумма')} value={item.amount} onChange={event => setRow(item.key, { amount: event.target.value })} inputMode="decimal" disabled={item.saving || savingAll} /><select aria-label={t('Валюта')} value={item.currency} onChange={event => setRow(item.key, { currency: event.target.value })} disabled={item.saving || savingAll}>{(currencyCodes.includes(item.currency) ? currencyCodes : [item.currency, ...currencyCodes]).map(code => <option key={code} value={code}>{code}</option>)}</select></span></label>
              <label className="bulk-edit-comment">{t('Комментарий')}<input value={cleanEntryComment(item.comment)} onChange={event => setRow(item.key, { comment: event.target.value })} disabled={item.saving || savingAll} /></label>
              <label className="bulk-edit-category">{t('Категория')}<select value={item.category} onChange={event => setRow(item.key, { category: event.target.value })} disabled={item.saving || savingAll}>{options.map(category => <option key={category} value={category}>{t(category)}</option>)}</select></label>
            </div>
            <div className="bulk-edit-row-footer">
              <label className="bulk-edit-date">{t('Дата')}<input type="date" value={item.date} onChange={event => setRow(item.key, { date: event.target.value })} disabled={item.saving || savingAll} /></label>
              {rateNote && <span className="bulk-edit-rate">{rateNote}</span>}
              <button type="button" className="danger bulk-edit-delete" onClick={() => void removeRow(item)} disabled={item.saving || savingAll} aria-label={t('Удалить операцию')} title={t('Удалить операцию')}>✕</button>
            </div>
            {item.error && <p className="error" role="alert">{item.error}</p>}
          </div>
        })}
        <div className="bulk-edit-actions">
          <span aria-live="polite">{t('Изменено:')} <strong>{changedCount}</strong></span>
          <div className="bulk-edit-buttons">
            <button type="submit" className="bulk-edit-save" disabled={savingAll || changedCount === 0}>{t('Сохранить изменения')}</button>
            <button type="button" className="bulk-edit-close" onClick={onClose} disabled={savingAll}>{t('Закрыть')}</button>
          </div>
        </div>
      </div>
    </form>}
  </section>
}

function row(kind: RowKind, entry: Entry): Row {
  return {
    key: `${kind}-${entry.id}`,
    kind,
    id: entry.id,
    amount: entryAmount(entry),
    currency: entryCurrency(entry),
    category: entry.category,
    date: entryDate(entry),
    comment: entry.comment,
    original: entry,
    saving: false,
    error: '',
  }
}
