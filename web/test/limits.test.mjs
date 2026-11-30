import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { formatLimitMoney } from '../src/format.ts'
import {
  applyLoadedInputCurrency,
  describeChipLimit,
  initialLimitCurrencyState,
  limitCurrencyOptions,
  submittedLimitCurrency,
} from '../src/limits.ts'

const normalizeSpaces = value => value.replace(/\s+/g, ' ').trim()

test('formatLimitMoney omits zero decimals and preserves non-zero cents', () => {
  assert.equal(normalizeSpaces(formatLimitMoney(25000, 'RUB')), '25 000 ₽')
  assert.equal(normalizeSpaces(formatLimitMoney(1400, 'GEL')), '1 400 GEL')
  assert.equal(normalizeSpaces(formatLimitMoney(1250.5, 'USD')), '1 250,50 $')
  assert.equal(normalizeSpaces(formatLimitMoney(0.4, 'USD')), '0,40 $')
})

test('describeChipLimit keeps limit currency when matching or viewing rubles', () => {
  assert.equal(describeChipLimit(undefined, 'RUB'), null)
  assert.equal(describeChipLimit({ amount: 0, spent: 100, currency: 'GEL' }, 'RUB'), null)

  const sameGel = describeChipLimit({ amount: 1400, spent: 1200, currency: 'GEL' }, 'GEL')
  assert.deepEqual({ ...sameGel, text: normalizeSpaces(sameGel.text) }, {
    text: 'из 1 400 GEL',
    over: false,
  })

  const gelOnRub = describeChipLimit({ amount: 1400, spent: 1200, currency: 'GEL' }, 'RUB')
  assert.deepEqual({ ...gelOnRub, text: normalizeSpaces(gelOnRub.text) }, {
    text: '1 200 GEL из 1 400 GEL',
    over: false,
  })

  const overGelOnRub = describeChipLimit({ amount: 1400, spent: 1610.25, currency: 'GEL' }, 'RUB')
  assert.deepEqual({ ...overGelOnRub, text: normalizeSpaces(overGelOnRub.text) }, {
    text: '1 610,25 GEL из 1 400 GEL',
    over: true,
  })
})

test('limitCurrencyOptions includes account currencies and skips USDT', () => {
  const options = limitCurrencyOptions('GEL', ['GEL', 'RSD', 'USDT', 'bad'])
  assert.equal(options.includes('GEL'), true)
  assert.equal(options.includes('RSD'), true)
  assert.equal(options.includes('USDT'), false)
  assert.equal(options.includes('bad'), false)
  assert.equal(options.filter(code => code === 'GEL').length, 1)
})

test('limit currency state avoids async overwrite and premature RUB fallback', () => {
  const existing = initialLimitCurrencyState(1400, 'GEL', 'USD', true)
  assert.deepEqual(existing, { code: 'GEL', resolved: true, touched: false })
  assert.equal(submittedLimitCurrency('1500', existing), 'GEL')

  const preloaded = initialLimitCurrencyState(0, '', 'GEL', true)
  assert.deepEqual(preloaded, { code: 'GEL', resolved: true, touched: false })
  assert.equal(submittedLimitCurrency('1400', preloaded), 'GEL')

  const pending = initialLimitCurrencyState(0, '', undefined, true)
  assert.equal(pending.resolved, false)
  assert.equal(submittedLimitCurrency('1400', pending), '')

  const loaded = applyLoadedInputCurrency(pending, 'GEL')
  assert.deepEqual(loaded, { code: 'GEL', resolved: true, touched: false })
  assert.equal(submittedLimitCurrency('1400', loaded), 'GEL')

  const userPicked = { code: 'EUR', resolved: true, touched: true }
  const afterLateResponse = applyLoadedInputCurrency(userPicked, 'GEL')
  assert.deepEqual(afterLateResponse, { code: 'EUR', resolved: true, touched: true })
  assert.equal(submittedLimitCurrency('500', afterLateResponse), 'EUR')
  assert.equal(submittedLimitCurrency('0', afterLateResponse), '')
})

test('limit form keeps compact currency select inside modals', () => {
  const css = readFileSync(new URL('../src/style.css', import.meta.url), 'utf8')
  assert.match(css, /\.ops-limit-form\s+select\s*\{[^}]*width:\s*auto\b/)
})

test('первый лимит сразу открывает форму и убирает нижнюю панель', () => {
  const editor = readFileSync(new URL('../src/LimitEditor.tsx', import.meta.url), 'utf8')
  const settings = readFileSync(new URL('../src/LimitSettings.tsx', import.meta.url), 'utf8')
  const css = readFileSync(new URL('../src/navigation.css', import.meta.url), 'utf8')
  assert.match(settings, /Задай первый лимит на категорию трат/)
  assert.match(settings, /autoOpen=\{data\.statuses\.items\.length === 0\}/)
  assert.match(editor, /useState\(autoOpen\)/)
  assert.match(editor, /if \(autoOpen\) start\(\)/)
  assert.doesNotMatch(editor, /autoFocus/)
  assert.doesNotMatch(editor, /formRef/)
  assert.match(editor, /onFocus=\{liftAboveKeyboard\}/)
  assert.match(editor, /onInput=\{liftAboveKeyboard\}/)
  assert.match(editor, /scrollIntoView\(\{ block: 'start' \}\)/)
  assert.doesNotMatch(editor, /onChange=\{event => setValue/)
  assert.match(editor, /defaultValue=\{limit \? String\(limit\) : ''\}/)
  assert.match(css, /\.app-shell:has\(\.ops-limit-form\) \.bottom-nav\s*\{\s*display: none/)
  assert.match(css, /\.ops-limit-form\s*\{[^}]*overflow-anchor:\s*none/)
  assert.match(css, /\.ops-limit-form input\s*\{[^}]*scroll-margin-top:\s*calc\(60px \+ var\(--top-inset\)\)/)
  assert.match(css, /html:has\(\.ops-limit-form input:focus\)\s*\{\s*overflow:\s*hidden/)
})
