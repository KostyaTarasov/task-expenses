import { useEffect, useRef } from 'react'
import { setReceiptNavigationGuard } from './receiptNavigation'
import { confirmAction, setClosingConfirmation } from './telegram'

export function useReceiptNavigationGuard(dirty: boolean, message: string, save?: () => Promise<boolean>, recoverable = false) {
  const currentSave = useRef(save)
  currentSave.current = save
  useEffect(() => {
    if (!dirty) return
    const clearGuard = setReceiptNavigationGuard(async () => await currentSave.current?.() || confirmAction(message))
    if (recoverable) return clearGuard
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
  }, [dirty, message, recoverable])
}
