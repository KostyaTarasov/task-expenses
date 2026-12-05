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

test('photo modes follow the bot order and keep single-photo modes off for several photos', () => {
  assert.ok(tsx.indexOf("id: 'split'") < tsx.indexOf("id: 'statement'"))
  assert.ok(tsx.indexOf("id: 'statement'") < tsx.indexOf("id: 'investments'"))
  assert.match(tsx, /disabled=\{tooMany \|\| \(mode\.single && !single\)\}/)
  assert.match(tsx, /const tooMany = files\.length > maxPhotos/)
})
