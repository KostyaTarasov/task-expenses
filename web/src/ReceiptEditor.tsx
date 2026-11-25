import { useEffect, useRef, useState } from 'react'
import { api, HttpError } from './api'
import { closeTelegramApp, confirmAction, openReceiptInBot, requestReceiptContacts } from './telegram'
import { ReceiptPhoto } from './ReceiptPhoto'
import { receiptModes } from './receiptModes'
import { ReceiptModePicker, ReceiptSteps } from './ReceiptSteps'
import { firstReceiptStage, type ReceiptStage } from './receiptFlow'
import { useReceiptNavigationGuard } from './useReceiptNavigationGuard'
import type { ReceiptChargePayload, ReceiptDraft, ReceiptInput, ReceiptInputPayload, ReceiptPreview, ReceiptResult, SharedReceiptMode, SharedReceiptView } from './types'
import { currencyCodes } from './format'

type Form = Omit<ReceiptInputPayload, 'shares'> & { manualShares: string[] }
type Mode = 'items' | 'shares'
type LocalReceiptDraft = { revision: number; form: Form; mode: Mode; stage: ReceiptStage }

function readLocalDraft(key: string, revision: number) {
  try {
    const raw = window.localStorage.getItem(key)
    const draft = raw ? JSON.parse(raw) as LocalReceiptDraft | null : null
    if (draft?.revision === revision) return draft
  } catch {
    return undefined
  }
}

function clearLocalDraft(key: string) {
  try { window.localStorage.removeItem(key) } catch { return }
}

const moneyText = (value: number | undefined) => value ? value.toFixed(2) : ''
const moneyPlaceholder = '0,00'
const displayMoney = (value: number, currency: string) => `${value.toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} ${currency}`

function chargeForm(charge: ReceiptInput['service']): ReceiptChargePayload {
  const method = charge.method
  return {
    amount: moneyText(charge.amount), included: charge.included,
    method: method === 'equal' || method === 'payer' || method === 'custom' ? method : 'proportional',
    custom: charge.custom?.map(moneyText),
  }
}

const blankItem = () => ({ id: Array.from(crypto.getRandomValues(new Uint8Array(16)), value => value.toString(16).padStart(2, '0')).join(''), name: '', amount: '' })
const isBlankItem = (item: { name: string; amount: string }) => !item.name.trim() && /^(?:0+(?:[.,]0*)?)?$/.test(item.amount.trim())

const hasDistribution = (form: Form) => form.manualShares.some(Boolean) || Object.values(form.allocations).some(people => people.length > 0) ||
  Boolean(form.service.custom?.some(Boolean) || form.tip.custom?.some(Boolean))

const receiptCurrencyTop = ['RUB', 'GEL', 'USD', 'EUR']
const receiptCurrencyFlags: Record<string, string> = {
  AED: '🇦🇪', AMD: '🇦🇲', AUD: '🇦🇺', BGN: '🇧🇬', BRL: '🇧🇷', CAD: '🇨🇦',
  CHF: '🇨🇭', CNY: '🇨🇳', CZK: '🇨🇿', DKK: '🇩🇰', EUR: '🇪🇺', GBP: '🇬🇧',
  GEL: '🇬🇪', HKD: '🇭🇰', HUF: '🇭🇺', IDR: '🇮🇩', ILS: '🇮🇱', INR: '🇮🇳',
  JPY: '🇯🇵', KRW: '🇰🇷', KZT: '🇰🇿', MXN: '🇲🇽', NOK: '🇳🇴', NZD: '🇳🇿',
  PLN: '🇵🇱', RON: '🇷🇴', RUB: '🇷🇺', SEK: '🇸🇪', SGD: '🇸🇬', THB: '🇹🇭',
  TRY: '🇹🇷', USD: '🇺🇸', VND: '🇻🇳',
}
const receiptCurrencies = (selected: string) => {
  const rest = currencyCodes.filter(code => !receiptCurrencyTop.includes(code)).sort()
  const codes = [...receiptCurrencyTop, ...rest]
  return selected && !codes.includes(selected) ? [selected, ...codes] : codes
}

function formFrom(input: ReceiptInput): Form {
  const participants = input.participants?.length ? input.participants : ['Я']
  const items = (input.items ?? []).map(item => ({ ...item, amount: moneyText(item.amount) }))
  return {
    place: input.place, category: input.category,
    currency: input.currency || 'RUB', date: input.date, total: moneyText(input.total),
    items: items.length || input.shares?.length ? items : [blankItem()],
    participants, allocations: input.allocations ?? {},
    service: chargeForm(input.service), tip: chargeForm(input.tip),
    discount: { amount: moneyText(input.discount.amount), included: input.discount.included, method: input.discount.method === 'equal' ? 'equal' : 'proportional' },
    manualShares: participants.map((_, index) => moneyText(input.shares?.[index])),
    account_id: input.account_id ?? undefined, needs_review: input.needs_review,
  }
}

function receiptPayload(form: Form, mode: Mode): ReceiptInputPayload {
  const { manualShares, ...input } = form
  const blank = new Set(input.items.filter(isBlankItem).map(item => item.id))
  const items = input.items.filter(item => !blank.has(item.id))
  const allocations = Object.fromEntries(Object.entries(input.allocations).filter(([itemID]) => !blank.has(itemID)))
  return { ...input, items, allocations,
    service: { ...input.service, custom: input.service.method === 'custom' ? input.service.custom : undefined },
    tip: { ...input.tip, custom: input.tip.method === 'custom' ? input.tip.custom : undefined },
    ...(mode === 'shares' ? { shares: manualShares } : {}) }
}

