import { test } from 'node:test'
import assert from 'node:assert/strict'
import { portfolioSection } from '../src/portfolioSection.ts'

test('crypto and stocks keep their own positions, sales and totals', () => {
  const portfolio = {
    positions: [
      { asset_type: 'crypto', ticker: 'BTC', value_rub: 10000 },
      { asset_type: 'stock', ticker: 'SBER', value_rub: 25000 },
      { asset_type: 'crypto', ticker: 'ETH', value_rub: 5000 },
    ],
    closed: [
      { asset_type: 'stock', ticker: 'GAZP' },
      { asset_type: 'crypto', ticker: 'SOL' },
    ],
  }
  const crypto = portfolioSection(portfolio, 'crypto')
  const stock = portfolioSection(portfolio, 'stock')
  assert.deepEqual(crypto.positions.map(position => position.ticker), ['BTC', 'ETH'])
  assert.deepEqual(crypto.closed.map(position => position.ticker), ['SOL'])
  assert.equal(crypto.value, 15000)
  assert.deepEqual(stock.positions.map(position => position.ticker), ['SBER'])
  assert.deepEqual(stock.closed.map(position => position.ticker), ['GAZP'])
  assert.equal(stock.value, 25000)
  assert.equal(portfolioSection({ ...portfolio, positions: [{ asset_type: 'stock', value_rub: null }] }, 'stock').value, undefined)
})
