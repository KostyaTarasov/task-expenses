import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bindChartTouch } from '../src/chartTouch.ts'

function fixture(t, initial = { start: 10, end: 20 }, count = 31) {
  const svg = new EventTarget()
  svg.getBoundingClientRect = () => ({ left: 0, width: 200 })
  const picks = [], pans = []
  let window = initial
  t.after(bindChartTouch(svg, () => ({
    zoom: { count, window, setWindow: next => { window = next; pans.push(next) } },
    pick: x => picks.push(x),
  })))
  const fire = (name, points, changed = [], time) => {
    const event = new Event(name, { cancelable: true })
    if (time !== undefined) Object.defineProperty(event, 'timeStamp', { value: time })
    const touches = values => values.map(([clientX, clientY = 0]) => ({ clientX, clientY }))
    Object.assign(event, { touches: touches(points), changedTouches: touches(changed) })
    svg.dispatchEvent(event)
    return event.defaultPrevented
  }
  return { picks, pans, fire }
}

test('a brief tap arms exactly the next drag to read prices without panning', t => {
  const { picks, pans, fire } = fixture(t)
  fire('touchstart', [[50]])
  fire('touchend', [], [[50]])
  fire('touchstart', [[50]])
  assert.equal(fire('touchmove', [[90]]), true)
  fire('touchend', [], [[90]])
  assert.deepEqual(picks, [50, 90])
  assert.deepEqual(pans, [])
  fire('touchstart', [[100]])
  assert.equal(fire('touchmove', [[140]]), true)
  fire('touchend', [], [[140]])
  assert.deepEqual(pans, [{ start: 8, end: 18 }])
  assert.deepEqual(picks, [50, 90])
})

test('an immediate swipe pans once; a tap reads the price; vertical motion does neither', t => {
  const { picks, pans, fire } = fixture(t)
  fire('touchstart', [[100]])
  assert.equal(fire('touchmove', [[140]]), true)
  fire('touchend', [], [[140]])
  assert.deepEqual(pans, [{ start: 8, end: 18 }])
  assert.deepEqual(picks, [])
  fire('touchstart', [[60]])
  fire('touchend', [], [[60]])
  fire('touchstart', [[70]])
  assert.equal(fire('touchmove', [[73, 20]]), false)
  fire('touchend', [], [[73, 20]])
  assert.deepEqual(picks, [60])
})

test('a second finger cancels price selection and pinches instead', t => {
  const { picks, pans, fire } = fixture(t)
  fire('touchstart', [[80]])
  fire('touchend', [], [[80]])
  fire('touchstart', [[80]])
  fire('touchstart', [[80], [120]])
  assert.equal(fire('touchmove', [[60], [140]]), true)
  fire('touchend', [[140]], [[60]])
  fire('touchend', [], [[140]])
  assert.deepEqual(picks, [80])
  assert.deepEqual(pans, [{ start: 12.5, end: 17.5 }])
})


test('a long hold without a short tap never arms price dragging', t => {
  const { picks, pans, fire } = fixture(t)
  fire('touchstart', [[80]], [], 0)
  fire('touchend', [], [[80]], 420)
  fire('touchstart', [[100]], [], 450)
  fire('touchmove', [[140]], [], 460)
  assert.deepEqual(picks, [])
  assert.deepEqual(pans, [{ start: 8, end: 18 }])
})


test('the unzoomed week can pan back; pinching inward reveals dates outside that week', t => {
  const { picks, pans, fire } = fixture(t, { start: 24, end: 30 })
  fire('touchstart', [[80]])
  assert.equal(fire('touchmove', [[180]]), true)
  fire('touchend', [], [[180]])
  assert.deepEqual(pans, [{ start: 21, end: 27 }])

  fire('touchstart', [[50], [150]])
  assert.equal(fire('touchmove', [[75], [125]]), true)
  assert.deepEqual(pans.at(-1), { start: 18, end: 30 })
  fire('touchend', [], [[75], [125]])
  assert.deepEqual(picks, [])
})
