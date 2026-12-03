import { t } from './i18n.ts'
import { useEffect, useState, type FormEvent } from 'react'
import { api } from './api'
import { useRequestGuard } from './useRequestGuard'

export function OpeningBalances({ userID, today, onSaved, onError }: EditorProps) {
  const [open, setOpen] = useState(false)
  return <details className="capital-secondary account-opening" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{t('Стартовые накопления')}</summary>
    {open && <OpeningEditor userID={userID} today={today} onSaved={onSaved} onError={onError} />}
  </details>
}

type EditorProps = {
  userID: string
  today: string
  onSaved: () => void
  onError: (message: string) => void
}

function OpeningEditor({ userID, today, onSaved, onError }: EditorProps) {
  const [form, setForm] = useState({ cash: '', started_at: today })
  const [ready, setReady] = useState(false)
  const [saving, setSaving] = useState(false)
  const beginRequest = useRequestGuard(userID)

  useEffect(() => {
    const current = beginRequest()
    setReady(false)
    api.openings(userID)
      .then(response => {
        if (!current()) return
        const own = response.items[0]
        if (userID && own) setForm({ cash: own.cash ? String(own.cash) : '', started_at: own.started_at })
        setReady(true)
      })
      .catch((cause: Error) => { if (current()) onError(cause.message) })
  }, [beginRequest])

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!ready || saving) return
    const current = beginRequest()
    setSaving(true)
    api.setOpening(Number(userID), { cash: form.cash.trim() || '0', started_at: form.started_at })
      .then(() => { if (current()) onSaved() })
      .catch((cause: Error) => { if (current()) onError(cause.message) })
      .finally(() => { if (current()) setSaving(false) })
  }

  return (
    <section className="opening">
      <form className="filters" onSubmit={submit}>
        <label>
          {t('Деньги на руках к началу учёта')}
          <input inputMode="decimal" placeholder="1000000" disabled={!ready || saving} value={form.cash} onChange={event => setForm({ ...form, cash: event.target.value })} />
        </label>
        <label>
          {t('Начало учёта')}
          <input type="date" required max={today} disabled={!ready || saving} value={form.started_at} onChange={event => setForm({ ...form, started_at: event.target.value })} />
        </label>
        <div className="actions push">
          <button type="submit" disabled={!ready || saving}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
        </div>
      </form>
      <details className="capital-secondary opening-help">
        <summary>{t('Как учитываются стартовые деньги')}</summary>
        <p className="hint">
          {t('Деньги на картах и наличные, которые были к началу учёта, — они не считаются доходом месяца. Если часть из них лежит на отдельном счёте (например, в лари), добавь его в разделе «Счета»: остаток перенесётся с основного счёта и не задвоится. Вклады и крипту, которые уже были, добавь как обычно, но с их настоящей датой до начала учёта: тогда они войдут в капитал, но не будут вычитаться из денег на руках и не попадут во «вложено» за месяц.')}
        </p>
      </details>
    </section>
  )
}
