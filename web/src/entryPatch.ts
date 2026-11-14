import type { Entry } from './types'

export type EntryForm = { amount: string; category: string; date: string; comment: string; account_id: number; currency?: string }
export const entryDate = (entry: Entry) => ('spent_at' in entry ? entry.spent_at : entry.received_at)
export function entryAmount(entry: Entry | null) {
  if (!entry) return ''
  return String(entry.source?.amount ?? entry.account_amount ?? entry.amount)
}
export function entryFields(form: EntryForm, entry: Entry | null, dateKey: string, currency: string) {
  const fields: Record<string, unknown> = {}
  if (!entry || form.amount !== entryAmount(entry)) { fields.amount = form.amount; fields.currency = form.currency ?? currency }
  if (!entry || form.category !== entry.category) fields.category = form.category
  if (!entry || form.date !== entryDate(entry)) fields[dateKey] = form.date
  if (!entry || form.comment !== entry.comment) fields.comment = form.comment
  if (!entry || form.account_id !== (entry.account_id ?? 0)) fields.account_id = form.account_id
  return fields
}

export function quickTemplates(entries: Entry[], userID: number, categories: string[]): Entry[] {
  if (!userID) return []
  const allowed = new Set(categories)
  const groups = new Map<string, { item: Entry; count: number }>()
  for (const item of entries) {
    if (item.user_id !== userID || item.transfer_id) continue
    const comment = item.comment.trim()
    if (!comment || (allowed.size > 0 && !allowed.has(item.category))) continue
    const key = `${comment.toLowerCase()}\0${entryAmount(item)}\0${item.source?.currency ?? (item.account_id ? '' : 'RUB')}\0${item.category}\0${item.account_id ?? 0}`
    const existing = groups.get(key)
    if (existing) existing.count++
    else groups.set(key, { item, count: 1 })
  }
  return [...groups.values()]
    .filter(group => group.count >= 2)
    .sort((a, b) => b.count - a.count)
    .slice(0, 4)
    .map(group => group.item)
}

export function rememberedCategory(entries: Entry[], userID: number, comment: string, categories: string[]): string | null {
  const target = comment.trim().toLowerCase().replace(/\s+/g, ' ')
  if (!userID || !target) return null
  const allowed = new Set(categories)
  let best: Entry | null = null
  let bestCorrected = false
  for (const item of entries) {
    if (item.user_id !== userID || item.transfer_id) continue
    if (allowed.size > 0 && !allowed.has(item.category)) continue
    const normalized = item.comment.trim().toLowerCase().replace(/\s+/g, ' ')
    if (normalized !== target) continue
    const corrected = Boolean(item.updated_at && item.created_at && item.updated_at > item.created_at)
    if (!best || (corrected && !bestCorrected)) {
      best = item
      bestCorrected = corrected
    }
  }
  return best ? best.category : null
}
