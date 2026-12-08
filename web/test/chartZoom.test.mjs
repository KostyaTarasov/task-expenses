import { test } from 'node:test'
import assert from 'node:assert/strict'
import { chartPresetWindow, isZoomed, sameChartWindow, zoomChartWindow } from '../src/chartZoom.ts'

test('pinch keeps the date under its center, including after a two-finger drag', () => {
  assert.deepEqual(zoomChartWindow(31, { start: 0, end: 30 }, 0.25, 0.25, 2), { start: 3.75, end: 18.75 })
  assert.deepEqual(zoomChartWindow(31, { start: 0, end: 30 }, 0.25, 0.5, 2), { start: 0, end: 15 })
})

test('pan stays inside the selected period; zoom keeps at least two dates', () => {
  const window = { start: 10, end: 20 }
  assert.deepEqual(zoomChartWindow(31, window, 0.5, 2), { start: 0, end: 10 })
  assert.deepEqual(zoomChartWindow(31, window, 0.5, -2), { start: 20, end: 30 })
  const closest = zoomChartWindow(31, window, 0.5, 0.5, 100)
  assert.equal(closest.end - closest.start, 1)
  assert.equal(isZoomed(closest, 31), true)
  const reset = zoomChartWindow(31, window, 0.5, 0.5, 0.1)
  assert.deepEqual(reset, { start: 0, end: 30 })
  assert.equal(isZoomed(reset, 31), false)
})

test('week is the initial view, not a limit on panning or zooming out', () => {
  const week = chartPresetWindow(366, 7)
  assert.deepEqual(week, { start: 359, end: 365 })
  assert.deepEqual(zoomChartWindow(366, week, 0.5, 1), { start: 356, end: 362 })
  const zoomedOut = zoomChartWindow(366, week, 0.5, 0.5, 0.1)
  assert.deepEqual(zoomedOut, { start: 305, end: 365 })
  assert.equal(sameChartWindow(week, zoomedOut), false)
  assert.equal(sameChartWindow(chartPresetWindow(366, 0), { start: 0, end: 365 }), true)
  assert.deepEqual(chartPresetWindow(5, 30), { start: 0, end: 4 })
})
