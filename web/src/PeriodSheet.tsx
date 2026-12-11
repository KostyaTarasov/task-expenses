import { t } from './i18n.ts'
import { useState } from 'react'
import { BottomSheet } from './BottomSheet'
import { allTimePeriod, canShift, periodAt, periodTitle, shiftPeriod, type Period } from './date'

export function PeriodSheet({ period, today, onChoose, onClose }: { period: Period; today: string; onChoose: (period: Period) => void; onClose: () => void }) {
  const anchor = period.unit === 'all' || period.to > today ? today : period.to
  const [ranging, setRanging] = useState(period.unit === null)
  const [from, setFrom] = useState(period.from)
  const [to, setTo] = useState(anchor)
  const month = periodAt('month', today)
  const months = canShift(month, -1, today) ? [month, shiftPeriod(month, -1)] : [month]
  const yearPeriod = periodAt('year', anchor)
  const weekActive = period.unit === 'week'
  const yearActive = period.unit === 'year' && period.from === yearPeriod.from
  const allActive = period.unit === 'all'
  const validRange = from && to && from <= to && from >= '2000-01-01' && to <= today
  return <BottomSheet title={t('Период')} className="period-sheet" onClose={onClose}>
    {leave => {
      const choose = (next: Period) => leave(() => onChoose(next))
      return <>
        <div className="period-quick">
          {months.map(next => {
            const active = period.unit === 'month' && period.from === next.from
            return <button key={next.from} type="button" className={active ? 'active' : ''} aria-pressed={active} onClick={() => choose(next)}>
              {periodTitle(next, today)}
            </button>
          })}
          <button type="button" className={period.unit === null ? 'active' : ''} aria-expanded={ranging} onClick={() => setRanging(!ranging)}>{t('Свои даты')}</button>
          <button type="button" className={weekActive ? 'active' : ''} aria-pressed={weekActive} onClick={() => choose(periodAt('week', anchor))}>{t('Неделя')}</button>
          <button type="button" className={yearActive ? 'active' : ''} aria-pressed={yearActive} onClick={() => choose(yearPeriod)}>{t('Весь {year}', { year: yearPeriod.from.slice(0, 4) })}</button>
          <button type="button" className={allActive ? 'active' : ''} aria-pressed={allActive} onClick={() => choose(allTimePeriod(today))}>{t('За всё время')}</button>
        </div>
        {ranging && <div className="period-range">
          <label>{t('С даты')}<input type="date" min="2000-01-01" max={today} value={from} onChange={event => setFrom(event.target.value)} /></label>
          <label>{t('По дату')}<input type="date" min="2000-01-01" max={today} value={to} onChange={event => setTo(event.target.value)} /></label>
          <button type="button" disabled={!validRange} onClick={() => choose({ unit: null, from, to })}>{t('Показать')}</button>
        </div>}
      </>
    }}
  </BottomSheet>
}
