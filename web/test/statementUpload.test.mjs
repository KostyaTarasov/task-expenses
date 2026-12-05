import { test } from 'node:test'
import assert from 'node:assert/strict'
import { api } from '../src/api.ts'

test('statement photos go as multipart without a JSON content type', async () => {
  const original = globalThis.fetch
  let sent
  globalThis.fetch = async (url, options) => {
    sent = { url, options }
    return { ok: true, status: 204 }
  }
  try {
    await api.uploadStatementPhotos([new Blob(['a'], { type: 'image/png' }), new Blob(['b'], { type: 'image/png' })], new AbortController().signal)
    assert.equal(sent.url, '/api/statements/photos')
    assert.ok(sent.options.body instanceof FormData)
    assert.equal(sent.options.body.getAll('images').length, 2)
    assert.equal(new Headers(sent.options.headers).get('Content-Type'), null)
  } finally {
    globalThis.fetch = original
  }
})
