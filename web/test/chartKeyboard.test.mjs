import { test } from 'node:test'
import assert from 'node:assert/strict'
import { chartKeyboardIndex } from '../src/chartKeyboard.ts'

test('chart keyboard navigation follows arrows and Home/End', () => {
  assert.equal(chartKeyboardIndex(1, 4, 'ArrowRight'), 2)
  assert.equal(chartKeyboardIndex(1, 4, 'ArrowUp'), 2)
  assert.equal(chartKeyboardIndex(1, 4, 'ArrowLeft'), 0)
  assert.equal(chartKeyboardIndex(1, 4, 'ArrowDown'), 0)
  assert.equal(chartKeyboardIndex(2, 4, 'Home'), 0)
  assert.equal(chartKeyboardIndex(1, 4, 'End'), 3)
})

test('chart keyboard navigation stops at both ends and ignores other keys', () => {
  assert.equal(chartKeyboardIndex(0, 3, 'ArrowLeft'), 0)
  assert.equal(chartKeyboardIndex(2, 3, 'ArrowRight'), 2)
  assert.equal(chartKeyboardIndex(1, 3, 'Escape'), null)
  assert.equal(chartKeyboardIndex(0, 0, 'End'), null)
})
