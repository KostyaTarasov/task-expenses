import type { api } from './api'

export async function loadInitialData(initData: string, client: Pick<typeof api, 'webAppLogin' | 'me' | 'users' | 'meta'>, telegram?: { version: string; platform: string }) {
  await client.webAppLogin(initData, telegram)
  return Promise.all([client.me(), client.users(), client.meta()])
}
