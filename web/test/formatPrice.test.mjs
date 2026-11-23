import { test } from 'node:test'
import assert from 'node:assert/strict'
import { formatPrice } from '../src/format.ts'

test('tiny prices show subscript zero count', () => {
  const cases = [
    [1.234e-7, 'USD', '0,0₆1234\u00A0$'],
    [1.234e-5, 'USD', '0,0₄1234\u00A0$'],
    [1e-5, 'USD', '0,0₄10\u00A0$'],
    [1.2e-7, 'RUB', '0,0₆12\u00A0₽'],
    [-1.234e-7, 'USD', '−0,0₆1234\u00A0$'],
    [1.23456789e-12, 'USD', '0,0₁₁1235\u00A0$'],
  ]
  for (const [value, currency, expected] of cases) {
    assert.equal(formatPrice(value, currency), expected, `${value} ${currency}`)
  }
})

test('prices without four leading zeros keep the plain format', () => {
  const cases = [0, 0.5, 0.0001, 0.00009999999, 136170]
  for (const value of cases) {
    const formatted = formatPrice(value, 'USD')
    assert.ok(!/[₀-₉]/.test(formatted), `${value}: ${formatted}`)
  }
  assert.equal(formatPrice(0.00009999999, 'USD'), '0,00010\u00A0$')
  assert.equal(formatPrice(0, 'USD'), '0,00\u00A0$')
})