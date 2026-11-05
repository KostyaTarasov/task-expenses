import { test } from 'node:test'
import assert from 'node:assert/strict'
import { api } from '../src/api.ts'
import { appendTransferPage } from '../src/transferPages.ts'

test('transfer history loads the 101st item with the same user filter', async () => {
  const fetchBefore = globalThis.fetch
  const urls = []
  globalThis.fetch = async url => {
    urls.push(url)
    const offset = Number(new URL(url, 'http://local').searchParams.get('offset'))
    return { ok: true, status: 200, json: async () => ({ items: Array.from({ length: offset ? 1 : 100 }, (_, index) => ({ id: offset + index + 1 })), total_count: 101 }) }
  }
  try {
    const first = await api.transfers('42')
    const page = { key: '42:0', items: first.items, total: first.total_count, nextOffset: first.items.length }
    const second = await api.transfers('42', page.nextOffset)
    const complete = appendTransferPage(page, second, page.nextOffset)
    assert.equal(complete.items.length, 101)
    assert.equal(complete.nextOffset, 101)
    assert.deepEqual(urls.map(url => [new URL(url, 'http://local').searchParams.get('user_id'), new URL(url, 'http://local').searchParams.get('offset')]), [['42', '0'], ['42', '100']])
  } finally {
    globalThis.fetch = fetchBefore
  }
})

test('overlapping transfer pages do not duplicate rows', () => {
  const first = { key: '42:0', items: [{ id: 100 }], total: 2, nextOffset: 1 }
  assert.deepEqual(appendTransferPage(first, { items: [{ id: 100 }, { id: 101 }], total_count: 2 }, 1).items.map(item => item.id), [100, 101])
})
