import { api } from './api'

export const telegramInitData = new URLSearchParams(window.location.hash.slice(1)).get('tgWebAppData')

export function postTelegramEvent(event: string, data?: object) {
  const proxy = (window as { TelegramWebviewProxy?: { postEvent: (event: string, data?: string) => void } }).TelegramWebviewProxy
  if (proxy) proxy.postEvent(event, data && JSON.stringify(data))
  else if (window.parent !== window) window.parent.postMessage(JSON.stringify({ eventType: event, eventData: data }), 'https://web.telegram.org')
}

export function openReceiptInBot(event: { preventDefault: () => void }, id: string) {
  if (!telegramInitData) return
  event.preventDefault()
  api.receiptTelegram(id)
    .then(({ link }) => {
      const url = new URL(link)
      postTelegramEvent('web_app_open_tg_link', { path_full: url.pathname + url.search })
    })
    .catch(() => window.location.assign(`/api/receipts/${encodeURIComponent(id)}/telegram`))
}
