import { locale, t } from './i18n.ts'
import { useState } from 'react'
import { BottomSheet } from './BottomSheet'
import { allTimePeriod, capitalize, periodAt, type Period } from './date'

export function PeriodSheet({ period, today, onChoose, onClose }: { period: Period; today: string; onChoose: (period: Period) => void; onClose: () => void }) {
  const anchor = period.unit === 'all' || period.to > today ? today : period.to
  const [year, setYear] = useState(Number(anchor.slice(0, 4)))
  const [ranging, setRanging] = useState(period.unit === null)
  const [from, setFrom] = useState(period.from)
  const [to, setTo] = useState(anchor)
  const thisYear = Number(today.slice(0, 4))
  const validRange = from && to && from <= to && from >= '2000-01-01' && to <= today
  return <BottomSheet title={t('Период')} className="period-sheet" onClose={onClose}>
    {leave => {
      const choose = (next: Period) => leave(() => onChoose(next))
      const yearPeriod = periodAt('year', `${year}-01-01`)
      return <>
        <div className="period-year">
          <button type="button" className="workspace-icon-button" aria-label={t('Предыдущий год')} disabled={year <= 2000} onClick={() => setYear(year - 1)}>‹</button>
          <strong>{year}</strong>
          <button type="button" className="workspace-icon-button" aria-label={t('Следующий год')} disabled={year >= thisYear} onClick={() => setYear(year + 1)}>›</button>
        </div>
        <div className="period-months">
          {Array.from({ length: 12 }, (_, index) => {
            const month = periodAt('month', `${year}-${String(index + 1).padStart(2, '0')}-01`)
            const active = period.unit === 'month' && period.from === month.from
            return <button key={month.from} type="button" className={active ? 'active' : ''} aria-pressed={active} disabled={month.from > today} onClick={() => choose(month)}>
              {capitalize(new Date(year, index, 1).toLocaleDateString(locale(), { month: 'long' }))}
            </button>
          })}
        </div>
        <div className="period-quick">
          <button type="button" className={period.unit === 'year' && period.from === yearPeriod.from ? 'active' : ''} onClick={() => choose(yearPeriod)}>{t('Весь {year}', { year })}</button>
          <button type="button" className={period.unit === 'week' ? 'active' : ''} onClick={() => choose(periodAt('week', anchor))}>{t('Неделя')}</button>
          <button type="button" className={period.unit === 'all' ? 'active' : ''} onClick={() => choose(allTimePeriod(today))}>{t('За всё время')}</button>
          <button type="button" className={period.unit === null ? 'active' : ''} aria-expanded={ranging} onClick={() => setRanging(!ranging)}>{t('Свои даты')}</button>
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
