import type { ReceiptMode } from './receiptModes'

export type ReceiptStage = 'mode' | 'people' | 'details' | 'review'

const modeStep = { stage: 'mode', label: 'Режим' } as const
const reviewStep = { stage: 'review', label: 'Отправка' } as const
const invitationsStep = { stage: 'review', label: 'Люди и отправка' } as const

const flows = {
  equal: [modeStep, { stage: 'people', label: 'Люди и сумма' }, reviewStep],
  manual: [modeStep, { stage: 'people', label: 'Люди' }, { stage: 'details', label: 'Доли' }, reviewStep],
  items: [modeStep, { stage: 'details', label: 'Позиции' }, invitationsStep],
  amounts: [modeStep, { stage: 'details', label: 'Итог чека' }, invitationsStep],
} as const

export function receiptSteps(mode?: ReceiptMode) {
  return mode ? flows[mode] : [modeStep]
}

export function firstReceiptStage(mode: ReceiptMode) {
  return flows[mode][1].stage
}
