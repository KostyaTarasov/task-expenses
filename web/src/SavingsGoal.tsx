import { t } from './i18n.ts'
import { useRef, useState, type FormEvent } from 'react'
import { api } from './api'
import { accountLabel, formatMoney } from './format'
import { ModalHeading } from './ModalHeading'
import { useModalFocus } from './useModalFocus'
import type { AccountBalance } from './types'

type Props = { accounts: AccountBalance[]; onSaved: () => void }

export function SavingsGoal({ accounts, onSaved }: Props) {
  const [editing, setEditing] = useState(false)
  const goal = accounts.find(account => account.savings_target != null)
  const target = goal?.savings_target
  if (!accounts.length) return null

  return (
    <section className="capital-secondary savings-goal" aria-labelledby="savings-goal-title">
      <div className="savings-goal-heading">
        <h3 id="savings-goal-title">{t('Цель накопления')}</h3>
        <button className="text" type="button" onClick={() => setEditing(true)}>{goal ? t('Настроить цель') : t('Поставить цель')}</button>
      </div>
      {goal && target != null && (
        <>
          <p>{goal.name} · <strong>{formatMoney(goal.balance, goal.currency)}</strong> {t('из')} {formatMoney(target, goal.currency)}</p>
          <progress aria-label={t('Прогресс накопления')} max={target} value={Math.max(0, Math.min(goal.balance, target))} />
          {goal.balance >= target && <p className="profit">{t('Цель достигнута')}</p>}
        </>
      )}
      {editing && <GoalForm accounts={accounts} goal={goal} onClose={() => setEditing(false)} onSaved={() => { setEditing(false); onSaved() }} />}
    </section>
  )
}

function GoalForm({ accounts, goal, onClose, onSaved }: Props & { goal?: AccountBalance; onClose: () => void }) {
  const dialog = useModalFocus(true, onClose)
  const [accountID, setAccountID] = useState(goal?.id ?? accounts[0].id)
  const [target, setTarget] = useState(goal?.savings_target?.toFixed(2) ?? '')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const inFlight = useRef(false)
  const account = accounts.find(item => item.id === accountID)

  const save = async (action: () => Promise<void>) => {
    if (inFlight.current) return
    if (document.activeElement instanceof HTMLElement && document.activeElement.closest('.modal')) document.activeElement.blur()
    inFlight.current = true
    setSaving(true)
    setError('')
    try {
      await action()
      onSaved()
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      inFlight.current = false
      setSaving(false)
    }
  }

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (account) void save(() => api.setSavingsGoal(account.id, target.trim()))
  }

  return (
    <div className="overlay">
      <form className="modal" role="dialog" aria-modal="true" aria-label={t('Цель накопления')} {...dialog} onSubmit={submit}>
        <ModalHeading title={t('Цель накопления')} onClose={onClose} />
        <label>
          {t('Счёт для накоплений')}
          <select value={accountID} disabled={saving} onChange={event => { setAccountID(Number(event.target.value)); setTarget('') }}>
            {accounts.map(item => <option key={item.id} value={item.id}>{accountLabel(item)}</option>)}
          </select>
        </label>
        <label>
          {t('Целевая сумма')}{account && `, ${account.currency}`}
          <input required inputMode="decimal" value={target} disabled={saving} onChange={event => setTarget(event.target.value)} />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="actions">
          {goal && <button className="text danger" type="button" disabled={saving} onClick={() => void save(api.removeSavingsGoal)}>{t('Убрать цель')}</button>}
          <button type="submit" disabled={saving || !account}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
        </div>
      </form>
    </div>
  )
}
