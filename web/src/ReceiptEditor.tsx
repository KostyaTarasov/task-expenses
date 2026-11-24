import { useEffect, useRef, useState } from 'react'
import { api, HttpError } from './api'
import { closeTelegramApp, confirmAction, openReceiptInBot, requestReceiptContacts, showBackButton } from './telegram'
import { ReceiptPhoto } from './ReceiptPhoto'
import { receiptModes } from './receiptModes'
import { canLeaveReceipt } from './receiptNavigation'
import { useReceiptNavigationGuard } from './useReceiptNavigationGuard'
import type { ReceiptChargePayload, ReceiptDraft, ReceiptInput, ReceiptInputPayload, ReceiptPreview, ReceiptResult, SharedReceiptMode } from './types'
import { currencyCodes } from './format'

type Form = Omit<ReceiptInputPayload, 'shares'> & { manualShares: string[] }
type Mode = 'items' | 'shares'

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

const blankItem = () => ({ id: crypto.randomUUID(), name: '', amount: '' })
const isBlankItem = (item: { name: string; amount: string }) => !item.name.trim() && /^(?:0+(?:[.,]0*)?)?$/.test(item.amount.trim())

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

function ChargeEditor<T extends ReceiptChargePayload>({ title, value, participants, onChange, fixedDistribution, discount = false }: {
  title: string; value: T; participants: string[]; onChange: (value: T) => void; fixedDistribution: boolean; discount?: boolean
}) {
  return <fieldset className="receipt-charge">
    <legend>{title}</legend>
    <div className="receipt-charge-fields">
      <label>Сумма<input inputMode="decimal" placeholder={moneyPlaceholder} value={value.amount} onChange={event => onChange({ ...value, amount: event.target.value })} /></label>
      {!fixedDistribution && <label>Как разделить<select value={value.method} onChange={event => onChange({ ...value, method: event.target.value as T['method'] })}>
        <option value="equal">Поровну на всех</option><option value="proportional">По сумме блюд</option>
        {!discount && <><option value="payer">Плачу я</option><option value="custom">Свои суммы</option></>}
      </select></label>}
    </div>
    <label className="check"><input type="checkbox" checked={value.included} onChange={event => onChange({ ...value, included: event.target.checked })} />{discount ? 'Уже вычтена из напечатанного итога' : 'Уже входит в напечатанный итог'}</label>
    {!value.included && <p className="hint">{discount ? 'Эта сумма будет вычтена из итога чека.' : 'Эта сумма будет прибавлена к итогу чека.'}</p>}
    {!fixedDistribution && value.method === 'custom' && <div className="receipt-custom-shares">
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

export function ReceiptEditor({ id, sharedSetup = false, collaborationMode, linkedParticipants, fromChat = false, onSharedChange, onBack }: { id: string; sharedSetup?: boolean; collaborationMode?: SharedReceiptMode; linkedParticipants?: string[]; fromChat?: boolean; onSharedChange?: () => void; onBack?: () => void }) {
  const [draft, setDraft] = useState<ReceiptDraft | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [mode, setMode] = useState<Mode>('items')
  const [dirty, setDirty] = useState(false)
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [reload, setReload] = useState(0)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const [deleted, setDeleted] = useState(false)
  const previewHeading = useRef<HTMLHeadingElement>(null)
  const successHeading = useRef<HTMLHeadingElement>(null)
  const [newName, setNewName] = useState<string | null>(null)
  const [nameError, setNameError] = useState('')
  const editor = useRef<HTMLElement>(null)
  const [keyboardOpen, setKeyboardOpen] = useState(false)
  const manualPickerStarted = useRef(false)
  const [pickedParticipants, setPickedParticipants] = useState<string[] | null>(null)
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
      setDraft(response)
      setForm(formFrom(response.input))
      setMode(response.input.shares?.length ? 'shares' : 'items')
      setResult(response.result ?? null)
      setPreview(null)
      setDirty(false)
    }).catch((cause: Error) => {
      if (controller.signal.aborted) return
      if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
      setError(cause.message)
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [id, reload])

  const leaveSharedSetup = async () => {
    if (await canLeaveReceipt()) onBack?.()
  }

  useEffect(() => onBack ? showBackButton(leaveSharedSetup) : undefined, [onBack])

  useReceiptNavigationGuard(dirty, 'Есть несохранённые изменения чека. Покинуть страницу без сохранения?')
  useEffect(() => {
    if (deleted) {
      if (closeTelegramApp) closeTelegramApp()
      else window.location.hash = ''
    }
  }, [deleted])
  useEffect(() => {
    if (preview) previewHeading.current?.focus()
  }, [preview])
  useEffect(() => {
    if (result) successHeading.current?.focus()
  }, [result])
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

  const edit = (update: (current: Form) => Form) => {
    setForm(current => current && { ...update(current), needs_review: true })
    setDirty(true)
    setPreview(null)
    setError('')
    setConflict(false)
  }

  const remember = async (current: Form | null = form): Promise<ReceiptDraft | null> => {
    if (!current || !draft) return null
    if (!dirty && current === form) return draft
    const { manualShares, ...input } = current
    const blank = new Set(input.items.filter(isBlankItem).map(item => item.id))
    const items = input.items.filter(item => !blank.has(item.id))
    const allocations = Object.fromEntries(Object.entries(input.allocations).filter(([itemID]) => !blank.has(itemID)))
    const response = await api.saveReceipt(id, draft.revision, { ...input, items, allocations, ...(mode === 'shares' ? { shares: manualShares } : {}) })
    setDraft(response)
    setForm(formFrom(response.input))
    setDirty(false)
    return response
  }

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

  const calculate = (current: Form) => run(async () => {
    setPreview(null)
    let saved = await remember(current)
    if (!saved) return
    if (saved.input.participants.length > 1) saved = await startManualReceipt(saved)
    const value = await api.previewReceipt(id, saved.revision)
    setPreview({ value, revision: saved.revision })
  })

  const commit = () => run(async () => {
    if (!preview || dirty || draft?.revision !== preview.revision) return
    const response = await api.commitReceipt(id, preview.revision)
    setResult(response)
  })

  const pickParticipants = () => run(async () => {
    const current = await remember()
    if (!current) return
    const saved = await startManualReceipt(current)
    if (!requestReceiptContacts) return openReceiptInBot(id)
    try {
      const requestID = await api.prepareReceiptContacts(id)
      if (!requestID) return openReceiptInBot(id)
      if (!await requestReceiptContacts(requestID)) return
    } catch (cause) {
      if (cause instanceof HttpError && cause.status < 500 && cause.status !== 404) throw cause
      return openReceiptInBot(id)
    }
    const signal = AbortSignal.timeout(6000)
    try {
      for (const delay of [0, 250, 500, 1000, 1500, 2000]) {
        if (delay) await new Promise(resolve => setTimeout(resolve, delay))
        const fresh = await api.receipt(id, signal)
        if (fresh.revision === saved.revision) continue
        const view = await api.sharedReceipt(id, signal)
        if (view.revision !== fresh.revision) continue
        setDraft(fresh)
        setForm(formFrom(fresh.input))
        setMode(fresh.input.shares?.length ? 'shares' : 'items')
        setResult(fresh.result ?? null)
        setPreview(null)
        setPickedParticipants(view.participants.slice(1).map(person => person.name))
        return
      }
    } catch (cause) {
      if (!signal.aborted) throw cause
    }
    setError('Список участников пока не изменился. Если имени нет, попробуй выбрать его ещё раз.')
  })

  const startManualReceipt = async (saved: ReceiptDraft) => {
    if (linkedParticipants || manualPickerStarted.current) return saved
    const { revision } = await api.startSharedReceipt(id, saved.revision, 'manual')
    manualPickerStarted.current = true
    const next = { ...saved, revision }
    setDraft(next)
    return next
  }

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
    setNewName(null)
  }

  const removeParticipant = (index: number) => edit(current => {
    const allocations = Object.fromEntries(Object.entries(current.allocations).map(([itemID, people]) => [itemID, people.filter(person => person !== index).map(person => person > index ? person - 1 : person)]))
    const custom = (charge: ReceiptChargePayload) => ({ ...charge, custom: charge.custom?.filter((_, i) => i !== index) })
    return { ...current, participants: current.participants.filter((_, i) => i !== index), manualShares: current.manualShares.filter((_, i) => i !== index), allocations, service: custom(current.service), tip: custom(current.tip) }
  })

  if (needLogin) return <section className="section-title"><p className="error">Сессия завершилась. Закрой панель и снова открой чек из сообщения бота.</p></section>
  if (loading) return <p className="notice" role="status">Загружаю чек…</p>
  if (!draft || !form) return <section className="section-title"><p className="error" role="alert">{error || 'Чек недоступен.'}</p><button onClick={() => setReload(current => current + 1)}>Повторить</button></section>

  const removeReceipt = () => run(async () => {
    if (!await confirmAction('Удалить чек? Черновик и его позиции будут удалены без возможности восстановить.')) return
    await api.deleteReceipt(id, draft.revision)
    setDirty(false)
    setDeleted(true)
  })

  if (deleted) return <p role="status">Чек удалён.</p>

  if (result) return <section className="receipt-editor section-title">
    <h1 ref={successHeading} tabIndex={-1}>Расчёт сохранён</h1>
    <ReceiptPhoto id={id} />
    {result.expense ? <p>Твой расход: <strong>{displayMoney(result.expense.amount, 'RUB')}</strong></p> : <p>Твоей доли нет — расход для тебя не создан.</p>}
    {result.debts.length > 0 && <>
      <h3>Отдельные долги</h3>
      <ul className="receipt-result-list">{result.debts.map(debt => <li key={debt.id}><strong>{debt.counterparty}: {displayMoney(debt.amount, debt.currency)}</strong><p className="hint">{debt.comment}</p></li>)}</ul>
      <p>Открой карточку чека в Telegram и отправь запросы участникам.</p>
      <button type="button" className="login-button" onClick={() => openReceiptInBot(id)}>Открыть чек в Telegram</button>
    </>}
    <p><a href="#">Вернуться в панель</a></p>
  </section>

  const checkedForm = form.needs_review ? { ...form, needs_review: false } : form
  const saveShared = () => run(async () => {
    const saved = await remember(checkedForm)
    if (!saved || saved.input.needs_review) return
    if (fromChat) await openReceiptInBot(id)
    else onSharedChange?.()
  })
  const positions = <>
    <p className="hint">Укажи стоимость за всё количество. Если две порции по 250, введи 500.{!sharedSetup && ' Эту сумму поделят отмеченные участники.'}</p>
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
        {!sharedSetup && <div className="receipt-assignees">
          {form.participants.map((name, person) => <label className="check" key={person}>
            <input type="checkbox" checked={(form.allocations[item.id] ?? []).includes(person)} onChange={event => edit(current => ({ ...current, allocations: { ...current.allocations, [item.id]: event.target.checked ? [...(current.allocations[item.id] ?? []), person] : (current.allocations[item.id] ?? []).filter(value => value !== person) } }))} />{person === 0 ? 'Я' : name || `Участник ${person + 1}`}
          </label>)}
        </div>}
        {!sharedSetup && !(form.allocations[item.id] ?? []).length && <p className="hint receipt-warning">Выбери, кому относится эта позиция.</p>}
      </div>)}
    </div>
    <button className="receipt-add" disabled={form.items.length >= 60} onClick={() => edit(current => ({ ...current, items: [...current.items, blankItem()] }))}>+ Добавить позицию</button>
  </>
  const fixedDistribution = mode === 'shares' || (sharedSetup && collaborationMode !== 'items')
  return <section ref={editor} className={`receipt-editor section-title receipt-edit${keyboardOpen ? ' receipt-keyboard-open' : ''}`} aria-busy={busy}>
    {onBack && <button type="button" className="text page-back" onClick={leaveSharedSetup}>← К совместному чеку</button>}
    <h1>{sharedSetup ? 'Проверь чек' : 'Распредели чек'}</h1>
    {collaborationMode && <p className="hint receipt-intro">{receiptModes[collaborationMode].label} · Приглашения отправляются отдельно с карточки чека.</p>}
    <fieldset className="receipt-form" disabled={busy}>
      <div className="receipt-paper">
        <div className="receipt-total-fields">
          <label>Итог в чеке<input inputMode="decimal" placeholder={moneyPlaceholder} value={form.total} onChange={event => edit(current => ({ ...current, total: event.target.value }))} /></label>
          <label>Валюта<select value={form.currency} onChange={event => edit(current => ({ ...current, currency: event.target.value }))}>
            {receiptCurrencies(form.currency).map(code => <option key={code} value={code}>{receiptCurrencyFlags[code] ?? ''} {code}</option>)}
          </select></label>
        </div>
        <ReceiptPhoto id={id} compact />
      </div>
      {!sharedSetup && <><h3>Участники</h3>
      {form.participants.length === 1 && <p className="hint">Добавь участников перед распределением позиций или сумм</p>}
      <div className="receipt-participants">
        <strong>Я — плательщик</strong>
        {form.participants.slice(1).map((name, slot) => <div className="receipt-person" key={slot}>
          {(pickedParticipants ?? linkedParticipants)?.includes(name) ? <strong>{name}</strong> : <label>Имя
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
      <div className="receipt-actions">
        {newName === null && <button type="button" className="text" disabled={form.participants.length >= 10} onClick={() => {
          setNameError('')
          setNewName('')
        }}>Добавить по имени</button>}
        {closeTelegramApp && <button type="button" className="text" disabled={form.participants.length >= 10 || newName !== null} onClick={pickParticipants}>Добавить через Telegram</button>}
      </div>
      </>}

      {!sharedSetup && <><h3>Как разделить</h3>
      <div className="receipt-split-options">
        <label className="check"><input type="radio" name="receipt-mode" checked={mode === 'items'} onChange={() => { setMode('items'); edit(current => current) }} />По позициям</label>
        <label className="check"><input type="radio" name="receipt-mode" checked={mode === 'shares'} onChange={() => { setMode('shares'); edit(current => current) }} />Указать суммы</label>
      </div>
      </>}
      {sharedSetup && collaborationMode !== 'items'
        ? <details className="receipt-extra"><summary>Позиции чека</summary>{positions}</details>
        : (sharedSetup || mode === 'items') && <><h3>Позиции чека</h3>{positions}</>}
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
        <ChargeEditor title="Сервис" value={form.service} participants={form.participants} fixedDistribution={fixedDistribution} onChange={value => edit(current => ({ ...current, service: value }))} />
        <ChargeEditor title="Чаевые" value={form.tip} participants={form.participants} fixedDistribution={fixedDistribution} onChange={value => edit(current => ({ ...current, tip: value }))} />
        <ChargeEditor title="Скидка" value={form.discount} participants={form.participants} fixedDistribution={fixedDistribution} discount onChange={value => edit(current => ({ ...current, discount: value }))} />
      </div>
      </details>
      <div className="receipt-fields receipt-details">
        <label>Заведение или магазин<input maxLength={120} value={form.place ?? ''} onChange={event => edit(current => ({ ...current, place: event.target.value }))} /></label>
        <label>Дата<input type="date" value={form.date} onChange={event => edit(current => ({ ...current, date: event.target.value }))} /></label>
      </div>
    </fieldset>

    {preview && <section className="receipt-preview" aria-live="polite">
      <h3 ref={previewHeading} tabIndex={-1}>Проверь итог</h3>
      <p>Всего к оплате: <strong>{displayMoney(preview.value.total, form.currency)}</strong></p>
      <ul className="receipt-result-list">{preview.value.shares.map((share, index) => <li key={index}><strong>{index === 0 ? 'Моя доля' : share.name}: {displayMoney(share.amount, form.currency)}</strong><p className="hint">{share.comment}</p></li>)}</ul>
      <p className="hint">Новые долги нужно будет отправить людям в Telegram и получить их подтверждение. После подтверждения долги в обе стороны в одной валюте объединятся в один на разницу.</p>

    </section>}
    <div className="receipt-dock">
      {error && <div className="error receipt-edit-error" role="alert">{error}{conflict && <button className="text" disabled={busy} onClick={async () => {
        if (dirty && !await confirmAction('Заменить изменения последней сохранённой версией?')) return
        setReload(current => current + 1)
      }}>Загрузить сохранённую версию</button>}</div>}
      <div className="receipt-dock-actions">
        <button type="button" className="receipt-primary" disabled={busy || Boolean(preview && (dirty || preview.revision !== draft.revision))} onClick={sharedSetup ? saveShared : preview ? commit : () => calculate(checkedForm)}>
          {busy ? 'Подожди…' : sharedSetup ? (fromChat ? 'Сохранить и вернуться в чат' : 'Сохранить чек') : preview ? 'Сохранить расход и долги' : 'Рассчитать доли'}
        </button>
        <button type="button" className="receipt-delete" disabled={busy} aria-label="Удалить чек" title="Удалить чек" onClick={removeReceipt}><TrashIcon /></button>
      </div>
      <div className="receipt-dock-meta">
        <span className="hint" role="status">{dirty ? 'Есть изменения' : 'Черновик сохранён'}</span>
        {!sharedSetup && <button type="button" className="text" disabled={busy || !dirty} onClick={() => run(async () => { await remember() })}>Сохранить черновик</button>}
      </div>
    </div>
  </section>
}
