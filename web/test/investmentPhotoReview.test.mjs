import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const review = readFileSync(new URL('../src/InvestmentPhotoReview.tsx', import.meta.url), 'utf8')

test('a required account starts with a hint and save reveals the field error without posting', () => {
  assert.match(review, /draft\.accounts\.length > 1 && fields\?\.account_id === undefined/)
  assert.match(review, /if \(needsAccount\) \{\s*revealAccount\(\)\s*return/)
  assert.match(review, /disabled=\{busy\} onClick=\{event => \{\s*if \(!needsAccount\) return\s*event\.preventDefault\(\)\s*revealAccount\(\)/)
  assert.match(review, /onInvalid=\{event => \{ event\.preventDefault\(\); revealAccount\(\) \}\}/)
  assert.match(review, /aria-describedby=\{needsAccount \? accountHint : undefined\} aria-invalid=\{accountError \|\| undefined\}/)
  assert.match(review, /needsAccount && <p id=\{accountHint\} className=\{accountError \? 'error' : 'hint'\} role=\{accountError \? 'alert' : undefined\}/)
})

test('missing-account feedback dismisses a text keyboard and reveals the select in the sheet', () => {
  assert.match(review, /field\.form\?\.contains\(active\)\) active\.blur\(\)/)
  assert.match(review, /field\.focus\(\{ preventScroll: true \}\)/)
  assert.match(review, /requestAnimationFrame\(\(\) => \{\s*if \(field\.ownerDocument\.activeElement === field\) field\.scrollIntoView/)
  assert.match(review, /<BottomSheet[^>]*fitVisualViewport/)
})

test('one matching account is selected automatically; no matching account uses the main account', () => {
  assert.match(review, /account_id: accounts\.length === 1 \? accounts\[0\]\.id : undefined/)
  assert.match(review, /draft\.accounts\.length === 0 && <p className="hint">/)
  assert.match(review, /draft\.accounts\.length > 1 && <div/)
})
