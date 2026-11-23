import { useEffect, useState } from 'react'
import { api, HttpError } from './api'
import { ReceiptEditor } from './ReceiptEditor'
import { ReceiptPhoto } from './ReceiptPhoto'
import { closeTelegramApp, confirmAction, openReceiptInBot } from './telegram'
import { canLeaveReceipt } from './receiptNavigation'
import { receiptProgress } from './receiptProgress'
import { useReceiptNavigationGuard } from './useReceiptNavigationGuard'
import type { ReceiptResult, ReceiptSharePreview, SharedReceiptView } from './types'

const money = (amount: number, currency: string) => `${amount.toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} ${currency}`
const modes = { equal: 'Поровну', items: 'Каждый выбирает своё', amounts: 'Каждый укажет свою сумму' }
const itemLabel = (item: { name: string; quantity?: number }) => item.quantity && item.quantity > 1 ? `${item.name} ×${item.quantity}` : item.name

export function ReceiptRoute({ id, fromChat }: { id: string; fromChat: boolean }) {
  const [view, setView] = useState<SharedReceiptView | null>(null)
  const [ordinary, setOrdinary] = useState(false)
  const [error, setError] = useState('')
  const [needLogin, setNeedLogin] = useState(false)
  const [reload, setReload] = useState(0)
  const [loading, setLoading] = useState(true)
  const [editOnOpen, setEditOnOpen] = useState(fromChat)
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
  if (ordinary) return <ReceiptEditor id={id} onSharedChange={() => {
    setEditOnOpen(false)
    refresh()
  }} />
  return view ? <SharedReceipt key={`${id}:${reload}`} initial={view} fromChat={fromChat} editOnOpen={editOnOpen} refresh={refresh} /> : null
}

