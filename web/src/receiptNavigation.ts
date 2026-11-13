let guard: (() => Promise<boolean>) | undefined
let confirming = false

export function setReceiptNavigationGuard(next: () => Promise<boolean>) {
  guard = next
  return () => {
    if (guard === next) guard = undefined
  }
}

export async function canLeaveReceipt() {
  if (!guard) return true
  if (confirming) return false
  confirming = true
  try {
    return await guard()
  } finally {
    confirming = false
  }
}
