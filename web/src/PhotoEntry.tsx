import { t } from './i18n.ts'
import { useEffect, useRef, useState } from 'react'
import { api, HttpError } from './api'
import { BottomSheet, type Leave } from './BottomSheet'
import { InvestmentPhotoReview } from './InvestmentPhotoReview'
import { prepareReceiptPhoto, receiptPhotoID, sendReceiptPhoto } from './receiptPhotoUpload'
import { hapticSelection, inTelegram } from './telegram'
import { accountLabel } from './format'
import type { AccountBalance } from './types'

const maxPhotos = 10

const modes = [
  { id: 'split', title: 'Общий чек', detail: 'Поделить с друзьями, долги запишутся', single: true, icon: 'M5 3h14v18l-3-2-4 2-4-2-3 2V3Zm4 5h6m-6 4h6' },
  { id: 'statement', title: 'Операции из банка', detail: 'Расходы и доходы со скринов банка', single: false, icon: 'M3 10 12 4l9 6M5 10v8m4.7-8v8m4.6-8v8M19 10v8M3 20h18' },
  { id: 'investments', title: 'Крипта и акции', detail: 'Скрин сделки из Bybit или Walt', single: true, icon: 'M3 17 9 11l4 4 8-10m-6 0h6v6' },
] as const

type Mode = typeof modes[number]['id']
type UploadResult = { kind: 'request' | 'statement'; id: string; status: string; result: string; editToken: string; currency: string }
const pendingStatuses = ['', 'queued', 'processing']

function plainText(value: string) {
  return new DOMParser().parseFromString(value, 'text/html').body.textContent ?? value
}

