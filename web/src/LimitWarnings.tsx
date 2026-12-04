import { locale, t } from './i18n.ts'
import { useEffect, useState } from 'react'
import { api } from './api'
import { formatMoney } from './format'
import { capitalize, chartDay } from './date'
import { onTelegramActivated } from './telegram'
import type { CategoryLimitStatuses } from './types'

export function LimitWarnings({ revision }: { revision: number }) {
  const [state, setState] = useState<{ revision: number; value: CategoryLimitStatuses }>()
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    let active = true
    let controller: AbortController | undefined
    const load = () => {
      if (document.visibilityState !== 'visible') return
      controller?.abort()
      const current = new AbortController()
      controller = current
      setError('')
      api.limitStatuses(current.signal)
        .then(value => { if (active && !current.signal.aborted) setState({ revision, value }) })
        .catch(() => { if (active && !current.signal.aborted) setError(t('Не удалось проверить личные лимиты.')) })
    }
    load()
    document.addEventListener('visibilitychange', load)
    const stopTelegram = onTelegramActivated(load)
    return () => {
      active = false
      controller?.abort()
      document.removeEventListener('visibilitychange', load)
      stopTelegram?.()
    }
  }, [revision, retry])
  const statuses = state?.revision === revision ? state.value : undefined
  const warnings = statuses?.items.filter(item => item.limit > 0 && item.level >= 80) ?? []
  if (!warnings.length && !error) return null
  return <section className="limit-warnings" aria-label={t('Предупреждения о личных лимитах')}>
    {error && <p className="hint">{error} <button className="text" onClick={() => setRetry(value => value + 1)}>{t('Повторить')}</button></p>}
    {!!warnings.length && <>
      <h2>{t('Мои лимиты')} · {chartDay(statuses!.month).toLocaleDateString(locale(), { month: 'long', year: 'numeric' })}</h2>
      {warnings.map(item => <div key={item.category} className={`limit-warning${item.level >= 100 ? ' exhausted' : ''}`} role="status">
        <strong>{capitalize(t(item.category))} · {item.level >= 100 ? t('лимит исчерпан') : t('осталось не больше 20%')}</strong>
        <span>{t('Потрачено')} {formatMoney(item.spent, item.currency)} {t('из')} {formatMoney(item.limit, item.currency)}{Boolean(item.currency && item.currency !== 'RUB' && item.spent_rub > 0) && ` (≈ ${formatMoney(item.spent_rub)})`}.</span>
        <span>{item.remaining < 0 ? t('Превышение {amount}.', { amount: formatMoney(-item.remaining, item.currency) }) : t('Осталось {amount}.', { amount: formatMoney(item.remaining, item.currency) })}</span>
      </div>)}
    </>}
  </section>
}
