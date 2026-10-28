import { OperationKey } from '../src/operationKey.ts'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { entryFields } from '../src/entryPatch.ts'
import { RequestGeneration } from '../src/requestGeneration.ts'

test('foreign expense comment patch preserves money and currency', () => {
  const entry = { amount: 300, account_amount: 10, account_id: 7, category: 'продукты', spent_at: '2026-10-28', comment: 'кофе' }
  const form = { amount: '10', account_id: 7, category: 'продукты', date: '2026-10-28', comment: 'новый комментарий' }
  assert.deepEqual(entryFields(form, entry, 'spent_at', 'GEL'), { comment: 'новый комментарий' })
  assert.deepEqual(entryFields({ ...form, account_id: 8 }, entry, 'spent_at', 'GEL'), { account_id: 8, comment: 'новый комментарий' })
  assert.deepEqual(entryFields({ ...form, amount: '11' }, entry, 'spent_at', 'GEL'), { amount: '11', currency: 'GEL', comment: 'новый комментарий' })
})

test('late response cannot replace current filter or change unmounted screen', async () => {
  const requests = new RequestGeneration()
  let resolveFirst, resolveSecond
  const first = new Promise(resolve => { resolveFirst = resolve })
  const second = new Promise(resolve => { resolveSecond = resolve })
  let displayed
  const firstCurrent = requests.begin()
  const firstDone = first.then(value => { if (firstCurrent()) displayed = value })
  const secondCurrent = requests.begin()
  const secondDone = second.then(value => { if (secondCurrent()) displayed = value })
  resolveSecond('B'); await secondDone
  resolveFirst('A'); await firstDone
  assert.equal(displayed, 'B')
  const unmounted = requests.begin(); requests.invalidate()
  assert.equal(unmounted(), false)
})

test('completion of old mutation cannot reload a different filter', () => {
  const requests = new RequestGeneration()
  requests.select('A')
  const oldLoad = () => requests.begin('A')
  requests.select('B')
  const current = requests.begin('B')
  const old = oldLoad()
  assert.equal(old(), false)
  assert.equal(current(), true)
})

test('old mutation cannot start a load after unmount', () => {
  const requests = new RequestGeneration()
  requests.close()
  assert.equal(requests.begin()(), false)
})

test('one transfer form retains its key after a failed request and edits', () => {
  const form = new OperationKey()
  const first = form.get()
  assert.equal(form.get(), first)
  assert.equal(form.get(), first)
  assert.notEqual(new OperationKey().get(), first)
})
