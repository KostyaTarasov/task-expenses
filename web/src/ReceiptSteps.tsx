import { useState, type ReactNode } from 'react'
import { receiptModes, type ReceiptMode } from './receiptModes'
import { receiptSteps, type ReceiptStage } from './receiptFlow'

export function ReceiptSteps({ mode, stage, onStep }: { mode?: ReceiptMode; stage: ReceiptStage; onStep?: (stage: ReceiptStage) => void }) {
  const steps = receiptSteps(mode)
  const active = steps.findIndex(step => step.stage === stage)
  return <ol className="receipt-steps" aria-label="Этапы разделения чека">
    {steps.map(({ stage: step, label }, index) => {
      const complete = index < active
      const content = <>
        <span className="receipt-step-marker" aria-hidden="true">{complete ? '✓' : index + 1}</span>
        {label}
      </>
      return <li key={step} aria-current={step === stage ? 'step' : undefined} className={complete ? 'complete' : undefined}>
        {complete && onStep ? <button type="button" className="text receipt-step-content receipt-step-link" onClick={() => onStep(step)}>{content}</button> : <span className="receipt-step-content">{content}</span>}
      </li>
    })}
  </ol>
}

export function ReceiptModePicker({ busy, currentMode, onSelect, onResume, children }: {
  busy: boolean; currentMode?: ReceiptMode; onSelect: (mode: ReceiptMode) => void; onResume?: () => void; children?: ReactNode
}) {
  const [mode, setMode] = useState(currentMode)
  return <>
    <ReceiptSteps mode={mode} stage="mode" />
    {children}
    <form onSubmit={event => { event.preventDefault(); if (mode) onSelect(mode) }} className="receipt-mode-picker">
      <fieldset disabled={busy} className="receipt-form">
        <legend>Как разделить чек?</legend>
        {(Object.keys(receiptModes) as ReceiptMode[]).map(key => <label className="check" key={key}>
          <input type="radio" name="receipt-split-mode" checked={mode === key} onChange={() => setMode(key)} />
          <span><strong>{receiptModes[key].label}</strong><small className="hint">{receiptModes[key].hint}</small></span>
        </label>)}
      </fieldset>
      <div className="receipt-actions">
        <button type="submit" disabled={busy || !mode}>{busy ? 'Подожди…' : currentMode && mode !== currentMode ? 'Сменить режим' : 'Продолжить'}</button>
        {onResume && mode !== currentMode && <button type="button" className="text" disabled={busy} onClick={onResume}>Вернуться к чеку</button>}
      </div>
    </form>
  </>
}
