import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bindChartTouch } from '../src/chartTouch.ts'

function fixture(t) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const svg = new EventTarget()
  svg.getBoundingClientRect = () => ({ left: 0, width: 200 })
  const picks = [], pans = []
  let window = { start: 10, end: 20 }
  t.after(bindChartTouch(svg, () => ({
    zoom: { count: 31, window, setWindow: next => { window = next; pans.push(next) } },
    pick: x => picks.push(x),
  })))
  const fire = (name, points, changed = []) => {
    const event = new Event(name, { cancelable: true })
    const touches = values => values.map(([clientX, clientY = 0]) => ({ clientX, clientY }))
    Object.assign(event, { touches: touches(points), changedTouches: touches(changed) })
    svg.dispatchEvent(event)
    return event.defaultPrevented
  }
  return { picks, pans, fire }
}

test('hold and drag reads prices without moving the visible dates', t => {
  const { picks, pans, fire } = fixture(t)
  fire('touchstart', [[50]])
  t.mock.timers.tick(350)
  assert.equal(fire('touchmove', [[90]]), true)
  fire('touchend', [], [[90]])
  assert.deepEqual(picks, [50, 90])
  assert.deepEqual(pans, [])
})

test('an immediate swipe pans once; a tap reads the price; vertical motion does neither', t => {
  const { picks, pans, fire } = fixture(t)
  fire('touchstart', [[100]])
  assert.equal(fire('touchmove', [[140]]), true)
  t.mock.timers.tick(500)
  fire('touchend', [], [[140]])
  assert.deepEqual(pans, [{ start: 8, end: 18 }])
  assert.deepEqual(picks, [])
  fire('touchstart', [[60]])
  fire('touchend', [], [[60]])
  fire('touchstart', [[70]])
  assert.equal(fire('touchmove', [[73, 20]]), false)
  t.mock.timers.tick(500)
  fire('touchend', [], [[73, 20]])
  assert.deepEqual(picks, [60])
})

test('a second finger cancels the hold and pinches instead', t => {
  const { picks, pans, fire } = fixture(t)
  fire('touchstart', [[80]])
  t.mock.timers.tick(200)
  fire('touchstart', [[80], [120]])
  t.mock.timers.tick(300)
  assert.equal(fire('touchmove', [[60], [140]]), true)
  fire('touchend', [[140]], [[60]])
  fire('touchend', [], [[140]])
  assert.deepEqual(picks, [])
  assert.deepEqual(pans, [{ start: 12.5, end: 17.5 }])
})
