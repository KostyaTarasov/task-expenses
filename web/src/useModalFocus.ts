import { useEffect, useRef, type KeyboardEvent } from 'react'

export function handleModalBackdropMouseDown(target: EventTarget | null, backdrop: EventTarget | null, close: () => void) {
  if (target === backdrop) close()
}

export function handleModalKey(event: KeyboardEvent<HTMLElement>, modal: HTMLElement | null, active: Element | null, close: () => void) {
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    close()
  }
  if (event.key !== 'Tab') return
  const items = Array.from(modal?.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])') ?? [])
    .filter(item => item.getClientRects().length > 0)
  const first = items[0]
  const last = items[items.length - 1]
  if (!first) event.preventDefault()
  else if (event.shiftKey && (active === first || active === modal)) { event.preventDefault(); last.focus() }
  else if (!event.shiftKey && active === last) { event.preventDefault(); first.focus() }
}

function isEditableControl(element: Element) {
  const tag = element.tagName?.toUpperCase()
  return tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA'
}

export function restoreModalFocus(modal: HTMLElement | null, active: Element | null, opener: Element | null, touch = false) {
  if (active && 'blur' in active && typeof active.blur === 'function' && modal?.contains(active)) active.blur()
  if (!opener || !('focus' in opener) || typeof opener.focus !== 'function' || !opener.isConnected) return
  if (touch && isEditableControl(opener)) return
  ;(opener as HTMLElement).focus({ preventScroll: true })
}

export function useModalFocus(open: boolean, onClose: () => void) {
  const modal = useRef<HTMLElement | null>(null)
  const close = useRef(onClose)
  close.current = onClose

  useEffect(() => {
    if (!open) return
    const opener = document.activeElement
    const element = modal.current
    const touch = window.matchMedia('(pointer: coarse)').matches
    const first = touch ? null : element?.querySelector<HTMLElement>('[data-modal-focus]') ?? element?.querySelector<HTMLElement>('input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled]), a[href]')
    ;(first ?? element)?.focus({ preventScroll: true })
    return () => restoreModalFocus(element, document.activeElement, opener, touch)
  }, [open])

  return { ref: (element: HTMLElement | null) => { modal.current = element }, tabIndex: -1, onKeyDown: (event: KeyboardEvent<HTMLElement>) => handleModalKey(event, modal.current, document.activeElement, () => close.current()) }
}
