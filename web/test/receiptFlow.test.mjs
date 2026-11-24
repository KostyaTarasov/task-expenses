import assert from 'node:assert/strict'
import test from 'node:test'
import { firstReceiptStage, receiptSteps } from '../src/receiptFlow.ts'

test('этапы чека соответствуют способу деления', () => {
  const expected = {
    equal: ['Режим', 'Люди и сумма', 'Отправка'],
    manual: ['Режим', 'Люди', 'Доли', 'Отправка'],
    items: ['Режим', 'Позиции', 'Люди и отправка'],
    amounts: ['Режим', 'Итог чека', 'Люди и отправка'],
  }
  assert.deepEqual(receiptSteps().map(step => step.label), ['Режим'])
  for (const [mode, labels] of Object.entries(expected)) {
    const steps = receiptSteps(mode)
    assert.deepEqual(steps.map(step => step.label), labels)
    assert.equal(steps[1].stage, firstReceiptStage(mode))
  }
})
