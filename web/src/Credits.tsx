import { locale, t } from './i18n.ts'
import { useRequestGuard } from './useRequestGuard'
import { useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { SectionAddButton } from './SectionAddButton'
import { NavigationIcon } from './BottomNavigation'
import { WorkspaceSection } from './WorkspaceSections'
import { api } from './api'
import { formatMoney } from './format'
import { chartDay, daysBetween, relativeDay } from './date'
import type { CreditResponse, User } from './types'

type Props = { users: User[]; today: string; localToday: string; userID: string; open: boolean; onToggle: (id: 'credits') => void; amount: ReactNode; onLoaded?: (items: CreditResponse[]) => void; onFailed?: () => void }
type CreditForm = { user_id: string; name: string; amount: string; due_day: string }

const blankForm = (userID: string): CreditForm => ({ user_id: userID, name: '', amount: '', due_day: '' })

export function Credits({ users, today, localToday, userID, open, onToggle, amount, onLoaded, onFailed }: Props) {
  const [items, setItems] = useState<CreditResponse[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [modalOpen, setModalOpen] = useState(false)
  const dialog = useModalFocus(modalOpen, () => setModalOpen(false))
  const [editing, setEditing] = useState<CreditResponse | null>(null)
  const [form, setForm] = useState<CreditForm>(() => blankForm(''))
  const [saving, setSaving] = useState(false)

  const beginRequest = useRequestGuard(userID)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    api.credits(userID)
      .then(response => { if (current()) { setItems(response.items); onLoaded?.(response.items) } })
      .catch((cause: Error) => { if (current()) { setError(cause.message); onFailed?.() } })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(load, [userID, today])

  const openCreate = () => {
    setEditing(null)
    setForm(blankForm(userID || String(users[0]?.telegram_id ?? '')))
    setModalOpen(true)
  }

  const openEdit = (credit: CreditResponse) => {
    setEditing(credit)
    setForm({
      user_id: String(credit.user_id),
      name: credit.name,
      amount: credit.amount.toFixed(2),
      due_day: String(credit.due_day),
    })
    setModalOpen(true)
  }

  const save = (event: FormEvent) => {
    event.preventDefault()
    const amount = form.amount.trim().replace(',', '.')
    const dueDay = Number(form.due_day)
    const owner = Number(form.user_id)
    if (!Number.isFinite(Number(amount)) || Number(amount) <= 0 || !Number.isInteger(dueDay) || dueDay < 1 || dueDay > 31) {
      setError(t('Укажи положительную сумму и день платежа от 1 до 31.'))
      return
    }
    setSaving(true)
    setError('')
    const request = editing
      ? api.updateCredit(editing.id, owner, { name: form.name, amount, due_day: dueDay })
      : api.createCredit({ user_id: owner, name: form.name, amount, due_day: dueDay })
    request
      .then(() => {
        setEditing(null)
        setModalOpen(false)
        if (!open) onToggle('credits')
        load()
      })
      .catch((cause: Error) => setError(cause.message))
      .finally(() => setSaving(false))
  }

  const toggle = (credit: CreditResponse) => {
    api.updateCredit(credit.id, credit.user_id, { active: !credit.active })
      .then(load)
      .catch((cause: Error) => setError(cause.message))
  }

  return (
    <>
      <WorkspaceSection group="settlement" id="credits" title={t('Кредиты')} description={t('Графики платежей и напоминания')} icon={<NavigationIcon name="credits" />} amount={amount} open={open} onToggle={onToggle} headerAction={<SectionAddButton label={t('Добавить кредит')} onClick={openCreate} disabled={!users.length} />}>
        <p className="hint">{t('Чтобы отметить платёж, открой /credits в Telegram и нажми «Оплатил». Расход запишется за дату по графику. Напоминания включаются через /digest и приходят после 10:00 в день платежа.')}</p>
        {error && <p className="error">{error}</p>}
        {loading && !items.length ? <p>{t('Загрузка…')}</p> : !items.length ? (
          <p className="empty">{t('Графиков пока нет. Добавь кредит, чтобы отмечать ежемесячные платежи.')}</p>
        ) : (
          <div className="table-wrap">
            <table className="compact wrap">
              <tbody>
                {items.map(item => (
                  <tr key={`${item.user_id}-${item.id}`}>
                    <td>
                      <strong>{item.name}</strong>
                      <small className={`sub${item.active && daysBetween(localToday, item.next_due_at) <= 7 ? ' due' : ''}`}>
                        {item.active ? t('Следующий платёж {date} · {rel}', { date: chartDay(item.next_due_at).toLocaleDateString(locale()), rel: relativeDay(item.next_due_at, localToday) }) : t('до {n}-го числа каждого месяца', { n: item.due_day })}
                      </small>
                      <div className="card-actions">
                        <button className="text" onClick={() => openEdit(item)}>{t('Изменить')}</button>
                        <button className="text" onClick={() => toggle(item)}>{item.active ? t('Пауза') : t('Возобновить')}</button>
                      </div>
                    </td>
                    <td className="num">
                      <strong>{formatMoney(item.amount)}</strong>
                      {!item.active && <small className="sub">{t('на паузе')}</small>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </WorkspaceSection>
      {modalOpen ? (
        <div className="overlay" onMouseDown={event => {
          if (event.target === event.currentTarget) setModalOpen(false)
        }}>
          <form className="modal" role="dialog" aria-modal="true" aria-label={editing ? t('Изменить график кредита') : t('Новый график кредита')} {...dialog} onSubmit={save}>
            <ModalHeading title={editing ? t('Изменить график кредита') : t('Новый график кредита')} onClose={() => setModalOpen(false)} />
            <label>
              {t('Название')}
              <input required maxLength={80} data-modal-focus value={form.name} onChange={event => setForm({ ...form, name: event.target.value })} placeholder={t('Ипотека')} />
            </label>
            <label>
              {t('Ежемесячный платёж, ₽')}
              <input required type="number" min="0.01" step="0.01" value={form.amount} onChange={event => setForm({ ...form, amount: event.target.value })} placeholder="35000" />
            </label>
            <label>
              {t('Платить до числа месяца')}
              <input required type="number" min="1" max="31" step="1" value={form.due_day} onChange={event => setForm({ ...form, due_day: event.target.value })} placeholder="15" />
            </label>
            <p className="hint">{t('Если такого числа в месяце нет, срок платежа сдвинется на последний день месяца.')}</p>
            <div className="actions">
              <button type="submit" disabled={saving}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
            </div>
          </form>
        </div>
      ) : null}
    </>
  )
}
