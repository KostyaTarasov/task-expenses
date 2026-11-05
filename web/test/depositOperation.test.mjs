import { test } from 'node:test'
import assert from 'node:assert/strict'
import { api } from '../src/api.ts'
import { OperationKey } from '../src/operationKey.ts'

test('deposit operation key is stable per request and changes with request data', () => {
  const operation = new OperationKey()
  const original = JSON.stringify([7, 'topup', '50.00', undefined, '2026-11-05'])
  const changed = JSON.stringify([7, 'topup', '55.00', undefined, '2026-11-05'])
  assert.equal(operation.getFor(original), operation.getFor(original))
  assert.notEqual(operation.getFor(original), operation.getFor(changed))
})

test('deposit operation sends one stable request key with user scope', async () => {
  const original = globalThis.fetch
  const seen = []
  globalThis.fetch = async (url, options) => {
    seen.push({ url, body: JSON.parse(options.body) })
    return { ok: true, status: 201, json: async () => ({ id: 7 }) }
  }
  try {
    const input = { user_id: 42, kind: 'topup', amount: '50.00', happened_at: '2026-11-05', request_key: 'fixed-key' }
    await api.depositOperation(7, input)
    await api.depositOperation(7, input)
    assert.deepEqual(seen, [{ url: '/api/deposits/7/operations', body: input }, { url: '/api/deposits/7/operations', body: input }])
  } finally {
    globalThis.fetch = original
  }
})

test('deposit settings can rename a deposit and set end-of-term payout', async () => {
  const original = globalThis.fetch
  const seen = []
  globalThis.fetch = async (url, options) => {
    seen.push({ url, method: options.method, body: JSON.parse(options.body) })
    return { ok: true, status: 204 }
  }
  try {
    const data = { bank: 'Мой вклад', payout: 'end', maturity_at: '2027-05-01' }
    await api.updateDeposit(7, data)
    assert.deepEqual(seen, [{ url: '/api/deposits/7', method: 'PATCH', body: data }])
  } finally {
    globalThis.fetch = original
  }
})
