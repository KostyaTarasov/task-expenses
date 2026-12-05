import { t } from './i18n.ts'
import { useEffect, useMemo, useRef, useState } from 'react'
import { api } from './api'
import { ModalHeading } from './ModalHeading'
import { prepareReceiptPhoto, receiptPhotoID, sendReceiptPhoto } from './receiptPhotoUpload'
import { hapticSelection, inTelegram } from './telegram'
import { handleModalBackdropMouseDown, useModalFocus } from './useModalFocus'

const maxPhotos = 10

const modes = [
  { id: 'split', title: 'Разделить чек', detail: 'Поделить с друзьями, долги запишутся', single: true, icon: 'M5 3h14v18l-3-2-4 2-4-2-3 2V3Zm4 5h6m-6 4h6' },
  { id: 'statement', title: 'Расходы/доходы из истории банка', detail: 'Скрины из приложения банка', single: false, icon: 'M3 10 12 4l9 6M5 10v8m4.7-8v8m4.6-8v8M19 10v8M3 20h18' },
  { id: 'investments', title: 'Крипта и Акции', detail: 'Скрин сделки из Bybit или Walt', single: true, icon: 'M3 17 9 11l4 4 8-10m-6 0h6v6' },
] as const

type Mode = typeof modes[number]['id']

export function PhotoEntry() {
  const input = useRef<HTMLInputElement>(null)
  const [files, setFiles] = useState<File[]>([])
  const [busy, setBusy] = useState(false)
  const [hint, setHint] = useState('')
  const [error, setError] = useState('')

  const pick = (list: FileList | null) => {
    const chosen = Array.from(list ?? [])
    if (input.current) input.current.value = ''
    if (!chosen.length) return
    setHint('')
    setError('')
    if (chosen.some(file => !file.type.startsWith('image/'))) setError(t('Можно загружать только изображения из галереи.'))
    else setFiles(chosen)
  }

  const send = async (mode: Mode) => {
    const chosen = files
    setFiles([])
    setBusy(true)
    try {
      const photos: Blob[] = []
      for (const file of chosen) photos.push(await prepareReceiptPhoto(file))
      const signal = new AbortController().signal
      if (mode === 'split') {
        await sendReceiptPhoto(receiptPhotoID(), photos[0], signal)
        return
      }
      if (mode === 'investments') await api.uploadInvestmentPhoto(photos[0], signal)
      else await api.uploadStatementPhotos(photos, signal)
      setHint(photos.length === 1 ? t('Фото отправлено. Обработка может занять несколько минут; результат появится в чате с ботом.') : t('Отправлено фото: {n}. Обработка может занять несколько минут; результат появится в чате с ботом.', { n: photos.length }))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось загрузить фото.'))
    } finally {
      setBusy(false)
    }
  }

  return <>
    <button type="button" className="photo-entry" aria-busy={busy || undefined} disabled={busy} onClick={() => { hapticSelection(); if (!inTelegram) navigator.vibrate?.(12); input.current?.click() }}>
      <span className="photo-entry-icon"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M3 8.5A2.5 2.5 0 0 1 5.5 6h1.8l1.6-2h6.2l1.6 2h1.8A2.5 2.5 0 0 1 21 8.5v9a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5Z" /><circle cx="12" cy="13" r="3.6" /></svg></span>
      <span className="photo-entry-text"><strong>{busy ? t('Загружаю фото…') : t('Чек или скрин')}</strong><small>{t('Распознаю и спрошу, что записать')}</small></span>
      <span className="photo-entry-plus"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg></span>
    </button>
    <input ref={input} type="file" accept="image/jpeg,image/png,image/heic,image/heif,image/webp" multiple hidden onChange={event => pick(event.target.files)} />
    {error && <p className="error photo-entry-status" role="alert">{error}</p>}
    {hint && <p className="hint photo-entry-status" role="status">{hint}</p>}
    {files.length > 0 && <PhotoModes files={files} onSelect={mode => void send(mode)} onRepick={() => input.current?.click()} onClose={() => setFiles([])} />}
  </>
}

function PhotoModes({ files, onSelect, onRepick, onClose }: { files: File[]; onSelect: (mode: Mode) => void; onRepick: () => void; onClose: () => void }) {
  const [leaving, setLeaving] = useState<() => void>()
  const leave = (done: () => void) => {
    if (leaving) return
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) done()
    else setLeaving(() => done)
  }
  const close = () => leave(onClose)
  const dialog = useModalFocus(true, close)
  const previews = useMemo(() => files.map(file => URL.createObjectURL(file)), [files])
  useEffect(() => () => previews.forEach(url => URL.revokeObjectURL(url)), [previews])
  const single = files.length === 1
  const tooMany = files.length > maxPhotos
  return <div className={`overlay photo-sheet${leaving ? ' is-leaving' : ''}`} onMouseDown={event => handleModalBackdropMouseDown(event.target, event.currentTarget, close)}>
    <div className="modal photo-modes" role="dialog" aria-modal="true" aria-label={t('Что сделать с фото?')} {...dialog} onAnimationEnd={event => { if (leaving && event.target === event.currentTarget) leaving() }}>
      <ModalHeading title={t('Что сделать с фото?')} onClose={close} />
      <div className="photo-previews">{previews.map(url => <img key={url} src={url} alt="" />)}</div>
      {modes.map(mode => <button key={mode.id} type="button" className={`photo-mode photo-mode-${mode.id}`} disabled={tooMany || (mode.single && !single)} onClick={() => { hapticSelection(); leave(() => onSelect(mode.id)) }}>
        <span className="photo-mode-icon"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={mode.icon} /></svg></span>
        <span className="photo-mode-text"><strong>{t(mode.title)}</strong><small>{t(mode.detail)}</small></span>
        <svg className="photo-mode-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m9 6 6 6-6 6" /></svg>
      </button>)}
      {tooMany ? <>
        <p className="error" role="alert">{t('Выбрано фото: {n}. За один раз можно загрузить не больше {max}.', { n: files.length, max: maxPhotos })}</p>
        <button type="button" className="wide" onClick={onRepick}>{t('Выбрать другие фото')}</button>
      </> : !single && <p className="hint">{t('Чек и сделку разбираю по одному фото, выписку — до 10 сразу.')}</p>}
    </div>
  </div>
}
