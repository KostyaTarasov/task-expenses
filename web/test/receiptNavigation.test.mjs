import { test } from 'node:test'
import assert from 'node:assert/strict'
import { canLeaveReceipt, setReceiptNavigationGuard } from '../src/receiptNavigation.ts'

test('receipt navigation stays blocked until unsaved changes are confirmed', () => {
  const restore = setReceiptNavigationGuard(() => false)
  try {
    assert.equal(canLeaveReceipt(), false)
  } finally {
    restore()
  }
  assert.equal(canLeaveReceipt(), true)
})

test('receipt navigation proceeds when the guard confirms', () => {
  const restore = setReceiptNavigationGuard(() => true)
  try {
    assert.equal(canLeaveReceipt(), true)
  } finally {
    restore()
  }
})
