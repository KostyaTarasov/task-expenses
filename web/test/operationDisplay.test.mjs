import { test } from 'node:test'
import assert from 'node:assert/strict'
import { displayedOperationMoney, originalOperationMoney, validDisplayCurrency } from '../src/operationDisplay.ts'

test('selected currency is primary and the other amount stays visible', () => {
  const entry = { amount: 750, display: { amount: 750, original_amount: 25, original_currency: 'GEL' } }
  assert.deepEqual(displayedOperationMoney(entry, 'RUB'), {
    primary: { amount: 750, currency: 'RUB' },
    secondary: { amount: 25, currency: 'GEL', approximate: false },
  })
  assert.deepEqual(displayedOperationMoney({ ...entry, display: { ...entry.display, amount: 25 } }, 'GEL'), {
    primary: { amount: 25, currency: 'GEL' },
    secondary: { amount: 750, currency: 'RUB', approximate: true },
  })
  assert.deepEqual(originalOperationMoney(entry), { amount: 25, currency: 'GEL' })
  assert.equal(entry.amount, 750)
  assert.equal(entry.display.amount, 750)
})

test('rubles are not repeated when both the original and selected currency are rubles', () => {
  assert.deepEqual(displayedOperationMoney({ amount: 750, display: { amount: 750, original_amount: 750, original_currency: 'RUB' } }, 'RUB'), {
    primary: { amount: 750, currency: 'RUB' },
    secondary: null,
  })
})

test('mixed currencies keep the original amount under the selected reporting currency', () => {
  assert.deepEqual(displayedOperationMoney({ amount: 900, display: { amount: 30, original_amount: 10, original_currency: 'USD' } }, 'GEL'), {
    primary: { amount: 30, currency: 'GEL' },
    secondary: { amount: 10, currency: 'USD', approximate: false },
  })
  assert.deepEqual(displayedOperationMoney({ amount: 750, display: { amount: 25, original_amount: 750, original_currency: 'RUB' } }, 'GEL'), {
    primary: { amount: 25, currency: 'GEL' },
    secondary: { amount: 750, currency: 'RUB', approximate: false },
  })
})

test('rubles and legacy responses keep their currency without inventing a conversion', () => {
  assert.deepEqual(originalOperationMoney({ amount: 750 }), { amount: 750, currency: 'RUB' })
  assert.deepEqual(originalOperationMoney({ amount: 750, source: { amount: 25, currency: 'GEL' } }), { amount: 25, currency: 'GEL' })
  assert.deepEqual(originalOperationMoney({ amount: 750, source: { amount: 25, currency: 'invalid' } }), { amount: 750, currency: 'RUB' })
  assert.equal(validDisplayCurrency('GEL'), true)
  assert.equal(validDisplayCurrency('invalid'), false)
  const entry = { amount: 750, source: { amount: 25, currency: 'GEL' } }
  assert.deepEqual(displayedOperationMoney(entry, 'RUB'), {
    primary: { amount: 750, currency: 'RUB' },
    secondary: { amount: 25, currency: 'GEL', approximate: false },
  })
  assert.deepEqual(displayedOperationMoney(entry, 'USD'), {
    primary: { amount: 25, currency: 'GEL' },
    secondary: { amount: 750, currency: 'RUB', approximate: true },
  })
})