function ChargeEditor<T extends ReceiptChargePayload>({ title, value, participants, onChange, fixedDistribution, allowCustom = true, discount = false }: {
  title: string; value: T; participants: string[]; onChange: (value: T) => void; fixedDistribution: boolean; allowCustom?: boolean; discount?: boolean
}) {
  return <fieldset className="receipt-charge">
    <legend>{title}</legend>
    <div className="receipt-charge-fields">
      <label>Сумма<input inputMode="decimal" placeholder={moneyPlaceholder} value={value.amount} onChange={event => onChange({ ...value, amount: event.target.value })} /></label>
      {!fixedDistribution && <label>Как разделить<select value={value.method} onChange={event => onChange({ ...value, method: event.target.value as T['method'] })}>
        <option value="equal">Поровну на всех</option><option value="proportional">По сумме блюд</option>
        {!discount && <><option value="payer">Плачу я</option>{(allowCustom || value.method === 'custom') && <option value="custom" disabled={!allowCustom}>Свои суммы</option>}</>}
      </select></label>}
    </div>
    <label className="check"><input type="checkbox" checked={value.included} onChange={event => onChange({ ...value, included: event.target.checked })} />{discount ? 'Уже вычтена из напечатанного итога' : 'Уже входит в напечатанный итог'}</label>
    {!value.included && <p className="hint">{discount ? 'Эта сумма будет вычтена из итога чека.' : 'Эта сумма будет прибавлена к итогу чека.'}</p>}
    {!fixedDistribution && allowCustom && value.method === 'custom' && <div className="receipt-custom-shares">
      {participants.map((name, index) => <label key={index}>{index === 0 ? 'Я' : name || `Участник ${index + 1}`}
        <input inputMode="decimal" placeholder={moneyPlaceholder} value={value.custom?.[index] ?? ''} onChange={event => {
          const custom = participants.map((_, i) => i === index ? event.target.value : value.custom?.[i] ?? '')
          onChange({ ...value, custom })
        }} />
      </label>)}
    </div>}
  </fieldset>
}

function TrashIcon() {
  return <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5" /></svg>
}

