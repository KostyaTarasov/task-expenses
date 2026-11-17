import { shownDate } from './date.ts'
import { formatMoney, formatPrice } from './format.ts'
import type { Holding, HoldingSale } from './types'

export type TradeMarker =
  | { id: string; index: number; date: string; kind: 'buy'; lots: Holding[] }
  | { id: string; index: number; date: string; kind: 'sell'; sales: HoldingSale[] }

export type TradeMarkerSummary = {
  kind: 'buy' | 'sell'
  title: string
  dateLabel: string
  primary: string
  detail?: string
  result?: { text: string; tone: 'profit' | 'loss' }
}

const findMarkerIndex = (date: string, dates: string[], exact: Map<string, number>, bucketStartDate?: string): number => {
  if (bucketStartDate === undefined) return exact.get(date) ?? -1
  if (date < bucketStartDate || date > dates[dates.length - 1]) return -1
  return dates.findIndex(pointDate => date <= pointDate)
}

const groupByIndex = <T>(items: T[], getDate: (item: T) => string, dates: string[], exact: Map<string, number>, bucketStartDate?: string) => {
  const grouped = new Map<number, T[]>()
  for (const item of items) {
    const index = findMarkerIndex(getDate(item), dates, exact, bucketStartDate)
    if (index < 0) continue
    const list = grouped.get(index)
    if (list) list.push(item)
    else grouped.set(index, [item])
  }
  return grouped
}

export function mapTradeMarkers(dates: string[], lots: Holding[], sales: HoldingSale[], bucketStartDate?: string): TradeMarker[] {
  if (!dates.length) return []
  const exact = new Map(dates.map((date, index) => [date, index]))
  const buys = groupByIndex(lots, lot => lot.bought_at, dates, exact, bucketStartDate)
  const sells = groupByIndex(sales, sale => sale.sold_at, dates, exact, bucketStartDate)
  const markers: TradeMarker[] = []
  for (let index = 0; index < dates.length; index++) {
    const date = dates[index]
    const dayLots = buys.get(index)
    if (dayLots?.length) markers.push({ id: `buy-${date}`, index, date, kind: 'buy', lots: dayLots })
    const daySales = sells.get(index)
    if (daySales?.length) markers.push({ id: `sell-${date}`, index, date, kind: 'sell', sales: daySales })
  }
  return markers
}

const formatQty = (value: number) => value.toLocaleString('ru-RU', { maximumFractionDigits: 8 })

const formatTickers = (tickers: string[]) => (tickers.length <= 3 ? tickers.join(', ') : `${tickers.slice(0, 3).join(', ')} +${tickers.length - 3}`)

const formatDateRange = (dates: string[]) => {
  const sorted = [...dates].sort()
  const first = sorted[0]
  const last = sorted[sorted.length - 1]
  return first === last ? shownDate(first) : `${shownDate(first)}–${shownDate(last)}`
}

const sumByCurrency = <T>(items: T[], getCurrency: (item: T) => string, getValue: (item: T) => number) => {
  const totals = new Map<string, number>()
  for (const item of items) {
    const currency = getCurrency(item)
    totals.set(currency, (totals.get(currency) ?? 0) + getValue(item))
  }
  return [...totals.entries()]
}

const signedMoney = (value: number, currency: string) => `${value > 0 ? '+' : value < 0 ? '−' : ''}${formatMoney(Math.abs(value), currency)}`

export function summarizeTradeMarker(marker: TradeMarker, total: boolean): TradeMarkerSummary {
  const items = marker.kind === 'buy' ? marker.lots : marker.sales
  const tickers = [...new Set(items.map(item => item.ticker).filter(Boolean))]
  const singleTicker = tickers.length === 1
  const baseTitle = marker.kind === 'buy' ? 'Покупка' : 'Продажа'
  const title = total && singleTicker ? `${baseTitle} ${tickers[0]}` : baseTitle
  const dateLabel = formatDateRange(marker.kind === 'buy' ? marker.lots.map(lot => lot.bought_at) : marker.sales.map(sale => sale.sold_at))

  if (marker.kind === 'buy') {
    const byCurrency = sumByCurrency(marker.lots, lot => lot.cost_currency, lot => lot.cost)
    if (byCurrency.length === 1) {
      const [currency, cost] = byCurrency[0]
      const quantity = marker.lots.reduce((sum, lot) => sum + lot.quantity, 0)
      const detail = total && !singleTicker
        ? formatTickers(tickers)
        : quantity > 0
          ? `+${formatQty(quantity)} шт. · по ${formatPrice(cost / quantity, currency)}`
          : undefined
      return { kind: 'buy', title, dateLabel, primary: formatMoney(cost, currency), detail }
    }
    return {
      kind: 'buy',
      title,
      dateLabel,
      primary: byCurrency.map(([currency, cost]) => formatMoney(cost, currency)).join(' + '),
      detail: total && !singleTicker ? formatTickers(tickers) : undefined,
    }
  }

  const byCurrency = sumByCurrency(marker.sales, sale => sale.currency, sale => sale.proceeds)
  if (byCurrency.length === 1) {
    const [currency, proceeds] = byCurrency[0]
    const profit = marker.sales.reduce((sum, sale) => sum + sale.profit, 0)
    const quantity = marker.sales.reduce((sum, sale) => sum + sale.quantity, 0)
    const detail = total && !singleTicker
      ? formatTickers(tickers)
      : quantity > 0
        ? `−${formatQty(quantity)} шт.`
        : undefined
    return {
      kind: 'sell',
      title,
      dateLabel,
      primary: formatMoney(proceeds, currency),
      detail,
      result: { text: signedMoney(profit, currency), tone: profit >= 0 ? 'profit' : 'loss' },
    }
  }
  return {
    kind: 'sell',
    title,
    dateLabel,
    primary: byCurrency.map(([currency, proceeds]) => formatMoney(proceeds, currency)).join(' + '),
    detail: total && !singleTicker ? formatTickers(tickers) : undefined,
  }
}
