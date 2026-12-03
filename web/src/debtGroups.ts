import { t } from './i18n.ts'
import type { Debt } from './types'

export type Person = {
  key: string
  userID: number
  name: string
  debts: (Debt & { user_id: number })[]
  owed: number
  owe: number
  net: number
  unknown: boolean
  overdue: number
  nextDue: string
}

export function groupByPerson(items: (Debt & { user_id: number })[], today: string): Person[] {
  const groups = new Map<string, Person>()
  for (const debt of items) {
    const name = debt.account || debt.counterparty
    const key = debt.anonymized
      ? `debt:${debt.user_id}:${debt.id}`
      : `${debt.user_id}:${name.trim().toLowerCase().split(/\s+/).join(' ')}`
    let person = groups.get(key)
    if (!person) {
      person = { key, userID: debt.user_id, name, debts: [], owed: 0, owe: 0, net: 0, unknown: false, overdue: 0, nextDue: '' }
      groups.set(key, person)
    }
    person.debts.push(debt)
    if (debt.remaining === 0) continue
    if (debt.remaining_rub == null) person.unknown = true
    else if (debt.direction === 'owed_to_me') person.owed += Math.round(debt.remaining_rub * 100)
    else person.owe += Math.round(debt.remaining_rub * 100)
    if (overdue(debt, today)) person.overdue++
    else if (debt.due_at && (!person.nextDue || debt.due_at < person.nextDue)) person.nextDue = debt.due_at
  }
  const people = [...groups.values()]
  for (const person of people) {
    person.net = person.owed - person.owe
    person.debts.sort((a, b) =>
      Number(a.remaining === 0) - Number(b.remaining === 0)
      || Number(overdue(b, today)) - Number(overdue(a, today))
      || (a.due_at ?? '9999').localeCompare(b.due_at ?? '9999')
      || b.lent_at.localeCompare(a.lent_at))
  }
  return people.sort((a, b) =>
    Number(b.overdue > 0) - Number(a.overdue > 0)
    || Math.abs(b.net) - Math.abs(a.net)
    || a.name.localeCompare(b.name, 'ru'))
}

export function overdue(debt: Debt, today: string) {
  return debt.due_at !== null && debt.remaining > 0 && debt.due_at < today
}

export function personNetText(person: Person, format: (value: number) => string) {
  if (person.net === 0) return person.unknown ? t('нет курса') : '0 ₽'
  return format(Math.abs(person.net) / 100)
}

export function summaryTotals(people: Person[]) {
  let owed = 0
  let owe = 0
  for (const person of people) {
    if (person.net > 0) owed += person.net
    else owe -= person.net
  }
  return { owed: owed / 100, owe: owe / 100 }
}
