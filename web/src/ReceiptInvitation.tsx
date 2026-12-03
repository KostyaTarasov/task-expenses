import { t } from './i18n.ts'
import { useRef, useState } from 'react'
import { api, HttpError } from './api'
import { closeTelegramApp, openPrivateInlineQuery, sharePreparedMessage, telegramClient } from './telegram'

export function ReceiptInvitation({ query, initData }: { query: string; initData: string }) {
  const running = useRef(false)
  const authenticated = useRef(false)
  const [busy, setBusy] = useState(false)
  const [outcome, setOutcome] = useState<'sent' | 'legacy'>()
  const [expired, setExpired] = useState(false)
  const [error, setError] = useState('')

  const send = async () => {
    if (running.current || outcome) return
    running.current = true
    setBusy(true)
    setError('')
    try {
      if (!sharePreparedMessage && openPrivateInlineQuery(query)) return
      if (!authenticated.current) {
        await api.webAppLogin(initData, telegramClient)
        authenticated.current = true
      }
      if (sharePreparedMessage) {
        const id = await api.prepareReceiptInvitation(query)
        if (!id) throw new Error(t('Не удалось подготовить приглашение'))
        if (!await sharePreparedMessage(id)) return
        setOutcome('sent')
      } else {
        await api.prepareReceiptInvitation(query, true)
        setOutcome('legacy')
      }
      closeTelegramApp?.()
    } catch (cause) {
      const unavailable = cause instanceof HttpError && (cause.status === 404 || cause.status === 401)
      setExpired(unavailable)
      setError(unavailable ? t('Открой приглашение заново из чата с ботом.') : t('Не удалось подготовить приглашение. Попробуй ещё раз.'))
    } finally {
      running.current = false
      setBusy(false)
    }
  }

  return <main className="app-shell">
    <section className="section-title receipt-editor">
      <h1>{t('Приглашение в чек')}</h1>
      {outcome ? <p role="status">{outcome === 'sent' ? t('Приглашение отправлено') : t('Кнопка пересылки в чате с ботом')}</p> : <>
        {!sharePreparedMessage && <p className="hint">{t('В личном чате нажми на карточку над полем ввода.')}</p>}
        {error && <p className="error" role="alert">{error}</p>}
        {!expired && <button type="button" disabled={busy} onClick={send}>{busy ? t('Подожди…') : t('Отправить приглашение')}</button>}
      </>}
    </section>
  </main>
}
