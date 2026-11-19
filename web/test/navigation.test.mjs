import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { defaultTab, primaryTabs } from '../src/navigation.ts'

test('the bottom menu keeps three destinations with capital in the center', () => {
  assert.equal(primaryTabs.length, 3)
  assert.equal(new Set(primaryTabs.map(tab => tab.id)).size, 3)
  assert.deepEqual(primaryTabs.map(tab => tab.title), ['Операции', 'Капитал', 'Долги'])
})

test('capital is the middle default tab opened on launch', () => {
  assert.equal(defaultTab, 'finances')
  assert.equal(primaryTabs[1].id, defaultTab)
})

test('разделы операций заканчиваются «Итогами» и «Лимитами» в этом порядке', () => {
  const entries = readFileSync(new URL('../src/Entries.tsx', import.meta.url), 'utf8')
  const limitsIndex = entries.indexOf("id: 'limits'")
  const budgetIndex = entries.indexOf("id: 'budget'")
  assert.ok(budgetIndex >= 0 && limitsIndex >= 0 && limitsIndex > budgetIndex)
  assert.match(entries, /title: 'Лимиты'/)
})

test('старые верхние кнопки «+ Расход» и «Лимиты» убраны из панели операций', () => {
  const entries = readFileSync(new URL('../src/Entries.tsx', import.meta.url), 'utf8')
  assert.doesNotMatch(entries, /id="add-expense"[\s\S]*?className="workspace-main-action"/)
  assert.doesNotMatch(entries, /setLimitsOpen/)
  assert.match(entries, /if \(initialLimits\) showSection\('limits'\)/)
})

test('лимиты открываются внутри раздела, а не модальным окном', () => {
  const settings = readFileSync(new URL('../src/LimitSettings.tsx', import.meta.url), 'utf8')
  const section = readFileSync(new URL('../src/LimitsSection.tsx', import.meta.url), 'utf8')
  assert.doesNotMatch(settings, /className="overlay"/)
  assert.doesNotMatch(settings, /role="dialog"/)
  assert.match(section, /<WorkspaceSection/)
})

test('sticky section shortcuts stay on one line with content-aware widths', () => {
  const css = readFileSync(new URL('../src/navigation.css', import.meta.url), 'utf8')
  const navBlock = css.match(/\.workspace-section-nav\s*\{([^}]*)\}/)?.[1] ?? ''
  const buttonBlock = css.match(/\.workspace-section-nav button\s*\{([^}]*)\}/)?.[1] ?? ''
  assert.match(navBlock, /display:\s*flex\b/)
  assert.doesNotMatch(navBlock, /grid-auto-columns/)
  assert.match(buttonBlock, /flex:\s*1 0 auto\b/)
  assert.match(buttonBlock, /white-space:\s*nowrap\b/)
})
