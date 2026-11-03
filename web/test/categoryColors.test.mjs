import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { categoryColors, otherColor } from '../src/categoryColors.ts'

test('every category has its own color that differs from «Остальное»', () => {
  const types = readFileSync(new URL('../src/api-types.ts', import.meta.url), 'utf8')
  const categories = [...types.matchAll(/^export type (?:Income)?Category = (.+)$/gm)]
    .flatMap(match => [...match[1].matchAll(/'([^']+)'/g)].map(item => item[1]))
  for (const category of categories) assert.ok(categoryColors[category], `нет цвета для «${category}»`)
  const values = Object.values(categoryColors)
  assert.equal(new Set(values).size, values.length)
  assert.ok(!values.includes(otherColor))
})
