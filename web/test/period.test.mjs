import { test } from 'node:test'
import assert from 'node:assert/strict'
import { allTimePeriod, canShift, comparablePeriod, periodAfterDateChange, periodAt, periodTitle, shiftPeriod } from '../src/date.ts'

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

test('a new server date follows only the current period', () => {
  assert.deepEqual(periodAfterDateChange(periodAt('month', '2026-11-30'), '2026-11-30', '2026-12-01'), periodAt('month', '2026-12-01'))
  assert.deepEqual(periodAfterDateChange(periodAt('week', '2026-11-08'), '2026-11-08', '2026-11-09'), periodAt('week', '2026-11-09'))
  assert.deepEqual(periodAfterDateChange(periodAt('month', '2026-09-01'), '2026-11-30', '2026-12-01'), periodAt('month', '2026-09-01'))
  assert.deepEqual(periodAfterDateChange({ unit: null, from: '2026-09-10', to: '2026-09-20' }, '2026-11-30', '2026-12-01'), { unit: null, from: '2026-09-10', to: '2026-09-20' })
  assert.deepEqual(periodAfterDateChange(allTimePeriod('2026-11-30'), '2026-11-30', '2026-12-01'), allTimePeriod('2026-12-01'))
})

test('period arrows stop at today and at 2000', () => {
  assert.equal(canShift(periodAt('month', '2026-12-05'), -1, '2026-12-05'), true)
  assert.equal(canShift(periodAt('month', '2026-12-05'), 1, '2026-12-05'), false)
  assert.equal(canShift(periodAt('month', '2026-11-05'), 1, '2026-12-05'), true)
  assert.equal(canShift(periodAt('month', '2000-01-15'), -1, '2026-12-05'), false)
  assert.equal(canShift(periodAt('year', '2000-06-01'), -1, '2026-12-05'), false)
  assert.equal(canShift({ unit: null, from: '2000-01-05', to: '2000-01-20' }, -1, '2026-12-05'), false)
  assert.equal(canShift(allTimePeriod('2026-12-05'), -1, '2026-12-05'), false)
})
