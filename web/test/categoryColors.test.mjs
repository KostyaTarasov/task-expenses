import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { categoryColors, categoryShade, otherColor } from '../src/categoryColors.ts'

test('every category has its own color that differs from «Остальное»', () => {
  const types = readFileSync(new URL('../src/api-types.ts', import.meta.url), 'utf8')
  const categories = [...types.matchAll(/^export type (?:Income)?Category = (.+)$/gm)]
    .flatMap(match => [...match[1].matchAll(/'([^']+)'/g)].map(item => item[1]))
  for (const category of categories) assert.ok(categoryColors[category], `нет цвета для «${category}»`)
  const values = Object.values(categoryColors)
  assert.equal(new Set(values).size, values.length)
  assert.ok(!values.includes(otherColor))
})

test('places inside a category use lighter shades of its color', () => {
  assert.equal(categoryShade('продукты', 0), categoryColors['продукты'])
  assert.notEqual(categoryShade('продукты', 1), categoryShade('продукты', 2))
  assert.match(categoryShade('продукты', 20), /^#[0-9a-f]{6}$/)
})
