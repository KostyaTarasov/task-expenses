export async function loadReceiptList<T>(request: () => Promise<{ items: T[] }>, current: () => boolean, onItems: (items: T[]) => void, onError: (message: string) => void, onLoading: (loading: boolean) => void) {
  onLoading(true)
  onError('')
  try {
    const response = await request()
    if (current()) onItems(response.items)
  } catch (cause) {
    if (current()) onError(cause instanceof Error ? cause.message : String(cause))
  } finally {
    if (current()) onLoading(false)
  }
}
