import { test } from 'node:test'
import assert from 'node:assert/strict'
import { setLanguage, t } from '../src/i18n.ts'

test('operations titles are translated in English', () => {
  setLanguage('en')
  assert.equal(t('Расходы'), 'Expenses')
  assert.equal(t('Доходы'), 'Incomes')
  assert.equal(t('расход'), 'expense')
  assert.equal(t('доход'), 'income')
})

test('known categories are translated in English, unknown pass through', () => {
  setLanguage('en')
  assert.equal(t('продукты'), 'Groceries')
  assert.equal(t('жильё и ЖКХ'), 'Housing & utilities')
  assert.equal(t('корректировка остатка'), 'Balance correction')
  assert.equal(t('зарплата и премии'), 'Salary & bonuses')
  assert.equal(t('проценты по вкладам'), 'Deposit interest')
  assert.equal(t('мой свой комментарий'), 'мой свой комментарий')
})

test('Russian stays the source language', () => {
  setLanguage('ru')
  assert.equal(t('Расходы'), 'Расходы')
  assert.equal(t('продукты'), 'продукты')
})
