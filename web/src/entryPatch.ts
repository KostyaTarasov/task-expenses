import type { Entry } from './types'

export type EntryForm = { amount: string; category: string; date: string; comment: string; account_id: number }
export const entryDate = (entry: Entry) => ('spent_at' in entry ? entry.spent_at : entry.received_at)
export function entryAmount(entry: Entry | null) {
  if (!entry) return ''
  return String(entry.account_amount ?? entry.amount)
}
export function entryFields(form: EntryForm, entry: Entry | null, dateKey: string, currency: string) {
  const fields: Record<string, unknown> = {}
  if (!entry || form.amount !== entryAmount(entry)) { fields.amount = form.amount; fields.currency = currency }
  if (!entry || form.category !== entry.category) fields.category = form.category
  if (!entry || form.date !== entryDate(entry)) fields[dateKey] = form.date
  if (!entry || form.comment !== entry.comment) fields.comment = form.comment
  if (!entry || form.account_id !== (entry.account_id ?? 0)) fields.account_id = form.account_id
  return fields
}
