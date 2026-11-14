import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'

const script = readFileSync(new URL('../public/legacy-panel.js', import.meta.url), 'utf8')
const receipt = 'a'.repeat(32)

test('legacy panel launches retain query and Telegram or receipt fragment', () => {
  for (const suffix of [
    '#tgWebAppData=user%3Dexample%26hash%3Dtest&tgWebAppVersion=9.1',
    `?receipt=${receipt}#tgWebAppData=user%3Dexample`,
    `?receipt=${receipt}`,
    '?login=expired#receipt=' + receipt,
    '?login=telegram-unavailable',
    '?tab=operations&operation=e42',
  ]) {
    assert.equal(redirect('/' + suffix), '/app' + suffix)
  }
})

test('public homepage and unrelated URL parameters stay in place', () => {
  for (const path of ['/', '/?utm_source=yandex#dolgi', '/#receipt=unknown', '/?login=other', '/app?tab=finances']) {
    assert.equal(redirect(path), undefined)
  }
})

function redirect(path) {
  const { pathname, search, hash } = new URL(path, 'https://example.test')
  let result
  runInNewContext(script, { URLSearchParams, window: { location: { pathname, search, hash, replace: value => { result = value } } } })
  return result
}
