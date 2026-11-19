import assert from 'node:assert/strict'
import test from 'node:test'
import { initialEntryAccountID, isDefaultAccount, isEligibleDefaultAccount } from '../src/defaultAccount.ts'

const accounts = [
  { id: 0, user_id: 1, currency: 'RUB', archived: false },
  { id: 10, user_id: 1, currency: 'RUB', archived: false },
  { id: 11, user_id: 1, currency: 'GEL', archived: false },
  { id: 12, user_id: 1, currency: 'GEL', archived: false },
  { id: 13, user_id: 1, currency: 'USDT', archived: false },
  { id: 14, user_id: 1, currency: 'GEL', archived: true },
  { id: 20, user_id: 2, currency: 'GEL', archived: false },
]

test('isDefaultAccount marks explicit card, Основной for RUB, and nothing when ambiguous', () => {
  const withTbc = { currency: 'GEL', account_id: 11, pending: false }
  assert.equal(isDefaultAccount(accounts[2], withTbc, '1', accounts), true)
  assert.equal(isDefaultAccount(accounts[3], withTbc, '1', accounts), false)
  assert.equal(isDefaultAccount(accounts[0], withTbc, '1', accounts), false)

  const rubMain = { currency: 'RUB', account_id: null, pending: false }
  assert.equal(isDefaultAccount(accounts[0], rubMain, '1', accounts), true)
  assert.equal(isDefaultAccount(accounts[1], rubMain, '1', accounts), false)

  const rubCard = { currency: 'RUB', account_id: 10, pending: false }
  assert.equal(isDefaultAccount(accounts[0], rubCard, '1', accounts), false)
  assert.equal(isDefaultAccount(accounts[1], rubCard, '1', accounts), true)

  const ambiguousGel = { currency: 'GEL', account_id: null, pending: false }
  assert.equal(isDefaultAccount(accounts[2], ambiguousGel, '1', accounts), false)
  assert.equal(isDefaultAccount(accounts[3], ambiguousGel, '1', accounts), false)

  const singleUsd = [{ id: 15, user_id: 1, currency: 'USD', archived: false }]
  assert.equal(isDefaultAccount(singleUsd[0], { currency: 'USD', account_id: null, pending: false }, '1', singleUsd), true)

  const usdtExplicit = { currency: 'USD', account_id: 13, pending: false }
  assert.equal(isDefaultAccount(accounts[4], usdtExplicit, '1', accounts), true)

  const singleUsdt = [{ id: 13, user_id: 1, currency: 'USDT', archived: false }]
  assert.equal(isDefaultAccount(singleUsdt[0], { currency: 'USD', account_id: null, pending: false }, '1', singleUsdt), true)

  const mixedUsdUsdt = [
    { id: 13, user_id: 1, currency: 'USDT', archived: false },
    { id: 15, user_id: 1, currency: 'USD', archived: false },
  ]
  assert.equal(isDefaultAccount(mixedUsdUsdt[0], { currency: 'USD', account_id: null, pending: false }, '1', mixedUsdUsdt), false)
  assert.equal(isDefaultAccount(mixedUsdUsdt[1], { currency: 'USD', account_id: null, pending: false }, '1', mixedUsdUsdt), false)
})

test('isEligibleDefaultAccount allows USDT and excludes archived and foreign user accounts', () => {
  assert.equal(isEligibleDefaultAccount(accounts[0], '1'), true)
  assert.equal(isEligibleDefaultAccount(accounts[4], '1'), true)
  assert.equal(isEligibleDefaultAccount(accounts[5], '1'), false)
  assert.equal(isEligibleDefaultAccount(accounts[6], '1'), false)
})

test('initialEntryAccountID pre-selects active default card or falls back to Основной', () => {
  assert.equal(initialEntryAccountID(accounts, { currency: 'GEL', account_id: 12, pending: false }), 12)
  assert.equal(initialEntryAccountID(accounts, { currency: 'GEL', account_id: 14, pending: false }), 0)
  assert.equal(initialEntryAccountID(accounts, { currency: 'GEL', account_id: null, pending: false }), 0)
  assert.equal(initialEntryAccountID(accounts, { currency: 'RUB', account_id: 10, pending: false }), 10)
  assert.equal(initialEntryAccountID(accounts, { currency: 'RUB', account_id: null, pending: false }), 0)
})

test('initialEntryAccountID treats a USDT account as a USD default', () => {
  const usd = { currency: 'USD', account_id: null, pending: false }
  assert.equal(initialEntryAccountID([{ id: 13, currency: 'USDT', archived: false }], usd), 13)
  assert.equal(initialEntryAccountID([{ id: 13, currency: 'USDT', archived: true }], usd), 0)
  const mixed = [
    { id: 13, currency: 'USDT', archived: false },
    { id: 15, currency: 'USD', archived: false },
  ]
  assert.equal(initialEntryAccountID(mixed, usd), 0)
})
