import { useEffect, useState } from 'react'
import { api } from './api'
import { entryAmount, entryDate, entryFields } from './entryPatch'
import type { Entry } from './types'

type RowKind = 'expense' | 'income'
type Row = {
  key: string
  kind: RowKind
  id: number
  amount: string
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
      .catch((cause: Error) => { if (active) setError(cause.message || 'Не удалось загрузить список операций') })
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

  const saveRow = async (item: Row): Promise<boolean> => {
    setRow(item.key, { saving: true, error: '' })
    try {
      const dateKey = item.kind === 'expense' ? 'spent_at' : 'received_at'
      const currency = item.original.source?.currency ?? 'RUB'
      const fields = entryFields({
        amount: item.amount,
        category: item.category,
        date: item.date,
        comment: item.comment,
        account_id: item.original.account_id ?? 0,
        currency: item.original.source?.currency,
      }, item.original, dateKey, currency)
      const saved = item.kind === 'expense'
        ? await api.updateExpense(item.id, fields as never)
        : await api.updateIncome(item.id, fields as never)
      setRow(item.key, {
        original: saved,
        amount: entryAmount(saved),
        category: saved.category,
        date: entryDate(saved),
        comment: saved.comment,
        saving: false,
        error: '',
      })
      onChanged?.()
      return true
    } catch (cause) {
      setRow(item.key, { saving: false, error: cause instanceof Error ? cause.message : 'Не удалось сохранить' })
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
      setRow(item.key, { saving: false, error: cause instanceof Error ? cause.message : 'Не удалось удалить' })
    }
  }

  const saveAll = async () => {
    setSavingAll(true)
    try {
      for (const item of rows) await saveRow(item)
    } finally {
      setSavingAll(false)
    }
  }

  return <section className="workspace section-workspace bulk-edit-session" aria-labelledby="page-title">
    <h1 id="page-title">Массовое редактирование</h1>
    <p>Отдельные операции из последнего разбора. Можно сохранить по строкам или всё сразу.</p>
    {error && <p className="error" role="alert">{error}</p>}
    {loading && <p>Загрузка…</p>}
    {!loading && rows.length === 0 && !error && <p>Нет операций в списке.</p>}
    <form onSubmit={event => { event.preventDefault(); void saveAll() }}>
      {rows.map(item => {
        const categories = item.kind === 'expense' ? expenseCategories : incomeCategories
        const options = categories.includes(item.category) ? categories : [item.category, ...categories]
        return <div className="bulk-edit-row" key={item.key}>
          <span className="bulk-edit-kind">{item.kind === 'expense' ? 'Расход' : 'Доход'}</span>
          <label>Сумма<input value={item.amount} onChange={event => setRow(item.key, { amount: event.target.value })} inputMode="decimal" /></label>
          <label>Категория<select value={item.category} onChange={event => setRow(item.key, { category: event.target.value })}>{options.map(category => <option key={category} value={category}>{category}</option>)}</select></label>
          <label>Дата<input type="date" value={item.date} onChange={event => setRow(item.key, { date: event.target.value })} /></label>
          <label>Комментарий<input value={item.comment} onChange={event => setRow(item.key, { comment: event.target.value })} /></label>
          <button type="button" onClick={() => void saveRow(item)} disabled={item.saving || savingAll}>Сохранить</button>
          <button type="button" className="danger" onClick={() => void removeRow(item)} disabled={item.saving || savingAll} aria-label="Удалить операцию">✕</button>
          {item.error && <p className="error" role="alert">{item.error}</p>}
        </div>
      })}
      <div className="bulk-edit-actions">
        <button type="submit" disabled={savingAll || rows.length === 0}>Сохранить всё</button>
        <button type="button" onClick={onClose} disabled={savingAll}>Закрыть</button>
      </div>
    </form>
  </section>
}

function row(kind: RowKind, entry: Entry): Row {
  return {
    key: `${kind}-${entry.id}`,
    kind,
    id: entry.id,
    amount: entryAmount(entry),
    category: entry.category,
    date: entryDate(entry),
    comment: entry.comment,
    original: entry,
    saving: false,
    error: '',
  }
}