export function ReceiptEditor({ id, initial, resumePeople, onPublished, onReload }: {
  id: string; initial?: SharedReceiptView; resumePeople: boolean; onPublished: (view: SharedReceiptView) => void; onReload: () => void
}) {
  const [view, setView] = useState(initial)
  const [stage, setStage] = useState<ReceiptStage>(() => {
    if (!initial) return 'mode'
    if (initial.mode === 'equal') return !resumePeople && !initial.input.needs_review && !initial.setup_issue && initial.participants.length > 1 ? 'review' : 'people'
    if (initial.mode === 'manual') return resumePeople || initial.input.participants.length < 2 ? 'people' : 'details'
    return initial.setup_issue || initial.input.needs_review ? 'details' : 'review'
  })
  const modeReturn = useRef<ReceiptStage>('mode')
  const collaborationMode = view?.mode ?? 'manual'
  const sharedSetup = collaborationMode !== 'manual'
  const [deliveryIssue, setDeliveryIssue] = useState('')
  const [needsDistribution, setNeedsDistribution] = useState(false)
  const [draft, setDraft] = useState<ReceiptDraft | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [mode, setMode] = useState<Mode>('items')
  const [dirty, setDirty] = useState(false)
  const [savedLocally, setSavedLocally] = useState(false)
  const localKey = `receipt-draft:${id}`
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [reload, setReload] = useState(0)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const [deleted, setDeleted] = useState(false)
  const stageHeading = useRef<HTMLHeadingElement>(null)
  const previewHeading = useRef<HTMLHeadingElement>(null)
  const successHeading = useRef<HTMLHeadingElement>(null)
  const [newName, setNewName] = useState<string | null>(null)
  const [nameError, setNameError] = useState('')
  const editor = useRef<HTMLElement>(null)
  const [keyboardOpen, setKeyboardOpen] = useState(false)
  const [needLogin, setNeedLogin] = useState(false)
  const [preview, setPreview] = useState<{ value: ReceiptPreview; revision: number } | null>(null)
  const [result, setResult] = useState<ReceiptResult | null>(null)

  useEffect(() => {
    if (!/^[a-f0-9]{32}$/.test(id)) {
      setError('Ссылка на чек некорректна. Открой чек ещё раз из бота.')
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError('')
    setConflict(false)
    setDraft(null)
    api.receipt(id, controller.signal).then(response => {
      if (controller.signal.aborted) return
      if (initial && initial.revision !== response.revision) {
        onReload()
        return
      }
      const local = !response.result ? readLocalDraft(localKey, response.revision) : undefined
      if (!local) clearLocalDraft(localKey)
      setDraft(response)
      setForm(local?.form ?? formFrom(response.input))
      if (local) setStage(local.stage)
      else if (!initial && (response.input.participants.length > 1 || response.result)) setStage('details')
      setMode(local?.mode ?? (response.input.shares?.length ? 'shares' : 'items'))
      setResult(response.result ?? null)
      setPreview(null)
      setDirty(Boolean(local))
      setSavedLocally(Boolean(local))
    }).catch((cause: Error) => {
      if (controller.signal.aborted) return
      if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
      setError(cause.message)
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [id, reload])

  useEffect(() => {
    if (deleted) {
      if (closeTelegramApp) closeTelegramApp()
      else window.location.hash = ''
    }
  }, [deleted])
  useEffect(() => {
    if (!loading) stageHeading.current?.focus({ preventScroll: true })
  }, [stage, loading])
  useEffect(() => {
    if (preview) previewHeading.current?.focus()
  }, [preview])
  useEffect(() => {
    if (result) successHeading.current?.focus()
  }, [result])
  const [contactButton, setContactButton] = useState('')
  const [contactRefresh, setContactRefresh] = useState(0)
  useEffect(() => {
    setContactButton('')
    if (!requestReceiptContacts || view?.state !== 'setup' || !draft) return
    const controller = new AbortController()
    api.prepareReceiptContacts(id, controller.signal).then(button => { if (!controller.signal.aborted) setContactButton(button) }, () => undefined)
    return () => controller.abort()
  }, [id, view?.state, draft?.revision, contactRefresh])
  useEffect(() => {
    const viewport = window.visualViewport
    let fullHeight = viewport?.height ?? window.innerHeight
    let frame = 0
    const check = () => {
      const field = document.activeElement
      const editing = field instanceof HTMLInputElement && field.type === 'text' && editor.current?.contains(field)
      const height = viewport?.height ?? window.innerHeight
      if (!editing) fullHeight = height
      const open = Boolean(editing && fullHeight - height > 100)
      setKeyboardOpen(open)
      const keyboardSpace = open ? Math.max(0, window.innerHeight - height) : 0
      editor.current?.style.setProperty('--receipt-keyboard-space', `${keyboardSpace}px`)
      if (!open || !field || viewport && viewport.scale !== 1) return
      const top = viewport?.offsetTop ?? 0
      const rect = field.getBoundingClientRect()
      const below = rect.bottom - (top + height - 16)
      const above = rect.top - (top + 16)
      if (below > 0 || above < 0) window.scrollBy(0, below > 0 ? below : above)
    }
    const schedule = () => {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(check)
    }
    window.addEventListener('resize', schedule)
    viewport?.addEventListener('resize', schedule)
    document.addEventListener('focusin', schedule)
    document.addEventListener('focusout', schedule)
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('resize', schedule)
      viewport?.removeEventListener('resize', schedule)
      document.removeEventListener('focusin', schedule)
      document.removeEventListener('focusout', schedule)
    }
  }, [])

  const edit = (update: (current: Form) => Form, nextMode = mode) => {
    if (!draft || !form) return
    const updated = { ...update(form), needs_review: true }
    setForm(updated)
    setMode(nextMode)
    setDirty(true)
    setPreview(null)
    setError('')
    setConflict(false)
    try {
      const local: LocalReceiptDraft = { revision: draft.revision, form: updated, mode: nextMode, stage }
      window.localStorage.setItem(localKey, JSON.stringify(local))
      setSavedLocally(true)
    } catch {
      setSavedLocally(false)
    }
  }

  const forgetLocal = () => {
    clearLocalDraft(localKey)
    setSavedLocally(false)
  }

  const remember = async (current: Form | null = form): Promise<ReceiptDraft | null> => {
    if (!current || !draft) return null
    if (!dirty && current === form) return draft
    const response = await api.saveReceipt(id, draft.revision, receiptPayload(current, mode))
    setDraft(response)
    setForm(formFrom(response.input))
    setDirty(false)
    forgetLocal()
    return response
  }

  useReceiptNavigationGuard(dirty, 'Есть несохранённые изменения чека. Покинуть страницу без сохранения?', async () => {
    try {
      return Boolean(await remember())
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось сохранить черновик.')
      return false
    }
  }, savedLocally)

  const running = useRef(false)
  const run = async (task: () => Promise<void>) => {
    if (running.current) return
    running.current = true
    setBusy(true)
    setError('')
    setConflict(false)
    try { await task() } catch (cause) {
      if (cause instanceof HttpError) {
        if (cause.status === 401) setNeedLogin(true)
        setConflict(cause.status === 409)
      }
      setError(cause instanceof Error ? cause.message : 'Не удалось выполнить действие. Попробуй ещё раз.')
    } finally {
      running.current = false
      setBusy(false)
    }
  }

  const resumeMode = () => {
    setError('')
    setConflict(false)
    setStage(modeReturn.current)
  }

  const selectMode = (next: SharedReceiptMode) => run(async () => {
    if (!draft || !form) return
    if (next === collaborationMode && modeReturn.current !== 'mode') {
      resumeMode()
      return
    }
    if (next !== 'manual' && !sharedSetup) {
      const linked = new Set(view?.participants.slice(1).map(person => person.name))
      const hasNames = form.participants.slice(1).some(name => !linked.has(name))
      const resetsShares = hasDistribution(form) || form.service.method === 'custom' || form.tip.method === 'custom'
      const consequences = [
        hasNames && 'Участников, добавленных по имени, нужно будет выбрать в Telegram.',
        resetsShares && 'Ручные доли и назначения сбросятся.',
      ].filter(Boolean)
      if (consequences.length && !await confirmAction(`${consequences.join(' ')} Сменить режим?`)) return
    }
    let account = form.account_id
    let selected: SharedReceiptView
    if (view) {
      const payload = receiptPayload(form, 'items')
      selected = await api.changeSharedReceiptMode(id, draft.revision, next, {
        ...payload,
        service: { ...payload.service, custom: undefined },
        tip: { ...payload.tip, custom: undefined },
      })
    } else {
      const saved = await remember()
      if (!saved) return
      account = saved.input.account_id ?? undefined
      selected = await api.startSharedReceipt(id, saved.revision, next)
    }
    const input = { ...selected.input, account_id: account }
    setView(selected)
    setDraft({ ...draft, input, revision: selected.revision, expires_at: selected.expires_at })
    setForm(formFrom(input))
    setMode(input.shares?.length ? 'shares' : 'items')
    setNewName(null)
    setNeedsDistribution(false)
    setPreview(null)
    setDirty(false)
    forgetLocal()
    setStage(firstReceiptStage(next))
  })

  const ensureManual = async (saved: ReceiptDraft) => {
    if (view) return saved
    const next = await api.startSharedReceipt(id, saved.revision, 'manual')
    setView(next)
    const updated = { ...saved, revision: next.revision }
    setDraft(updated)
    return updated
  }

  const refreshContactList = async (next: SharedReceiptView) => {
    const fresh = await api.receipt(id)
    if (fresh.revision !== next.revision) throw new HttpError('Чек изменился. Обнови черновик.', 409)
    setDraft(fresh)
    setView(next)
    setForm(formFrom(fresh.input))
    setPreview(null)
    if (!sharedSetup && form && hasDistribution(form)) setNeedsDistribution(true)
  }

  const changeContacts = (change: { recent: number[] } | { remove: number }) => run(async () => {
    const current = await remember()
    if (!current) return
    const saved = sharedSetup ? current : await ensureManual(current)
    await refreshContactList(await api.changeReceiptContacts(id, saved.revision, change))
  })

  const pickInChat = () => run(async () => {
    const current = await remember()
    if (!current) return
    if (!sharedSetup) await ensureManual(current)
    await openReceiptInBot(id)
  })

  const pickParticipants = () => {
    if (!contactButton || !requestReceiptContacts) return pickParticipantsAfterSave()
    const picked = requestReceiptContacts(contactButton)
    let revision: number | undefined
    const saving = run(async () => { revision = (await remember())?.revision })
    picked.then(async sent => {
      await saving
      setContactRefresh(count => count + 1)
      if (sent && revision !== undefined) await run(() => waitForContacts(revision!))
    }, () => openReceiptInBot(id))
  }

  const pickParticipantsAfterSave = () => run(async () => {
    const current = await remember()
    if (!current) return
    const saved = sharedSetup ? current : await ensureManual(current)
    if (!requestReceiptContacts) return openReceiptInBot(id)
    let requestID: string
    try {
      requestID = await api.prepareReceiptContacts(id)
    } catch (cause) {
      if (cause instanceof HttpError && cause.status < 500 && cause.status !== 404) throw cause
      return openReceiptInBot(id)
    }
    if (!requestID) return openReceiptInBot(id)
    requestReceiptContacts(requestID).then(sent => { if (sent) void run(() => waitForContacts(saved.revision)) }, () => openReceiptInBot(id))
  })

  const waitForContacts = async (revision: number) => {
    for (const delay of [0, 250, 500, 1000, 1500, 2000]) {
      if (delay) await new Promise(resolve => setTimeout(resolve, delay))
      const fresh = await api.sharedReceipt(id)
      if (fresh.revision === revision) continue
      await refreshContactList(fresh)
      return
    }
    setError('Список участников пока не изменился. Проверь, добавился ли контакт, или выбери его через бота.')
  }

  const sendManual = async () => {
    const current = await api.sharedReceipt(id)
    setView(current)
    try {
      const response = await api.sendSharedReceiptInvitations(id, current.revision)
      setView(response.view)
    } catch (cause) {
      setDeliveryIssue(cause instanceof Error ? cause.message : 'Не удалось отправить запросы')
      setView(await api.sharedReceipt(id))
    }
  }

  const send = () => run(async () => {
    if (sharedSetup) {
      if (!view || view.revision !== draft?.revision) throw new HttpError('Чек изменился. Обнови черновик.', 409)
      const response = await api.sendSharedReceiptInvitations(id, view.revision)
      onPublished(response.view)
      return
    }
    if (!preview || dirty || draft?.revision !== preview.revision) return
    const response = await api.commitReceipt(id, preview.revision)
    setResult(response)
    if (view?.participants.some(person => person.slot > 0 && response.debts.some(debt => debt.counterparty === person.name))) await sendManual()
  })

  const addParticipant = () => {
    if (!form || newName == null) return
    const name = newName.trim().replace(/\s+/g, ' ')
    if (!name) return
    if (form.participants.some(person => person.toLowerCase() === name.toLowerCase())) {
      setNameError('Такое имя уже есть. Добавь фамилию или прозвище.')
      return
    }
    edit(current => ({
      ...current,
      participants: [...current.participants, name],
      manualShares: [...current.manualShares, ''],
      service: current.service.custom ? { ...current.service, custom: [...current.service.custom, ''] } : current.service,
      tip: current.tip.custom ? { ...current.tip, custom: [...current.tip.custom, ''] } : current.tip,
    }))
    if (hasDistribution(form)) setNeedsDistribution(true)
    setNewName(null)
  }

  const removeParticipant = (index: number) => {
    const slot = view?.participants.find(person => person.name === form?.participants[index])?.slot
    if (slot) { void changeContacts({ remove: slot }); return }
    if (sharedSetup) return
    if (form && hasDistribution(form)) setNeedsDistribution(true)
    edit(current => {
      const allocations = Object.fromEntries(Object.entries(current.allocations).map(([itemID, people]) => [itemID, people.filter(person => person !== index).map(person => person > index ? person - 1 : person)]))
      const custom = (charge: ReceiptChargePayload) => ({ ...charge, custom: charge.custom?.filter((_, i) => i !== index) })
      return { ...current, participants: current.participants.filter((_, i) => i !== index), manualShares: current.manualShares.filter((_, i) => i !== index), allocations, service: custom(current.service), tip: custom(current.tip) }
    })
  }

  if (needLogin) return <section className="section-title"><p className="error">Сессия завершилась. Закрой панель и снова открой чек из сообщения бота.</p></section>
  if (loading) return <p className="notice" role="status">Загружаю чек…</p>
  if (!draft || !form) return <section className="section-title"><p className="error" role="alert">{error || 'Чек недоступен.'}</p><button onClick={() => setReload(current => current + 1)}>Повторить</button></section>

  const removeReceipt = () => run(async () => {
    if (!await confirmAction('Удалить чек? Черновик и его позиции будут удалены без возможности восстановить.')) return
    await api.deleteReceipt(id, draft.revision)
    setDirty(false)
    forgetLocal()
    setDeleted(true)
  })

  if (deleted) return <p role="status">Чек удалён.</p>

  if (result) {
    const status = (name: string) => {
      const person = view?.participants.find(person => person.name === name && person.slot > 0)
      if (!person) return 'Нужно выбрать получателя в чате'
      if (person.status === 'submitted') return 'Долг подтверждён'
      if (person.status === 'declined') return 'Запрос отклонён'
      if (person.status === 'removed') return 'Долг удалён'
      if (person.invitation_delivery === 'failed') return 'Не доставлено · передай личное приглашение'
      if (person.invitation_delivery === 'sent') return 'Запрос отправлен · ждём подтверждения'
      return 'Запрос ещё не отправлен'
    }
    const unsent = view?.participants.some(person => person.slot > 0 && !person.invitation_delivery && person.status === 'pending' &&
      result.debts.some(debt => debt.counterparty === person.name))
    return <section className="receipt-editor section-title" aria-busy={busy}>
      <ReceiptSteps mode="manual" stage="review" />
      <h1 ref={successHeading} tabIndex={-1}>Расчёт сохранён</h1>
      <ReceiptPhoto id={id} />
      {result.expense ? <p>Твой расход: <strong>{displayMoney(result.expense.amount, 'RUB')}</strong></p> : <p>Твоей доли нет.</p>}
      {result.debts.length > 0 && <>
        <h2>Запросы по долям</h2>
        <ul className="receipt-result-list">{result.debts.map(debt => <li key={debt.id}><strong>{debt.counterparty} · {displayMoney(debt.amount, debt.currency)}</strong><p className="hint">{status(debt.counterparty)}</p></li>)}</ul>
        {unsent && <button type="button" disabled={busy} onClick={() => run(async () => { setDeliveryIssue(''); await sendManual() })}>Отправить оставшиеся запросы</button>}
        {result.debts.some(debt => status(debt.counterparty) === 'Нужно выбрать получателя в чате' || status(debt.counterparty).startsWith('Не доставлено')) &&
          <button type="button" className="text" disabled={busy} onClick={() => openReceiptInBot(id)}>Открыть личные приглашения в чате</button>}
      </>}
      {(deliveryIssue || error) && <p role="alert" className="error">{deliveryIssue || error}</p>}
    </section>
  }

  const editorError = error && <div className="error receipt-edit-error" role="alert">{error}{conflict && <button className="text" disabled={busy} onClick={async () => {
    if (dirty && !await confirmAction('Заменить изменения последней сохранённой версией?')) return
    forgetLocal()
    onReload()
  }}>Загрузить сохранённую версию</button>}</div>

  if (stage === 'mode') return <section className="receipt-editor">
    <ReceiptModePicker busy={busy} currentMode={modeReturn.current === 'mode' ? undefined : collaborationMode}
      onSelect={selectMode} onResume={modeReturn.current === 'mode' ? undefined : resumeMode} />
    {editorError}
  </section>

  const checkedForm = form.needs_review ? { ...form, needs_review: false } : form
  const advance = () => run(async () => {
    if (stage === 'people' && !sharedSetup) {
      setStage('details')
    } else {
      let saved = await remember(checkedForm)
      if (!saved) return
      if (sharedSetup) {
        const next = await api.sharedReceipt(id)
        if (next.revision !== saved.revision) throw new HttpError('Чек изменился. Обнови черновик.', 409)
        setView(next)
        if (next.setup_issue) throw new Error(next.setup_issue)
      } else {
        if (saved.input.participants.length > 1) saved = await ensureManual(saved)
        const value = await api.previewReceipt(id, saved.revision)
        setPreview({ value, revision: saved.revision })
        setNeedsDistribution(false)
      }
      setStage('review')
    }
    window.scrollTo(0, 0)
  })
  const returnToStage = (next: ReceiptStage) => {
    setError('')
    setConflict(false)
    if (next === 'mode') modeReturn.current = stage
    else setPreview(null)
    setStage(next)
    window.scrollTo(0, 0)
  }
  const showingPeople = stage === 'people' || (stage === 'review' && sharedSetup && collaborationMode !== 'equal')
  const showingDetails = stage === 'details' || (stage === 'people' && collaborationMode === 'equal')
  const assignPositions = !sharedSetup && mode === 'items'
  const positions = <>
    <p className="hint">Укажи стоимость за всё количество. Если две порции по 250, введи 500.{assignPositions && ' Эту сумму поделят отмеченные участники.'}</p>
    <div className="receipt-lines">
      {form.items.map((item, index) => <div className="receipt-line" key={item.id}>
        <div className="receipt-line-fields">
          <label className="receipt-line-name">Позиция {index + 1}<input value={item.name} maxLength={120} placeholder="Название" onChange={event => edit(current => ({ ...current, items: current.items.map(line => line.id === item.id ? { ...line, name: event.target.value } : line) }))} /></label>
          <label>Кол-во<input inputMode="numeric" maxLength={3} placeholder="1" value={item.quantity ?? ''} onChange={event => { const quantity = Number(event.target.value.replace(/\D/g, '')); edit(current => ({ ...current, items: current.items.map(line => line.id === item.id ? { ...line, quantity: quantity || undefined } : line) })) }} /></label>
          <label>Стоимость<input inputMode="decimal" placeholder={moneyPlaceholder} value={item.amount} onChange={event => edit(current => ({ ...current, items: current.items.map(line => line.id === item.id ? { ...line, amount: event.target.value } : line) }))} /></label>
          <button type="button" className="receipt-delete-line" aria-label={`Убрать позицию ${index + 1}`} onClick={() => edit(current => {
            const allocations = { ...current.allocations }
            delete allocations[item.id]
            return { ...current, items: current.items.filter(line => line.id !== item.id), allocations }
          })}><TrashIcon /></button>
        </div>
        {item.original_name && <p className="hint" style={{ overflowWrap: 'anywhere' }}>В чеке: <span lang="und">{item.original_name}</span></p>}
        {assignPositions && <div className="receipt-assignees">
          {form.participants.map((name, person) => <label className="check" key={person}>
            <input type="checkbox" checked={(form.allocations[item.id] ?? []).includes(person)} onChange={event => edit(current => ({ ...current, allocations: { ...current.allocations, [item.id]: event.target.checked ? [...(current.allocations[item.id] ?? []), person] : (current.allocations[item.id] ?? []).filter(value => value !== person) } }))} />{person === 0 ? 'Я' : name || `Участник ${person + 1}`}
          </label>)}
        </div>}
        {assignPositions && !(form.allocations[item.id] ?? []).length && <p className="hint receipt-warning">Выбери, кому относится эта позиция.</p>}
      </div>)}
    </div>
    <button className="receipt-add" disabled={form.items.length >= 60} onClick={() => edit(current => ({ ...current, items: [...current.items, blankItem()] }))}>+ Добавить позицию</button>
  </>
  const fixedDistribution = mode === 'shares' || (sharedSetup && collaborationMode !== 'items')
  return <section ref={editor} className={`receipt-editor section-title receipt-edit${keyboardOpen ? ' receipt-keyboard-open' : ''}`} aria-busy={busy}>
    <ReceiptSteps mode={collaborationMode} stage={stage} onStep={busy ? undefined : returnToStage} />
    <h1 ref={stageHeading} tabIndex={-1}>{stage === 'people' ? collaborationMode === 'equal' ? 'Люди и сумма' : 'Добавь участников' : stage === 'details' ? collaborationMode === 'items' ? 'Проверь позиции' : collaborationMode === 'amounts' ? 'Проверь итог' : 'Распредели чек' : 'Проверка и отправка'}</h1>
    <p className="hint receipt-intro">{receiptModes[collaborationMode].label}</p>
    <fieldset className="receipt-form" disabled={busy}>
      {showingDetails && <div className="receipt-paper">
        <div className="receipt-total-fields">
          <label>Итог в чеке<input inputMode="decimal" placeholder={moneyPlaceholder} value={form.total} onChange={event => edit(current => ({ ...current, total: event.target.value }))} /></label>
          <label>Валюта<select value={form.currency} onChange={event => edit(current => ({ ...current, currency: event.target.value }))}>
            {receiptCurrencies(form.currency).map(code => <option key={code} value={code}>{receiptCurrencyFlags[code] ?? ''} {code}</option>)}
          </select></label>
        </div>
        <ReceiptPhoto id={id} compact />
      </div>}
      {showingPeople && <><h3>Участники</h3>
      {sharedSetup && form.participants.length === 1 && <p className="hint">Добавь хотя бы одного участника.</p>}
      <div className="receipt-participants">
        <strong>Я — плательщик</strong>
        {form.participants.slice(1).map((name, slot) => <div className="receipt-person" key={slot}>
          {sharedSetup || view?.participants.some(person => person.slot > 0 && person.name === name) ? <strong>{name}</strong> : <label>Имя
            <input value={name} maxLength={64} onChange={event => edit(current => ({ ...current, participants: current.participants.map((person, i) => i === slot + 1 ? event.target.value : person) }))} />
          </label>}
          <button type="button" className="text danger" onClick={() => removeParticipant(slot + 1)} aria-label={`Убрать участника ${name}`}>Убрать</button>
        </div>)}
      </div>
      {newName !== null && <div className="receipt-person">
        <label>Имя<input autoFocus maxLength={64} value={newName} aria-invalid={nameError ? true : undefined} aria-describedby={nameError ? 'receipt-name-error' : undefined} onChange={event => {
          setNewName(event.target.value)
          setNameError('')
        }} onKeyDown={event => {
          if (event.key === 'Enter') { event.preventDefault(); addParticipant() }
        }} /></label>
        <button type="button" disabled={!newName.trim()} onClick={addParticipant}>Добавить</button>
        <button type="button" className="text" onClick={() => setNewName(null)}>Отмена</button>
      </div>}
      {newName !== null && nameError && <p className="hint receipt-warning" id="receipt-name-error" role="alert">{nameError}</p>}
      <div className="receipt-add">
        {view && <RecentReceiptContacts id={id} revision={draft.revision} limit={10 - form.participants.length} onAdd={recent => changeContacts({ recent })} />}
        {closeTelegramApp && requestReceiptContacts && <AddRow icon="contacts" end="window" title="Контакты Telegram" hint="Откроется окно выбора" disabled={form.participants.length >= 10 || newName !== null} onClick={pickParticipants} />}
        {closeTelegramApp && <AddRow icon="bot" end="leave" title="Через бота" hint="Откроется чат" disabled={form.participants.length >= 10 || newName !== null} onClick={pickInChat} />}
        {!sharedSetup && newName === null && <AddRow icon="name" end="plus" title="По имени" hint="Без Telegram" disabled={form.participants.length >= 10} onClick={() => {
          setNameError('')
          setNewName('')
        }} />}
      </div>
      </>}

      {showingDetails && <>
      {!sharedSetup && <><h3>Как разделить</h3>
      {needsDistribution && <p className="notice">Состав изменился. Проверь, кому назначены позиции или суммы.</p>}
      <div className="receipt-split-options">
        <label className="check"><input type="radio" name="receipt-mode" checked={mode === 'items'} onChange={() => edit(current => current, 'items')} />По позициям</label>
        <label className="check"><input type="radio" name="receipt-mode" checked={mode === 'shares'} onChange={() => edit(current => current, 'shares')} />Указать суммы</label>
      </div>
      </>}
      {collaborationMode === 'items' || assignPositions
        ? <><h3>Позиции чека</h3>{positions}</>
        : <details className="receipt-extra"><summary>Позиции чека · необязательно</summary>
          <p className="hint">{sharedSetup ? 'Для отправки достаточно сверить итог к оплате.' : 'Для этого расчёта используются введённые доли.'}</p>
          {positions}
        </details>}
      {!sharedSetup && mode === 'shares' && <>
        <p className="hint">Укажи окончательную сумму на каждого: уже с его долей чаевых, сервиса и скидки. Их сумма должна совпасть с оплатой. Твоя доля может быть нулевой.</p>
        <div className="receipt-custom-shares">{form.participants.map((name, index) => <label key={index}>{index === 0 ? 'Моя доля' : name || `Участник ${index + 1}`}<input inputMode="decimal" placeholder={moneyPlaceholder} value={form.manualShares[index] ?? ''} onChange={event => edit(current => ({ ...current, manualShares: current.participants.map((_, i) => i === index ? event.target.value : current.manualShares[i] ?? '') }))} /></label>)}</div>
      </>}

      <details className="receipt-extra">
        <summary>Сервис, чаевые и скидка</summary>
      {sharedSetup && collaborationMode === 'equal' && <p className="hint">Весь итог к оплате, включая сервис, чаевые и скидку, делится поровну между всеми участниками.</p>}
      {sharedSetup && collaborationMode === 'amounts' && <p className="hint">Каждый укажет окончательную сумму уже с учётом сервиса, чаевых и скидки. Эти сборы не будут прибавляться повторно.</p>}
      {mode === 'shares' && <p className="hint">Эти поля определяют общую оплату. Они не прибавляются повторно к указанным выше итоговым долям.</p>}
      <div className="receipt-charges">
        <ChargeEditor title="Сервис" value={form.service} participants={form.participants} fixedDistribution={fixedDistribution} allowCustom={!sharedSetup} onChange={value => edit(current => ({ ...current, service: value }))} />
        <ChargeEditor title="Чаевые" value={form.tip} participants={form.participants} fixedDistribution={fixedDistribution} allowCustom={!sharedSetup} onChange={value => edit(current => ({ ...current, tip: value }))} />
        <ChargeEditor title="Скидка" value={form.discount} participants={form.participants} fixedDistribution={fixedDistribution} discount onChange={value => edit(current => ({ ...current, discount: value }))} />
      </div>
      </details>
      <div className="receipt-fields receipt-details">
        <label>Заведение или магазин<input maxLength={120} value={form.place ?? ''} onChange={event => edit(current => ({ ...current, place: event.target.value }))} /></label>
        <label>Дата<input type="date" value={form.date} onChange={event => edit(current => ({ ...current, date: event.target.value }))} /></label>
      </div>
      </>}
    </fieldset>

    {stage === 'review' && sharedSetup && view && <section className="receipt-review">
      <h2>К оплате · {displayMoney(view.total, form.currency)}</h2>
      <p className="hint">{collaborationMode === 'equal' ? 'Каждому придёт личный запрос на подтверждение доли.' : `${receiptModes[collaborationMode].hint}. Каждому придёт личное приглашение.`}</p>
      {collaborationMode === 'equal' && <ul className="receipt-result-list">{view.participants.map(person => <li key={person.slot}>
        <strong>{person.slot ? person.name : 'Моя доля'}</strong>
        {person.amount != null && <span> · {displayMoney(person.amount, form.currency)}</span>}
      </li>)}</ul>}
    </section>}
    {stage === 'review' && preview && <section className="receipt-preview" aria-live="polite">
      <h3 ref={previewHeading} tabIndex={-1}>Проверь итог</h3>
      <p>Всего к оплате: <strong>{displayMoney(preview.value.total, form.currency)}</strong></p>
      <ul className="receipt-result-list">{preview.value.shares.map((share, index) => <li key={index}>
        <strong>{index === 0 ? 'Моя доля' : share.name} · {displayMoney(share.amount, form.currency)}</strong>
        {share.comment && <p className="hint">{share.comment}</p>}
        {index > 0 && share.amount > 0 && <p className="hint">{view?.participants.some(person => person.slot > 0 && person.name === share.name) ? 'Личный запрос в Telegram' : 'Получателя можно выбрать позже в чате'}</p>}
      </li>)}</ul>
    </section>}
    <div className="receipt-dock">
      {editorError}
      <div className="receipt-dock-actions">
        <button type="button" className="receipt-primary" disabled={busy || (sharedSetup && collaborationMode === 'equal' && form.participants.length < 2) || (sharedSetup && stage === 'review' && form.participants.length < 2)} onClick={stage === 'review' ? send : advance}>
          {busy ? 'Подожди…' : stage === 'review' ? sharedSetup ? 'Отправить приглашения' : view?.participants.some(person => person.slot > 0 && preview?.value.shares.some(share => share.name === person.name && share.amount > 0)) ? 'Сохранить и отправить запросы' : 'Сохранить расход и долги'
            : stage === 'people' && !sharedSetup ? 'К распределению' : stage === 'details' && sharedSetup ? 'К участникам' : 'Проверить доли'}
        </button>
        <button type="button" className="receipt-delete" disabled={busy} aria-label="Удалить чек" title="Удалить чек" onClick={removeReceipt}><TrashIcon /></button>
      </div>
    </div>
  </section>
}


function RecentReceiptContacts({ id, revision, limit, onAdd }: { id: string; revision: number; limit: number; onAdd: (ids: number[]) => Promise<void> }) {
  const [open, setOpen] = useState(false)
  const [items, setItems] = useState<{ id: number; name: string; selected: boolean }[]>()
  const [selected, setSelected] = useState<number[]>([])
  const [error, setError] = useState('')
  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    setError('')
    api.receiptRecentContacts(id, controller.signal).then(({ items }) => { if (!controller.signal.aborted) setItems(items) }).catch(() => {
      if (!controller.signal.aborted) setError('Не удалось загрузить недавних участников.')
    })
    return () => controller.abort()
  }, [id, revision, open])

  return <details onToggle={event => setOpen(event.currentTarget.open)}>
    <summary className="receipt-add-row"><AddIcon name="recent" /><span>Недавние<small>Уже были в расчётах</small></span><AddIcon name="expand" /></summary>
    <div className="receipt-add-recent">
      {error && <p className="error" role="alert">{error}</p>}
      {open && !items && !error && <p role="status">Загружаю…</p>}
      {items?.length === 0 && <p className="hint">Здесь появятся люди, с которыми уже были расчёты.</p>}
      {items?.map(person => <label className="check" key={person.id}>
        <input type="checkbox" checked={person.selected || selected.includes(person.id)} disabled={person.selected || !selected.includes(person.id) && selected.length >= limit} onChange={event => {
          setSelected(current => event.target.checked ? [...current, person.id] : current.filter(id => id !== person.id))
        }} />{person.name}
      </label>)}
      {Boolean(items?.length) && <button type="button" disabled={!selected.length || selected.length > limit} onClick={async () => { await onAdd(selected); setSelected([]) }}>Добавить выбранных</button>}
    </div>
  </details>
}

const addIcons = {
  recent: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18Zm0 4v5l3 2',
  contacts: 'M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2m8-10a4 4 0 1 0 0-8 4 4 0 0 0 0 8',
  bot: 'M12 8V4h-2M6 8h12a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2ZM2 14h2m16 0h2M9 13v2m6-2v2',
  name: 'M4 20h4L19 9l-4-4L4 16v4Zm9-13 4 4',
  expand: 'm6 9 6 6 6-6',
  window: 'M14 4h6v6m0-6-9 9m7 1v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5',
  leave: 'M9 4H5a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1h4m7-13 5 5-5 5m5-5H9',
  plus: 'M12 5v14m-7-7h14',
} as const

function AddIcon({ name }: { name: keyof typeof addIcons }) {
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={addIcons[name]} /></svg>
}

function AddRow({ icon, end, title, hint, disabled, onClick }: { icon: keyof typeof addIcons; end: keyof typeof addIcons; title: string; hint: string; disabled: boolean; onClick: () => void }) {
  return <button type="button" className="receipt-add-row" disabled={disabled} onClick={onClick}><AddIcon name={icon} /><span>{title}<small>{hint}</small></span><AddIcon name={end} /></button>
}
