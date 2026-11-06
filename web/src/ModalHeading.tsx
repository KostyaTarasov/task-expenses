import { useEffect, useRef } from 'react'
import { hasBackButton, showBackButton } from './telegram'

export function ModalHeading({ title, onClose }: { title: string; onClose: () => void }) {
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => showBackButton(() => close.current()), [])
  return (
    <div className="modal-heading">
      <h2>{title}</h2>
      {!hasBackButton && <button type="button" className="modal-close" aria-label="Закрыть без сохранения" onClick={onClose}>×</button>}
    </div>
  )
}
