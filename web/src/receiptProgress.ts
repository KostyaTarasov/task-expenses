import type { SharedReceiptView } from './types'
import { t } from './i18n.ts'

export function receiptProgress(view: SharedReceiptView) {
  const guests = view.participants.filter(person => person.slot !== 0)
  const answered = guests.filter(person => person.status === 'submitted' || person.status === 'declined').length
  const complete = view.state === 'committed'
  const unfinished = view.state === 'collecting' || view.state === 'expired'
  const ready = view.state === 'review' || unfinished && (guests.length > 0 || view.state === 'expired') && answered === guests.length
  const title = complete ? t('Расчёт завершён') : view.state === 'setup' ? t('Чек готовится к отправке') : view.state === 'expired' ? t('Приём ответов закрыт') : ready ? t('Ответы собраны, расчёт ещё не завершён') : t('Сбор долей открыт')
  const canFinishWithoutPending = view.owner && unfinished && answered < guests.length
  return { answered, total: guests.length, complete, canFinish: view.owner && ready, canFinishWithoutPending, title }
}

export function participantStatus(person: SharedReceiptView['participants'][number], { owner, state, self_slot }: SharedReceiptView) {
  if (person.slot === 0) return t('Плательщик')
  if (person.status === 'declined') return t('Отказался')
  if (person.status === 'submitted') return state === 'committed' ? t('Доля зафиксирована') : t('Доля учтена')
  if (!owner) return state === 'collecting' && person.slot === self_slot ? t('Нужно ответить') : t('Без ответа')
  if (person.invitation_delivery === 'sent') return state === 'collecting' ? t('Ждём ответа') : t('Без ответа')
  if (person.invitation_delivery === 'failed') return t('Не удалось доставить приглашение')
  return person.notified ? t('Доставка не подтверждена') : t('Приглашение не отправлено')
}
