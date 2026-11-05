import { test } from 'node:test'
import assert from 'node:assert/strict'
import { portfolioBreakdown } from '../src/portfolioBreakdown.ts'

test('portfolio breakdown separates new purchases from period return', () => {
  const first = { date: '2026-10-08', value: 12_183_196, invested: 13_015_577, realized: 0, sold: 0 }
  const selected = { date: '2026-11-06', value: 13_571_654, invested: 13_790_537, realized: 0, sold: 0 }

  assert.deepEqual(portfolioBreakdown(first, selected), {
    bought: 774_960,
    sold: 0,
    realized: 0,
    unrealized: 613_498,
    profit: -218_883,
    investedSinceStart: 13_790_537,
  })
})

test('portfolio breakdown uses positive sale proceeds and realized gains', () => {
  const first = { date: '2026-10-08', value: 10_000, invested: 10_000, realized: 0, sold: 0 }
  const selected = { date: '2026-11-06', value: 6_000, invested: 6_000, realized: 1_000, sold: 5_000 }

  assert.deepEqual(portfolioBreakdown(first, selected), {
    bought: 0,
    sold: 5_000,
    realized: 1_000,
    unrealized: 0,
    profit: 1_000,
    investedSinceStart: 10_000,
  })
})
