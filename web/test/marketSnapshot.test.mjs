import test from 'node:test'
import assert from 'node:assert/strict'
import { loadMarketSnapshot } from '../src/marketSnapshot.ts'

test('shows saved quotes while the live request is still pending', async () => {
  const saved = { stale_prices: true, value: 23 }
  const live = { value: 42 }
  const calls = []
  const shown = []
  let finish
  const pending = new Promise(resolve => { finish = resolve })
  const run = loadMarketSnapshot(async cached => {
    calls.push(cached)
    return cached ? saved : pending
  }, snapshot => {
    shown.push(snapshot)
    return true
  })

  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(shown, [saved])
  assert.deepEqual(calls, [true, false])
  finish(live)
  assert.equal(await run, live)
})

test('fresh or discarded snapshots do not fetch market data again', async () => {
  for (const [saved, show] of [[{ value: 23 }, true], [{ stale_prices: true }, false]]) {
    const run = loadMarketSnapshot(async cached => {
      assert.equal(cached, true)
      return saved
    }, () => show)
    assert.equal(await run, saved)
  }
})

test('a cold snapshot gets a live result and a failed refresh keeps saved quotes', async () => {
  const fresh = { value: 23 }
  assert.equal(await loadMarketSnapshot(async cached => cached ? { stale_prices: true } : fresh, () => true), fresh)
  const saved = { stale_prices: true, value: 23 }
  const failed = { stale_prices: true, warning: 'No market data' }
  assert.equal(await loadMarketSnapshot(async cached => cached ? saved : failed, () => true), saved)
})


test('a live network failure preserves the saved snapshot but a cached request failure is reported', async () => {
  const saved = { stale_prices: true, value: 23 }
  const failure = new Error('network down')
  assert.equal(await loadMarketSnapshot(async cached => {
    if (!cached) throw failure
    return saved
  }, () => true), saved)
  await assert.rejects(loadMarketSnapshot(async () => { throw failure }, () => true), failure)
})
