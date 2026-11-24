import { useRef, useState } from 'react'
import { api, HttpError } from './api'
import { closeTelegramApp, openPrivateInlineQuery, sharePreparedMessage, telegramClient } from './telegram'

export function ReceiptInvitation({ query, initData }: { query: string; initData: string }) {
  const running = useRef(false)
  const authenticated = useRef(false)
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false)
  const [expired, setExpired] = useState(false)
  const [error, setError] = useState('')

  const send = async () => {
    if (running.current || sent) return
    running.current = true
    setBusy(true)
    setError('')
    try {
      if (!sharePreparedMessage) {
        openPrivateInlineQuery?.(query)
        return
      }
      if (!authenticated.current) {
        await api.webAppLogin(initData, telegramClient)
        authenticated.current = true
      }
      const id = await api.prepareReceiptInvitation(query)
      if (await sharePreparedMessage(id)) {
        setSent(true)
        closeTelegramApp?.()
      }
    } catch (cause) {
      const unavailable = cause instanceof HttpError && (cause.status === 404 || cause.status === 401)
      setExpired(unavailable)
      setError(unavailable ? 'Открой приглашение заново из чата с ботом.' : 'Не удалось подготовить приглашение. Попробуй ещё раз.')
    } finally {
      running.current = false
      setBusy(false)
    }
  }

  return <main className="app-shell">
    <section className="section-title receipt-editor">
      <h1>Приглашение в чек</h1>
      {sent ? <p role="status">Приглашение отправлено</p> : <>
        {!sharePreparedMessage && <p className="hint">{openPrivateInlineQuery ? 'Выбери личный чат и нажми на карточку над полем ввода.' : 'Обнови Telegram, чтобы отправить приглашение.'}</p>}
        {error && <p className="error" role="alert">{error}</p>}
        {!expired && (sharePreparedMessage || openPrivateInlineQuery) && <button type="button" disabled={busy} onClick={send}>{busy ? 'Подожди…' : 'Отправить приглашение'}</button>}
      </>}
    </section>
  </main>
}
