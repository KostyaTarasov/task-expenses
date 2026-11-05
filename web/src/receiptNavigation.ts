let guard = () => true

export function setReceiptNavigationGuard(next: () => boolean) {
  guard = next
  return () => {
    if (guard === next) guard = () => true
  }
}

export function canLeaveReceipt() {
  return guard()
}
