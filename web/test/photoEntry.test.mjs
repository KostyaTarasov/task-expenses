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

test('each photo mode opens its picker directly and uploads without a preselected account', () => {
  assert.ok(tsx.indexOf("id: 'split'") < tsx.indexOf("id: 'statement'"))
  assert.ok(tsx.indexOf("id: 'statement'") < tsx.indexOf("id: 'investments'"))
  assert.match(tsx, /chosenMode\.current = next\.id\n\s*if \(!input\.current\) return\n\s*input\.current\.multiple = !next\.single\n\s*input\.current\.click\(\)/)
  assert.match(tsx, /files\.length > maxPhotos/)
  assert.match(tsx, /uploadStatementPhotos\(photos, signal\)/)
  assert.match(tsx, /uploadInvestmentPhoto\(photos\[0\], signal\)/)
  assert.doesNotMatch(tsx, /С какого счёта\?|chosenAccount/)
  assert.match(tsx, /title=\{t\('Что загрузить\?'\)\} className="photo-modes" showCloseButton=\{false\}/)
})

test('result opens operations inside the panel and polls once per interval until a final status', () => {
  assert.doesNotMatch(tsx, /href=\{`\?tab=operations/)
  assert.match(tsx, /onClick=\{\(\) => onOpenOperations\(result\.editToken\)\}/)
  assert.match(main, /onOpenOperations=\{token => \{ if \(token\) setEditSession\(token\); selectTab\('operations'\) \}\}/)
  assert.match(tsx, /\}, \[userID, pendingID, pendingKind\]\)/)
  assert.match(tsx, /cause\.status === 404/)
  assert.match(tsx, /setError\(''\)\n\s*setResult\(null\)/)
})

test('photo result remains available after the picker closes and with one matching account', () => {
  assert.match(tsx, /if \(!userID \|\| !pendingID\) return/)
  assert.doesNotMatch(tsx, /if \(!open \|\| !userID\) return/)
  assert.match(tsx, /matchingAccounts\.length > 1/)
  assert.match(tsx, /matchingAccounts\?\.length === 0/)
  assert.match(tsx, /!accountChoice && result.editToken && <button/)
})

test('statement draft opens the same review from the bot and from photo upload', () => {
  const review = readFileSync(new URL('../src/StatementReview.tsx', import.meta.url), 'utf8')
  assert.match(main, /launchQuery\.get\('statement-review'\)/)
  assert.match(main, /onReview=\{setStatementReview\}/)
  assert.match(main, /<StatementReview key=\{statementReview\}/)
  assert.match(review, /<BottomSheet.*statement-review/)
  assert.match(review, /await api\.saveStatementDraft\(token, included, \[\.\.\.excluded\]\)/)
  assert.match(review, /setRows\(draft.rows.map\(row => \(\{ \.\.\.row, account_id: statementAccountID\(activeAccounts, row.currency, row.account_id\) \}\)\)\)/)
  assert.match(review, /^\s*<select className="statement-account"[^\n]*value=\{row.account_id \?\? ''\}/m)
  assert.match(review, /disabled=\{saving \|\| needsAccount \|\| !included.length\}/)
  assert.match(review, /if \(manualAccounts.current.has\(index\)\) \{\s*update\(index, \{ currency \}\)/)
  assert.match(review, /differentCurrency && <p[^>]+className="statement-account-warning"/)
  assert.match(review, /t\('Сохранить'\)/)
  assert.match(review, /data-sheet-scroll/)
  assert.match(review, /leave\(onClose\)/)
  assert.doesNotMatch(review, /bulk-edit-close/)
  assert.doesNotMatch(review, /api\.(createExpense|createIncome|updateExpense|updateIncome)/)
})

test('investment review scrolls its fields and keeps save and draft trash in the same in-flow row', () => {
  const review = readFileSync(new URL('../src/InvestmentPhotoReview.tsx', import.meta.url), 'utf8')
  const navigation = readFileSync(new URL('../src/navigation.css', import.meta.url), 'utf8')
  const sheet = readFileSync(new URL('../src/BottomSheet.tsx', import.meta.url), 'utf8')
  assert.match(review, /<BottomSheet[^>]+fitVisualViewport/)
  assert.match(review, /<textarea rows=\{2\}/)
  assert.match(review, /investment-review-account[^>]*>[^]*?<select required/)
  assert.match(review, /receipt-dock-actions investment-review-actions[^]*?type="submit"[^]*?receipt-delete/)
  assert.doesNotMatch(review, /bulk-edit-actions|bulk-edit-close/)
  assert.match(navigation, /investment-review-account\s*\{ grid-column: 1 \/ -1; \}/)
  assert.match(sheet, /viewport\.addEventListener\('resize', schedule\)/)
  assert.match(review, /confirmAction\(t\('Удалить черновик сделки\?'\)\)[^]*?api\.deleteInvestmentPhotoDraft\(id\)/)
})

test('confirmed imports invalidate visible data and replace the card with a compact confirmation', () => {
  const entries = readFileSync(new URL('../src/Entries.tsx', import.meta.url), 'utf8')
  const review = readFileSync(new URL('../src/StatementReview.tsx', import.meta.url), 'utf8')
  assert.match(review, /await api\.saveStatementDraft\(token, included, \[\.\.\.excluded\]\)\s*setSaved\(true\)\s*onSaved\(\)/)
  assert.match(tsx, /success && <p className="notice-ok photo-entry-status photo-entry-confirmation" role="status"/)
  assert.match(tsx, /result && !success && <div/)
  assert.doesNotMatch(tsx, /Открыть операции/)
  assert.match(main, /setSavedStatementReview\(statementReview\); refreshOperationData\(\)/)
  assert.match(main, /onOperationsSaved=\{refreshOperationData\}/)
  assert.match(main, /investmentRevision=\{investmentRevision \+ operationsRevision\}/)
  assert.match(entries, /\[active, userID, accountsRevision, operationsRevision\]/)
})
