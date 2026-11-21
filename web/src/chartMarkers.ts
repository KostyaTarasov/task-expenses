import { shownDate } from './date.ts'
import { formatMoney, formatPrice } from './format.ts'
import type { Holding, HoldingSale } from './types'

export type TradeMarker =
  | { id: string; index: number; date: string; kind: 'buy'; lots: Holding[] }
  | { id: string; index: number; date: string; kind: 'sell'; sales: HoldingSale[] }

export type TradeMarkerSummary = {
  kind: 'buy' | 'sell'
  ariaLabel: string
  tickerLabel?: string
  qtyLabel?: string
  priceLabel?: string
  dateLabel: string
  primary: string
  result?: { text: string; tone: 'profit' | 'loss' }
}

export type MarkerPopoverPlacement = {
  bars: boolean
  leftPct: number
  pointTopPct: number
  above: boolean
  groupIndex: number
  groupSize: number
}

export function markerPopoverStyle({
  bars,
  leftPct,
  pointTopPct,
  above,
  groupIndex,
  groupSize,
}: MarkerPopoverPlacement): {
  left?: string
  right?: string
  top?: string
  bottom?: string
  maxWidth: string
} {
  const horizontal = leftPct > 50
    ? {
        right: `calc(${(100 - leftPct).toFixed(2)}% + 12px)`,
        maxWidth: `min(220px, calc(${leftPct.toFixed(2)}% - 14px))`,
      }
    : {
        left: `calc(${leftPct.toFixed(2)}% + 12px)`,
        maxWidth: `min(220px, calc(${(100 - leftPct).toFixed(2)}% - 14px))`,
      }

  if (bars) {
    return { ...horizontal, bottom: `${4 + (groupSize - 1 - groupIndex) * 20}px` }
  }
  if (above) {
    return { ...horizontal, bottom: `calc(${(100 - pointTopPct).toFixed(2)}% + ${10 + (groupSize - 1 - groupIndex) * 20}px)` }
  }
  if (pointTopPct > 60) {
    return { ...horizontal, bottom: `calc(${(100 - pointTopPct).toFixed(2)}% - ${28 + groupIndex * 20}px)` }
  }
  return { ...horizontal, top: `calc(${pointTopPct.toFixed(2)}% + ${10 + groupIndex * 20}px)` }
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

const formatQty = (value: number, ticker?: string) => {
  if (ticker === 'BTC' && Math.abs(value) < 0.01) return `${Math.round(value * 1e8).toLocaleString('ru-RU')} сат`
  if (Math.abs(value) < 1) return value.toLocaleString('ru-RU', { maximumSignificantDigits: 4 })
  return value.toLocaleString('ru-RU', { maximumFractionDigits: 2 })
}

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
  const isBuy = marker.kind === 'buy'
  const items = isBuy ? marker.lots : marker.sales
  const tickers = [...new Set(items.map(item => item.ticker).filter(Boolean))]
  const singleTicker = tickers.length === 1
  const tickerLabel = total && tickers.length ? (singleTicker ? tickers[0] : formatTickers(tickers)) : undefined
  const dateLabel = formatDateRange(isBuy ? marker.lots.map(lot => lot.bought_at) : marker.sales.map(sale => sale.sold_at))
  const byCurrency = isBuy
    ? sumByCurrency(marker.lots, lot => lot.cost_currency, lot => lot.cost)
    : sumByCurrency(marker.sales, sale => sale.currency, sale => sale.proceeds)

  const primary = byCurrency.length === 1
    ? formatMoney(byCurrency[0][1], byCurrency[0][0])
    : byCurrency.map(([currency, amount]) => formatMoney(amount, currency)).join(' + ')

  const title = `${isBuy ? 'Покупка' : 'Продажа'}${total && singleTicker ? ` ${tickers[0]}` : ''}`
  const ariaLabel = `${title} ${dateLabel}: ${primary}`

  if (byCurrency.length !== 1) {
    return { kind: marker.kind, ariaLabel, tickerLabel, dateLabel, primary }
  }

  const [currency, amount] = byCurrency[0]
  const quantity = items.reduce((sum, item) => sum + item.quantity, 0)
  const canShowQty = (!total || singleTicker) && quantity > 0
  const countSuffix = items.length > 1 ? ` (×${items.length})` : ''
  const qtyLabel = canShowQty ? `${isBuy ? '+' : '−'}${formatQty(quantity, singleTicker ? tickers[0] : undefined)} шт.${countSuffix}` : undefined
  const priceLabel = canShowQty ? `${items.length > 1 ? 'ср. по ' : 'по '}${formatPrice(amount / quantity, currency)}` : undefined

  if (isBuy) {
    return { kind: 'buy', ariaLabel, tickerLabel, qtyLabel, priceLabel, dateLabel, primary }
  }

  const profit = marker.sales.reduce((sum, sale) => sum + sale.profit, 0)
  return {
    kind: 'sell',
    ariaLabel,
    tickerLabel,
    qtyLabel,
    priceLabel,
    dateLabel,
    primary,
    result: { text: signedMoney(profit, currency), tone: profit >= 0 ? 'profit' : 'loss' },
  }
}
