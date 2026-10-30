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
  showConfirm: (message: string, callback: (ok: boolean) => void) => void
  colorScheme: 'light' | 'dark'
  BackButton: { show: () => void; hide: () => void; onClick: (callback: () => void) => void; offClick: (callback: () => void) => void }
}

export const telegramInitData = new URLSearchParams(window.location.hash.slice(1)).get('tgWebAppData')

const webApp = (window as { Telegram?: { WebApp?: WebApp } }).Telegram?.WebApp

export function setupTelegram() {
  if (!webApp || !telegramInitData) return
  webApp.ready()
  webApp.expand()
  document.documentElement.style.colorScheme = webApp.colorScheme
  if (webApp.isVersionAtLeast('6.1')) {
    webApp.setHeaderColor('secondary_bg_color')
    webApp.setBackgroundColor('secondary_bg_color')
  }
  if (webApp.isVersionAtLeast('7.7')) webApp.disableVerticalSwipes()
  if ((webApp.platform === 'ios' || webApp.platform === 'android') && webApp.isVersionAtLeast('8.0')) webApp.requestFullscreen()
}

export function confirmAction(message: string): Promise<boolean> {
  if (webApp && telegramInitData && webApp.isVersionAtLeast('6.2')) return new Promise(resolve => webApp.showConfirm(message, resolve))
  return Promise.resolve(window.confirm(message))
}

export function showBackButton(onBack: () => void) {
  if (!webApp || !telegramInitData || !webApp.isVersionAtLeast('6.1')) return undefined
  webApp.BackButton.onClick(onBack)
  webApp.BackButton.show()
  return () => {
    webApp.BackButton.offClick(onBack)
    webApp.BackButton.hide()
  }
}

export function openReceiptInBot(event: { preventDefault: () => void }, id: string) {
  if (!webApp || !telegramInitData) return
  event.preventDefault()
  api.receiptTelegram(id)
    .then(({ link }) => webApp.openTelegramLink(link))
    .catch(() => window.location.assign(`/api/receipts/${encodeURIComponent(id)}/telegram`))
}
