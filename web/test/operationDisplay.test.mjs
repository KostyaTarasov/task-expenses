import { test } from 'node:test'
import assert from 'node:assert/strict'
import { originalOperationMoney, validDisplayCurrency } from '../src/operationDisplay.ts'

test('the original currency stays primary when the currency of totals changes', () => {
  const entry = { amount: 750, display: { amount: 750, original_amount: 25, original_currency: 'GEL' } }
  assert.deepEqual(originalOperationMoney(entry), { amount: 25, currency: 'GEL' })
  assert.deepEqual(originalOperationMoney({ ...entry, display: { ...entry.display, amount: 25 } }), { amount: 25, currency: 'GEL' })
  assert.equal(entry.amount, 750)
})

test('rubles and legacy responses keep their currency without inventing a conversion', () => {
  assert.deepEqual(originalOperationMoney({ amount: 750 }), { amount: 750, currency: 'RUB' })
  assert.deepEqual(originalOperationMoney({ amount: 750, source: { amount: 25, currency: 'GEL' } }), { amount: 25, currency: 'GEL' })
  assert.deepEqual(originalOperationMoney({ amount: 750, source: { amount: 25, currency: 'invalid' } }), { amount: 750, currency: 'RUB' })
  assert.equal(validDisplayCurrency('GEL'), true)
  assert.equal(validDisplayCurrency('invalid'), false)
})
