export async function loadMarketSnapshot<T extends { stale_prices?: boolean; warning?: string }>(
  read: (cached: boolean) => Promise<T>,
  show: (snapshot: T) => boolean,
): Promise<T> {
  const snapshot = await read(true)
  if (!show(snapshot) || !snapshot.stale_prices) return snapshot

  const refreshed = await read(false).catch(() => snapshot)
  return refreshed.stale_prices && refreshed.warning && !snapshot.warning ? snapshot : refreshed
}
