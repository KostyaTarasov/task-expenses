import { useEffect, useRef } from 'react'
import { showBackButton } from './telegram'

export function ModalHeading({ title, back = false, onClose }: { title: string; back?: boolean; onClose: () => void }) {
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => showBackButton(() => close.current()), [])
  return (
    <div className="modal-heading">
      <h2>{title}</h2>
      <button type="button" className="modal-close" aria-label={back ? 'Назад' : 'Закрыть без сохранения'} onClick={onClose}>{back ? '‹' : '×'}</button>
    </div>
  )
}
