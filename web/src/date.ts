import { locale, t } from './i18n.ts'

export function localDateString(date: Date): string {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

export type Unit = 'week' | 'month' | 'year'
export type Period = { unit: Unit | 'all' | null; from: string; to: string }

export const allTimePeriod = (today: string): Period => ({ unit: 'all', from: '2000-01-01', to: today })

export const chartDay = (date: string) => {
  const [year, month, dayOfMonth] = date.split('-').map(Number)
  return new Date(year, month - 1, dayOfMonth)
}

const addDays = (date: string, days: number) => {
  const value = chartDay(date)
  return localDateString(new Date(value.getFullYear(), value.getMonth(), value.getDate() + days))
}

export const shownDate = (date: string) => chartDay(date).toLocaleDateString(locale())

export const daysBetween = (from: string, to: string) => Math.round((chartDay(to).getTime() - chartDay(from).getTime()) / 86400000)

export function relativeDay(date: string, today: string) {
  const days = daysBetween(today, date)
  if (days < 0) return t('просрочено на {n} дн.', { n: -days })
  if (days === 0) return t('сегодня')
  if (days === 1) return t('завтра')
  return t('через {n} дн.', { n: days })
}

export function periodAt(unit: Unit, date: string): Period {
  const value = chartDay(date)
  const year = value.getFullYear()
  const month = value.getMonth()
  if (unit === 'year') return { unit, from: `${year}-01-01`, to: `${year}-12-31` }
  if (unit === 'month') return { unit, from: localDateString(new Date(year, month, 1)), to: localDateString(new Date(year, month + 1, 0)) }
  const from = addDays(date, -((value.getDay() + 6) % 7))
  return { unit, from, to: addDays(from, 6) }
}

export function periodAfterDateChange(period: Period, previousToday: string, today: string): Period {
  if (period.unit === 'all') return allTimePeriod(today)
  if (period.unit && period.from === periodAt(period.unit, previousToday).from) return periodAt(period.unit, today)
  return period
}

export function shiftPeriod(period: Period, step: number): Period {
  if (period.unit === 'all') return period
  if (!period.unit) {
    const days = (daysBetween(period.from, period.to) + 1) * step
    return { unit: null, from: addDays(period.from, days), to: addDays(period.to, days) }
  }
  const start = chartDay(period.from)
  const next = period.unit === 'year'
    ? new Date(start.getFullYear() + step, 0, 1)
    : period.unit === 'month'
      ? new Date(start.getFullYear(), start.getMonth() + step, 1)
      : new Date(start.getFullYear(), start.getMonth(), start.getDate() + 7 * step)
  return periodAt(period.unit, localDateString(next))
}

export function canShift(period: Period, step: number, today: string) {
  if (period.unit === 'all') return false
  const next = shiftPeriod(period, step)
  return next.from >= '2000-01-01' && next.from <= today
}

export function comparablePeriod(period: Period, today: string): Period {
  const previous = shiftPeriod(period, -1)
  const to = addDays(previous.from, daysBetween(period.from, today))
  return today < period.from || to >= previous.to ? previous : { unit: null, from: previous.from, to }
}

export const capitalize = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

export function periodTitle(period: Period, today: string) {
  if (period.unit === 'all') return t('За всё время')
  const from = chartDay(period.from)
  const year = from.getFullYear()
  if (period.unit === 'year') return String(year)
  if (period.unit === 'month') {
    const month = capitalize(from.toLocaleDateString(locale(), { month: 'long' }))
    return year === Number(today.slice(0, 4)) ? month : `${month} ${year}`
  }
  const sameYear = year === chartDay(period.to).getFullYear() && year === Number(today.slice(0, 4))
  const short = (date: string) => chartDay(date).toLocaleDateString(locale(), { day: 'numeric', month: 'short', ...(sameYear ? {} : { year: 'numeric' }) })
  return period.from === period.to ? short(period.from) : `${short(period.from)} – ${short(period.to)}`
}
