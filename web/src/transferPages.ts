import type { Transfer, TransferList } from './types'

export type TransferPage = { key: string; items: Transfer[]; total: number; nextOffset: number }

export function appendTransferPage(previous: TransferPage, response: TransferList, offset: number): TransferPage {
  const ids = new Set(previous.items.map(item => item.id))
  return {
    key: previous.key,
    items: [...previous.items, ...response.items.filter(item => !ids.has(item.id))],
    total: response.total_count,
    nextOffset: offset + response.items.length,
  }
}
