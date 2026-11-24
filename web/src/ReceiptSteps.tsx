import { useState } from 'react'
import { receiptModes, type ReceiptMode } from './receiptModes'

export type ReceiptStage = 'mode' | 'people' | 'details' | 'review'

const labels: Record<ReceiptStage, string> = {
  mode: 'Режим', people: 'Люди', details: 'Распределение', review: 'Отправка',
}

export function ReceiptSteps({ mode, stage, onStep }: { mode?: ReceiptMode; stage: ReceiptStage; onStep?: (stage: ReceiptStage) => void }) {
  const steps: ReceiptStage[] = !mode ? ['mode'] : mode === 'equal' ? ['mode', 'people', 'review']
    : mode === 'manual' ? ['mode', 'people', 'details', 'review']
      : ['mode', 'details', 'review']
  const active = steps.indexOf(stage)
  return <ol className="receipt-steps" aria-label="Этапы разделения чека">
    {steps.map((step, index) => {
      const complete = index < active
      const content = <>
        <span className="receipt-step-marker" aria-hidden="true">{complete ? '✓' : index + 1}</span>
        {step === 'people' && mode === 'equal' ? 'Люди и сумма' : step === 'details' && mode !== 'manual' ? 'Сверка' : step === 'review' && mode !== 'manual' && mode !== 'equal' ? 'Люди и отправка' : labels[step]}
      </>
      return <li key={step} aria-current={step === stage ? 'step' : undefined} className={complete ? 'complete' : undefined}>
        {complete && step !== 'mode' && onStep ? <button type="button" className="text receipt-step-link" onClick={() => onStep(step)}>{content}</button> : content}
      </li>
    })}
  </ol>
}

export function ReceiptModePicker({ busy, onSelect }: { busy: boolean; onSelect: (mode: ReceiptMode) => void }) {
  const [mode, setMode] = useState<ReceiptMode>()
  return <>
    <ReceiptSteps mode={mode} stage="mode" />
    <form onSubmit={event => { event.preventDefault(); if (mode) onSelect(mode) }} className="receipt-mode-picker">
      <fieldset disabled={busy} className="receipt-form">
        <legend>Как разделить чек?</legend>
        {(Object.keys(receiptModes) as ReceiptMode[]).map(key => <label className="check" key={key}>
          <input type="radio" name="receipt-split-mode" checked={mode === key} onChange={() => setMode(key)} />
          <span><strong>{receiptModes[key].label}</strong><small className="hint">{receiptModes[key].hint}</small></span>
        </label>)}
      </fieldset>
      <button type="submit" disabled={busy || !mode}>{busy ? 'Открываю чек…' : 'Продолжить'}</button>
    </form>
  </>
}
