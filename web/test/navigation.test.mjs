import { test } from 'node:test'
import assert from 'node:assert/strict'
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
