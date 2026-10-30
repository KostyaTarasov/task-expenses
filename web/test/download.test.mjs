import assert from 'node:assert/strict'
import { test } from 'node:test'
import { downloadMonth } from '../src/api.ts'
import { canShareFile, saveFile } from '../src/download.ts'

function replaceGlobal(t, name, value) {
  const previous = Object.getOwnPropertyDescriptor(globalThis, name)
  Object.defineProperty(globalThis, name, { configurable: true, value })
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, name, previous)
    else delete globalThis[name]
  })
}

const type = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
const file = new File(['test workbook'], 'budget-2026-10.xlsx', { type })

test('mobile saves the prepared file through the system menu without opening a blob URL', async t => {
  let shared
  replaceGlobal(t, 'navigator', {
    canShare: () => true,
    share: data => { shared = data; return Promise.resolve() },
  })
  t.mock.method(URL, 'createObjectURL', () => assert.fail('unexpected blob navigation'))
  assert.equal(canShareFile(file), true)
  const pending = saveFile(file)
  assert.deepEqual(shared, { files: [file] })
  assert.equal(await pending, 'shared')
})

test('cancelling the system menu does not trigger a download or error', async t => {
  replaceGlobal(t, 'navigator', {
    canShare: () => true,
    share: () => Promise.reject(new DOMException('cancel', 'AbortError')),
  })
  t.mock.method(URL, 'createObjectURL', () => assert.fail('unexpected download'))
  assert.equal(await saveFile(file), 'cancelled')
})

test('share failure is visible and does not silently navigate away', async t => {
  replaceGlobal(t, 'navigator', {
    canShare: () => true,
    share: () => Promise.reject(new DOMException('denied', 'NotAllowedError')),
  })
  await assert.rejects(saveFile(file), /Safari или Chrome/)
})

test('desktop attaches a named download and keeps its URL alive until the browser can use it', async t => {
  replaceGlobal(t, 'navigator', {})
  const events = []
  const link = {
    click() { events.push('click') },
    remove() { events.push('remove') },
  }
  t.mock.method(globalThis, 'setTimeout', (callback, delay) => {
    assert.equal(delay, 60_000)
    assert.deepEqual(events, ['append', 'click', 'remove'])
    callback()
  })
  t.mock.method(URL, 'createObjectURL', value => {
    assert.equal(value, file)
    return 'blob:test'
  })
  t.mock.method(URL, 'revokeObjectURL', value => {
    assert.equal(value, 'blob:test')
    events.push('revoke')
  })
  replaceGlobal(t, 'document', {
    createElement: () => link,
    body: { appendChild: value => { assert.equal(value, link); events.push('append') } },
  })
  assert.equal(await saveFile(file), 'downloaded')
  assert.equal(link.href, 'blob:test')
  assert.equal(link.download, file.name)
  assert.deepEqual(events, ['append', 'click', 'remove', 'revoke'])
})

test('export fetch uses the authenticated same-origin endpoint and preserves the filename', async t => {
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    assert.equal(url, '/api/export?month=2026-10')
    assert.deepEqual(options, { headers: {} })
    return new Response(file, { headers: { 'Content-Type': type } })
  })
  const result = await downloadMonth('2026-10')
  assert.equal(result.name, file.name)
  assert.equal(result.type, type)
  assert.equal(await result.text(), await file.text())
})

test('expired session and HTML fallback are errors, not downloadable spreadsheets', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => new Response('{"error":{"message":"Войдите заново"}}', { status: 401 }))
  await assert.rejects(downloadMonth('2026-10'), /Войдите заново/)
  fetch.mock.mockImplementation(async () => new Response('<html>Login</html>', { headers: { 'Content-Type': 'text/html' } }))
  await assert.rejects(downloadMonth('2026-10'), /Сервер не вернул Excel/)
  fetch.mock.mockImplementation(async () => new Response('', { headers: { 'Content-Type': type } }))
  await assert.rejects(downloadMonth('2026-10'), /Сервер не вернул Excel/)
})
