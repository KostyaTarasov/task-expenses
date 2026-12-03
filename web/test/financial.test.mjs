import { OperationKey } from '../src/operationKey.ts'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { cleanEntryComment, entryAmount, entryCurrency, entryFields, entryRateNote } from '../src/entryPatch.ts'
import { RequestGeneration } from '../src/requestGeneration.ts'

test('foreign expense comment patch preserves money and currency', () => {
  const entry = { amount: 300, account_amount: 10, account_id: 7, category: 'продукты', spent_at: '2026-10-28', comment: 'кофе' }
  const form = { amount: '10', account_id: 7, category: 'продукты', date: '2026-10-28', comment: 'новый комментарий' }
  assert.deepEqual(entryFields(form, entry, 'spent_at', 'GEL'), { comment: 'новый комментарий' })
  assert.deepEqual(entryFields({ ...form, account_id: 8 }, entry, 'spent_at', 'GEL'), { account_id: 8, amount: '10', currency: 'GEL', comment: 'новый комментарий' })
  assert.deepEqual(entryFields({ ...form, amount: '11' }, entry, 'spent_at', 'GEL'), { amount: '11', currency: 'GEL', comment: 'новый комментарий' })
  assert.deepEqual(entryFields({ ...form, comment: entry.comment, currency: 'USD' }, entry, 'spent_at', 'GEL'), { currency: 'USD' })
})

test('editing or repeating a foreign expense on the main account uses its original amount', () => {
  const entry = { amount: 300, account_id: null, source: { amount: 10, currency: 'GEL' }, category: 'продукты', spent_at: '2026-10-28', comment: 'торт' }
  const form = { amount: entryAmount(entry), currency: entry.source.currency, account_id: 0, category: entry.category, date: entry.spent_at, comment: entry.comment }
  assert.equal(form.amount, '10')
  assert.deepEqual(entryFields(form, entry, 'spent_at', 'RUB'), {})
  assert.deepEqual(entryFields({ ...form, amount: '12' }, entry, 'spent_at', 'RUB'), { amount: '12', currency: 'GEL' })
  const repeat = entryFields(form, null, 'spent_at', 'RUB')
  assert.equal(repeat.amount, '10')
  assert.equal(repeat.currency, 'GEL')
  assert.equal(repeat.account_id, 0)
})

test('bulk edit separates the original currency and exchange note from the comment', () => {
  const entry = { amount: 3772.25, source: { amount: 118.83, currency: 'GEL', rate: 31.7449 }, category: 'фастфуд и перекусы', spent_at: '2026-11-28', comment: 'FLT*Glovoapp (118.83 GEL по курсу ЦБ 31.7449)' }
  assert.equal(entryCurrency(entry), 'GEL')
  assert.equal(cleanEntryComment(entry.comment), 'FLT*Glovoapp')
  assert.equal(entryRateNote(entry), 'ЦБ 31.7449')
  const legacy = { ...entry, source: undefined }
  assert.equal(entryCurrency(legacy), 'GEL')
  assert.equal(entryRateNote(legacy), 'ЦБ 31.7449')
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

test('ticker and currency changes reject delayed history responses', async () => {
  const requests = new RequestGeneration()
  let resolveBTC, resolveETH
  requests.select('1:crypto:BTC:USD')
  const btcCurrent = requests.begin()
  const btc = new Promise(resolve => { resolveBTC = resolve }).then(value => btcCurrent() ? value : undefined)
  requests.select('1:crypto:ETH:USD')
  const ethCurrent = requests.begin()
  const eth = new Promise(resolve => { resolveETH = resolve }).then(value => ethCurrent() ? value : undefined)
  resolveBTC('BTC')
  assert.equal(await btc, undefined)
  resolveETH('ETH')
  assert.equal(await eth, 'ETH')
  requests.select('1:crypto:ETH:RUB')
  assert.equal(ethCurrent(), false)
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
