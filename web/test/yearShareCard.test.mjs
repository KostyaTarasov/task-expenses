import { test } from 'node:test'
import assert from 'node:assert/strict'
import { buildShareablePeriodCard } from '../src/yearShareCard.ts'

const sampleReport = {
  currency: 'RUB',
  year: 2026,
  income: 300000,
  expense: 200000,
  saved: 100000,
  incomes: [{ category: 'зарплата и премии', amount: 300000 }],
  expenses: [
    { category: 'продукты', amount: 90000 },
    { category: 'кафе и рестораны', amount: 60000 },
    { category: 'транспорт', amount: 30000 },
    { category: 'развлечения', amount: 20000 },
  ],
  months: [
    { month: '2026-09-01', income: 100000, expense: 50000, saved: 50000, incomes: [], expenses: [] },
    { month: '2026-10-01', income: 100000, expense: 60000, saved: 40000, incomes: [], expenses: [] },
    { month: '2026-11-01', income: 100000, expense: 90000, saved: 10000, incomes: [], expenses: [] },
    { month: '2026-12-01', income: 0, expense: 0, saved: 0, incomes: [], expenses: [] },
  ],
}

test('shareable period card hides money amounts by default and keeps only shares', () => {
  const card = buildShareablePeriodCard(sampleReport, '2026-11-15', {
    hideAmounts: true,
    includeCategories: true,
    includeSavingsRate: true,
    includePeakMonth: true,
  })
  assert.equal(card.isNewcomer, false)
  assert.equal(card.activeMonthsCount, 3)
  assert.equal(card.title, 'Итоги 2026 года')
  assert.equal(card.subtitle, '3 месяца учёта · без личных сумм')
  assert.deepEqual(card.lines, [
    'Отложено 33% дохода',
    'Самый затратный месяц — ноябрь (45% трат периода)',
  ])
  assert.deepEqual(card.categories.map(item => item.label), [
    'продукты — 45%',
    'кафе и рестораны — 30%',
    'транспорт — 15%',
  ])
  assert.equal(/300|200|100|90|60|₽/.test(card.text), false)
})

test('shareable period card includes formatted money amounts when hideAmounts is false', () => {
  const card = buildShareablePeriodCard(sampleReport, '2026-11-15', {
    hideAmounts: false,
    includeCategories: true,
    includeSavingsRate: false,
    includePeakMonth: true,
  })
  assert.equal(card.subtitle, '3 месяца учёта · RUB')
  assert.equal(card.lines.length, 4)
  assert.match(card.lines[0], /^Получено: /)
  assert.match(card.lines[1], /^Потрачено: /)
  assert.match(card.lines[2], /^Накоплено: \+/)
  assert.match(card.lines[3], /^Самый затратный месяц — ноябрь \(/)
  assert.equal(card.categories.length, 3)
  assert.match(card.categories[0].label, /^продукты — 45% \(/)
})

test('newcomer with a single active month gets first-summary title without fake peak month comparison', () => {
  const newcomerReport = {
    ...sampleReport,
    months: [
      { month: '2026-11-01', income: 100000, expense: 40000, saved: 60000, incomes: [], expenses: [] },
    ],
  }
  const card = buildShareablePeriodCard(newcomerReport, '2026-11-15', {
    hideAmounts: true,
    includeCategories: false,
    includeSavingsRate: true,
    includePeakMonth: true,
  })
  assert.equal(card.isNewcomer, true)
  assert.equal(card.activeMonthsCount, 1)
  assert.equal(card.title, 'Первые итоги · ноябрь')
  assert.equal(card.subtitle, '1 месяц учёта · без личных сумм')
  assert.deepEqual(card.lines, ['Отложено 33% дохода'])
  assert.deepEqual(card.categories, [])
})
