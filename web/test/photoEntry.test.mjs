import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const tsx = readFileSync(new URL('../src/PhotoEntry.tsx', import.meta.url), 'utf8')
const main = readFileSync(new URL('../src/main.tsx', import.meta.url), 'utf8')
const actions = readFileSync(new URL('../src/OperationActions.tsx', import.meta.url), 'utf8')

test('photo entry sits under the page title on every tab and replaces the statement toolbar button', () => {
  assert.match(main, /<\/header>\}\n\s*\{!receiptID && viewer && <PhotoEntry userID=/)
  assert.doesNotMatch(actions, /uploadStatementPhotos|workspace-statement/)
})

test('mode comes first, account is chosen for bank and investment photos, and the 10-photo limit is checked', () => {
  assert.ok(tsx.indexOf("id: 'split'") < tsx.indexOf("id: 'statement'"))
  assert.ok(tsx.indexOf("id: 'statement'") < tsx.indexOf("id: 'investments'"))
  assert.match(tsx, /if \(next\.id === 'split'\) openPicker\(next\.id\)\n\s*else setMode\(next\.id\)/)
  assert.match(tsx, /input\.current\.multiple = nextMode === 'statement'/)
  assert.match(tsx, /files\.length > maxPhotos/)
  assert.match(tsx, /uploadStatementPhotos\(photos, signal, accountID\)/)
  assert.match(tsx, /uploadInvestmentPhoto\(photos\[0\], signal, accountID\)/)
})
