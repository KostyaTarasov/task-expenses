import { t } from './i18n.ts'
import type { CategoryAmount, Entry, ExpenseList, Filters } from './types'

type SubscriptionFilters = Pick<Filters, 'user_id' | 'from' | 'to' | 'display_currency'>

export async function loadSubscriptionEntries(
  { user_id, from, to, display_currency }: SubscriptionFilters,
  list: (filters: Filters, signal: AbortSignal) => Promise<ExpenseList>,
  signal: AbortSignal,
): Promise<Entry[]> {
  const entries = new Map<number, Entry>()
  let offset = 0
  while (!signal.aborted) {
    const page = await list({ user_id, from, to, display_currency, category: 'подписки', limit: '100', offset: String(offset) }, signal)
    if (page.display?.currency !== display_currency || page.items.some(item => !item.display)) {
      throw new Error(t('Не удалось получить суммы подписок в выбранной валюте.'))
    }
    for (const item of page.items) entries.set(item.id, item)
    offset += page.items.length
    if (offset >= page.total_count) break
    if (!page.items.length) throw new Error(t('Список подписок изменился во время загрузки.'))
  }
  return [...entries.values()]
}

export type SubscriptionServiceGroup = {
  key: string
  title: string
  count: number
  totalAmount: number
  lastAmount: number
  lastDate: string
  latestEntry: Entry
}

export type SubscriptionsSummary = {
  totalAmount: number
  sharePercent: number
  services: SubscriptionServiceGroup[]
}

function entryDay(entry: Entry): string {
  return 'spent_at' in entry ? entry.spent_at : entry.received_at
}

function entryShownAmount(entry: Entry): number {
  return entry.display ? entry.display.amount : entry.amount
}

function cleanSubscriptionTitle(comment: string): string {
  const withoutRate = comment.replace(/\s*\((?:\d[\d\s.,]*\s*[A-Z]{3}\s+)?по курсу[^)]*\)\s*$/i, '')
  const normalized = withoutRate.trim().replace(/\s+/g, ' ')
  return normalized || t('Подписка без названия')
}

export function buildSubscriptionsSummary(
  categories: CategoryAmount[],
  items: Entry[],
  viewerID = 0,
): SubscriptionsSummary | null {
  const reportSub = categories.find(item => item.category === 'подписки')
  const reportTotal = categories.reduce((sum, item) => sum + (item.amount > 0 ? item.amount : 0), 0)
  const ownItems = items.filter(
    item => item.category === 'подписки' && (viewerID <= 0 || item.user_id === viewerID),
  )

  const itemsTotal = ownItems.reduce((sum, item) => sum + entryShownAmount(item), 0)
  const totalAmount = reportSub && reportSub.amount > 0 ? reportSub.amount : itemsTotal
  if (totalAmount <= 0 && ownItems.length === 0) {
    return null
  }

  const sharePercent = reportTotal > 0 && totalAmount > 0
    ? Math.max(1, Math.round((totalAmount / reportTotal) * 100))
    : 0

  const byKey = new Map<string, SubscriptionServiceGroup>()
  for (const item of ownItems) {
    const title = cleanSubscriptionTitle(item.comment || '')
    const key = title.toLowerCase()
    const amount = entryShownAmount(item)
    const date = entryDay(item)
    const existing = byKey.get(key)
    if (!existing) {
      byKey.set(key, {
        key,
        title,
        count: 1,
        totalAmount: amount,
        lastAmount: amount,
        lastDate: date,
        latestEntry: item,
      })
      continue
    }
    existing.count += 1
    existing.totalAmount += amount
    if (date > existing.lastDate || (date === existing.lastDate && item.id > existing.latestEntry.id)) {
      existing.lastDate = date
      existing.lastAmount = amount
      existing.latestEntry = item
      existing.title = title
    }
  }

  const services = Array.from(byKey.values())
    .sort((a, b) => b.totalAmount - a.totalAmount || b.lastDate.localeCompare(a.lastDate))
    .slice(0, 6)

  return {
    totalAmount,
    sharePercent,
    services,
  }
}
