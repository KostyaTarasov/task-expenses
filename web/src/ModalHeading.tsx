export function ModalHeading({ title, onClose }: { title: string; onClose: () => void }) {
  return (
    <div className="modal-heading">
      <h2>{title}</h2>
      <button type="button" className="modal-close" aria-label="Закрыть без сохранения" onClick={onClose}>×</button>
    </div>
  )
}
