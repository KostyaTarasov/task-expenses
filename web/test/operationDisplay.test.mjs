import { test } from 'node:test'
import assert from 'node:assert/strict'
import { displayedOperationMoney, originalOperationMoney, validDisplayCurrency } from '../src/operationDisplay.ts'

test('the selected currency is primary and rubles move below it without changing stored amounts', () => {
  const entry = { amount: 750, display: { amount: 25, original_amount: 25, original_currency: 'GEL' } }
  assert.deepEqual(displayedOperationMoney(entry, 'GEL'), {
    primary: { amount: 25, currency: 'GEL', approximate: false },
    secondary: { amount: 750, currency: 'RUB', approximate: false },
  })
  assert.deepEqual(displayedOperationMoney({ ...entry, display: { ...entry.display, amount: 750 } }, 'RUB'), {
    primary: { amount: 750, currency: 'RUB', approximate: false },
    secondary: { amount: 25, currency: 'GEL', approximate: false },
  })
  assert.deepEqual(originalOperationMoney(entry), { amount: 25, currency: 'GEL' })
  assert.equal(entry.amount, 750)
  assert.equal(entry.display.amount, 25)
})

test('rubles are not repeated when both the original and selected currency are rubles', () => {
  assert.deepEqual(displayedOperationMoney({ amount: 750, display: { amount: 750, original_amount: 750, original_currency: 'RUB' } }, 'RUB'), {
    primary: { amount: 750, currency: 'RUB', approximate: false },
    secondary: null,
  })
})

test('the approximate marker follows the converted amount in both lari and dollars', () => {
  assert.deepEqual(displayedOperationMoney({ amount: 900, display: { amount: 30, original_amount: 10, original_currency: 'USD' } }, 'GEL'), {
    primary: { amount: 30, currency: 'GEL', approximate: true },
    secondary: { amount: 900, currency: 'RUB', approximate: false },
  })
  assert.deepEqual(displayedOperationMoney({ amount: 900, display: { amount: 10, original_amount: 900, original_currency: 'RUB' } }, 'USD'), {
    primary: { amount: 10, currency: 'USD', approximate: true },
    secondary: { amount: 900, currency: 'RUB', approximate: false },
  })
})

test('legacy responses use original money only when it matches the selected currency', () => {
  assert.deepEqual(originalOperationMoney({ amount: 750 }), { amount: 750, currency: 'RUB' })
  assert.deepEqual(originalOperationMoney({ amount: 750, source: { amount: 25, currency: 'GEL' } }), { amount: 25, currency: 'GEL' })
  assert.deepEqual(originalOperationMoney({ amount: 750, source: { amount: 25, currency: 'invalid' } }), { amount: 750, currency: 'RUB' })
  assert.equal(validDisplayCurrency('GEL'), true)
  assert.equal(validDisplayCurrency('invalid'), false)
  const entry = { amount: 750, source: { amount: 25, currency: 'GEL' } }
  assert.deepEqual(displayedOperationMoney(entry, 'GEL'), {
    primary: { amount: 25, currency: 'GEL', approximate: false },
    secondary: { amount: 750, currency: 'RUB', approximate: false },
  })
  assert.deepEqual(displayedOperationMoney(entry, 'USD'), {
    primary: { amount: 750, currency: 'RUB', approximate: false },
    secondary: { amount: 25, currency: 'GEL', approximate: false },
  })
})
