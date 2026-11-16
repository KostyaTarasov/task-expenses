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

test('sticky section shortcuts stay on one line with content-aware widths', () => {
  const css = readFileSync(new URL('../src/navigation.css', import.meta.url), 'utf8')
  const navBlock = css.match(/\.workspace-section-nav\s*\{([^}]*)\}/)?.[1] ?? ''
  const buttonBlock = css.match(/\.workspace-section-nav button\s*\{([^}]*)\}/)?.[1] ?? ''
  assert.match(navBlock, /display:\s*flex\b/)
  assert.doesNotMatch(navBlock, /grid-auto-columns/)
  assert.match(buttonBlock, /flex:\s*1 0 auto\b/)
  assert.match(buttonBlock, /white-space:\s*nowrap\b/)
})
