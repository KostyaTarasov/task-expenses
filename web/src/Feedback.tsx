import { t } from './i18n.ts'
import { useEffect, useState } from 'react'
import { api, HttpError } from './api'
import type { Feedback as FeedbackEntry } from './types'

const pageSize = 20
type Status = '' | 'new' | 'reviewed'

function displayDate(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? t('Дата неизвестна') : date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

function Screenshot({ feedbackID, imageID, number }: { feedbackID: number; imageID: number; number: number }) {
  const [failed, setFailed] = useState(false)
  const [source, setSource] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    let url = ''
    api.feedbackImage(feedbackID, imageID, controller.signal).then(blob => {
      if (controller.signal.aborted) return
      url = URL.createObjectURL(blob)
      setSource(url)
    }).catch(() => {
      if (!controller.signal.aborted) setFailed(true)
    })
    return () => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [feedbackID, imageID])
  return (
    <figure className="feedback-screenshot">
      {failed ? (
        <p className="error">{t('Не удалось загрузить скриншот. Закрой и снова открой вложения, чтобы повторить.')}</p>
      ) : source && (
        <a href={source} target="_blank" rel="noreferrer">
          <img src={source} loading="lazy" alt={t('Скриншот {n}', { n: number })} onError={() => setFailed(true)} />
        </a>
      )}
      <figcaption>{t('Скриншот {n}', { n: number })}{!failed && source && t(' · Нажми, чтобы открыть полностью')}</figcaption>
    </figure>
  )
}

function FeedbackCard({ item, saving, onStatus }: { item: FeedbackEntry; saving: boolean; onStatus: (item: FeedbackEntry) => void }) {
  const [imagesOpen, setImagesOpen] = useState(false)
  const attachments = item.attachments ?? []
  return (
    <article className="feedback-card">
      <div className="feedback-card-heading">
        <div>
          <h3>{item.user_name || t('Без имени')}</h3>
          <span className="hint">Telegram ID: {item.user_id} · <time dateTime={item.created_at}>{displayDate(item.created_at)}</time></span>
        </div>
        <span className={`feedback-status ${item.status === 'new' ? 'is-new' : ''}`}>
          {item.status === 'new' ? t('Новое') : t('Просмотрено')}
        </span>
      </div>
      <p className="feedback-text">{item.text}</p>
      <div className="feedback-card-actions">
        {attachments.length > 0 && (
          <button className="text" onClick={() => setImagesOpen(open => !open)} aria-expanded={imagesOpen}>
            {imagesOpen ? t('Скрыть скриншоты') : t('Показать скриншоты ({n})', { n: attachments.length })}
          </button>
        )}
        <button className="text" onClick={() => onStatus(item)} disabled={saving}>
          {saving ? t('Сохраняю…') : item.status === 'new' ? t('Отметить просмотренным') : t('Вернуть в новые')}
        </button>
      </div>
      {imagesOpen && (
        <div className="feedback-screenshots">
          {attachments.map((attachment, index) => (
            <Screenshot key={attachment.id} feedbackID={item.id} imageID={attachment.id} number={index + 1} />
          ))}
        </div>
      )}
    </article>
  )
}

export function Feedback({ onChange }: { onChange?: () => void }) {
  const [status, setStatus] = useState<Status>('new')
  const [page, setPage] = useState(0)
  const [revision, setRevision] = useState(0)
  const [items, setItems] = useState<FeedbackEntry[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [actionError, setActionError] = useState('')
  const [savingIDs, setSavingIDs] = useState<Set<number>>(() => new Set())
  const [needLogin, setNeedLogin] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    api.feedback(status, pageSize, page * pageSize, controller.signal)
      .then(response => {
        if (controller.signal.aborted) return
        if (page > 0 && page * pageSize >= response.total_count) {
          setPage(Math.max(0, Math.ceil(response.total_count / pageSize) - 1))
          return
        }
        setItems(response.items)
        setTotal(response.total_count)
      })
      .catch((cause: Error) => {
        if (controller.signal.aborted) return
        if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
        setError(cause.message)
      })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [status, page, revision])

  const updateStatus = async (item: FeedbackEntry) => {
    if (savingIDs.has(item.id)) return
    setSavingIDs(current => new Set(current).add(item.id))
    setActionError('')
    try {
      await api.updateFeedback(item.id, item.status === 'new' ? 'reviewed' : 'new')
      setRevision(current => current + 1)
      onChange?.()
    } catch (cause) {
      if (cause instanceof HttpError && cause.status === 401) setNeedLogin(true)
      setActionError(cause instanceof Error ? cause.message : t('Не удалось изменить статус. Попробуй ещё раз.'))
    } finally {
      setSavingIDs(current => {
        const next = new Set(current)
        next.delete(item.id)
        return next
      })
    }
  }

  if (needLogin) {
    return <section className="section-title"><p className="error">{t('Сессия завершилась.')} <a href="/api/auth/telegram">{t('Открой панель заново из чата с ботом.')}</a></p></section>
  }

  return (
    <section className="feedback-section section-title" aria-busy={loading}>
      <h2>{t('Предложения')}</h2>
      <p className="hint">{t('Идеи и сообщения об ошибках, отправленные в боте через «❔ Помощь» → «💡 Предложения».')}</p>
      <div className="filters feedback-filters">
        <label>{t('Показать')}
          <select value={status} onChange={event => { setStatus(event.target.value as Status); setPage(0); setActionError('') }}>
            <option value="new">{t('Новые')}</option>
            <option value="reviewed">{t('Просмотренные')}</option>
            <option value="">{t('Все')}</option>
          </select>
        </label>
        <button className="push" onClick={() => { setRevision(current => current + 1); onChange?.() }} disabled={loading}>{t('Обновить')}</button>
      </div>
      {actionError && <p className="error" role="alert">{actionError}</p>}
      {error && (
        <div className="error" role="alert">
          {error} <button className="text" onClick={() => { setRevision(current => current + 1); onChange?.() }}>{t('Повторить')}</button>
        </div>
      )}
      <div aria-live="polite">
        {loading && <p className="notice">{t('Загружаю предложения…')}</p>}
        {!loading && !error && items.length === 0 && (
          <p className="notice">{status === 'new' ? t('Новых предложений пока нет.') : status === 'reviewed' ? t('Просмотренных предложений пока нет.') : t('Предложений пока нет.')}</p>
        )}
      </div>
      {!loading && !error && (
        <div className="feedback-list">
          {items.map(item => <FeedbackCard key={item.id} item={item} saving={savingIDs.has(item.id)} onStatus={updateStatus} />)}
        </div>
      )}
      {!error && total > 0 && (
        <footer>
          <span className="hint">{t('Всего:')} {total} · {t('Страница')} {page + 1} {t('из')} {Math.max(1, Math.ceil(total / pageSize))}</span>
          <div>
            <button className="text" disabled={loading || page === 0} onClick={() => setPage(current => current - 1)}>{t('Назад')}</button>
            <button className="text" disabled={loading || (page + 1) * pageSize >= total} onClick={() => setPage(current => current + 1)}>{t('Далее')}</button>
          </div>
        </footer>
      )}
    </section>
  )
}
