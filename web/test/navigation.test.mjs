import { test } from 'node:test'
import assert from 'node:assert/strict'
import { defaultTab, primaryTabs, restoreTab } from '../src/navigation.ts'

test('saved sections open the merged workspace after the navigation update', () => {
  const savedSections = new Map([
    ['accounts', 'finances'], ['investments', 'finances'],
    ['debts', 'settlements'], ['receipts', 'settlements'], ['credits', 'settlements'],
    ['overview', 'operations'], ['calendar', 'operations'], ['expenses', 'operations'], ['incomes', 'operations'], ['year', 'operations'],
  ])
  for (const [saved, expected] of savedSections) assert.equal(restoreTab(saved), expected)
})

test('the bottom menu keeps three destinations and restores each one', () => {
  assert.equal(primaryTabs.length, 3)
  assert.equal(new Set(primaryTabs.map(tab => tab.id)).size, 3)
  assert.deepEqual(primaryTabs.map(tab => tab.title), ['Капитал', 'Операции', 'Долги'])
  for (const tab of primaryTabs) assert.equal(restoreTab(tab.id), tab.id)
})

test('operations is the default tab when no saved tab is available', () => {
  assert.equal(defaultTab, 'operations')
  assert.equal(primaryTabs[1].id, defaultTab)
  assert.equal(restoreTab(''), null)
})

test('saved preferences cannot restore the admin page or an unknown page', () => {
  for (const value of ['feedback', '', 'constructor', 'unknown']) assert.equal(restoreTab(value), null)
})
