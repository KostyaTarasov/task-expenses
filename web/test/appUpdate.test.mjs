import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createUpdateCheck } from '../src/appUpdate.ts'

test('opening reloads a changed build only once and leaves the same build alone', async () => {
  let latest = 'old', reloads = 0
  const check = createUpdateCheck('old', async () => latest, () => true, () => reloads++)
  await check()
  assert.equal(reloads, 0)
  latest = 'new'
  await check()
  await check()
  assert.equal(reloads, 1)
})

test('editing blocks checks and a form opened during the request blocks reload', async () => {
  let editing = true, reads = 0, reloads = 0, resolve
  const check = createUpdateCheck('old', () => {
    reads++
    return new Promise(done => { resolve = done })
  }, () => !editing, () => reloads++)
  await check()
  assert.equal(reads, 0)
  editing = false
  const pending = check()
  await check()
  assert.equal(reads, 1)
  editing = true
  resolve('new')
  await pending
  assert.equal(reloads, 0)
  editing = false
  const reopened = check()
  resolve('new')
  await reopened
  assert.equal(reloads, 1)
})

test('network errors and invalid pages preserve the app and allow a later retry', async () => {
  let attempts = 0, reloads = 0
  const check = createUpdateCheck('old', async () => {
    attempts++
    if (attempts === 1) throw new Error('offline')
    return attempts === 2 ? '' : 'new'
  }, () => true, () => reloads++)
  await check()
  await check()
  assert.equal(reloads, 0)
  await check()
  assert.equal(reloads, 1)
})
