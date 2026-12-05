import { t } from './i18n.ts'
import { useRef, useState } from 'react'
import { api } from './api'
import { BottomSheet, type Leave } from './BottomSheet'
import { prepareReceiptPhoto, receiptPhotoID, sendReceiptPhoto } from './receiptPhotoUpload'
import { hapticSelection, inTelegram } from './telegram'

const maxPhotos = 10

const modes = [
  { id: 'split', title: 'Общий чек', detail: 'Поделить с друзьями, долги запишутся', single: true, icon: 'M5 3h14v18l-3-2-4 2-4-2-3 2V3Zm4 5h6m-6 4h6' },
  { id: 'statement', title: 'Операции из банка', detail: 'Расходы и доходы со скринов банка', single: false, icon: 'M3 10 12 4l9 6M5 10v8m4.7-8v8m4.6-8v8M19 10v8M3 20h18' },
  { id: 'investments', title: 'Крипта и акции', detail: 'Скрин сделки из Bybit или Walt', single: true, icon: 'M3 17 9 11l4 4 8-10m-6 0h6v6' },
] as const

type Mode = typeof modes[number]['id']

export function PhotoEntry() {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [hint, setHint] = useState('')
  const [error, setError] = useState('')

  const send = async (mode: Mode, files: File[]) => {
    setOpen(false)
    setBusy(true)
    try {
      const photos: Blob[] = []
      for (const file of files) photos.push(await prepareReceiptPhoto(file))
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
    <button type="button" className="photo-entry" aria-busy={busy || undefined} disabled={busy} onClick={() => { hapticSelection(); if (!inTelegram) navigator.vibrate?.(12); setHint(''); setError(''); setOpen(true) }}>
      <span className="photo-entry-icon"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M3 8.5A2.5 2.5 0 0 1 5.5 6h1.8l1.6-2h6.2l1.6 2h1.8A2.5 2.5 0 0 1 21 8.5v9a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5Z" /><circle cx="12" cy="13" r="3.6" /></svg></span>
      <span className="photo-entry-text"><strong>{busy ? t('Загружаю фото…') : t('Добавить по фото')}</strong><small>{t('Общий чек, операции из банка, крипта и акции')}</small></span>
      <span className="photo-entry-plus"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg></span>
    </button>
    {error && <p className="error photo-entry-status" role="alert">{error}</p>}
    {hint && <p className="hint photo-entry-status" role="status">{hint}</p>}
    {open && <PhotoModes onChosen={(mode, files) => void send(mode, files)} onClose={() => setOpen(false)} />}
  </>
}

function PhotoModes({ onChosen, onClose }: { onChosen: (mode: Mode, files: File[]) => void; onClose: () => void }) {
  const input = useRef<HTMLInputElement>(null)
  const chosenMode = useRef<Mode>('split')
  const [error, setError] = useState('')
  const choose = (mode: typeof modes[number]) => {
    hapticSelection()
    setError('')
    chosenMode.current = mode.id
    if (!input.current) return
    input.current.multiple = !mode.single
    input.current.click()
  }
  const pick = (list: FileList | null, leave: Leave) => {
    const files = Array.from(list ?? [])
    if (input.current) input.current.value = ''
    if (!files.length) return
    const mode = chosenMode.current
    if (files.some(file => !file.type.startsWith('image/'))) setError(t('Можно загружать только изображения из галереи.'))
    else if (files.length > maxPhotos) setError(t('Выбрано фото: {n}. За один раз можно загрузить не больше {max}.', { n: files.length, max: maxPhotos }))
    else leave(() => onChosen(mode, mode === 'statement' ? files : files.slice(0, 1)))
  }
  return <BottomSheet title={t('Что загрузить?')} className="photo-modes" onClose={onClose}>
    {leave => <>
      {modes.map(mode => <button key={mode.id} type="button" className={`photo-mode photo-mode-${mode.id}`} onClick={() => choose(mode)}>
        <span className="photo-mode-icon"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={mode.icon} /></svg></span>
        <span className="photo-mode-text"><strong>{t(mode.title)}</strong><small>{t(mode.detail)}</small></span>
        <svg className="photo-mode-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m9 6 6 6-6 6" /></svg>
      </button>)}
      {error && <p className="error" role="alert">{error}</p>}
      <input ref={input} type="file" accept="image/jpeg,image/png,image/heic,image/heif,image/webp" hidden onChange={event => pick(event.target.files, leave)} />
    </>}
  </BottomSheet>
}
