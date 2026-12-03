import { t } from './i18n.ts'
import type { Entry } from './types'

export type EntryForm = { amount: string; category: string; date: string; comment: string; account_id: number; currency?: string }
export const entryDate = (entry: Entry) => ('spent_at' in entry ? entry.spent_at : entry.received_at)
export function entryAmount(entry: Entry | null) {
  if (!entry) return ''
  return String(entry.source?.amount ?? entry.account_amount ?? entry.amount)
}
export function entryFields(form: EntryForm, entry: Entry | null, dateKey: string, currency: string) {
  const fields: Record<string, unknown> = {}
  const accountChanged = form.account_id !== (entry?.account_id ?? 0)
  const amountChanged = !entry || form.amount !== entryAmount(entry)
  if (amountChanged || (!!entry && accountChanged)) { fields.amount = form.amount; fields.currency = form.currency ?? currency }
  if (!entry || form.category !== entry.category) fields.category = form.category
  if (!entry || form.date !== entryDate(entry)) fields[dateKey] = form.date
  if (!entry || form.comment !== entry.comment) fields.comment = form.comment
  if (!entry || accountChanged) fields.account_id = form.account_id
  const baselineCurrency = entry ? entryCurrency(entry) : currency
  if (form.currency && form.currency !== baselineCurrency) fields.currency = form.currency
  return fields
}

const rateNotePattern = /\s*\(?([0-9]+\.[0-9]{2}) ([A-Z]{3}) по курсу ЦБ ([0-9.]+)\)?$/
const generatedCommentPattern = /^(?:доля по чеку|по чеку:|🧾\s*чек №|чек №|плат[её]ж по кредиту:)/i
const excludedTemplateCategories = new Set(['корректировка остатка', 'комиссии переводов', 'кредиты', 'выгода при обмене'])

const genericCategoryTitles: Record<string, string> = {
  проезд: 'транспорт',
  'общественный транспорт': 'транспорт',
  дорога: 'транспорт',
  транспорт: 'транспорт',
  еда: 'продукты',
  продуктовый: 'продукты',
  'продукты питания': 'продукты',
  продукты: 'продукты',
  фастфуд: 'фастфуд и перекусы',
  'фаст фуд': 'фастфуд и перекусы',
  перекус: 'фастфуд и перекусы',
  перекусы: 'фастфуд и перекусы',
  'фастфуд и перекусы': 'фастфуд и перекусы',
  кафе: 'кафе и рестораны',
  ресторан: 'кафе и рестораны',
  рестораны: 'кафе и рестораны',
  'кафе и рестораны': 'кафе и рестораны',
  здоровье: 'здоровье и аптека',
  аптека: 'здоровье и аптека',
  лекарства: 'здоровье и аптека',
  лекарство: 'здоровье и аптека',
  'здоровье и аптека': 'здоровье и аптека',
  личное: 'личное',
  'личные расходы': 'личное',
  развлечения: 'развлечения',
  развлечение: 'развлечения',
  досуг: 'развлечения',
  сигареты: 'сигареты',
  сигарета: 'сигареты',
  'пачка сигарет': 'сигареты',
  табак: 'сигареты',
  красота: 'красота и уход',
  уход: 'красота и уход',
  'красота и уход': 'красота и уход',
  'связь и интернет': 'связь и интернет',
  подписки: 'подписки',
  подписка: 'подписки',
  подарки: 'подарки',
  подарок: 'подарки',
  'одежда и обувь': 'одежда и обувь',
  прочее: 'прочее и непредвиденное',
  разное: 'прочее и непредвиденное',
  другое: 'прочее и непредвиденное',
  непредвиденное: 'прочее и непредвиденное',
  'прочее и непредвиденное': 'прочее и непредвиденное',
  жилье: 'жильё и ЖКХ',
  жкх: 'жильё и ЖКХ',
  коммуналка: 'жильё и ЖКХ',
  коммунальные: 'жильё и ЖКХ',
  'коммунальные услуги': 'жильё и ЖКХ',
  квартплата: 'жильё и ЖКХ',
  'жилье и жкх': 'жильё и ЖКХ',
  покупки: 'покупки и хотелки',
  покупка: 'покупки и хотелки',
  хотелки: 'покупки и хотелки',
  шопинг: 'покупки и хотелки',
  'покупки и хотелки': 'покупки и хотелки',
  налоги: 'налоги',
  налог: 'налоги',
  техника: 'техника',
  электроника: 'техника',
  путешествия: 'путешествия',
  путешествие: 'путешествия',
  автомобиль: 'автомобиль',
  авто: 'автомобиль',
  машина: 'автомобиль',
}

