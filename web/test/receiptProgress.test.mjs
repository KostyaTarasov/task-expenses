import { test } from 'node:test'
import assert from 'node:assert/strict'
import { participantStatus, receiptProgress } from '../src/receiptProgress.ts'

const participants = [
  { slot: 0, status: 'pending' },
  { slot: 1, status: 'submitted' },
  { slot: 2, status: 'pending' },
]

test('a saved share does not mark the whole receipt complete', () => {
  const progress = receiptProgress({ state: 'collecting', owner: true, participants })
  assert.equal(progress.answered, 1)
  assert.equal(progress.total, 2)
  assert.equal(progress.complete, false)
  assert.equal(progress.canFinish, false)
  assert.equal(progress.canFinishWithoutPending, true)
  assert.equal(receiptProgress({ state: 'collecting', owner: false, participants }).canFinishWithoutPending, false)
})

test('only the payer can retry completion after every guest answered', () => {
  const answered = participants.map(person => ({ ...person, status: person.slot === 0 ? 'pending' : 'submitted' }))
  for (const state of ['collecting', 'review', 'expired']) {
    assert.equal(receiptProgress({ state, owner: true, participants: answered }).canFinish, true)
    assert.equal(receiptProgress({ state, owner: false, participants: answered }).canFinish, false)
  }
  assert.equal(receiptProgress({ state: 'collecting', owner: true, participants: [] }).canFinish, false)
})

test('an expired receipt can be closed by the payer without new answers', () => {
  const progress = receiptProgress({ state: 'expired', owner: true, participants })
  assert.equal(progress.canFinishWithoutPending, true)
  assert.equal(progress.canFinish, false)
  assert.equal(receiptProgress({ state: 'expired', owner: false, participants }).canFinishWithoutPending, false)
})

test('a declined equal share counts as a response', () => {
  const answered = [
    { slot: 0, status: 'pending' },
    { slot: 1, status: 'declined' },
  ]
  const progress = receiptProgress({ state: 'collecting', mode: 'equal', owner: true, participants: answered })
  assert.equal(progress.answered, 1)
  assert.equal(progress.canFinish, true)
})

test('setup and committed receipts never offer completion again', () => {
  for (const state of ['setup', 'committed']) {
    const progress = receiptProgress({ state, owner: true, participants })
    assert.equal(progress.canFinish, false)
    assert.equal(progress.canFinishWithoutPending, false)
    assert.equal(progress.complete, state === 'committed')
  }
})

test('guests see answer status even if the bot could not deliver their invitation', () => {
  const view = { state: 'collecting', owner: false, self_slot: 1 }
  const guest = { slot: 1, status: 'pending', invitation_delivery: 'failed', notified: true }

  assert.equal(participantStatus(guest, view), 'Нужно ответить')
  assert.equal(participantStatus({ ...guest, slot: 2 }, view), 'Без ответа')
  assert.equal(participantStatus(guest, { ...view, state: 'expired' }), 'Без ответа')
  assert.equal(participantStatus({ ...guest, status: 'submitted' }, view), 'Доля учтена')
  assert.equal(participantStatus(guest, { ...view, owner: true, self_slot: 0 }), 'Не удалось доставить приглашение')
})
