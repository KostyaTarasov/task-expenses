import { test } from 'node:test'
import assert from 'node:assert/strict'
import { allTimePeriod, comparablePeriod, periodAt, periodTitle, shiftPeriod } from '../src/date.ts'

test('period navigation keeps calendar boundaries', () => {
  assert.deepEqual(periodAt('week', '2026-11-03'), { unit: 'week', from: '2026-11-02', to: '2026-11-08' })
  assert.deepEqual(periodAt('week', '2026-11-08'), { unit: 'week', from: '2026-11-02', to: '2026-11-08' })
  assert.deepEqual(periodAt('month', '2024-02-10'), { unit: 'month', from: '2024-02-01', to: '2024-02-29' })
  assert.deepEqual(shiftPeriod(periodAt('month', '2026-01-31'), -1), { unit: 'month', from: '2025-12-01', to: '2025-12-31' })
  assert.deepEqual(shiftPeriod(periodAt('week', '2026-01-01'), -1), { unit: 'week', from: '2025-12-22', to: '2025-12-28' })
  assert.deepEqual(shiftPeriod({ unit: null, from: '2026-03-10', to: '2026-03-19' }, -1), { unit: null, from: '2026-02-28', to: '2026-03-09' })
})

test('current period is compared with the same number of days before it', () => {
  assert.deepEqual(comparablePeriod(periodAt('month', '2026-11-03'), '2026-11-03'), { unit: null, from: '2026-10-01', to: '2026-10-03' })
  assert.deepEqual(comparablePeriod(periodAt('month', '2026-03-30'), '2026-03-30'), { unit: 'month', from: '2026-02-01', to: '2026-02-28' })
  assert.deepEqual(comparablePeriod(periodAt('month', '2026-08-01'), '2026-11-03'), { unit: 'month', from: '2026-07-01', to: '2026-07-31' })
  assert.deepEqual(comparablePeriod(periodAt('year', '2026-11-03'), '2026-11-03'), { unit: null, from: '2025-01-01', to: '2025-11-03' })
})

test('all time covers every valid operation date without navigation', () => {
  const period = allTimePeriod('2026-11-05')
  assert.deepEqual(period, { unit: 'all', from: '2000-01-01', to: '2026-11-05' })
  assert.equal(periodTitle(period, '2026-11-05'), 'За всё время')
  assert.deepEqual(shiftPeriod(period, -1), period)
})
