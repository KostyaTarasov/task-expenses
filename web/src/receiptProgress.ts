import type { SharedReceiptView } from './types'

export function receiptProgress(view: SharedReceiptView) {
  const guests = view.participants.filter(person => person.slot !== 0)
  const answered = guests.filter(person => person.status === 'submitted' || person.status === 'declined').length
  const complete = view.state === 'committed'
  const unfinished = view.state === 'collecting' || view.state === 'expired'
  const ready = view.state === 'review' || unfinished && (guests.length > 0 || view.state === 'expired') && answered === guests.length
  const title = complete ? 'Расчёт завершён' : view.state === 'setup' ? 'Чек готовится к отправке' : view.state === 'expired' ? 'Приём ответов закрыт' : ready ? 'Ответы собраны, расчёт ещё не завершён' : 'Сбор долей открыт'
  const canFinishWithoutPending = view.owner && unfinished && answered < guests.length
  return { answered, total: guests.length, complete, canFinish: view.owner && ready, canFinishWithoutPending, title }
}

export function participantStatus(person: SharedReceiptView['participants'][number], { owner, state, self_slot }: SharedReceiptView) {
  if (person.slot === 0) return 'Плательщик'
  if (person.status === 'declined') return 'Отказался'
  if (person.status === 'submitted') return state === 'committed' ? 'Доля зафиксирована' : 'Доля учтена'
  if (!owner) return state === 'collecting' && person.slot === self_slot ? 'Нужно ответить' : 'Без ответа'
  if (person.invitation_delivery === 'sent') return state === 'collecting' ? 'Ждём ответа' : 'Без ответа'
  if (person.invitation_delivery === 'failed') return 'Не удалось доставить приглашение'
  return person.notified ? 'Доставка не подтверждена' : 'Приглашение не отправлено'
}
