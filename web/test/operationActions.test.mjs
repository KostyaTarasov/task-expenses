import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const tsx = readFileSync(new URL('../src/OperationActions.tsx', import.meta.url), 'utf8')
const app = readFileSync(new URL('../src/main.tsx', import.meta.url), 'utf8')
const entries = readFileSync(new URL('../src/Entries.tsx', import.meta.url), 'utf8')
const css = readFileSync(new URL('../src/navigation.css', import.meta.url), 'utf8')

test('excel action renders the green SVG icon with accessibility, loading, haptic, and updated share hint', () => {
  assert.match(tsx, /className=\{`workspace-excel-button\$\{exporting \? ' is-exporting' : ''\}`\}/)
  assert.match(tsx, /aria-label=\{exporting \? t\('Подготовка Excel'\) : exportFile\?\.month === month \? t\('Сохранить файл Excel'\) : t\('Скачать Excel'\)\}/)
  assert.match(tsx, /aria-busy=\{exporting \|\| undefined\}/)
  assert.match(tsx, /title=\{t\('Excel за выбранный месяц; суммы в рублях'\)\}/)
  assert.match(tsx, /hapticSelection\(\)/)
  assert.match(tsx, /<svg viewBox="0 0 32 32" aria-hidden="true">/)
  assert.match(tsx, /fill="#217346"/)
  assert.match(tsx, /fill="#185c37"/)
  assert.match(tsx, /setHint\(t\('Файл готов\. Нажми значок Excel, затем выбери, куда сохранить файл\.'\)\)/)
  assert.doesNotMatch(tsx, /<details\b/)
  assert.doesNotMatch(tsx, />\{exporting \? 'Подготовка Excel…'/)
})

test('excel follows the admin-only feedback button in the Operations header and home stays with the toolbar', () => {
  assert.match(app, /\{viewer\.admin && tab === 'operations' && <button[^>]*feedback-entry[\s\S]*?<\/button>\}[\s\S]*?\{tab === 'operations' && <div className="header-excel" ref=\{setExcelTarget\} \/>\}/)
  assert.match(entries, /<OperationActions period=\{period\} excelTarget=\{excelTarget\}/)
  assert.match(tsx, /className="workspace-icon-button workspace-home-button"/)
  assert.match(tsx, /<div className="workspace-toolbar-actions">\{home\}<\/div>/)
  assert.match(tsx, /excel && excelTarget && createPortal\(excel, excelTarget\)/)
  assert.match(css, /\.header-excel:empty\s*\{[^}]*display:\s*none\b/)
})

test('toolbar action buttons use 44px touch targets, 26px Excel SVG, and reduced-motion-safe pulse', () => {
  assert.match(css, /\.workspace-toolbar-actions\s*\{[^}]*margin-left:\s*auto\b/)
  assert.match(css, /\.workspace-icon-button,\s*\.workspace-excel-button\s*\{[^}]*width:\s*44px\b[^}]*height:\s*44px\b[^}]*min-height:\s*44px\b/)
  assert.match(css, /\.workspace-excel-button svg\s*\{[^}]*width:\s*26px\b[^}]*height:\s*26px\b/)
  assert.match(css, /@media \(prefers-reduced-motion: no-preference\)[\s\S]*\.workspace-excel-button\.is-exporting svg\s*\{[^}]*animation:\s*workspace-excel-pulse\b/)
  assert.match(css, /@media \(prefers-reduced-motion: reduce\)[\s\S]*\.workspace-icon-button,\s*\.workspace-excel-button\s*\{[^}]*transition:\s*none\b/)
})
