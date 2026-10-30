import { api } from './api'

type WebApp = {
  platform: string
  isVersionAtLeast: (version: string) => boolean
  ready: () => void
  expand: () => void
  requestFullscreen: () => void
  disableVerticalSwipes: () => void
  setHeaderColor: (color: string) => void
  setBackgroundColor: (color: string) => void
  openTelegramLink: (url: string) => void
}

export const telegramInitData = new URLSearchParams(window.location.hash.slice(1)).get('tgWebAppData')

const webApp = (window as { Telegram?: { WebApp?: WebApp } }).Telegram?.WebApp

export function setupTelegram() {
  if (!webApp || !telegramInitData) return
  webApp.ready()
  webApp.expand()
  if (webApp.isVersionAtLeast('6.1')) {
    webApp.setHeaderColor('#f5f7f5')
    webApp.setBackgroundColor('#f5f7f5')
  }
  if (webApp.isVersionAtLeast('7.7')) webApp.disableVerticalSwipes()
  if ((webApp.platform === 'ios' || webApp.platform === 'android') && webApp.isVersionAtLeast('8.0')) webApp.requestFullscreen()
}

export function openReceiptInBot(event: { preventDefault: () => void }, id: string) {
  if (!webApp || !telegramInitData) return
  event.preventDefault()
  api.receiptTelegram(id)
    .then(({ link }) => webApp.openTelegramLink(link))
    .catch(() => window.location.assign(`/api/receipts/${encodeURIComponent(id)}/telegram`))
}
