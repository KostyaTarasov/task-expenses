import { test } from 'node:test'
import assert from 'node:assert/strict'
import { loadReceiptList } from '../src/receiptLoading.ts'

for (const label of ['незавершённые', 'завершённые']) {
  test(`${label} чеки показывают ошибку и загружаются после повтора`, async () => {
    let attempts = 0
    const states = []
    const state = { items: null, error: '', loading: false }
    const request = async () => {
      if (++attempts === 1) throw new Error('Временная ошибка')
      return { items: [{ receipt_id: 'fake-1' }] }
    }
    const load = () => loadReceiptList(request, () => true, items => { state.items = items }, error => { state.error = error }, loading => { state.loading = loading; states.push(loading) })
    await load()
    assert.deepEqual(state, { items: null, error: 'Временная ошибка', loading: false })
    await load()
    assert.deepEqual(state, { items: [{ receipt_id: 'fake-1' }], error: '', loading: false })
    assert.deepEqual(states, [true, false, true, false])
  })
}
