import { t } from './i18n.ts'
import { useEffect, useRef } from 'react'
import { showBackButton } from './telegram'

export function ModalHeading({ title, back = false, showCloseButton = true, onClose }: { title: string; back?: boolean; showCloseButton?: boolean; onClose: () => void }) {
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => showBackButton(() => close.current()), [])
  return (
    <div className="modal-heading">
      <h2>{title}</h2>
      {showCloseButton && <button type="button" className="modal-close" aria-label={back ? t('Назад') : t('Закрыть без сохранения')} onClick={onClose}>{back ? '‹' : '×'}</button>}
    </div>
  )
}
