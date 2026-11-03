import { useEffect, useState } from 'react'
import { api, HttpError } from './api'
import { ReceiptEditor } from './ReceiptEditor'
import { ReceiptPhoto } from './ReceiptPhoto'
import { inTelegram, openReceiptInBot } from './telegram'
import type { ReceiptPreview, ReceiptResult, SharedReceiptView } from './types'

const money = (amount: number, currency: string) => `${amount.toLocaleString('ru-RU', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} ${currency}`
const modes = { equal: 'Поровну', items: 'Каждый выбирает своё', amounts: 'Каждый укажет свою сумму' }
const itemLabel = (item: { name: string; quantity?: number }) => item.quantity && item.quantity > 1 ? `${item.name} ×${item.quantity}` : item.name

export function ReceiptRoute({ id }: { id: string }) {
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
  if (needLogin) return <p className="error">Сессия завершилась. <a href={`/api/auth/telegram?receipt=${encodeURIComponent(id)}`}>Получить новую ссылку через бота</a></p>
  if (error) return <section><p className="error" role="alert">{error}</p><button onClick={refresh}>Повторить</button></section>
  if (ordinary) return <ReceiptEditor id={id} onSharedChange={refresh} />
  return view ? <SharedReceipt key={`${id}:${reload}`} initial={view} refresh={refresh} /> : null
}