export function PhotoEntry({ userID, onOpenOperations, onReview, savedReview, onClearSavedReview, onOperationsSaved, onInvestmentSaved }: { userID: string; onOpenOperations: (editToken: string) => void; onReview: (token: string) => void; savedReview?: string; onClearSavedReview: () => void; onOperationsSaved: () => void; onInvestmentSaved?: () => void }) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [hint, setHint] = useState('')
  const [error, setError] = useState('')
  const [result, setResult] = useState<UploadResult | null>(null)
  const [investmentReview, setInvestmentReview] = useState<string | null>(null)
  const openedInvestmentReview = useRef<string>()
  const investmentDraft = result?.kind === 'request' && result.status === 'ready' && result.editToken === 'investment-review' ? result.id : null
  const investmentSaved = result?.kind === 'request' && result.editToken === 'investment-saved'
  useEffect(() => {
    if (!investmentDraft || openedInvestmentReview.current === investmentDraft || document.querySelector('[aria-modal="true"]')) return
    openedInvestmentReview.current = investmentDraft
    setInvestmentReview(investmentDraft)
  }, [investmentDraft])
  const [matchingAccounts, setMatchingAccounts] = useState<AccountBalance[] | null>(null)
  const accountChoice = result?.currency && matchingAccounts && matchingAccounts.length > 1
    ? { currency: result.currency, accounts: matchingAccounts } : null

  const review = result?.editToken.match(/^review:([a-f0-9]{32})$/)?.[1]
  const openedReview = useRef<string>()
  useEffect(() => {
    if (!review || openedReview.current === review || ['queued', 'processing', '', 'failed'].includes(result?.status ?? '')) return
    openedReview.current = review
    if (!document.querySelector('[aria-modal="true"]')) onReview(review)
  }, [result?.status, review, onReview])
  const importedStatement = result?.kind === 'statement' && !review && result.editToken && (result.status === 'ready' || result.status === 'partial') ? result.id : undefined
  const notifiedImport = useRef<string>()
  useEffect(() => {
    if (!importedStatement || importedStatement === notifiedImport.current) return
    notifiedImport.current = importedStatement
    onOperationsSaved()
  }, [importedStatement, onOperationsSaved])
  const pending = result && pendingStatuses.includes(result.status) ? result : null
  const pendingID = pending?.id
  const pendingKind = pending?.kind

  useEffect(() => {
    if (!userID || !pendingID) return
    let active = true
    const load = () => {
      const request = pendingKind === 'statement' ? api.statementResult(pendingID) : api.photoResult(pendingID)
      request.then(response => {
        if (!active) return
        setResult(current => current && current.id === response.id ? { ...current, status: response.status, result: response.result, editToken: response.edit_token, currency: response.currency ?? '' } : current)
      }).catch(cause => {
        if (active && cause instanceof HttpError && cause.status === 404) setResult(current => current && current.id === pendingID ? { ...current, status: 'failed' } : current)
      })
    }
    load()
    const timer = window.setInterval(load, 2000)
    return () => { active = false; window.clearInterval(timer) }
  }, [userID, pendingID, pendingKind])

  useEffect(() => {
    const done = Boolean(result && !pendingStatuses.includes(result.status))
    if (review || result?.kind !== 'statement' || !userID || !done || result?.status === 'failed' || !result?.currency || !result?.editToken) return
    let active = true
    api.accounts(userID)
      .then(response => {
        if (!active) return
        setMatchingAccounts(response.items.filter(account => !account.archived && String(account.user_id) === userID && account.currency === result.currency))
      })
      .catch(() => {})
    return () => { active = false }
  }, [result, userID, review])

  const send = async (mode: Mode, files: File[]) => {
    setOpen(false)
    setBusy(true)
    setError('')
    setResult(null)
    setMatchingAccounts(null)
    try {
      const photos: Blob[] = []
      for (const file of files) photos.push(await prepareReceiptPhoto(file))
      const signal = new AbortController().signal
      if (mode === 'split') {
        await sendReceiptPhoto(receiptPhotoID(), photos[0], signal)
        setHint(t('Фото отправлено. Обработка может занять несколько минут.'))
        return
      }
      const upload = mode === 'investments'
        ? await api.uploadInvestmentPhoto(photos[0], signal)
        : await api.uploadStatementPhotos(photos, signal)
      setResult({ kind: mode === 'investments' ? 'request' : 'statement', id: upload.id, status: 'queued', result: '', editToken: '', currency: '' })
      setHint(photos.length === 1 ? t('Фото отправлено. Результат появится здесь.') : t('Отправлено фото: {n}. Результат появится здесь.', { n: photos.length }))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('Не удалось загрузить фото.'))
    } finally {
      setBusy(false)
    }
  }

  const applyAccountAndOpen = async (accountID: number) => {
    if (!result?.editToken) return
    try {
      const session = await api.editSession(result.editToken)
      for (const expense of session.expenses ?? []) {
        await api.updateExpense(expense.id, { account_id: accountID })
      }
      for (const income of session.incomes ?? []) {
        await api.updateIncome(income.id, { account_id: accountID })
      }
    } catch {
    }
    onOpenOperations(result.editToken)
  }

  const done = Boolean(result && !pendingStatuses.includes(result.status))
  let resultTitle = result?.status === 'queued' ? t('Фото в очереди') : t('Обрабатываю фото…')
  const reviewSaved = Boolean(savedReview && (!result || review === savedReview))
  const success = reviewSaved ? t('Операции сохранены') : investmentSaved ? t('Сделка сохранена') : ''
  if (result && done) resultTitle = result.status === 'failed' ? t('Не удалось обработать фото')
    : review || investmentDraft ? t('Черновик готов')
      : result.status === 'partial' ? t('Обработано частично') : t('Готово')
  return <>
    <button type="button" className="photo-entry" aria-busy={busy || undefined} disabled={busy} onClick={() => { hapticSelection(); if (!inTelegram) navigator.vibrate?.(12); if (success) { setResult(null); onClearSavedReview() }; setHint(''); setError(''); setOpen(true) }}>
      <span className="photo-entry-icon"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M3 8.5A2.5 2.5 0 0 1 5.5 6h1.8l1.6-2h6.2l1.6 2h1.8A2.5 2.5 0 0 1 21 8.5v9a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5Z" /><circle cx="12" cy="13" r="3.6" /></svg></span>
      <span className="photo-entry-text"><strong>{busy ? t('Загружаю фото…') : t('Добавить по фото')}</strong><small>{t('Общий чек, операции из банка, крипта и акции')}</small></span>
      <span className="photo-entry-plus"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg></span>
    </button>
    {error && <p className="error photo-entry-status" role="alert">{error}</p>}
    {hint && !done && !success && <p className="hint photo-entry-status" role="status">{hint}</p>}
    {success && <p className="notice-ok photo-entry-status photo-entry-confirmation" role="status">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m5 12 4 4L19 6" /></svg>
      {success}
    </p>}
    {result && !success && <div className="card photo-result" role="status">
      <strong>{resultTitle}</strong>
      {result.result && <p>{plainText(result.result)}</p>}
      {done && result.status !== 'failed' && accountChoice && (<div>
        <p className="hint">{t('В чеке валюта {currency}. Выберите счёт для операций:', { currency: accountChoice.currency })}</p>
        {accountChoice.accounts.map(account => <button key={account.id} type="button" className="photo-mode" onClick={() => void applyAccountAndOpen(account.id)}>
          <span className="photo-mode-text"><strong>{accountLabel(account)}</strong><small>{account.currency}</small></span>
        </button>)}
        <button type="button" className="text" onClick={() => onOpenOperations(result.editToken)}>{t('На основной счёт')}</button>
      </div>)}
      {done && result.status !== 'failed' && result.currency && matchingAccounts?.length === 0 && <p className="error">{t('Счетов в валюте {currency} не найдено. Операции записаны на основной счёт.', { currency: result.currency })}</p>}
      {done && review && <button type="button" onClick={() => onReview(review)}>{t('Проверить операции')}</button>}
      {investmentDraft && <button type="button" onClick={() => setInvestmentReview(investmentDraft)}>{t('Проверить сделку')}</button>}
      {done && !review && result.kind === 'statement' && result.status !== 'failed' && !accountChoice && result.editToken && <button type="button" className="text" onClick={() => onOpenOperations(result.editToken)}>{t('Исправить операции')}</button>}
    </div>}
    {investmentReview && <InvestmentPhotoReview key={investmentReview} id={investmentReview}
      onClose={() => setInvestmentReview(null)} onSaved={() => {
        setInvestmentReview(null)
        setResult(current => current?.id === investmentReview ? { ...current, editToken: 'investment-saved' } : current)
        onInvestmentSaved?.()
      }} onDeleted={() => {
        setInvestmentReview(null)
        setResult(current => current?.id === investmentReview ? null : current)
        setHint(t('Черновик сделки удалён'))
      }} />}
    {open && <PhotoModes onChosen={(mode, files) => void send(mode, files)} onClose={() => setOpen(false)} />}
  </>
}

