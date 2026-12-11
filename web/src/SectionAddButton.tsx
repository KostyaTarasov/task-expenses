type Props = {
  label: string
  caption?: string
  id?: string
  disabled?: boolean
  onClick: () => void
}

export function SectionAddButton({ label, caption, id, disabled, onClick }: Props) {
  return (
    <button
      type="button"
      id={id}
      className={caption ? 'section-add section-add-labelled' : 'section-add'}
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
    >
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" aria-hidden="true">
        <path d="M12 4v16M4 12h16" />
      </svg>
      {caption}
    </button>
  )
}
