import { test } from 'node:test'
import assert from 'node:assert/strict'
import { canLeaveReceipt, setReceiptNavigationGuard } from '../src/receiptNavigation.ts'

test('receipt navigation stays blocked until unsaved changes are confirmed', async () => {
  const restore = setReceiptNavigationGuard(async () => false)
  try {
    assert.equal(await canLeaveReceipt(), false)
  } finally {
    restore()
  }
  assert.equal(await canLeaveReceipt(), true)
})

test('another navigation does not open a second confirmation while the first is pending', async () => {
  let confirm
  const restore = setReceiptNavigationGuard(() => new Promise(resolve => { confirm = resolve }))
  try {
    const attempt = canLeaveReceipt()
    assert.equal(await canLeaveReceipt(), false)
    confirm(true)
    assert.equal(await attempt, true)
  } finally {
    restore()
  }
})
