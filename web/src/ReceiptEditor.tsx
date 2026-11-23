import { useEffect, useState } from 'react'
import { api, HttpError } from './api'
import { closeTelegramApp, confirmAction, openReceiptInBot, showBackButton } from './telegram'
import { ReceiptPhoto } from './ReceiptPhoto'
import { canLeaveReceipt } from './receiptNavigation'
import { useReceiptNavigationGuard } from './useReceiptNavigationGuard'
import type { Category, ReceiptChargePayload, ReceiptDraft, ReceiptInput, ReceiptInputPayload, ReceiptPreview, ReceiptResult, SharedReceiptMode } from './types'

type Form = Omit<ReceiptInputPayload, 'shares'> & { manualShares: string[] }
type Mode = 'items' | 'shares'

const moneyText = (value: number | undefined) => value === undefined ? '0.00' : value.toFixed(2)
const displayMoney = (value: number, currency: string) => `${value.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })} ${currency}`

function chargeForm(charge: ReceiptInput['service']): ReceiptChargePayload {
  const method = charge.method
  return {
    amount: moneyText(charge.amount), included: charge.included,
    method: method === 'equal' || method === 'payer' || method === 'custom' ? method : 'proportional',
    custom: charge.custom?.map(moneyText),
  }
}

const blankItem = () => ({ id: crypto.randomUUID(), name: '', amount: '0.00' })
const isBlankItem = (item: { name: string; amount: string }) => !item.name.trim() && !(Number(item.amount.replace(',', '.')) > 0)

function formFrom(input: ReceiptInput): Form {
  const participants = input.participants?.length ? input.participants : ['Я']
  const items = (input.items ?? []).map(item => ({ ...item, amount: moneyText(item.amount) }))
  return {
    place: input.place, category: input.category,
    currency: input.currency || 'RUB', date: input.date, total: moneyText(input.total),
    items: items.length || input.shares?.length ? items : [blankItem()],
    participants, allocations: input.allocations ?? {},
    service: chargeForm(input.service), tip: chargeForm(input.tip),
    discount: { amount: moneyText(input.discount.amount), included: input.discount.included },
    manualShares: participants.map((_, index) => moneyText(input.shares?.[index])),
    account_id: input.account_id ?? undefined, needs_review: input.needs_review,
  }
}

function ChargeEditor({ title, value, participants, onChange, fixedDistribution = false }: {
  title: string; value: ReceiptChargePayload; participants: string[]; onChange: (value: ReceiptChargePayload) => void; fixedDistribution?: boolean
}) {
  return <fieldset className="receipt-charge">
    <legend>{title}</legend>
    <div className="receipt-fields">
      <label>Сумма<input inputMode="decimal" value={value.amount} onChange={event => onChange({ ...value, amount: event.target.value })} /></label>
      {!fixedDistribution && <label>Как разделить<select value={value.method} onChange={event => onChange({ ...value, method: event.target.value as ReceiptChargePayload['method'] })}>
        <option value="proportional">Пропорционально еде</option><option value="equal">Поровну на всех</option>
        <option value="payer">Плачу я</option><option value="custom">Свои суммы</option>
      </select></label>}
    </div>
    <label className="check"><input type="checkbox" checked={value.included} onChange={event => onChange({ ...value, included: event.target.checked })} />Уже входит в напечатанный итог</label>
    {!value.included && <p className="hint">Эта сумма будет прибавлена к итогу чека.</p>}
    {!fixedDistribution && value.method === 'custom' && <div className="receipt-custom-shares">
      {participants.map((name, index) => <label key={index}>{index === 0 ? 'Я' : name || `Участник ${index + 1}`}
        <input inputMode="decimal" value={value.custom?.[index] ?? '0.00'} onChange={event => {
          const custom = participants.map((_, i) => i === index ? event.target.value : value.custom?.[i] ?? '0.00')
          onChange({ ...value, custom })
        }} />
      </label>)}
    </div>}
  </fieldset>
}

