import { test } from 'node:test'
import assert from 'node:assert/strict'
import { backStack } from '../src/backStack.ts'

test('back button closes only the topmost screen and hides after the last one', () => {
  const handlers = new Set()
  let shown = false
  const show = backStack({ onClick: handler => handlers.add(handler), offClick: handler => handlers.delete(handler), show: () => { shown = true }, hide: () => { shown = false } })
  const closed = []
  const hidePerson = show(() => closed.push('person'))
  const hideModal = show(() => closed.push('modal'))
  handlers.forEach(handler => handler())
  assert.deepEqual(closed, ['modal'])
  hideModal()
  assert.equal(shown, true)
  handlers.forEach(handler => handler())
  assert.deepEqual(closed, ['modal', 'person'])
  hidePerson()
  assert.equal(shown, false)
  assert.equal(handlers.size, 0)
})
