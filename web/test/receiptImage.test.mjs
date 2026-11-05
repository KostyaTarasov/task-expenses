import { test } from 'node:test'
import assert from 'node:assert/strict'
import { HttpError, receiptImage } from '../src/api.ts'

test('a missing receipt image remains a not-found result', async () => {
  const original = globalThis.fetch
  globalThis.fetch = async () => ({ status: 404, ok: false })
  try {
    assert.equal(await receiptImage('a'.repeat(32)), null)
  } finally {
    globalThis.fetch = original
  }
})

test('network and server failures remain retryable errors, not missing images', async () => {
  const original = globalThis.fetch
  try {
    globalThis.fetch = async () => { throw new TypeError('offline') }
    await assert.rejects(receiptImage('a'.repeat(32)), /offline/)
    globalThis.fetch = async () => ({ status: 503, ok: false })
    await assert.rejects(receiptImage('a'.repeat(32)), error => error instanceof HttpError && error.status === 503)
  } finally {
    globalThis.fetch = original
  }
})
