export const receiptModes = {
  equal: { label: 'Поровну', hint: 'У всех одинаковая доля' },
  amounts: { label: 'Каждый укажет сумму', hint: 'Участники сами вводят, сколько должны' },
  items: { label: 'Каждый выбирает своё', hint: 'Участники отмечают свои позиции' },
  manual: { label: 'Распределю сам', hint: 'Ты назначаешь каждому позиции или суммы' },
} as const

export type ReceiptMode = keyof typeof receiptModes
