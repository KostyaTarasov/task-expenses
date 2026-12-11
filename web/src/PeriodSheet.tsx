import { t } from './i18n.ts'
import { useId, useState } from 'react'
import { BottomSheet } from './BottomSheet'
import { allTimePeriod, canShift, periodAt, periodTitle, shiftPeriod, type Period } from './date'

export function PeriodSheet({ period, today, onChoose, onClose }: { period: Period; today: string; onChoose: (period: Period) => void; onClose: () => void }) {
  const anchor = period.unit === 'all' || period.to > today ? today : period.to
  const [from, setFrom] = useState(period.from)
  const [to, setTo] = useState(anchor)
  const month = periodAt('month', today)
  const months = canShift(month, -1, today) ? [shiftPeriod(month, -1), month] : [month]
  const yearPeriod = periodAt('year', anchor)
  const yearActive = period.unit === 'year' && period.from === yearPeriod.from
  const allActive = period.unit === 'all'
  const rangeErrorID = useId()
  const reversedRange = Boolean(from && to && to < from)
  const validRange = from && to && from <= to && from >= '2000-01-01' && to <= today
  return <BottomSheet title={t('Период')} className="period-sheet" onClose={onClose} showCloseButton={false}>
    {leave => {
      const choose = (next: Period) => leave(() => onChoose(next))
      return <>
        <div className="period-range">
          <div className="period-range-fields">
            <input type="date" aria-label={t('с — начало периода')} min="2000-01-01" max={today} value={from} onChange={event => setFrom(event.target.value)} />
            <span aria-hidden="true">–</span>
            <input type="date" aria-label={t('по — конец периода')} aria-invalid={reversedRange || undefined} aria-describedby={reversedRange ? rangeErrorID : undefined} min="2000-01-01" max={today} value={to} onChange={event => setTo(event.target.value)} />
          </div>
          <button type="button" aria-label={t('Показать')} title={t('Показать')} disabled={!validRange} onClick={() => choose({ unit: null, from, to })}>
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m5 12 4 4L19 6" /></svg>
          </button>
        </div>
        <p id={rangeErrorID} className="period-range-error" role="status">{reversedRange ? t('Конец периода не может быть раньше начала.') : null}</p>
        <div className="period-quick">
          {months.map(next => {
            const active = period.unit === 'month' && period.from === next.from
            return <button key={next.from} type="button" className={active ? 'active' : ''} aria-pressed={active} onClick={() => choose(next)}>
              {periodTitle(next, today)}
            </button>
          })}
          <button type="button" className={yearActive ? 'active' : ''} aria-pressed={yearActive} onClick={() => choose(yearPeriod)}>{t('Весь {year}', { year: yearPeriod.from.slice(0, 4) })}</button>
          <button type="button" className={allActive ? 'active' : ''} aria-pressed={allActive} onClick={() => choose(allTimePeriod(today))}>{t('За всё время')}</button>
        </div>
      </>
    }}
  </BottomSheet>
}
