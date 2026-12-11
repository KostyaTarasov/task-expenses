import { test } from 'node:test'
import assert from 'node:assert/strict'
import { api } from '../src/api.ts'

test('statement photos go as multipart without a JSON content type', async () => {
  const original = globalThis.fetch
  let sent
  globalThis.fetch = async (url, options) => {
    sent = { url, options }
    return { ok: true, status: 201, json: async () => ({ id: 'abc' }) }
  }
  try {
    const result = await api.uploadStatementPhotos([new Blob(['a'], { type: 'image/png' }), new Blob(['b'], { type: 'image/png' })], new AbortController().signal, 7)
    assert.equal(result.id, 'abc')
    assert.equal(sent.url, '/api/statements/photos')
    assert.ok(sent.options.body instanceof FormData)
    assert.equal(sent.options.body.getAll('images').length, 2)
    assert.equal(sent.options.body.get('account_id'), '7')
    assert.equal(new Headers(sent.options.headers).get('Content-Type'), null)
  } finally {
    globalThis.fetch = original
  }
})

test('statement confirmation submits remaining rows and optional excluded indexes', async t => {
  const sent = []
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    sent.push({ url, body: JSON.parse(options.body) })
    return { ok: true, status: 204 }
  })
  const rows = [{ kind: 'expense', amount: '12.34', currency: 'RUB' }]
  await api.saveStatementDraft('fixture', rows, [])
  await api.saveStatementDraft('fixture', rows, [0, 2])
  assert.deepEqual(sent, [
    { url: '/api/statement-drafts/fixture', body: { rows } },
    { url: '/api/statement-drafts/fixture', body: { rows, excluded: [0, 2] } },
  ])
})
