import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const tsx = readFileSync(new URL('../src/PhotoEntry.tsx', import.meta.url), 'utf8')
const main = readFileSync(new URL('../src/main.tsx', import.meta.url), 'utf8')
const actions = readFileSync(new URL('../src/OperationActions.tsx', import.meta.url), 'utf8')

test('photo entry sits under the page title on every tab and replaces the statement toolbar button', () => {
  assert.match(main, /<\/header>\}\n\s*\{!receiptID && viewer && <PhotoEntry \/>\}/)
  assert.doesNotMatch(actions, /uploadStatementPhotos|workspace-statement/)
})

test('mode comes first, gallery allows several photos only for bank history, and the 10-photo limit is checked', () => {
  assert.ok(tsx.indexOf("id: 'split'") < tsx.indexOf("id: 'statement'"))
  assert.ok(tsx.indexOf("id: 'statement'") < tsx.indexOf("id: 'investments'"))
  assert.match(tsx, /input\.current\.multiple = !mode\.single\n\s*input\.current\.click\(\)/)
  assert.match(tsx, /files\.length > maxPhotos/)
})
