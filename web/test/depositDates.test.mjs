import { test } from 'node:test'
import assert from 'node:assert/strict'
import { depositEventTitle, depositRubles, upcomingDepositEvents } from '../src/depositDates.ts'
import { daysBetween, relativeDay } from '../src/date.ts'

const deposit = (id, fields = {}) => ({ id, user_id: 1, bank: 'Яндекс Банк', payout: 'monthly', closed_at: null, maturity_at: null, next_payout_at: null, matured: false, ...fields })

test('deposit groups omit a ruble total when one rate is missing', () => {
  assert.equal(depositRubles([{ value_rub: 10000 }, { value_rub: null }]), undefined)
  assert.equal(depositRubles([{ value_rub: 10000 }, { value_rub: 2500 }]), 12500)
})

test('a two-week deposit ending tomorrow is prominent and its final payout is not duplicated', () => {
  const item = deposit(1, { term_days: 14, term_months: null, opened_at: '2026-10-22', maturity_at: '2026-11-05', next_payout_at: '2026-11-05' })
  const events = upcomingDepositEvents([item], '2026-11-04')
  assert.equal(events.length, 1)
  assert.equal(events[0].deposit, item)
  assert.equal(events[0].kind, 'maturity')
  assert.equal(events[0].days, 1)
  assert.equal(depositEventTitle(events[0]), 'Завтра заканчивается вклад')
})

test('closed deposits and distant or past payouts do not crowd near events', () => {
  const events = upcomingDepositEvents([
    deposit(1, { maturity_at: '2026-11-05', closed_at: '2026-11-01' }),
    deposit(2, { maturity_at: '2026-11-12' }),
    deposit(3, { next_payout_at: '2026-11-03' }),
    deposit(4, { next_payout_at: '2026-11-11' }),
    deposit(5, { maturity_at: '2026-11-05', matured: true, next_payout_at: '2026-11-04' }),
    deposit(6),
  ], '2026-11-04')
  assert.deepEqual(events.map(event => [event.deposit.id, event.kind]), [[5, 'maturity'], [4, 'payout']])
})

test('today and tomorrow stay visible before old unclosed deposits', () => {
  const events = upcomingDepositEvents([
    deposit(1, { maturity_at: '2026-10-01', matured: true }),
    deposit(2, { maturity_at: '2026-11-05' }),
    deposit(3, { maturity_at: '2026-11-04', matured: true }),
    deposit(4, { maturity_at: '2026-11-10', next_payout_at: '2026-11-06' }),
  ], '2026-11-04')
  assert.deepEqual(events.map(event => [event.deposit.id, event.kind]), [[3, 'maturity'], [2, 'maturity'], [1, 'maturity'], [4, 'payout'], [4, 'maturity']])
  assert.match(depositEventTitle(events[0]), /^Сегодня/)
  assert.match(depositEventTitle(events[2]), /Срок вклада закончился/)
})

test('an expiring deposit takes precedence over routine and monthly payouts', () => {
  const events = upcomingDepositEvents([
    deposit(6, { payout: 'daily', next_payout_at: '2026-11-05' }),
    deposit(7, { next_payout_at: '2026-11-04' }),
    deposit(11, { payout: 'daily', maturity_at: '2026-11-05', next_payout_at: '2026-11-05' }),
  ], '2026-11-04')
  assert.deepEqual(events.map(event => [event.deposit.id, event.kind]), [[11, 'maturity'], [7, 'payout']])
  assert.equal(depositEventTitle(events[0]), 'Завтра заканчивается вклад')
})

test('date labels handle year, leap day and month boundaries', () => {
  assert.equal(relativeDay('2027-01-01', '2026-12-31'), 'завтра')
  assert.equal(relativeDay('2024-03-01', '2024-02-28'), 'через 2 дн.')
  assert.equal(relativeDay('2026-11-04', '2026-11-04'), 'сегодня')
  assert.equal(relativeDay('2026-11-03', '2026-11-04'), 'просрочено на 1 дн.')
  assert.equal(daysBetween('2026-10-22', '2026-11-05'), 14)
})
