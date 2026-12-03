import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const tsx = readFileSync(new URL('../src/OperationActions.tsx', import.meta.url), 'utf8')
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

test('home and excel icon buttons share a compact right-aligned toolbar group', () => {
  assert.match(tsx, /className="workspace-icon-button workspace-home-button"/)
  assert.match(tsx, /<div className="workspace-toolbar-actions">\{home\}\{statement\}\{excel\}/)
})

test('statement action accessible name includes its visible label while uploading', () => {
  assert.match(tsx, /aria-label=\{uploading \? t\('Скрин истории банка — загрузка'\) : t\('Скрин истории банка'\)\}/)
  assert.match(tsx, /<span className="workspace-statement-label">\{t\('Скрин истории'\)\}<br \/>\{t\('банка'\)\}<\/span>/)
})

test('toolbar action buttons use 44px touch targets, 26px Excel SVG, and reduced-motion-safe pulse', () => {
  assert.match(css, /\.workspace-toolbar-actions\s*\{[^}]*margin-left:\s*auto\b/)
  assert.match(css, /\.workspace-icon-button,\s*\.workspace-excel-button\s*\{[^}]*width:\s*44px\b[^}]*height:\s*44px\b[^}]*min-height:\s*44px\b/)
  assert.match(css, /\.workspace-excel-button svg\s*\{[^}]*width:\s*26px\b[^}]*height:\s*26px\b/)
  assert.match(css, /@media \(prefers-reduced-motion: no-preference\)[\s\S]*\.workspace-excel-button\.is-exporting svg\s*\{[^}]*animation:\s*workspace-excel-pulse\b/)
  assert.match(css, /@media \(prefers-reduced-motion: reduce\)[\s\S]*\.workspace-icon-button,\s*\.workspace-excel-button\s*\{[^}]*transition:\s*none\b/)
})
