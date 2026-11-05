import type { api } from './api'

export async function loadInitialData(initData: string | null, client: Pick<typeof api, 'webAppLogin' | 'me' | 'users' | 'meta'>) {
  if (initData) await client.webAppLogin(initData)
  return Promise.all([client.me(), client.users(), client.meta()])
}