const specificItemAliases: Record<string, string> = {
  бензин: 'бензин',
  топливо: 'бензин',
  заправка: 'бензин',
  азс: 'бензин',
  парковка: 'парковка',
  стоянка: 'парковка',
  'бизнес ланч': 'обед',
  ланч: 'обед',
  обед: 'обед',
  'мобильная связь': 'связь',
  'сотовая связь': 'связь',
  'домашний интернет': 'интернет',
  стрижка: 'стрижка',
  барбершоп: 'стрижка',
  парикмахерская: 'стрижка',
}

export function cleanEntryComment(raw: string): string {
  return raw.replace(rateNotePattern, '').trim().replace(/\s+/g, ' ')
}

export function entryCurrency(entry: Entry) {
  return entry.source?.currency || entry.comment.match(rateNotePattern)?.[2] || 'RUB'
}

export function entryRateNote(entry: Entry) {
  const source = entry.source
  if (source?.currency && source.currency !== 'RUB') return t('ЦБ {rate}', { rate: source.rate })
  const [, , , rate] = entry.comment.match(rateNotePattern) ?? []
  return rate ? t('ЦБ {rate}', { rate }) : ''
}

function normalizeQuickTitle(raw: string): string {
  let norm = raw
    .toLowerCase()
    .replace(/ё/g, 'е')
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim()
    .replace(/\s+/g, ' ')
  for (const prefix of ['на ', 'за ']) {
    if (norm.startsWith(prefix) && norm.length > prefix.length) {
      norm = norm.slice(prefix.length)
      break
    }
  }
  return norm
}

function quickConcept(clean: string, category: string): { concept: string; isGeneric: boolean } {
  const norm = normalizeQuickTitle(clean)
  if (!norm || norm === normalizeQuickTitle(category)) return { concept: `cat:${category}`, isGeneric: true }
  const generic = genericCategoryTitles[norm]
  if (generic) return { concept: `cat:${generic}`, isGeneric: true }
  return { concept: `item:${specificItemAliases[norm] ?? norm}`, isGeneric: false }
}

function trimQuickPreposition(clean: string): { trimmed: string; hadPrep: boolean } {
  const lower = clean.toLowerCase()
  for (const prefix of ['на ', 'за ']) {
    if (lower.startsWith(prefix)) {
      const rest = clean.slice(prefix.length).trim()
      if (rest) return { trimmed: rest, hadPrep: true }
    }
  }
  return { trimmed: clean, hadPrep: false }
}