function SharedReceipt({ initial, fromChat, editOnOpen, refresh }: { initial: SharedReceiptView; fromChat: boolean; editOnOpen: boolean; refresh: () => void }) {
  const [view, setView] = useState(initial)
  const self = view.participants.find(person => person.slot === view.self_slot)
  const [selected, setSelected] = useState<string[]>(self?.item_ids ?? [])
  const [amount, setAmount] = useState(self?.amount?.toFixed(2) ?? '')
  const [editing, setEditing] = useState(initial.owner && initial.state === 'setup' && (editOnOpen || initial.input.needs_review))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [needLogin, setNeedLogin] = useState(false)
  const [message, setMessage] = useState('')
  const [result, setResult] = useState<ReceiptResult | null>(null)
  const [cancelChecked, setCancelChecked] = useState(false)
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
    if (!await confirmAction('Отправить приглашения добавленным участникам? После отправки состав участников и суммы будут зафиксированы.')) return
    const response = await api.sendSharedReceiptInvitations(view.receipt_id, view.revision)
    setView(response.view)
    setMessage('Отправлено приглашений: ' + response.sent + ' из ' + view.pending_invites + '.')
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
    setMessage(response.owner ? 'Твой выбор сохранён. Долги участников записываются независимо от твоего ответа.' : 'Твоя доля сохранена и учтена в «Долгах». Ответов остальных и подтверждения плательщика ждать не нужно.')
  })
  const createOwnReceipt = () => run(async () => {
    const draft = await api.createReceipt({ currency: input.currency || 'RUB', date: input.date, total: '0', participants: ['Я'], needs_review: true })
    window.location.hash = `receipt=${encodeURIComponent(draft.id)}`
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
  const summary = <section className="receipt-review" aria-live="polite">
    <h3>{progress.title}</h3>
    {view.state !== 'setup' && <p>Ответили участников: {progress.answered} из {progress.total}.</p>}
    {self?.amount != null && <p>{progress.complete ? 'Твоя итоговая доля' : 'Твоя записанная доля'}: <strong>{money(self.amount, input.currency)}</strong></p>}
    {self?.comment && <p className="hint">{self.comment}</p>}
    {self?.share_update_blocked && <p className="notice">Доля пересчиталась, но долг не обновлён: его уже начали возвращать или объединили с другими. В долгах осталась прежняя сумма.</p>}
    {view.owner && view.participants.some(person => person.share_update_blocked) && <p className="notice">Долг по чеку не обновлён у участников: {view.participants.filter(person => person.share_update_blocked).map(person => person.name).join(', ')}. Его уже начали возвращать или объединили с другими. Перед завершением чека согласуй доли с участниками.</p>}
    {!view.owner && self?.amount != null && self.amount > 0 && <p>Расчёт с плательщиком: {view.payer_name || 'Плательщик'}. Остаток долга с учётом возвратов и подтверждение оплаты — в разделе «Долги» в Telegram.</p>}
    {!view.owner && self?.amount != null && self.amount > 0 && (self.status === 'submitted' || progress.complete) && (
      self.expense_id ? (
        <p className="hint">✓ Твоя доля учтена в твоих личных расходах (раздел «Операции»). Возврат долга не уменьшит баланс повторно.</p>
      ) : !self.share_update_blocked && (
        <div className="receipt-personal-expense">
          <button type="button" className="text" disabled={busy || dirty} onClick={savePersonalExpense}>
            Записать мою долю в личные расходы
          </button>
          <p className="hint">По желанию: добавит трату в твой личный учёт («Операции»), а возврат этого долга не спишет деньги со счёта второй раз.</p>
        </div>
      )
    )}
    {!progress.complete && view.state === 'collecting' && <p className="hint">{view.mode === 'equal' ? 'Проверь свою долю и подтверди или отклони её кнопкой в Telegram. До подтверждения долг не записан.' : 'Записанные доли уже учтены в долгах. Общий расчёт завершится после ответов всех участников.'}{view.mode === 'items' && ' Пока сбор открыт, доля общего блюда может измениться после новых ответов.'}</p>}
    {(progress.canFinish || progress.canFinishWithoutPending) && dirty && <p>Сначала сохрани свой выбор кнопкой «Записать мою долю» или «Обновить мою долю».</p>}
    {progress.canFinishWithoutPending && <button type="button" disabled={busy || dirty} onClick={finishWithoutPending}>Завершить без ответивших</button>}
    {progress.canFinish && <><p>Проверь ответы и повтори сохранение. Если в суммах ошибка, участник может исправить свою долю, пока сбор открыт.</p><button disabled={busy || dirty} onClick={() => run(async () => { setView(await api.finishSharedReceipt(view.receipt_id, view.revision)) })}>{busy ? 'Сохраняю…' : 'Повторить завершение расчёта'}</button></>}
    {progress.complete && !view.owner && self?.status === 'pending' && <p>Плательщик завершил чек без твоего ответа. Долг по чеку не записан.</p>}
    {!view.owner && self?.status === 'submitted' && <div className="receipt-actions">
      <p>Хочешь вести свои расходы? Напиши боту «кофе 350».</p>
      {closeTelegramApp && <button type="button" className="text" disabled={busy || dirty} onClick={closeTelegramApp}>Вернуться в чат</button>}
    </div>}
    {progress.complete && <p>Суммы зафиксированы. Завершение расчёта не означает, что участники уже вернули деньги.</p>}
  </section>
  if (needLogin) return <p className="error">Сессия завершилась. Закрой панель и снова открой чек из сообщения бота.</p>
  if (editing && view.owner && view.state === 'setup') return <ReceiptEditor
    id={view.receipt_id}
    sharedSetup
    collaborationMode={view.mode}
    fromChat={fromChat}
    onSharedChange={refresh}
    onBack={fromChat ? undefined : () => setEditing(false)}
  />
  if (result) return <section className="receipt-editor section-title">
    <h1>{input.place ? `Чек «${input.place}»` : 'Совместный чек'}</h1>
    {summary}
    <ReceiptPhoto id={view.receipt_id} />
    <p>{result.expense ? `Твой расход: ${money(result.expense.amount, 'RUB')}` : 'Твоей доли нет — расход для тебя не создан.'}</p>
    <ul className="receipt-result-list">{(result.debts ?? []).map(debt => <li key={debt.id}><strong>{debt.counterparty}: {money(debt.amount, debt.currency)}</strong><p className="hint">{debt.comment}</p></li>)}</ul>
    {result.debts?.some(debt => debt.status === 'personal' || debt.status === 'pending') ? <><p>Ранее созданные неподтверждённые долги можно открыть в Telegram.</p><button type="button" className="login-button" onClick={() => openReceiptInBot(view.receipt_id)}>Открыть долги в Telegram</button></> : <p>Долги записаны участникам. Дополнительных подтверждений не требуется.</p>}
    <p><a href="#">Вернуться в панель</a></p>
  </section>

  return <section className="receipt-editor section-title shared-receipt" aria-busy={busy}>
    <h1>{input.place ? `Чек «${input.place}»` : 'Совместный чек'}</h1>
    {summary}
    <p><strong>{modes[view.mode]}</strong> · {input.date} · {input.currency}</p>
    <p>Оплатил: <strong>{view.payer_name || 'Плательщик'}</strong></p>
    <p className="hint">{view.owner ? 'Ты — плательщик.' : `Тебя пригласил(а) ${view.payer_name || 'Плательщик'}. Твоя доля: ${self?.name ?? 'участник'}. Остальные участники чека увидят только выбранные тобой позиции и твою долю — личные записи и счета им недоступны.`} Этот чек не меняет другие долги.</p>
    <p className="hint">Доступен до {new Date(view.expires_at).toLocaleString('ru-RU')}. Можно вернуться по той же кнопке в Telegram.</p>
    {error && <p className="error" role="alert">{error} <button className="text" disabled={busy} onClick={refreshAnswers}>Обновить данные</button></p>}
    {message && <p className="shared-receipt-saved" role="status">{message}</p>}
    {view.state !== 'setup' && <div className="receipt-actions"><button className="text" disabled={busy} onClick={refreshAnswers}>Обновить ответы</button></div>}

    {view.state === 'setup' && view.owner && <section className="receipt-review">
      <h3>Подготовка приглашений</h3>
      <p>{input.needs_review ? 'Сначала проверь итог и позиции' : 'Чек проверен'}</p>
      <div className="receipt-actions">
        {!input.needs_review && view.pending_invites > 0 && <button type="button" disabled={busy} onClick={sendInvitations}>Отправить приглашения ({view.pending_invites})</button>}
        <button type="button" className={!input.needs_review && view.pending_invites > 0 ? 'text' : undefined} disabled={busy} onClick={() => setEditing(true)}>
          {input.needs_review ? 'Проверить чек' : '✏️ Изменить чек'}
        </button>
        {!input.needs_review && closeTelegramApp && <button type="button" className="text" disabled={busy} onClick={() => run(() => openReceiptInBot(view.receipt_id))}>К участникам в Telegram</button>}
      </div>
      <p className="hint">Цены и состав участников фиксируются после отправки приглашений</p>
    </section>}

    <h3>Чек</h3>
    <ReceiptPhoto id={view.receipt_id} />
    <p>Напечатанный итог: <strong>{money(input.total, input.currency)}</strong></p>
    <p>Всего к оплате: <strong>{money(view.total, input.currency)}</strong></p>
    {view.mode === 'equal' && <p className="hint">Весь итог, включая сервис, чаевые и скидку, делится поровну между всеми участниками, включая плательщика.</p>}
    {view.mode === 'amounts' && <p className="hint">Участники указывают окончательные суммы со всеми сборами и скидками. Сервис и чаевые повторно не прибавляются.</p>}
    <ul className="shared-receipt-charges">
      <li>Сервис: {money(input.service.amount, input.currency)} — {input.service.included ? 'входит в напечатанный итог' : 'сверху'}{view.mode === 'items' && `; ${chargeMethod(input.service.method)}`}</li>
      <li>Чаевые: {money(input.tip.amount, input.currency)} — {input.tip.included ? 'входят в напечатанный итог' : 'сверху'}{view.mode === 'items' && `; ${chargeMethod(input.tip.method)}`}</li>
      <li>Скидка: {money(input.discount.amount, input.currency)} — {input.discount.included ? 'уже вычтена' : 'вычитается дополнительно'}</li>
    </ul>

    <fieldset className="receipt-form" disabled={busy || view.state !== 'collecting'}>
      <div className="receipt-lines">{items.map(item => {
        const choosers = view.participants.filter(person => (person.item_ids ?? []).includes(item.id))
        return <div className="receipt-line" key={item.id}>
          {view.mode === 'items' && view.state === 'collecting' ? <label className="check shared-receipt-choice"><input type="checkbox" checked={selected.includes(item.id)} onChange={event => { setSelected(current => event.target.checked ? [...current, item.id] : current.filter(id => id !== item.id)); setDirty(true) }} /><span>{itemLabel(item)} <strong>{money(item.amount, input.currency)}</strong></span></label> : <div className="shared-receipt-item"><span>{itemLabel(item)}</span><strong>{money(item.amount, input.currency)}</strong></div>}
          {item.original_name && <p className="hint">В чеке: {item.original_name}</p>}
          {view.mode === 'items' && <p className="hint">{choosers.length ? `Выбрали: ${choosers.map(person => person.slot === view.self_slot ? 'ты' : person.slot === 0 ? view.payer_name || 'плательщик' : person.name).join(', ')}. ${choosers.length > 1 ? 'Строка делится между выбравшими поровну.' : ''}` : 'Пока никто не выбрал'}</p>}
        </div>
      })}</div>
      {view.state === 'collecting' && view.mode !== 'equal' && <form className="receipt-review receipt-share-form" aria-busy={busy} onSubmit={event => { event.preventDefault(); submit() }}>
        <h3>{view.mode === 'items' ? 'Твои позиции' : 'Твоя итоговая сумма'}</h3>
        {view.mode === 'items' ? <p className="hint">Отметь свои блюда выше. Если блюдо было общим, его могут выбрать несколько участников — стоимость разделится поровну. Можно отправить пустой выбор, если твоей еды в чеке нет.</p> : <><label>Сумма с твоей долей сервиса, чаевых и скидки<input inputMode="decimal" value={amount} onChange={event => { setAmount(event.target.value); setDirty(true) }} /></label><p className="hint">Укажи окончательную сумму в {input.currency}. Сборы к ней повторно не добавляются. Если твоей доли нет, укажи 0.</p></>}
        {needsSharePreview && <p aria-live="polite">{previewAmount != null ? <>Твоя доля: <strong>{money(previewAmount, input.currency)}</strong></> : currentPreview?.error || 'Рассчитываем долю…'}</p>}
        {needsSharePreview && currentPreview?.error && <button type="button" className="text" onClick={() => setSelected(current => [...current])}>Пересчитать долю</button>}
        <button type="submit" disabled={needsSharePreview ? previewAmount == null : view.mode === 'amounts' && !amount.trim()}>{self?.status === 'submitted' ? 'Обновить мою долю' : 'Записать мою долю'}{needsSharePreview && previewAmount != null ? ` · ${money(previewAmount, input.currency)}` : ''}</button>
        {self?.status === 'submitted' && <p className="hint">Доля уже учтена. Новый ответ обновит её без создания второго долга, пока распределение открыто и долг не начали возвращать.</p>}
      </form>}
    </fieldset>

    <h3>Участники</h3>
    <ul className="receipt-result-list">{view.participants.map(person => <li key={person.slot}><strong>{person.slot === 0 && !view.owner ? view.payer_name || 'Плательщик' : person.name}{person.slot === view.self_slot ? ' (ты)' : ''}</strong><span className={`shared-receipt-status ${person.status}`}>{person.slot === 0 ? 'Плательщик' : !person.notified ? 'Приглашение не отправлено' : person.status === 'declined' ? 'Отказался' : person.status === 'submitted' ? progress.complete ? 'Доля зафиксирована' : 'Доля учтена' : progress.complete ? 'Без ответа' : 'Ещё не указал долю'}</span>{person.amount != null && <p>{money(person.amount, input.currency)}</p>}{person.comment && <p className="hint">{person.comment}</p>}</li>)}</ul>
    {view.mode === 'items' && view.state !== 'setup' && unassigned.length > 0 && <section className="receipt-review"><h3>Невыбранные позиции</h3><p>Остаются в доле плательщика. Долги ответивших участников уже записаны.</p><ul>{unassigned.map(item => <li key={item.id}>{itemLabel(item)}: {money(item.amount, input.currency)}</li>)}</ul></section>}
    {progress.canCreateOwn && <section className="receipt-review"><h3>Нужно разделить свой чек?</h3><p>Пришли боту фото чека в Telegram для распознавания позиций или создай новый расчёт вручную.</p><div className="receipt-actions"><button type="button" className="text" disabled={busy} onClick={createOwnReceipt}>+ Разделить свой чек</button></div></section>}
    {view.owner && view.state !== 'committed' && <details className="shared-receipt-cancel"><summary>Отменить совместное распределение</summary><p>Приглашения и ответы станут недоступны. Долги по этому чеку и сохранённые расходы по долям будут удалены. Сам чек останется твоим черновиком.</p><label className="check"><input type="checkbox" checked={cancelChecked} disabled={busy} onChange={event => setCancelChecked(event.target.checked)} />Хочу отменить сбор ответов</label><button className="danger text" disabled={busy || !cancelChecked} onClick={() => run(async () => { await api.cancelSharedReceipt(view.receipt_id, view.revision); refresh() })}>Отменить сбор</button></details>}
  </section>
}

function chargeMethod(method: string) {
  return ({ proportional: 'пропорционально еде', equal: 'поровну', payer: 'платит плательщик', custom: 'свои суммы' } as Record<string, string>)[method] ?? method
}
