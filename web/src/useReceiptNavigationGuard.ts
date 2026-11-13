import { useEffect } from 'react'
import { setReceiptNavigationGuard } from './receiptNavigation'
import { confirmAction, setClosingConfirmation } from './telegram'

export function useReceiptNavigationGuard(dirty: boolean, message: string) {
  useEffect(() => {
    if (!dirty) return
    const clearGuard = setReceiptNavigationGuard(() => confirmAction(message))
    setClosingConfirmation(true)
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      clearGuard()
      setClosingConfirmation(false)
      window.removeEventListener('beforeunload', warn)
    }
  }, [dirty, message])
}