export function ReceiptEditor({ id, sharedSetup = false, collaborationMode, onSharedChange, onBack }: { id: string; sharedSetup?: boolean; collaborationMode?: SharedReceiptMode; onSharedChange?: () => void; onBack?: () => void }) {
  const [draft, setDraft] = useState<ReceiptDraft | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [mode, setMode] = useState<Mode>('items')
  const [dirty, setDirty] = useState(false)
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [reload, setReload] = useState(0)
  const [error, setError] = useState('')
  const [needLogin, setNeedLogin] = useState(false)
  const [preview, setPreview] = useState<{ value: ReceiptPreview; revision: number } | null>(null)
  const [result, setResult] = useState<ReceiptResult | null>(null)
  const [sharedMode, setSharedMode] = useState<SharedReceiptMode>('items')
  const [checkedSaved, setCheckedSaved] = useState(false)
  const [categories, setCategories] = useState<Category[]>([])

  useEffect(() => {
    let active = true
    api.categories().then(({ items }) => { if (active) setCategories(items) }).catch(() => {})
    return () => { active = false }
  }, [])

  useEffect(() => {
    if (!/^[a-f0-9]{32}$/.test(id)) {
      setError('Ссылка на чек некорректна. Открой чек ещё раз из бота.')
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError('')
    setCheckedSaved(false)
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
    if (await canLeaveReceipt()) (checkedSaved ? onSharedChange : onBack ?? onSharedChange)?.()
  }

  useEffect(() => sharedSetup ? showBackButton(leaveSharedSetup) : undefined, [sharedSetup, checkedSaved, onBack, onSharedChange])

  useReceiptNavigationGuard(dirty, 'Есть несохранённые изменения чека. Покинуть страницу без сохранения?')

  const edit = (update: (current: Form) => Form) => {
    setForm(current => current && { ...update(current), needs_review: true })
    setDirty(true)
    setPreview(null)
    setError('')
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

  const run = async (task: () => Promise<void>) => {
    if (busy) return
    setBusy(true)
    setError('')
    try { await task() } catch (cause) {
      if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
      setError(cause instanceof Error ? cause.message : 'Не удалось выполнить действие. Попробуй ещё раз.')
    } finally { setBusy(false) }
  }

  const calculate = (current: Form | null = form) => run(async () => {
    setPreview(null)
    const saved = await remember(current)
    if (!saved) return
    const value = await api.previewReceipt(id, saved.revision)
    setPreview({ value, revision: saved.revision })
  })

  const commit = () => run(async () => {
    if (!preview || dirty || draft?.revision !== preview.revision) return
    const response = await api.commitReceipt(id, preview.revision)
    setResult(response)
  })

  const startShared = () => run(async () => {
    const saved = await remember()
    if (!saved || saved.input.needs_review) return
    await api.startSharedReceipt(id, saved.revision, sharedMode)
    onSharedChange?.()
  })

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
    if (closeTelegramApp) closeTelegramApp()
    else window.location.hash = ''
  })

  if (sharedSetup && checkedSaved) return <section className="receipt-editor section-title">
    <h2>Проверенный чек сохранён</h2>
    <div className="receipt-actions">
      <button type="button" className="login-button" onClick={() => openReceiptInBot(id)}>Открыть актуальную карточку в Telegram</button>
      <button type="button" className="text" onClick={onSharedChange}>Вернуться к совместному чеку</button>
    </div>
  </section>

  if (result) return <section className="receipt-editor section-title">
    <h2>Расчёт сохранён</h2>
    <ReceiptPhoto id={id} />
    {result.expense ? <p>Твой расход: <strong>{displayMoney(result.expense.amount, 'RUB')}</strong></p> : <p>Твоей доли нет — расход для тебя не создан.</p>}
    {result.debts.length > 0 && <>
      <h3>Отдельные долги</h3>
      <ul className="receipt-result-list">{result.debts.map(debt => <li key={debt.id}><strong>{debt.counterparty}: {displayMoney(debt.amount, debt.currency)}</strong><p className="hint">{debt.comment}</p></li>)}</ul>
      <p>Открой бота и выбери получателя для каждого долга. Суммы появятся в общих долгах после подтверждения этих людей.</p>
      <button type="button" className="login-button" onClick={() => openReceiptInBot(id)}>Отправить долги в Telegram</button>
    </>}
    <p><a href="#">Вернуться в панель</a></p>
  </section>

  return <section className="receipt-editor section-title" aria-busy={busy}>
    {sharedSetup && <button className="text page-back" onClick={leaveSharedSetup}>← К совместному чеку</button>}
    <h2>{sharedSetup ? 'Проверить чек перед приглашением' : 'Разделить чек'}</h2>
    <p className="hint">{sharedSetup ? 'Сверь позиции, валюту, дату, сервис и чаевые. После отправки приглашений изменить эти данные можно будет только после отмены сбора.' : 'Проверь распознанные суммы, укажи, кто что ел, и отдельно распредели сервис и чаевые. До финального подтверждения расходы и долги не создаются.'}</p>
    <p className="hint">Черновик доступен до {new Date(draft.expires_at).toLocaleString()}.</p>
    {mode === 'shares' && !sharedSetup && <ReceiptPhoto id={id} />}
    {error && <div className="error" role="alert">{error}<p><button className="text" disabled={busy} onClick={async () => {
      if (dirty && !await confirmAction('Заменить несохранённые изменения сохранённой версией?')) return
      setReload(current => current + 1)
    }}>Загрузить сохранённую версию заново</button></p></div>}
    <fieldset className="receipt-form" disabled={busy}>
      <div className="receipt-fields">
        <label>Итог, напечатанный в чеке<input inputMode="decimal" value={form.total} onChange={event => edit(current => ({ ...current, total: event.target.value }))} /></label>
        <label>Валюта<input list="receipt-currencies" maxLength={3} value={form.currency} onChange={event => edit(current => ({ ...current, currency: event.target.value.toUpperCase() }))} /></label>
        <datalist id="receipt-currencies"><option value="GEL" /><option value="RUB" /><option value="USD" /><option value="EUR" /></datalist>
        <label>Дата чека<input type="date" value={form.date} onChange={event => edit(current => ({ ...current, date: event.target.value }))} /></label>
        <label>Заведение или магазин<input maxLength={120} value={form.place ?? ''} onChange={event => edit(current => ({ ...current, place: event.target.value }))} /></label>
        <label>Категория твоего расхода<select value={form.category ?? 'кафе и рестораны'} onChange={event => edit(current => ({ ...current, category: event.target.value as Category }))}>
          {(categories.length ? categories : [form.category ?? 'кафе и рестораны']).map(category => <option key={category} value={category}>{category}</option>)}
        </select></label>
      </div>

      {!sharedSetup && <><h3>Участники</h3>
      <div className="receipt-participants">
        {form.participants.map((name, index) => <div className="receipt-person" key={index}>
          <label>{index === 0 ? 'Я — плательщик' : `Участник ${index + 1}`}<input value={name} maxLength={64} onChange={event => edit(current => ({ ...current, participants: current.participants.map((person, i) => i === index ? event.target.value : person) }))} /></label>
          {index > 0 && <button className="text danger" onClick={() => removeParticipant(index)} aria-label={`Убрать участника ${name}`}>Убрать</button>}
        </div>)}
      </div>
      <button className="text" disabled={form.participants.length >= 10} onClick={() => edit(current => ({ ...current, participants: [...current.participants, `Участник ${current.participants.length + 1}`], manualShares: [...current.manualShares, '0.00'] }))}>+ Добавить участника</button>
      </>}

      {!sharedSetup && <><h3>Как распределить</h3>
      <div className="segmented">
        <label className="check"><input type="radio" name="receipt-mode" checked={mode === 'items'} onChange={() => { setMode('items'); edit(current => current) }} />По блюдам</label>
        <label className="check"><input type="radio" name="receipt-mode" checked={mode === 'shares'} onChange={() => { setMode('shares'); edit(current => current) }} />Знаю суммы на каждого</label>
      </div>
      </>}
      {sharedSetup || mode === 'items' ? <>
        <h3>Позиции чека</h3>
        <p className="hint">Название и полная стоимость строки, а не цена за штуку. Несколько отмеченных людей делят строку поровну.</p>
        {form.items.some(item => item.original_name) && <p className="hint">Названия переведены на русский при распознавании. Оригинал указан под каждой переведённой позицией; проверь перевод и суммы по фото.</p>}
        <div className="receipt-edit-lines">
        <ReceiptPhoto id={id} />
        <div className="receipt-lines">
          {form.items.map((item, index) => <div className="receipt-line" key={item.id}>
            <div className="receipt-fields">
              <label>Позиция {index + 1}<input value={item.name} maxLength={120} placeholder="Например, хинкали" onChange={event => edit(current => ({ ...current, items: current.items.map(line => line.id === item.id ? { ...line, name: event.target.value } : line) }))} /></label>
              <label className="receipt-qty">Кол-во<input inputMode="numeric" value={item.quantity ?? 1} onChange={event => { const quantity = Number(event.target.value.replace(/\D/g, '')); edit(current => ({ ...current, items: current.items.map(line => line.id === item.id ? { ...line, quantity: quantity > 1 ? Math.min(quantity, 999) : undefined } : line) })) }} /></label>
              <label>Стоимость строки<input inputMode="decimal" value={item.amount} onChange={event => edit(current => ({ ...current, items: current.items.map(line => line.id === item.id ? { ...line, amount: event.target.value } : line) }))} /></label>
              <button className="text danger" onClick={() => edit(current => {
                const allocations = { ...current.allocations }
                delete allocations[item.id]
                return { ...current, items: current.items.filter(line => line.id !== item.id), allocations }
              })}>Убрать позицию</button>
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
        </div>
        <button className="receipt-add" disabled={form.items.length >= 60} onClick={() => edit(current => ({ ...current, items: [...current.items, blankItem()] }))}>+ Добавить позицию</button>
      </> : <>
        <p className="hint">Укажи окончательную сумму на каждого: уже с его долей чаевых, сервиса и скидки. Их сумма должна совпасть с оплатой. Твоя доля может быть нулевой.</p>
        <div className="receipt-custom-shares">{form.participants.map((name, index) => <label key={index}>{index === 0 ? 'Моя итоговая доля' : name || `Участник ${index + 1}`}<input inputMode="decimal" value={form.manualShares[index] ?? '0.00'} onChange={event => edit(current => ({ ...current, manualShares: current.participants.map((_, i) => i === index ? event.target.value : current.manualShares[i] ?? '0.00') }))} /></label>)}</div>
      </>}

      <h3>Сервис, чаевые и скидка</h3>
      {sharedSetup && collaborationMode === 'equal' && <p className="hint">Весь итог к оплате, включая сервис, чаевые и скидку, делится поровну между всеми участниками.</p>}
      {sharedSetup && collaborationMode === 'amounts' && <p className="hint">Каждый укажет окончательную сумму уже с учётом сервиса, чаевых и скидки. Эти сборы не будут прибавляться повторно.</p>}
      {mode === 'shares' && <p className="hint">Эти поля определяют общую оплату. Они не прибавляются повторно к указанным выше итоговым долям.</p>}
      <div className="receipt-charges">
        <ChargeEditor title="Сервис" value={form.service} participants={form.participants} fixedDistribution={sharedSetup && collaborationMode !== 'items'} onChange={value => edit(current => ({ ...current, service: value }))} />
        <ChargeEditor title="Чаевые" value={form.tip} participants={form.participants} fixedDistribution={sharedSetup && collaborationMode !== 'items'} onChange={value => edit(current => ({ ...current, tip: value }))} />
        <fieldset className="receipt-charge">
          <legend>Скидка</legend>
          <label>Сумма скидки<input inputMode="decimal" value={form.discount.amount} onChange={event => edit(current => ({ ...current, discount: { ...current.discount, amount: event.target.value } }))} /></label>
          <label className="check"><input type="checkbox" checked={form.discount.included} onChange={event => edit(current => ({ ...current, discount: { ...current.discount, included: event.target.checked } }))} />Уже вычтена из напечатанного итога</label>
          <p className="hint">По блюдам скидка распределяется пропорционально. Для индивидуальных скидок выбери «Знаю суммы на каждого».</p>
        </fieldset>
      </div>
      <div className="receipt-review">
        <label className="check"><input type="checkbox" checked={!form.needs_review} onChange={event => {
          const next = { ...form, needs_review: !event.target.checked }
          setForm(next)
          setDirty(true)
          setPreview(null)
          if (event.target.checked && !sharedSetup) calculate(next)
        }} />Я сверил суммы, валюту, дату, участников, сервис и чаевые с чеком{!sharedSetup && ' — итог посчитается ниже'}</label>
        <div className="receipt-actions">
          {sharedSetup ? <button disabled={form.needs_review} onClick={() => run(async () => {
            const saved = await remember()
            if (saved && !saved.input.needs_review) setCheckedSaved(true)
          })}>Сохранить проверенный чек</button> : !preview && !form.needs_review && <button onClick={() => calculate()}>{busy ? 'Считаю…' : 'Посчитать итог'}</button>}
          <button type="button" className="receipt-delete" disabled={busy} aria-label="Удалить чек" title="Удалить чек" onClick={removeReceipt}>
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5" /></svg>
          </button>
          {!sharedSetup && <button className="text" onClick={() => run(async () => { await remember() })}>Сохранить черновик</button>}
          <span className="hint">{dirty ? 'Есть несохранённые изменения' : 'Черновик сохранён'}</span>
        </div>
      </div>
    </fieldset>

    {!sharedSetup && <section className="receipt-review">
      <h3>Участники могут выбрать сами</h3>
      <p className="hint">Сначала проверь чек выше. Затем выбери людей в Telegram и отправь им приглашения. Каждый ответит в своём чеке, даже через несколько дней. До твоей проверки долги не создаются.</p>
      <p className="hint">Для совместного чека участников выбирают заново из контактов. Распределённые вручную доли будут сброшены.</p>
      <label>Способ распределения<select value={sharedMode} disabled={busy} onChange={event => setSharedMode(event.target.value as SharedReceiptMode)}>
        <option value="equal">Поровну</option><option value="items">Каждый выбирает своё</option><option value="amounts">Каждый укажет свою сумму</option>
      </select></label>
      <button disabled={busy || form.needs_review} onClick={startShared}>Подготовить совместный чек</button>
    </section>}

    {preview && <section className="receipt-preview" aria-live="polite">
      <h3>Проверь итог</h3>
      <p>Всего к оплате: <strong>{displayMoney(preview.value.total, form.currency)}</strong></p>
      <ul className="receipt-result-list">{preview.value.shares.map((share, index) => <li key={index}><strong>{index === 0 ? 'Моя доля' : share.name}: {displayMoney(share.amount, form.currency)}</strong><p className="hint">{share.comment}</p></li>)}</ul>
      <p className="hint">Новые долги нужно будет отправить людям в Telegram и получить их подтверждение. После подтверждения долги в обе стороны в одной валюте объединятся в один на разницу.</p>
      <button disabled={busy || dirty || preview.revision !== draft.revision} onClick={commit}>{busy ? 'Сохраняю…' : 'Итог верен — сохранить мой расход и долги'}</button>
    </section>}
  </section>
}