export function quickTemplates(entries: Entry[], userID: number, categories: string[]): Entry[] {
  if (!userID) return []
  const allowed = new Set(categories)
  type Variant = { item: Entry; comment: string; hadPrep: boolean; count: number; order: number }
  type Candidate = {
    concept: string
    isGeneric: boolean
    count: number
    order: number
    variants: Map<string, Variant>
    winner?: Entry
  }
  const byExact = new Map<string, Candidate>()
  entries.forEach((item, order) => {
    if (item.user_id !== userID || item.transfer_id) return
    if (excludedTemplateCategories.has(item.category)) return
    if (allowed.size > 0 && !allowed.has(item.category)) return
    const comment = cleanEntryComment(item.comment)
    if (generatedCommentPattern.test(comment)) return
    const { concept, isGeneric } = quickConcept(comment, item.category)
    const currency = item.source?.currency ?? (item.account_id ? '' : 'RUB')
    const exactKey = `${concept}\0${entryAmount(item)}\0${currency}\0${item.account_id ?? 0}`
    let bucket = byExact.get(exactKey)
    if (!bucket) {
      bucket = { concept, isGeneric, count: 0, order, variants: new Map() }
      byExact.set(exactKey, bucket)
    }
    bucket.count++
    if (order < bucket.order) bucket.order = order
    const { trimmed, hadPrep } = trimQuickPreposition(comment)
    const vKey = `${normalizeQuickTitle(comment)}\0${item.category}`
    const existing = bucket.variants.get(vKey)
    if (existing) {
      existing.count++
      if (existing.hadPrep && !hadPrep) {
        existing.item = item
        existing.comment = trimmed
        existing.hadPrep = false
      } else if (order < existing.order && (!hadPrep || existing.hadPrep)) {
        existing.item = item
        existing.comment = trimmed
        existing.hadPrep = hadPrep
      }
      if (order < existing.order) existing.order = order
    } else {
      bucket.variants.set(vKey, { item, comment: trimmed, hadPrep, count: 1, order })
    }
  })

  const compareCandidates = (a: Candidate, b: Candidate) => b.count - a.count || a.order - b.order
  const byConcept = new Map<string, Candidate>()
  for (const candidate of byExact.values()) {
    if (candidate.count < 2) continue
    const bestVariant = [...candidate.variants.values()].sort((a, b) => (
      b.count - a.count ||
      Number(Boolean(b.comment)) - Number(Boolean(a.comment)) ||
      a.order - b.order
    ))[0]
    candidate.winner = { ...bestVariant.item, comment: bestVariant.comment }
    const prev = byConcept.get(candidate.concept)
    if (!prev || compareCandidates(candidate, prev) < 0) byConcept.set(candidate.concept, candidate)
  }

  const slotOf = (entry: Entry) => `${entry.category}\0${entryAmount(entry)}\0${entry.source?.currency ?? (entry.account_id ? '' : 'RUB')}\0${entry.account_id ?? 0}`
  const specificBySlot = new Map<string, Candidate>()
  for (const candidate of byConcept.values()) {
    if (candidate.isGeneric || !candidate.winner) continue
    const slot = slotOf(candidate.winner)
    const prev = specificBySlot.get(slot)
    if (!prev || compareCandidates(candidate, prev) < 0) specificBySlot.set(slot, candidate)
  }

  const deduped: Candidate[] = []
  for (const candidate of byConcept.values()) {
    if (!candidate.winner) continue
    if (candidate.isGeneric) {
      const specific = specificBySlot.get(slotOf(candidate.winner))
      if (specific) {
        if (compareCandidates(candidate, specific) < 0) specific.winner = candidate.winner
        specific.count += candidate.count
        if (candidate.order < specific.order) specific.order = candidate.order
        continue
      }
    }
    deduped.push(candidate)
  }

  return deduped
    .sort(compareCandidates)
    .slice(0, 4)
    .map(group => group.winner!)
}

export function rememberedCategory(entries: Entry[], userID: number, comment: string, categories: string[]): string | null {
  const target = cleanEntryComment(comment).toLowerCase()
  if (!userID || !target) return null
  const allowed = new Set(categories)
  let best: Entry | null = null
  let bestCorrected = false
  for (const item of entries) {
    if (item.user_id !== userID || item.transfer_id) continue
    if (allowed.size > 0 && !allowed.has(item.category)) continue
    const normalized = cleanEntryComment(item.comment).toLowerCase()
    if (normalized !== target) continue
    const corrected = Boolean(item.updated_at && item.created_at && item.updated_at > item.created_at)
    if (!best || (corrected && !bestCorrected)) {
      best = item
      bestCorrected = corrected
    }
  }
  return best ? best.category : null
}
