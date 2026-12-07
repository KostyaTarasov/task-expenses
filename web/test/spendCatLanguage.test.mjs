import {test} from 'node:test'
import assert from 'node:assert/strict'
import {isSpendCatHost, language, setLanguage} from '../src/i18n.ts'

test('SpendCat uses English without changing other domains or matching lookalikes', () => {
  setLanguage('ru', 'spendcat.ward-hub.com')
  assert.equal(language(), 'en')
  assert.ok(isSpendCatHost('SPENDCAT.WARD-HUB.COM'))
  assert.ok(!isSpendCatHost('spendcat.ward-hub.com.example.invalid'))
  setLanguage('ru', 'tratkot.ward-hub.com')
  assert.equal(language(), 'ru')
  setLanguage('en', 'expense-diary.somewell.ru')
  assert.equal(language(), 'en')
  setLanguage('ru', '')
})
