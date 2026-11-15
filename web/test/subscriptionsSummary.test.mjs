import { test } from 'node:test'
import assert from 'node:assert/strict'
import { buildSubscriptionsSummary, loadSubscriptionEntries } from '../src/subscriptionsSummary.ts'

test('loads every page of subscriptions with independent period and currency filters', async () => {
  const rows = Array.from({ length: 101 }, (_, index) => ({
    id: 101 - index,
    user_id: 7,
    category: 'подписки',
    spent_at: '2026-11-01',
    comment: index === 100 ? 'Видео' : 'Музыка',
    display: { amount: index === 100 ? 150 : 1 },
  }))
  const filters = { user_id: '7', from: '2026-11-01', to: '2026-11-30', display_currency: 'GEL' }
  const signal = new AbortController().signal
  const offsets = []
  const entries = await loadSubscriptionEntries(filters, async (request, requestSignal) => {
    const { offset, ...query } = request
    assert.deepEqual(query, { ...filters, category: 'подписки', limit: '100' })
    assert.equal(requestSignal, signal)
    offsets.push(Number(offset))
    return { items: rows.slice(Number(offset), Number(offset) + 100), total_count: rows.length, display: { currency: 'GEL' } }
  }, signal)
  assert.deepEqual(offsets, [0, 100])
  const summary = buildSubscriptionsSummary([], entries, 7)
  assert.equal(summary.totalAmount, 250)
  assert.deepEqual(summary.services.map(({ title, count }) => [title, count]), [['Видео', 1], ['Музыка', 100]])
})

test('returns null when there are no subscription expenses', () => {
  const result = buildSubscriptionsSummary(
    [{ category: 'продукты', amount: 15000 }],
    [{ id: 1, user_id: 7, amount: 500, category: 'продукты', spent_at: '2026-11-10', comment: 'молоко', created_at: '' }],
    7,
  )
  assert.equal(result, null)
})

test('groups own subscription entries and keeps latest entry for manual repeat', () => {
  const categories = [
    { category: 'продукты', amount: 18000 },
    { category: 'подписки', amount: 2000 },
  ]
  const items = [
    { id: 1, user_id: 7, amount: 399, display: { amount: 399, original_amount: 399, original_currency: 'RUB' }, category: 'подписки', spent_at: '2026-10-12', comment: 'Яндекс Плюс', created_at: '' },
    { id: 2, user_id: 7, amount: 399, display: { amount: 399, original_amount: 399, original_currency: 'RUB' }, category: 'подписки', spent_at: '2026-11-12', comment: '  яндекс   плюс ', created_at: '' },
    { id: 3, user_id: 7, amount: 1201, display: { amount: 1201, original_amount: 12, original_currency: 'USD' }, category: 'подписки', spent_at: '2026-11-05', comment: 'YouTube Premium (12 USD по курсу 100.08 ₽)', created_at: '' },
    { id: 4, user_id: 99, amount: 999, display: { amount: 999, original_amount: 999, original_currency: 'RUB' }, category: 'подписки', spent_at: '2026-11-11', comment: 'Чужая подписка', created_at: '' },
  ]

  const summary = buildSubscriptionsSummary(categories, items, 7)
  assert.ok(summary)
  assert.equal(summary.totalAmount, 2000)
  assert.equal(summary.sharePercent, 10)
  assert.equal(summary.services.length, 2)
  assert.equal(summary.services[0].title, 'YouTube Premium')
  assert.equal(summary.services[0].count, 1)
  assert.equal(summary.services[0].lastAmount, 1201)
  assert.equal(summary.services[1].key, 'яндекс плюс')
  assert.equal(summary.services[1].count, 2)
  assert.equal(summary.services[1].totalAmount, 798)
  assert.equal(summary.services[1].lastDate, '2026-11-12')
  assert.equal(summary.services[1].latestEntry.id, 2)
})
