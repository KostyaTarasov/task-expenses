import { test } from 'node:test'
import assert from 'node:assert/strict'
import { loadInitialData } from '../src/initialLoad.ts'

test('initial data waits for a delayed login before any protected request', async () => {
  const calls = []
  let authorize
  const login = new Promise(resolve => { authorize = resolve })
  const client = {
    webAppLogin: () => { calls.push('login'); return login },
    me: async () => { calls.push('me'); return { user_id: 42 } },
    users: async () => { calls.push('users'); return { items: [{ telegram_id: 42 }] } },
    meta: async () => { calls.push('meta'); return { today: '2026-11-05' } },
  }
  const pending = loadInitialData('fake-login', client)
  assert.deepEqual(calls, ['login'])
  authorize()
  const [viewer, users, meta] = await pending
  assert.deepEqual(calls, ['login', 'me', 'users', 'meta'])
  assert.equal(viewer.user_id, 42)
  assert.equal(users.items[0].telegram_id, 42)
  assert.equal(meta.today, '2026-11-05')
})

test('initial login passes the Telegram app version for widgets', async () => {
  const logins = []
  const client = {
    webAppLogin: async (...args) => { logins.push(args) },
    me: async () => ({}),
    users: async () => ({}),
    meta: async () => ({}),
  }
  await loadInitialData('fake-login', client, { version: '10.4', platform: 'ios', time_zone: 'Asia/Tbilisi' })
  assert.deepEqual(logins, [['fake-login', { version: '10.4', platform: 'ios', time_zone: 'Asia/Tbilisi' }, undefined]])
})
