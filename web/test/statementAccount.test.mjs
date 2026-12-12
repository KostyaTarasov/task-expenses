import assert from 'node:assert/strict'
import test from 'node:test'
import { statementAccountID } from '../src/statementAccount.ts'

const main = { id: 0, currency: 'RUB' }
const gel = { id: 1, currency: 'GEL' }
const usd = { id: 2, currency: 'USD' }
const usdt = { id: 3, currency: 'USDT' }

test('suggests a sole eligible account, even in another currency, and does not invent a choice when none exists', () => {
  assert.equal(statementAccountID([main], 'USD'), 0)
  assert.equal(statementAccountID([gel], 'USD'), 1)
  assert.equal(statementAccountID([], 'USD', 1), undefined)
})

test('prefers the only exact match, falling back to a unique equivalent only when no exact match exists', () => {
  assert.equal(statementAccountID([usdt, gel, usd], 'USD'), 2)
  assert.equal(statementAccountID([gel, usdt], 'USD'), 3)
  assert.equal(statementAccountID([gel, usd], 'USDT'), 2)
  assert.equal(statementAccountID([main, gel, usd], 'GEL'), 1)
})

test('preserves explicit choices and never guesses among multiple matching accounts', () => {
  assert.equal(statementAccountID([main, gel, usd], 'USD', 1), 1)
  assert.equal(statementAccountID([main, gel, usd], 'USD', 0), 0)
  assert.equal(statementAccountID([main, gel, usd], 'USD', 99), 2)
  assert.equal(statementAccountID([main, usd, { id: 4, currency: 'USD' }, usdt], 'USD'), undefined)
})

test('uses Main only when no account matches the currency and Main is available', () => {
  assert.equal(statementAccountID([main, gel], 'USD'), 0)
  assert.equal(statementAccountID([gel, usd], 'GBP'), undefined)
  assert.equal(statementAccountID([main, gel, usdt], 'USD'), 3)
})