function PhotoModes({ onChosen, onClose }: { onChosen: (mode: Mode, files: File[]) => void; onClose: () => void }) {
  const input = useRef<HTMLInputElement>(null)
  const chosenMode = useRef<Mode>('split')
  const [error, setError] = useState('')

  const choose = (next: typeof modes[number]) => {
    hapticSelection()
    setError('')
    chosenMode.current = next.id
    if (!input.current) return
    input.current.multiple = !next.single
    input.current.click()
  }
  const pick = (list: FileList | null, leave: Leave) => {
    const files = Array.from(list ?? [])
    if (input.current) input.current.value = ''
    if (!files.length) return
    const selected = chosenMode.current
    if (files.some(file => !file.type.startsWith('image/'))) setError(t('Можно загружать только изображения из галереи.'))
    else if (files.length > maxPhotos) setError(t('Выбрано фото: {n}. За один раз можно загрузить не больше {max}.', { n: files.length, max: maxPhotos }))
    else leave(() => onChosen(selected, selected === 'statement' ? files : files.slice(0, 1)))
  }
  return <BottomSheet title={t('Что загрузить?')} className="photo-modes" showCloseButton={false} onClose={onClose}>
    {leave => <>
      {modes.map(item => <button key={item.id} type="button" className={`photo-mode photo-mode-${item.id}`} onClick={() => choose(item)}>
        <span className="photo-mode-icon"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={item.icon} /></svg></span>
        <span className="photo-mode-text"><strong>{t(item.title)}</strong><small>{t(item.detail)}</small></span>
        <svg className="photo-mode-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m9 6 6 6-6 6" /></svg>
      </button>)}
      {error && <p className="error" role="alert">{error}</p>}
      <input ref={input} type="file" accept="image/jpeg,image/png,image/heic,image/heif,image/webp" hidden onChange={event => pick(event.target.files, leave)} />
    </>}
  </BottomSheet>
}
