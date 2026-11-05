import { test } from 'node:test'
import assert from 'node:assert/strict'
import { handleModalBackdropMouseDown, handleModalKey } from '../src/useModalFocus.ts'

test('dialog closes on backdrop click but not on dialog content click', () => {
  const backdrop = {}
  let closed = 0
  handleModalBackdropMouseDown({}, backdrop, () => { closed++ })
  assert.equal(closed, 0)
  handleModalBackdropMouseDown(backdrop, backdrop, () => { closed++ })
  assert.equal(closed, 1)
})

test('dialog keeps Tab in its visible controls and Escape closes it', () => {
  let focused = '', closed = 0, prevented = 0
  const first = { focus: () => { focused = 'first' }, getClientRects: () => [1] }
  const hidden = { focus: () => { focused = 'hidden' }, getClientRects: () => [] }
  const last = { focus: () => { focused = 'last' }, getClientRects: () => [1] }
  const modal = { querySelectorAll: () => [first, hidden, last] }
  const key = (value, shiftKey = false) => ({ key: value, shiftKey, preventDefault: () => { prevented++ }, stopPropagation: () => {} })
  handleModalKey(key('Tab', true), modal, first, () => { closed++ })
  assert.equal(focused, 'last')
  handleModalKey(key('Tab'), modal, last, () => { closed++ })
  assert.equal(focused, 'first')
  assert.equal(prevented, 2)
  handleModalKey(key('Escape'), modal, first, () => { closed++ })
  assert.equal(closed, 1)
  assert.equal(prevented, 3)
  handleModalKey(key('Enter'), modal, first, () => { closed++ })
  handleModalKey(key(' '), modal, first, () => { closed++ })
  assert.equal(prevented, 3)
})
