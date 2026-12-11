import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'

const script = readFileSync(new URL('../public/telegram-expand.js', import.meta.url), 'utf8')

test('requests early expansion only for Telegram launches', () => {
  for (const [app, expected] of [
    [{ initData: 'test' }, 1],
    [{ platform: 'ios' }, 1],
    [{ platform: 'unknown', initData: '' }, 0],
    [{}, 0],
    [undefined, 0],
  ]) {
    let calls = 0
    const window = app ? { Telegram: { WebApp: { ...app, expand() { calls++ } } } } : {}
    runInNewContext(script, { window })
    assert.equal(calls, expected)
  }
  assert.doesNotThrow(() => runInNewContext(script, { window: { Telegram: { WebApp: { platform: 'ios' } } } }))
})
