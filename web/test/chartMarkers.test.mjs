import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mapTradeMarkers, priceTradeMarkers, markerPopoverStyle, summarizeTradeMarker } from '../src/chartMarkers.ts'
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
    ariaLabel: `Покупка 10.05.2026: ${formatMoney(500, 'USD')}`,
    tickerLabel: undefined,
    qtyLabel: undefined,
    priceLabel: `по ${formatPrice(1000, 'USD')}`,
    dateLabel: '10.05.2026',
    primary: formatMoney(500, 'USD'),
  })

  assert.deepEqual(summarizeTradeMarker(sellMarker, false), {
    kind: 'sell',
    ariaLabel: `Продажа 12.05.2026: ${formatMoney(300, 'USD')}`,
    tickerLabel: undefined,
    qtyLabel: undefined,
    priceLabel: `по ${formatPrice(1200, 'USD')}`,
    dateLabel: '12.05.2026',
    primary: formatMoney(300, 'USD'),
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
    ariaLabel: `Покупка 03.05.2026–04.05.2026: ${formatMoney(800, 'USD')}`,
    tickerLabel: 'BTC, ETH',
    qtyLabel: undefined,
    priceLabel: undefined,
    dateLabel: '03.05.2026–04.05.2026',
    primary: formatMoney(800, 'USD'),
  })

  assert.deepEqual(summarizeTradeMarker(sellMarker, true), {
    kind: 'sell',
    ariaLabel: `Продажа BTC 04.05.2026: ${formatMoney(620, 'USD')}`,
    tickerLabel: 'BTC',
    qtyLabel: undefined,
    priceLabel: `по ${formatPrice(1240, 'USD')}`,
    dateLabel: '04.05.2026',
    primary: formatMoney(620, 'USD'),
    result: { text: `+${formatMoney(120, 'USD')}`, tone: 'profit' },
  })
})

test('summarizeTradeMarker hides quantity for fractional amounts and shows integer counts', () => {
  const [fractionalBuy, integerBuy, fractionalSell] = mapTradeMarkers(
    ['2026-05-10', '2026-05-11', '2026-05-12'],
    [lot({ quantity: 1.23656789, cost: 500, cost_currency: 'USD', bought_at: '2026-05-10' }), lot({ id: 2, quantity: 3, cost: 300, cost_currency: 'USD', bought_at: '2026-05-11' })],
    [sale({ quantity: 0.03245678, proceeds: 100, profit: 10, currency: 'USD', sold_at: '2026-05-12' })],
  )

  assert.equal(summarizeTradeMarker(fractionalBuy, false).qtyLabel, undefined)
  assert.equal(summarizeTradeMarker(fractionalSell, false).qtyLabel, undefined)
  assert.equal(summarizeTradeMarker(integerBuy, false).qtyLabel, '+3 шт.')
})

test('markerPopoverStyle places popover adjacent to marker within chart bounds', () => {
  assert.deepEqual(
    markerPopoverStyle({ bars: false, leftPct: 20, pointTopPct: 30, above: false, groupIndex: 0, groupSize: 1 }),
    { left: 'calc(20.00% + 12px)', maxWidth: 'min(220px, calc(80.00% - 14px))', top: 'calc(30.00% + 10px)' },
  )

  assert.deepEqual(
    markerPopoverStyle({ bars: false, leftPct: 80, pointTopPct: 65, above: false, groupIndex: 0, groupSize: 1 }),
    { right: 'calc(20.00% + 12px)', maxWidth: 'min(220px, calc(80.00% - 14px))', bottom: 'calc(35.00% - 28px)' },
  )

  assert.deepEqual(
    markerPopoverStyle({ bars: false, leftPct: 75, pointTopPct: 85, above: true, groupIndex: 0, groupSize: 2 }),
    { right: 'calc(25.00% + 12px)', maxWidth: 'min(220px, calc(75.00% - 14px))', bottom: 'calc(15.00% + 30px)' },
  )

  assert.deepEqual(
    markerPopoverStyle({ bars: true, leftPct: 40, pointTopPct: 50, above: false, groupIndex: 0, groupSize: 2 }),
    { left: 'calc(40.00% + 12px)', maxWidth: 'min(220px, calc(60.00% - 14px))', bottom: '24px' },
  )
})


test('asset markers keep individual unit prices on one date without inventing missing prices', () => {
  const markers = mapTradeMarkers(
    ['2026-05-10', '2026-05-11'],
    [lot({ id: 1 }), lot({ id: 2 }), lot({ id: 3 })],
    [sale({ id: 1, sold_at: '2026-05-10' })],
  )
  assert.deepEqual(priceTradeMarkers(markers, { 'buy-1': 132, 'buy-2': 135, 'sell-1': 134 })
    .map(({ id, index, price }) => [id, index, price]),
    [['buy-1', 0, 132], ['buy-2', 0, 135], ['sell-1', 0, 134]])
})
