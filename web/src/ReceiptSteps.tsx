import { t } from './i18n.ts'
import { useState, type ReactNode } from 'react'
import { receiptModes, type ReceiptMode } from './receiptModes'
import { receiptSteps, type ReceiptStage } from './receiptFlow'

export function ReceiptSteps({ mode, stage, reached, onStep }: { mode?: ReceiptMode; stage: ReceiptStage; reached?: ReceiptStage; onStep?: (stage: ReceiptStage) => void }) {
  const steps = receiptSteps(mode)
  const active = steps.findIndex(step => step.stage === stage)
  const last = Math.max(active - 1, steps.findIndex(step => step.stage === reached))
  return <ol className="receipt-steps" aria-label={t('Этапы разделения чека')}>
    {steps.map(({ stage: step, label }, index) => {
      const complete = index !== active && index <= last
      const content = <>
        <span className="receipt-step-marker" aria-hidden="true">{complete ? '✓' : index + 1}</span>
        {t(label)}
      </>
      return <li key={step} aria-current={step === stage ? 'step' : undefined} className={complete ? 'complete' : undefined}>
        {complete && onStep ? <button type="button" className="text receipt-step-content receipt-step-link" onClick={() => onStep(step)}>{content}</button> : <span className="receipt-step-content">{content}</span>}
      </li>
    })}
  </ol>
}

export function ReceiptModePicker({ busy, currentMode, reached, onSelect, onResume, onStep, children }: {
  busy: boolean; currentMode?: ReceiptMode; reached?: ReceiptStage; onSelect: (mode: ReceiptMode) => void; onResume?: () => void; onStep?: (stage: ReceiptStage) => void; children?: ReactNode
}) {
  const [mode, setMode] = useState(currentMode)
  const unchanged = Boolean(currentMode) && mode === currentMode && !busy
  return <>
    <ReceiptSteps mode={mode} stage="mode" reached={unchanged ? reached : undefined} onStep={unchanged ? onStep : undefined} />
    {children}
    <form onSubmit={event => { event.preventDefault(); if (mode) onSelect(mode) }} className="receipt-mode-picker">
      <fieldset disabled={busy} className="receipt-form">
        <legend>{t('Как разделить чек?')}</legend>
        {(Object.keys(receiptModes) as ReceiptMode[]).map(key => <label className="check" key={key}>
          <input type="radio" name="receipt-split-mode" checked={mode === key} onChange={() => setMode(key)} />
          <span><strong>{t(receiptModes[key].label)}</strong><small className="hint">{t(receiptModes[key].hint)}</small></span>
        </label>)}
      </fieldset>
      <div className="receipt-actions">
        <button type="submit" disabled={busy || !mode}>{busy ? t('Подожди…') : currentMode && mode !== currentMode ? t('Сменить режим') : t('Продолжить')}</button>
        {onResume && mode !== currentMode && <button type="button" className="text" disabled={busy} onClick={onResume}>{t('Вернуться к чеку')}</button>}
      </div>
    </form>
  </>
}