function SharedReceipt({ initial, refresh }: { initial: SharedReceiptView; refresh: () => void }) {
  const [view, setView] = useState(initial)
  const self = view.participants.find(person => person.slot === view.self_slot)
  const [selected, setSelected] = useState<string[]>(self?.item_ids ?? [])
  const [amount, setAmount] = useState(self?.amount?.toFixed(2) ?? '')
  const [editing, setEditing] = useState(initial.owner && initial.state === 'setup' && initial.input.needs_review)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [needLogin, setNeedLogin] = useState(false)
  const [message, setMessage] = useState('')
  const [preview, setPreview] = useState<ReceiptPreview | null>(null)
  const [result, setResult] = useState<ReceiptResult | null>(null)
  const [cancelChecked, setCancelChecked] = useState(false)
  const input = view.input
  const items = input.items ?? []
  const unassigned = items.filter(item => !view.participants.some(person => (person.item_ids ?? []).includes(item.id)))
  const allSubmitted = view.participants.every(person => person.status === 'submitted')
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
  const submit = () => run(async () => {
    const response = await api.submitSharedReceipt(view.receipt_id, view.self_version, selected, view.mode === 'amounts' ? amount : undefined)
    setView(response)
    setMessage(response.mode === 'equal' ? 'Ответ сохранён.' : 'Ответ сохранён — ваш долг плательщику записан в «Долги». Изменить ответ можно, пока чек не сохранён.')
  })
  const finish = () => run(async () => {
    const response = await api.finishSharedReceipt(view.receipt_id, view.revision)
    setView(response)
    setPreview(await api.previewReceipt(response.receipt_id, response.revision))
    setMessage('Сбор закрыт. Проверьте итог ниже и сохраните.')
  })
  const calculate = () => run(async () => {
    setPreview(await api.previewReceipt(view.receipt_id, view.revision))
  })
  if (needLogin) return <p className="error">Сессия завершилась. <a href={`/api/auth/telegram?receipt=${encodeURIComponent(view.receipt_id)}`}>Получить новую ссылку через бота</a></p>
  if (editing && view.owner && view.state === 'setup') return <ReceiptEditor id={view.receipt_id} sharedSetup collaborationMode={view.mode} onSharedChange={refresh} onBack={() => setEditing(false)} />
  if (result) return <section className="receipt-editor section-title">
    <h2>Расчёт сохранён</h2>
    <ReceiptPhoto id={view.receipt_id} />
    <p>{result.expense ? `Ваш расход: ${money(result.expense.amount, 'RUB')}` : 'Вашей доли нет — расход для вас не создан.'}</p>
    <ul className="receipt-result-list">{(result.debts ?? []).map(debt => <li key={debt.id}><strong>{debt.counterparty}: {money(debt.amount, debt.currency)}</strong><p className="hint">{debt.comment}</p></li>)}</ul>
    <p>Новые долги остаются отдельными и требуют подтверждения получателей.</p>
    <a className="login-button" href={`/api/receipts/${encodeURIComponent(view.receipt_id)}/telegram`} onClick={event => openReceiptInBot(event, view.receipt_id)}>Отправить долги в Telegram</a>
    <p><a href="#">Вернуться в панель</a></p>
  </section>

  return <section className="receipt-editor section-title shared-receipt" aria-busy={busy}>
    <a href="#">← В панель</a>
    <h2>Совместный чек</h2>
    <p><strong>{modes[view.mode]}</strong> · {input.date} · {input.currency}</p>
    <p>Оплатил: <strong>{view.payer_name || 'Плательщик'}</strong></p>
    <p className="hint">{view.owner ? 'Вы — плательщик.' : `Ваша доля: ${self?.name ?? 'участник'}.`} Этот чек не меняет другие долги и не мешает обычным сообщениям боту.</p>
    <p className="hint">Доступен до {new Date(view.expires_at).toLocaleString('ru-RU')}. Можно вернуться по той же кнопке в Telegram.</p>
    {error && <p className="error" role="alert">{error} <button className="text" disabled={busy} onClick={refresh}>Обновить данные</button></p>}
    {message && <p className="shared-receipt-saved" role="status">{message}</p>}
    <div className="receipt-actions"><button className="text" disabled={busy} onClick={refresh}>Обновить ответы</button><span className="hint">Обновите, чтобы увидеть последние ответы.</span></div>

    {view.state === 'setup' && view.owner && <section className="receipt-review">
      <h3>Подготовка приглашений</h3>
      <p>{input.needs_review ? 'Сначала проверьте распознанные позиции, валюту и сборы.' : 'Чек проверен. Людей добавьте в карточке чека в боте кнопками «Недавние» или «Из контактов», там же отправьте приглашения.'}</p>
      <div className="receipt-actions"><button disabled={busy} onClick={() => setEditing(true)}>✏️ Изменить позиции и суммы</button>
        {!inTelegram && <a href={`/api/receipts/${encodeURIComponent(view.receipt_id)}/telegram`} onClick={event => openReceiptInBot(event, view.receipt_id)}>Открыть чек в боте</a>}</div>
      <p className="hint">До отправки приглашений участники не получают сообщений. После отправки цены и состав участников фиксируются.</p>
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
          {view.mode === 'items' && view.state === 'collecting' ? <label className="check shared-receipt-choice"><input type="checkbox" checked={selected.includes(item.id)} onChange={event => setSelected(current => event.target.checked ? [...current, item.id] : current.filter(id => id !== item.id))} /><span>{itemLabel(item)} <strong>{money(item.amount, input.currency)}</strong></span></label> : <div className="shared-receipt-item"><span>{itemLabel(item)}</span><strong>{money(item.amount, input.currency)}</strong></div>}
          {item.original_name && <p className="hint">В чеке: {item.original_name}</p>}
          {view.mode === 'items' && <p className="hint">{choosers.length ? `Выбрали: ${choosers.map(person => person.slot === view.self_slot ? 'вы' : person.slot === 0 ? view.payer_name || 'плательщик' : person.name).join(', ')}. ${choosers.length > 1 ? 'Строка делится между выбравшими поровну.' : ''}` : 'Пока никто не выбрал'}</p>}
        </div>
      })}</div>
      {view.state === 'collecting' && view.mode !== 'equal' && <div className="receipt-review">
        <h3>{view.mode === 'items' ? 'Что ели вы' : 'Ваша итоговая сумма'}</h3>
        {view.mode === 'items' ? <p className="hint">Отметьте свои блюда выше. Если блюдо было общим, его могут выбрать несколько участников — стоимость разделится поровну. Можно отправить пустой выбор, если вашей еды в чеке нет.</p> : <><label>Сумма с вашей долей сервиса, чаевых и скидки<input inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} /></label><p className="hint">Укажите окончательную сумму в {input.currency}. Сборы к ней повторно не добавляются. Если вашей доли нет, укажите 0.</p></>}
        <button onClick={submit} disabled={busy || view.mode === 'amounts' && !amount.trim()}>{self?.status === 'submitted' ? 'Сохранить новый ответ' : 'Мой ответ готов'}</button>
        {self?.status === 'submitted' && <p className="hint">Ваш предыдущий ответ уже сохранён. Его можно изменить, пока плательщик не закрыл сбор.</p>}
      </div>}
    </fieldset>

    <h3>Участники</h3>
    <ul className="receipt-result-list">{view.participants.map(person => <li key={person.slot}><strong>{person.slot === 0 && !view.owner ? view.payer_name || 'Плательщик' : person.name}{person.slot === view.self_slot ? ' (вы)' : ''}</strong><span className={`shared-receipt-status ${person.status}`}>{person.status === 'submitted' ? 'Ответ готов' : 'Ждём ответа'}</span>{person.amount != null && <p>{money(person.amount, input.currency)}</p>}</li>)}</ul>
    {view.mode === 'items' && view.state !== 'setup' && unassigned.length > 0 && <section className="receipt-review"><h3>Пока не распределено</h3><p>Эти позиции не будут автоматически добавлены кому-либо:</p><ul>{unassigned.map(item => <li key={item.id}>{itemLabel(item)}: {money(item.amount, input.currency)}</li>)}</ul></section>}
    {view.state === 'collecting' && view.mode === 'equal' && <p>Сумма будет разделена поровну между всеми участниками, включая плательщика. Остаток в копейках распределит программа.</p>}
    {view.state === 'collecting' && !view.owner && <p className="hint">{view.mode === 'equal' ? 'После ответов плательщик проверит итог.' : 'После ответа ваша доля сразу записывается долгом плательщику. Когда ответят все, чек сохранится сам.'}</p>}
    {view.owner && view.state === 'collecting' && <section className="receipt-review"><h3>Завершение сбора</h3><p>{view.mode === 'equal' ? 'Закройте сбор, когда все ответили. После этого ответы фиксируются, а вы проверите расчёт перед созданием долгов.' : 'Долг каждого участника записывается сразу после его ответа. Когда ответят все, чек сохранится сам: ваша доля — остаток итога или невыбранные позиции. Закрыть вручную нужно, только если итог не сошёлся.'}</p><button disabled={busy || !allSubmitted || view.mode === 'items' && unassigned.length > 0} onClick={finish}>Закрыть сбор и проверить итог</button>{!allSubmitted && <p className="hint">Ещё не все участники ответили.</p>}</section>}
    {view.state === 'review' && <section className="receipt-preview"><h3>Сбор закрыт</h3>{view.owner ? <><p>Ответы зафиксированы. Проверьте окончательные суммы перед сохранением.</p>{!preview && <button disabled={busy} onClick={calculate}>Показать итоговые доли</button>}
      {preview && <><p>Всего к оплате: <strong>{money(preview.total, input.currency)}</strong></p><ul className="receipt-result-list">{preview.shares.map((share, index) => <li key={index}><strong>{share.name}: {money(share.amount, input.currency)}</strong><p className="hint">{share.comment}</p></li>)}</ul><button disabled={busy} onClick={() => run(async () => { setResult(await api.commitReceipt(view.receipt_id, view.revision)) })}>Итог верен — сохранить мой расход и долги</button><p className="hint">После сохранения долги отдельно отправляются в Telegram и подтверждаются получателями.</p></>}
    </> : <p>Плательщик проверяет расчёт. Если появится предложение долга, его нужно будет подтвердить отдельно в Telegram.</p>}</section>}
    {view.state === 'committed' && <p className="shared-receipt-saved">Расчёт сохранён. Предложения новых долгов подтверждаются отдельно в Telegram. Ответы по этому чеку больше не меняются.</p>}
    {view.owner && view.state !== 'committed' && <details className="shared-receipt-cancel"><summary>Отменить совместное распределение</summary><p>Приглашения и ответы для этого сбора станут недоступны. Сам чек останется вашим черновиком.</p><label className="check"><input type="checkbox" checked={cancelChecked} disabled={busy} onChange={event => setCancelChecked(event.target.checked)} />Хочу отменить сбор ответов</label><button className="danger text" disabled={busy || !cancelChecked} onClick={() => run(async () => { await api.cancelSharedReceipt(view.receipt_id, view.revision); refresh() })}>Отменить сбор</button></details>}
  </section>
}

function chargeMethod(method: string) {
  return ({ proportional: 'пропорционально еде', equal: 'поровну', payer: 'платит плательщик', custom: 'свои суммы' } as Record<string, string>)[method] ?? method
}
