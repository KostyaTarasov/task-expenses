import { t } from './i18n.ts'
import { daysBetween } from './date.ts'
import type { Deposit } from './types'

export type UpcomingDepositEvent = { deposit: Deposit; kind: 'maturity' | 'payout'; date: string; days: number }

export function depositRubles(deposits: Pick<Deposit, 'value_rub'>[]): number | undefined {
  return deposits.every(deposit => deposit.value_rub !== null)
    ? deposits.reduce((sum, deposit) => sum + (deposit.value_rub ?? 0), 0)
    : undefined
}

export function upcomingDepositEvents(deposits: Deposit[], today: string): UpcomingDepositEvent[] {
  const events: UpcomingDepositEvent[] = []
  for (const deposit of deposits) {
    if (deposit.closed_at) continue
    if (deposit.maturity_at) {
      const days = daysBetween(today, deposit.maturity_at)
      if (days <= 7) events.push({ deposit, kind: 'maturity', date: deposit.maturity_at, days })
    }
    if (deposit.payout !== 'daily' && deposit.next_payout_at && !deposit.matured && deposit.next_payout_at !== deposit.maturity_at) {
      const days = daysBetween(today, deposit.next_payout_at)
      if (days >= 0 && days <= 7) events.push({ deposit, kind: 'payout', date: deposit.next_payout_at, days })
    }
  }
  const priority = (event: UpcomingDepositEvent) => event.kind === 'maturity' && event.days >= 0 && event.days <= 1 ? 0 : event.days < 0 ? 1 : event.days <= 1 ? 2 : 3
  return events.sort((a, b) => priority(a) - priority(b) || a.date.localeCompare(b.date) || Number(a.kind === 'payout') - Number(b.kind === 'payout') || a.deposit.id - b.deposit.id)
}

export function depositEventTitle(event: UpcomingDepositEvent) {
  const action = event.kind === 'maturity' ? t('заканчивается вклад') : t('выплата процентов')
  if (event.days < 0) return t('Срок вклада закончился — что сделал банк?')
  if (event.days === 0) return `${t('Сегодня')} ${action}`
  if (event.days === 1) return `${t('Завтра')} ${action}`
  return `${t('Через {n} дн.', { n: event.days })} ${action}`
}
