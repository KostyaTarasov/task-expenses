import assert from 'node:assert/strict'
import { test } from 'node:test'
import { groupByPerson, personNetText, summaryTotals } from '../src/debtGroups.ts'

const debt = (id, fields) => ({
  user_id: 1, id, direction: 'owed_to_me', counterparty: 'Roman', currency: 'RUB', amount: 100, repaid: 0,
  remaining: 100, remaining_rub: 100, lent_at: '2026-10-01', due_at: null, status: 'confirmed', ...fields,
})

test('groupByPerson merges debts with one person and sorts overdue people first', () => {
  const people = groupByPerson([
    debt(1, { counterparty: 'Рома', account: 'Roman', remaining_rub: 0.1 }),
    debt(2, { counterparty: 'roman ', direction: 'i_owe', remaining_rub: 0.2 }),
    debt(3, { counterparty: 'Maksim', remaining_rub: 10, due_at: '2026-10-02' }),
    debt(4, { counterparty: 'Roman', remaining: 0, remaining_rub: 0, lent_at: '2026-10-05' }),
    debt(5, { counterparty: 'Roman', remaining_rub: null, currency: 'GEL' }),
  ], '2026-11-03')
  assert.deepEqual(people.map(person => person.name), ['Maksim', 'Roman'])
  const roman = people[1]
  assert.deepEqual(roman.debts.map(item => item.id), [1, 2, 5, 4])
  assert.equal(roman.owed, 10)
  assert.equal(roman.owe, 20)
  assert.equal(roman.net, -10)
  assert.equal(roman.unknown, true)
  assert.equal(people[0].overdue, 1)
})

test('summary totals offset counterpart debts before summing', () => {
  const people = groupByPerson([
    debt(1, { counterparty: 'Максим', currency: 'GEL', remaining: 32, remaining_rub: 1014.85 }),
    debt(2, { counterparty: 'Максим', direction: 'i_owe', currency: 'GEL', remaining: 12, remaining_rub: 380.57 }),
    debt(3, { counterparty: 'Имран', currency: 'GEL', remaining: 8, remaining_rub: 258.85 }),
  ], '2026-11-03')
  assert.deepEqual(summaryTotals(people), { owed: 893.13, owe: 0 })
})

test('summary totals keep the direction of each netted pair', () => {
  const people = groupByPerson([
    debt(1, { counterparty: 'Вася', remaining_rub: 100 }),
    debt(2, { counterparty: 'Петя', direction: 'i_owe', remaining_rub: 250 }),
  ], '2026-11-03')
  assert.deepEqual(summaryTotals(people), { owed: 100, owe: 250 })
})

test('a debt without an exchange rate is not shown as a zero balance', () => {
  const [person] = groupByPerson([debt(1, { currency: 'GEL', remaining_rub: null })], '2026-11-03')
  assert.equal(personNetText(person, String), 'нет курса')
})

test('anonymized debts do not group different people under the same label', () => {
  const people = groupByPerson([
    debt(1, { counterparty: 'Удалённый аккаунт', anonymized: true }),
    debt(2, { counterparty: 'Удалённый аккаунт', anonymized: true, direction: 'i_owe' }),
  ], '2026-11-03')
  assert.deepEqual(people.map(person => person.debts.map(item => item.id)), [[1], [2]])
})

test('a known zero balance remains zero', () => {
  const [person] = groupByPerson([debt(1, { remaining: 0, remaining_rub: 0 })], '2026-11-03')
  assert.equal(personNetText(person, String), '0 ₽')
})
