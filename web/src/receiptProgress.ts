import type { SharedReceiptView } from './types'

export function receiptProgress(view: SharedReceiptView) {
  const guests = view.participants.filter(person => person.slot !== 0)
  const answered = guests.filter(person => person.status === 'submitted' || person.status === 'declined').length
  const complete = view.state === 'committed'
  const ready = view.state === 'review' || view.state === 'collecting' && guests.length > 0 && answered === guests.length
  const self = view.participants.find(person => person.slot === view.self_slot)
  const canCreateOwn = !view.owner && (complete || self?.status === 'submitted' || view.mode === 'equal' && view.state !== 'setup')
  const title = complete ? 'Расчёт завершён' : view.state === 'setup' ? 'Чек готовится к отправке' : ready ? 'Ответы собраны, расчёт ещё не завершён' : 'Сбор долей открыт'
  const canFinishWithoutPending = view.owner && view.state === 'collecting' && answered < guests.length
  return { answered, total: guests.length, complete, canFinish: view.owner && ready, canFinishWithoutPending, canCreateOwn, title }
}
