import { test } from 'node:test'
import assert from 'node:assert/strict'
import { primaryTabs, restoreTab } from '../src/navigation.ts'

test('saved sections open the merged workspace after the navigation update', () => {
  const savedSections = new Map([
    ['accounts', 'finances'], ['investments', 'finances'],
    ['debts', 'settlements'], ['receipts', 'settlements'], ['credits', 'settlements'],
    ['calendar', 'overview'], ['expenses', 'operations'], ['incomes', 'operations'], ['year', 'operations'],
  ])
  for (const [saved, expected] of savedSections) assert.equal(restoreTab(saved), expected)
})

test('the bottom menu keeps exactly four destinations and restores each one', () => {
  assert.equal(primaryTabs.length, 4)
  assert.equal(new Set(primaryTabs.map(tab => tab.id)).size, 4)
  assert.deepEqual(primaryTabs.map(tab => tab.title), ['Обзор', 'Операции', 'Капитал', 'Долги'])
  for (const tab of primaryTabs) assert.equal(restoreTab(tab.id), tab.id)
})

test('saved preferences cannot restore the admin page or an unknown page', () => {
  for (const value of ['feedback', '', 'constructor', 'unknown']) assert.equal(restoreTab(value), null)
})
