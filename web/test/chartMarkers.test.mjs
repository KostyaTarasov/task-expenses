import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mapTradeMarkers, summarizeTradeMarker } from '../src/chartMarkers.ts'
import { formatMoney, formatPrice } from '../src/format.ts'

const lot = (fields) => ({
  id: 1,
  user_id: 1,
  asset_type: 'crypto',
  ticker: 'BTC',
  quantity: 0.5,
  cost: 500,
  cost_currency: 'USD',
  bought_at: '2026-05-10',
  pre_start: false,
  comment: '',
  account_id: null,
  created_at: '2026-05-10T00:00:00Z',
  updated_at: '2026-05-10T00:00:00Z',
  ...fields,
})

const sale = (fields) => ({
  id: 1,
  user_id: 1,
  asset_type: 'crypto',
  ticker: 'BTC',
  quantity: 0.5,
  proceeds: 620,
  currency: 'USD',
  sold_at: '2026-05-12',
  comment: '',
  account_id: null,
  created_at: '2026-05-12T00:00:00Z',
  basis: 500,
  profit: 120,
  ...fields,
})

test('daily mode matches exact dates and separates buy and sell on the same date', () => {
  const dates = ['2026-05-10', '2026-05-11', '2026-05-12']
  const lots = [
    lot({ id: 1, bought_at: '2026-05-09' }),
    lot({ id: 2, bought_at: '2026-05-10', cost: 300 }),
    lot({ id: 3, bought_at: '2026-05-10', cost: 200 }),
    lot({ id: 4, bought_at: '2026-05-12', cost: 400 }),
  ]
  const sales = [
    sale({ id: 1, sold_at: '2026-05-12', proceeds: 620 }),
    sale({ id: 2, sold_at: '2026-05-13', proceeds: 100 }),
  ]

  const markers = mapTradeMarkers(dates, lots, sales)
  assert.deepEqual(
    markers.map(m => [m.id, m.index, m.kind, m.kind === 'buy' ? m.lots.length : m.sales.length]),
    [
      ['buy-2026-05-10', 0, 'buy', 2],
      ['buy-2026-05-12', 2, 'buy', 1],
      ['sell-2026-05-12', 2, 'sell', 1],
    ],
  )
})

test('bucketed mode maps trades inside period intervals to their bucket index', () => {
  const bucketDates = ['2026-05-02', '2026-05-04', '2026-05-06']
  const lots = [
    lot({ id: 1, bought_at: '2026-04-30' }),
    lot({ id: 2, bought_at: '2026-05-01' }),
    lot({ id: 3, bought_at: '2026-05-02' }),
    lot({ id: 4, bought_at: '2026-05-03' }),
    lot({ id: 5, bought_at: '2026-05-07' }),
  ]
  const sales = [
    sale({ id: 1, sold_at: '2026-05-05' }),
    sale({ id: 2, sold_at: '2026-05-06' }),
  ]

  const markers = mapTradeMarkers(bucketDates, lots, sales, '2026-05-01')
  assert.deepEqual(
    markers.map(m => [m.id, m.index, m.kind, m.kind === 'buy' ? m.lots.map(l => l.id) : m.sales.map(s => s.id)]),
    [
      ['buy-2026-05-02', 0, 'buy', [2, 3]],
      ['buy-2026-05-04', 1, 'buy', [4]],
      ['sell-2026-05-06', 2, 'sell', [1, 2]],
    ],
  )
})

test('summarizeTradeMarker formats single-asset buy and sell summaries', () => {
  const [buyMarker, sellMarker] = mapTradeMarkers(
    ['2026-05-10', '2026-05-12'],
    [lot({ quantity: 0.5, cost: 500, cost_currency: 'USD', bought_at: '2026-05-10' })],
    [sale({ quantity: 0.25, proceeds: 300, profit: -40, currency: 'USD', sold_at: '2026-05-12' })],
  )

  assert.deepEqual(summarizeTradeMarker(buyMarker, false), {
    kind: 'buy',
    title: 'Покупка',
    dateLabel: '10.05.2026',
    primary: formatMoney(500, 'USD'),
    detail: `+0,5 шт. · по ${formatPrice(1000, 'USD')}`,
  })

  assert.deepEqual(summarizeTradeMarker(sellMarker, false), {
    kind: 'sell',
    title: 'Продажа',
    dateLabel: '12.05.2026',
    primary: formatMoney(300, 'USD'),
    detail: '−0,25 шт.',
    result: { text: `−${formatMoney(40, 'USD')}`, tone: 'loss' },
  })
})

test('summarizeTradeMarker lists tickers on whole-portfolio buckets and aggregates profit', () => {
  const [buyMarker, sellMarker] = mapTradeMarkers(
    ['2026-05-04'],
    [
      lot({ id: 1, ticker: 'BTC', cost: 500, bought_at: '2026-05-03' }),
      lot({ id: 2, ticker: 'ETH', cost: 300, bought_at: '2026-05-04' }),
    ],
    [
      sale({ id: 1, ticker: 'BTC', proceeds: 620, profit: 120, sold_at: '2026-05-04' }),
    ],
    '2026-05-03',
  )

  assert.deepEqual(summarizeTradeMarker(buyMarker, true), {
    kind: 'buy',
    title: 'Покупка',
    dateLabel: '03.05.2026–04.05.2026',
    primary: formatMoney(800, 'USD'),
    detail: 'BTC, ETH',
  })

  assert.deepEqual(summarizeTradeMarker(sellMarker, true), {
    kind: 'sell',
    title: 'Продажа BTC',
    dateLabel: '04.05.2026',
    primary: formatMoney(620, 'USD'),
    detail: '−0,5 шт.',
    result: { text: `+${formatMoney(120, 'USD')}`, tone: 'profit' },
  })
})
