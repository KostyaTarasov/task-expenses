import assert from 'node:assert/strict'
import test from 'node:test'
import { entryAmount, entryFields, quickTemplates, rememberedCategory } from '../src/entryPatch.ts'

test('rememberedCategory prefers corrected user entry and ignores foreign users', () => {
  const entries = [
    { id: 4, user_id: 2, amount: 500, category: 'развлечения', spent_at: '2026-11-04', comment: 'Магнит у дома', created_at: '2026-11-04T10:00:00Z', updated_at: '2026-11-04T12:00:00Z' },
    { id: 3, user_id: 1, amount: 300, category: 'продукты', spent_at: '2026-11-03', comment: 'Магнит у дома', created_at: '2026-11-03T10:00:00Z', updated_at: '2026-11-03T10:00:00Z' },
    { id: 2, user_id: 1, amount: 450, category: 'дом и ремонт', spent_at: '2026-11-02', comment: 'магнит у дома', created_at: '2026-11-02T10:00:00Z', updated_at: '2026-11-02T11:00:00Z' },
  ]
  const categories = ['продукты', 'дом и ремонт', 'кафе']
  assert.equal(rememberedCategory(entries, 1, '  Магнит   у дома ', categories), 'дом и ремонт')
  assert.equal(rememberedCategory(entries, 1, 'Чужой магазин', categories), null)
})

test('quickTemplates returns only repeated operations of the current user', () => {
  const entries = [
    { id: 1, user_id: 1, amount: 250, category: 'кафе', spent_at: '2026-11-04', comment: 'Кофе' },
    { id: 2, user_id: 1, amount: 250, category: 'кафе', spent_at: '2026-11-03', comment: 'Кофе' },
    { id: 3, user_id: 1, amount: 900, category: 'продукты', spent_at: '2026-11-02', comment: 'Разовая покупка' },
    { id: 4, user_id: 2, amount: 400, category: 'такси', spent_at: '2026-11-04', comment: 'Такси' },
    { id: 5, user_id: 2, amount: 400, category: 'такси', spent_at: '2026-11-03', comment: 'Такси' },
  ]
  const templates = quickTemplates(entries, 1, ['кафе', 'продукты', 'такси'])
  assert.equal(templates.length, 1)
  assert.equal(templates[0].comment, 'Кофе')
})

test('quickTemplates merges transport synonyms, strips rate notes, and skips receipt shares', () => {
  const entries = [
    { id: 10, user_id: 1, amount: 31.68, category: 'транспорт', spent_at: '2026-11-06', comment: 'Проезд (1.00 GEL по курсу ЦБ 31.6760)', source: { amount: 1, currency: 'GEL', rate: 31.676, date: '2026-11-06' } },
    { id: 9, user_id: 1, amount: 31.80, category: 'транспорт', spent_at: '2026-11-05', comment: 'Транспорт (1.00 GEL по курсу ЦБ 31.8000)', source: { amount: 1, currency: 'GEL', rate: 31.8, date: '2026-11-05' } },
    { id: 8, user_id: 1, amount: 1200, category: 'кафе и рестораны', spent_at: '2026-11-04', comment: 'Доля по чеку (сервис, чаевые и скидки включены)' },
    { id: 7, user_id: 1, amount: 1200, category: 'кафе и рестораны', spent_at: '2026-11-03', comment: 'Доля по чеку (сервис, чаевые и скидки включены)' },
    { id: 6, user_id: 1, amount: 800, category: 'кафе и рестораны', spent_at: '2026-11-02', comment: 'По чеку: Хинкали 25.00' },
    { id: 5, user_id: 1, amount: 800, category: 'кафе и рестораны', spent_at: '2026-11-01', comment: 'По чеку: Хинкали 25.00' },
    { id: 4, user_id: 1, amount: 500, category: 'кафе и рестораны', spent_at: '2026-11-01', comment: '🧾 Чек №123456 от 2026-11-01: поровну по чеку' },
    { id: 3, user_id: 1, amount: 500, category: 'кафе и рестораны', spent_at: '2026-11-01', comment: '🧾 Чек №123456 от 2026-11-01: поровну по чеку' },
  ]
  const templates = quickTemplates(entries, 1, ['транспорт', 'кафе и рестораны'])
  assert.equal(templates.length, 1)
  assert.equal(templates[0].comment, 'Проезд')
})

test('moving an expense to a ruble account re-sends amount in rubles, not original GEL', () => {
  const entry = {
    id: 1, user_id: 1, amount: 200000, category: 'прочее и непредвиденное', spent_at: '2026-12-01', comment: 'x',
    account_id: 1, account_amount: 2000, transfer_id: null, created_at: '', updated_at: '',
    source: { amount: 2000, currency: 'GEL', rate: 25, date: '2026-12-01' },
  }
  const form = { amount: entryAmount(entry), category: entry.category, date: entry.spent_at, comment: entry.comment, account_id: 2 }
  assert.deepEqual(entryFields(form, entry, 'spent_at', 'RUB'), { amount: '2000', currency: 'RUB', account_id: 2 })
})

test('choosing a ruble account clears sticky source currency', () => {
  const entry = {
    id: 1, user_id: 1, amount: 200000, category: 'прочее и непредвиденное', spent_at: '2026-12-01', comment: 'x',
    account_id: 1, account_amount: 2000, transfer_id: null, created_at: '', updated_at: '',
    source: { amount: 2000, currency: 'GEL', rate: 25, date: '2026-12-01' },
  }
  const form = { amount: '2000', category: entry.category, date: entry.spent_at, comment: entry.comment, account_id: 2, currency: undefined }
  assert.equal(form.currency, undefined)
  assert.equal(entryFields(form, entry, 'spent_at', 'RUB').currency, 'RUB')
})
