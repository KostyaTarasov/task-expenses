import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { handleModalBackdropMouseDown, handleModalKey, restoreModalFocus } from '../src/useModalFocus.ts'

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

test('closing dialog blurs active modal field, prevents scroll jump, and avoids refocusing inputs on touch', () => {
  let blurred = 0
  let focusOptions = null
  const input = { tagName: 'INPUT', blur: () => { blurred++ } }
  const modal = { contains: target => target === input }
  const buttonOpener = { tagName: 'BUTTON', isConnected: true, focus: options => { focusOptions = options } }

  restoreModalFocus(modal, input, buttonOpener, true)
  assert.equal(blurred, 1)
  assert.deepEqual(focusOptions, { preventScroll: true })

  let inputFocused = 0
  const inputOpener = { tagName: 'INPUT', isConnected: true, focus: () => { inputFocused++ } }
  restoreModalFocus(modal, null, inputOpener, true)
  assert.equal(inputFocused, 0)
  restoreModalFocus(modal, null, inputOpener, false)
  assert.equal(inputFocused, 1)
})

test('form controls keep at least 16px font size so mobile WebViews never auto-zoom on focus', () => {
  const styleCss = readFileSync(new URL('../src/style.css', import.meta.url), 'utf8')
  const navCss = readFileSync(new URL('../src/navigation.css', import.meta.url), 'utf8')
  assert.match(styleCss, /input,\s*select,\s*textarea\s*\{[^}]*font-size:\s*16px\b/)
  for (const css of [styleCss, navCss]) {
    for (const [, selector, body] of css.matchAll(/([^{}]+)\{([^{}]+)\}/g)) {
      if (!/\b(input|select|textarea)\b/.test(selector) || selector.includes('user-select')) continue
      const size = body.match(/font-size:\s*([0-9.]+)px\b/)
      if (size) assert.ok(Number(size[1]) >= 16, `${selector.trim()} sets font-size ${size[1]}px (< 16px)`)
    }
  }
})
