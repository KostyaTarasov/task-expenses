import { useEffect, useState } from 'react'
import { api, HttpError } from './api'
import { shownDate } from './date'
import { ReceiptEditor } from './ReceiptEditor'
import { ReceiptPhoto } from './ReceiptPhoto'
import { closeTelegramApp, confirmAction, openReceiptInBot } from './telegram'
import { canLeaveReceipt } from './receiptNavigation'
import { receiptModes } from './receiptModes'
import { receiptProgress } from './receiptProgress'
import { useReceiptNavigationGuard } from './useReceiptNavigationGuard'
import type { ReceiptResult, ReceiptSharePreview, SharedReceiptView } from './types'

const money = (amount: number, currency: string) => `${amount.toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} ${currency}`
const itemLabel = (item: { name: string; quantity?: number }) => item.quantity && item.quantity > 1 ? `${item.name} ×${item.quantity}` : item.name

export function ReceiptRoute({ id, fromChat }: { id: string; fromChat: boolean }) {
  const [view, setView] = useState<SharedReceiptView | null>(null)
  const [ordinary, setOrdinary] = useState(false)
  const [error, setError] = useState('')
  const [needLogin, setNeedLogin] = useState(false)
  const [reload, setReload] = useState(0)
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    api.sharedReceipt(id, controller.signal).then(response => {
      if (!controller.signal.aborted) { setView(response); setOrdinary(false) }
    }).catch((cause: unknown) => {
      if (controller.signal.aborted) return
      if (cause instanceof HttpError && cause.status === 404) setOrdinary(true)
      else {
        if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
        setError(cause instanceof Error ? cause.message : 'Не удалось загрузить чек')
      }
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [id, reload])
  const refresh = () => setReload(current => current + 1)
  if (loading) return <p className="notice" role="status">Загружаю чек…</p>
  if (needLogin) return <p className="error">Сессия завершилась. Закрой панель и снова открой чек из сообщения бота.</p>
  if (error) return <section><p className="error" role="alert">{error}</p><button onClick={refresh}>Повторить</button></section>
  if (ordinary) return <ReceiptEditor id={id} />
  if (view?.mode === 'manual') return <ReceiptEditor id={id} linkedParticipants={view.participants.slice(1).map(person => person.name)} />
  return view ? <SharedReceipt key={`${id}:${reload}`} initial={view} fromChat={fromChat} refresh={refresh} /> : null
}

function SharedReceipt({ initial, fromChat, refresh }: { initial: SharedReceiptView; fromChat: boolean; refresh: () => void }) {
  const [view, setView] = useState(initial)
  const self = view.participants.find(person => person.slot === view.self_slot)
  const [selected, setSelected] = useState<string[]>(self?.item_ids ?? [])
  const [amount, setAmount] = useState(self?.amount?.toFixed(2) ?? '')
  const [editing, setEditing] = useState(initial.owner && initial.state === 'setup' && (fromChat || initial.input.needs_review && Boolean(initial.setup_issue)))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [needLogin, setNeedLogin] = useState(false)
  const [message, setMessage] = useState('')
  const [result, setResult] = useState<ReceiptResult | null>(null)
  const [cancelChecked, setCancelChecked] = useState(false)
  const [ownShareOpen, setOwnShareOpen] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [sharePreview, setSharePreview] = useState<{ selected: string[]; version: number; value?: ReceiptSharePreview; error?: string } | null>(null)
  const input = view.input
  const items = input.items ?? []
  const unassigned = items.filter(item => !view.participants.some(person => (person.item_ids ?? []).includes(item.id)))
  const progress = receiptProgress(view)
  const needsSharePreview = !view.owner && view.state === 'collecting' && view.mode === 'items'
  const currentPreview = sharePreview?.selected === selected && sharePreview.version === view.self_version ? sharePreview : null
  const previewAmount = currentPreview?.value?.amount
  const refreshAnswers = async () => { if (await canLeaveReceipt()) refresh() }
  useReceiptNavigationGuard(dirty, 'Твой выбор ещё не сохранён. Продолжить без сохранения?')
  useEffect(() => {
    if (!needsSharePreview) return
    const controller = new AbortController()
    const version = view.self_version
    const debounce = window.setTimeout(() => {
      api.previewSharedReceiptShare(view.receipt_id, version, selected, controller.signal).then(value => {
        if (!controller.signal.aborted) setSharePreview({ selected, version, value })
      }).catch((cause: unknown) => {
        if (controller.signal.aborted) return
        if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
        setSharePreview({ selected, version, error: cause instanceof Error ? cause.message : 'Не удалось рассчитать долю' })
      })
    }, 150)
    return () => { window.clearTimeout(debounce); controller.abort() }
  }, [needsSharePreview, selected, view.receipt_id, view.self_version])
  useEffect(() => {
    if (view.state !== 'committed' || !view.owner) return
    const controller = new AbortController()
    api.receipt(view.receipt_id, controller.signal).then(draft => {
      if (!controller.signal.aborted) setResult(draft.result ?? null)
    }).catch((cause: unknown) => {
      if (controller.signal.aborted) return
      if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
      setError(cause instanceof Error ? cause.message : 'Не удалось получить сохранённый расчёт')
    })
    return () => controller.abort()
  }, [view.state, view.owner, view.receipt_id])
  const run = async (task: () => Promise<void>) => {
    if (busy) return
    setBusy(true); setError(''); setMessage('')
    try { await task() } catch (cause) {
      if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
      setError(cause instanceof Error ? cause.message : 'Не удалось выполнить действие')
    } finally { setBusy(false) }
  }
  const sendInvitations = () => run(async () => {
    const response = await api.sendSharedReceiptInvitations(view.receipt_id, view.revision)
    setView(response.view)
    const { sent, failed, forwarding_message_sent: forwardingSent } = response
    if (!sent && !failed) {
      setMessage('Новых приглашений для отправки нет.')
      return
    }
    const undelivered = failed ? ` Не доставлено: ${failed}.` : ''
    const forwarding = forwardingSent ? ' Открой чат с ботом и отправь готовые приглашения в личку тем, кому они не пришли.' : ''
    setMessage(`Доставлено приглашений: ${sent}.${undelivered}${forwarding}`)
  })
  const submit = () => run(async () => {
    const revision = currentPreview?.value?.revision
    if (needsSharePreview && revision === undefined) return
    let response: SharedReceiptView
    try {
      response = await api.submitSharedReceipt(view.receipt_id, view.self_version, selected, view.mode === 'amounts' ? amount : undefined, revision)
    } catch (cause) {
      if (needsSharePreview && cause instanceof HttpError && cause.status === 409) setSelected(current => [...current])
      throw cause
    }
    setView(response)
    setDirty(false)
    setMessage('Доля сохранена')
  })
  const savePersonalExpense = () => run(async () => {
    const response = await api.saveSharedReceiptExpense(view.receipt_id)
    setView(response)
    setMessage('Твоя доля добавлена в личные расходы (раздел «Операции»). При возврате долга баланс повторно не уменьшится.')
  })
  const finishWithoutPending = () => run(async () => {
    const { amount } = await api.previewFinishSharedReceipt(view.receipt_id, view.revision)
    const confirmed = await confirmAction(`Твоя итоговая доля — ${money(amount, input.currency)}. Доли ответивших сохранятся. У остальных долг не появится. Завершить расчёт?`)
    if (confirmed) setView(await api.finishSharedReceipt(view.receipt_id, view.revision, true))
  })
  const canAnswer = view.state === 'collecting' && view.mode !== 'equal'
  const equalPending = !view.owner && view.mode === 'equal' && view.state === 'collecting' && self?.status === 'pending'
  const hasDebt = !view.owner && self?.status === 'submitted' && ((self.amount ?? 0) > 0 || self.share_update_blocked)
  const payer = view.payer_name || 'Плательщик'
  const title = `Чек · ${money(view.total, input.currency)} · ${shownDate(input.date)}`
  const summary = <section className="receipt-review" aria-live="polite">
    <h2>{view.owner ? progress.complete ? 'Доли зафиксированы' : view.state === 'collecting' && !progress.canFinish ? `Ответили ${progress.answered} из ${progress.total}` : progress.title
      : equalPending ? 'Твоя доля' : self?.status === 'submitted' ? 'Доля записана' : self?.status === 'declined' ? 'Доля отклонена' : progress.title}</h2>
    {self?.amount != null && (view.owner || self.status === 'submitted' || equalPending) && <p className="receipt-share-amount">{view.owner && 'Твоя доля: '}{money(self.amount, input.currency)}</p>}
    {equalPending && <p>Подтверди или отклони долю в сообщении с приглашением в Telegram</p>}
    {equalPending && fromChat && closeTelegramApp && <button type="button" onClick={closeTelegramApp}>Вернуться в Telegram</button>}
    {hasDebt && !self.share_update_blocked && <p>Долг по чеку учтён. Остаток к возврату виден в «Долгах»</p>}
    {hasDebt && <a href="#section=debts" className="receipt-debt-link">Открыть «Долги»</a>}
    {self?.status === 'submitted' && self.amount === 0 && !self.share_update_blocked && !view.owner && <p>По чеку нет долга</p>}
    {self?.share_update_blocked && <p className="notice">Долг остался прежним: его уже начали возвращать или объединили с другими</p>}
    {view.owner && view.participants.some(person => person.share_update_blocked) && <p className="notice">Долг остался прежним у участников: {view.participants.filter(person => person.share_update_blocked).map(person => person.name).join(', ')}. Долг уже начали возвращать или объединили с другими</p>}
    {progress.complete && !view.owner && self?.status === 'pending' && <p>Чек завершён без твоего ответа. Долг не записан</p>}
    {progress.canFinish && <button type="button" disabled={busy || dirty} onClick={() => run(async () => { setView(await api.finishSharedReceipt(view.receipt_id, view.revision)) })}>Завершить расчёт</button>}
  </section>
  const itemRows = (selectable: boolean) => <div className="receipt-lines">{items.map(item => {
    const choosers = view.participants.filter(person => (person.item_ids ?? []).includes(item.id))
    return <div className="receipt-line" key={item.id}>
      {selectable ? <label className="check shared-receipt-choice">
        <input type="checkbox" checked={selected.includes(item.id)} onChange={event => { setSelected(current => event.target.checked ? [...current, item.id] : current.filter(id => id !== item.id)); setDirty(true) }} />
        <span>{itemLabel(item)} <strong>{money(item.amount, input.currency)}</strong></span>
      </label> : <div className="shared-receipt-item"><span>{itemLabel(item)}</span><strong>{money(item.amount, input.currency)}</strong></div>}
      {item.original_name && <small className="hint" lang="und">{item.original_name}</small>}
      {view.mode === 'items' && choosers.length > 0 && <small className="hint">Выбрали: {choosers.map(person => person.slot === view.self_slot ? 'ты' : person.slot === 0 ? payer : person.name).join(', ')}</small>}
    </div>
  })}</div>
  const shareForm = canAnswer && <form className="receipt-share-form" aria-busy={busy} onSubmit={event => { event.preventDefault(); submit() }}>
    <fieldset className="receipt-form" disabled={busy}>
      <legend>{view.mode === 'items' ? 'Отметь свои позиции' : 'Укажи свою сумму'}</legend>
      {view.mode === 'items' ? <>
        <p className="hint">Общую позицию могут выбрать несколько людей. Твоя доля может измениться после их ответов</p>
        {itemRows(true)}
      </> : <>
        <label>Твоя итоговая сумма, {input.currency}<input inputMode="decimal" value={amount} onChange={event => { setAmount(event.target.value); setDirty(true) }} /></label>
        <p className="hint">Включи свою часть сервиса, чаевых и скидки. Если доли нет, укажи 0</p>
      </>}
      {error && <p className="error" role="alert">{error}</p>}
      {needsSharePreview && <p role="status">{previewAmount != null ? <>Твоя доля сейчас: <strong>{money(previewAmount, input.currency)}</strong></> : currentPreview?.error || 'Рассчитываю долю…'}</p>}
      {needsSharePreview && currentPreview?.error && <button type="button" className="text" onClick={() => setSelected(current => [...current])}>Пересчитать долю</button>}
      <button type="submit" disabled={needsSharePreview ? previewAmount == null : view.mode === 'amounts' && !amount.trim()}>
        {self?.status === 'submitted' ? 'Обновить долю' : view.mode === 'items' && selected.length === 0 ? 'Записать нулевую долю' : 'Записать долю'}
        {previewAmount != null && previewAmount > 0 ? ` · ${money(previewAmount, input.currency)}` : ''}
      </button>
    </fieldset>
  </form>
  if (needLogin) return <p className="error">Сессия завершилась. Закрой панель и снова открой чек из сообщения бота.</p>
  if (editing && view.owner && view.state === 'setup') return <ReceiptEditor
    id={view.receipt_id}
    sharedSetup
    collaborationMode={view.mode}
    fromChat={fromChat}
    onSharedChange={refresh}
    onBack={fromChat ? undefined : () => setEditing(false)}
  />
  if (result) return <section className="receipt-editor section-title shared-receipt">
    <h1>{title}</h1>
    {summary}
    <p>{result.expense ? `Твой расход: ${money(result.expense.amount, 'RUB')}` : 'Твоей доли нет'}</p>
    <h2>Доли по чеку</h2>
    <ul className="receipt-result-list">{(result.debts ?? []).map(debt => {
      const comment = debt.comment.replace(/^🧾 Чек №[a-f0-9]{6} от \d{4}-\d{2}-\d{2}: /, '')
      return <li key={debt.id}><strong>{debt.counterparty}: {money(debt.amount, debt.currency)}</strong>{comment && <p className="hint">{comment}</p>}</li>
    })}</ul>
    {result.debts?.some(debt => debt.status === 'personal' || debt.status === 'pending')
      ? <button type="button" onClick={() => openReceiptInBot(view.receipt_id)}>Открыть запросы в Telegram</button>
      : <a href="#section=debts">Открыть «Долги»</a>}
    <details className="receipt-extra"><summary>Детали чека</summary><ReceiptPhoto id={view.receipt_id} /></details>
  </section>

  const needsEdit = Boolean(view.setup_issue)
  const readyToSend = !needsEdit && view.pending_invites > 0
  const showingEqualPreview = view.mode === 'equal' && view.state === 'setup' && view.owner && view.total > 0 && view.participants.length > 1
  const canPickPeople = Boolean(closeTelegramApp)
  return <section className="receipt-editor section-title shared-receipt" aria-busy={busy}>
    <h1>{title}</h1>
    <p className="hint">{input.place && `${input.place} · `}{receiptModes[view.mode].label}{!view.owner && ` · Оплатил: ${payer}`}</p>
    {message && <p className="shared-receipt-saved" role="status">{message}</p>}
    {view.state !== 'setup' && (view.owner || !canAnswer || self?.status === 'submitted') && summary}
    {canAnswer && !view.owner && shareForm}
    {canAnswer && view.owner && <details className="receipt-extra" onToggle={event => setOwnShareOpen(event.currentTarget.open)}>
      <summary>Моя доля</summary>{ownShareOpen && shareForm}
    </details>}
    {error && (!canAnswer || view.owner && !ownShareOpen) && <p className="error" role="alert">{error} <button type="button" className="text" disabled={busy} onClick={refreshAnswers}>Обновить данные</button></p>}

    {view.state === 'setup' && view.owner && <section className="receipt-review">
      <h2>{needsEdit ? 'Чек пока не готов' : readyToSend ? 'Чек готов к отправке' : 'Добавь участников'}</h2>
      {view.setup_issue && <p>{view.setup_issue[0].toLocaleUpperCase('ru-RU') + view.setup_issue.slice(1)}.</p>}
      {showingEqualPreview && <ul className="receipt-result-list">{view.participants.map(person => <li key={person.slot}>
        <strong>{person.slot === view.self_slot ? 'Твоя доля' : person.name}</strong>
        {person.amount != null && <span> · {money(person.amount, input.currency)}</span>}
      </li>)}</ul>}
      {readyToSend && <p className="hint">Приглашения ещё не отправлены. {view.mode === 'equal' ? 'Каждый подтвердит свою долю или откажется.' : receiptModes[view.mode].hint + '.'}</p>}
      <div className="receipt-actions">
        {readyToSend && <button type="button" disabled={busy} onClick={sendInvitations}>Отправить всем</button>}
        <button type="button" className={!needsEdit && (readyToSend || canPickPeople) ? 'text' : undefined} disabled={busy} onClick={() => setEditing(true)}>
          ✏️ Изменить чек
        </button>
        {canPickPeople && <button type="button" className={needsEdit || readyToSend ? 'text' : undefined} disabled={busy} onClick={() => run(() => openReceiptInBot(view.receipt_id))}>Добавить участников в Telegram</button>}
      </div>
    </section>}

    <details className="receipt-extra">
      <summary>Детали чека</summary>
      <ReceiptPhoto id={view.receipt_id} />
      <p className="hint">Напечатанный итог {money(input.total, input.currency)}</p>
      {(input.service.amount > 0 || input.tip.amount > 0 || input.discount.amount > 0) && <ul className="shared-receipt-charges">
        {input.service.amount > 0 && <li>Сервис: {money(input.service.amount, input.currency)} · {input.service.included ? 'уже в итоге' : 'сверху'}{view.mode === 'items' && ` · ${chargeMethod(input.service.method)}`}</li>}
        {input.tip.amount > 0 && <li>Чаевые: {money(input.tip.amount, input.currency)} · {input.tip.included ? 'уже в итоге' : 'сверху'}{view.mode === 'items' && ` · ${chargeMethod(input.tip.method)}`}</li>}
        {input.discount.amount > 0 && <li>Скидка: {money(input.discount.amount, input.currency)} · {input.discount.included ? 'уже вычтена' : 'вычитается дополнительно'}</li>}
      </ul>}
      {items.length > 0 && (!canAnswer || view.mode !== 'items') && itemRows(false)}
      {view.owner && view.mode === 'items' && view.state !== 'setup' && unassigned.length > 0 && <p className="hint">Невыбранные позиции остаются у плательщика: {unassigned.map(itemLabel).join(', ')}</p>}
    </details>

    {!showingEqualPreview && <><h3>Участники</h3>
    <ul className="receipt-result-list">{view.participants.map(person => <li key={person.slot}><strong>{person.slot === 0 && !view.owner ? view.payer_name || 'Плательщик' : person.name}{person.slot === view.self_slot ? ' (ты)' : ''}</strong><span className={`shared-receipt-status ${person.status}`}>{participantStatus(person, view.state, progress.complete)}</span>{person.amount != null && <p>{money(person.amount, input.currency)}</p>}{person.comment && <p className="hint">{person.comment}</p>}</li>)}</ul>
    </>}
    {view.owner && view.state === 'collecting' && view.pending_invites > 0 && <button type="button" className="text" disabled={busy} onClick={sendInvitations}>Отправить оставшиеся приглашения ({view.pending_invites})</button>}
    {view.state !== 'setup' && !progress.complete && <button type="button" className="text" disabled={busy} onClick={refreshAnswers}>Обновить ответы</button>}
    {progress.canFinishWithoutPending && <button type="button" className="text" disabled={busy || dirty} onClick={finishWithoutPending}>Завершить без ответивших</button>}
    {hasDebt && <details className="receipt-extra">
      <summary>Личные расходы</summary>
      {self.expense_id ? <p>Доля уже записана в «Операциях»</p> : !self.share_update_blocked && <button type="button" className="text" disabled={busy || dirty} onClick={savePersonalExpense}>Записать долю в личные расходы</button>}
    </details>}
    {view.owner && view.state !== 'committed' && <details className="shared-receipt-cancel"><summary>Отменить совместное распределение</summary><p>Приглашения и ответы станут недоступны. Долги по этому чеку и сохранённые расходы по долям будут удалены. Сам чек останется твоим черновиком.</p><label className="check"><input type="checkbox" checked={cancelChecked} disabled={busy} onChange={event => setCancelChecked(event.target.checked)} />Хочу отменить сбор ответов</label><button className="danger text" disabled={busy || !cancelChecked} onClick={() => run(async () => { await api.cancelSharedReceipt(view.receipt_id, view.revision); refresh() })}>Отменить сбор</button></details>}
  </section>
}

function participantStatus(person: SharedReceiptView['participants'][number], state: SharedReceiptView['state'], complete: boolean) {
  if (person.slot === 0) return 'Плательщик'
  if (person.status === 'declined') return 'Отказался'
  if (person.status === 'submitted') return complete ? 'Доля зафиксирована' : 'Доля учтена'
  if (person.invitation_delivery === 'sent') return state === 'collecting' ? 'Ждём ответа' : 'Без ответа'
  if (person.invitation_delivery === 'failed') return 'Не удалось доставить приглашение'
  return person.notified ? 'Доставка не подтверждена' : 'Приглашение не отправлено'
}

function chargeMethod(method: string) {
  return ({ proportional: 'пропорционально еде', equal: 'поровну', payer: 'платит плательщик', custom: 'свои суммы' } as Record<string, string>)[method] ?? method
}
