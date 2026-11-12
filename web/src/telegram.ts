import { api } from './api'
import { backStack } from './backStack'

type WebApp = {
  initData: string
  version: string
  platform: string
  isVersionAtLeast: (version: string) => boolean
  ready: () => void
  expand: () => void
  disableVerticalSwipes: () => void
  setHeaderColor: (color: string) => void
  setBackgroundColor: (color: string) => void
  openTelegramLink: (url: string) => void
  showConfirm: (message: string, callback: (ok: boolean) => void) => void
  colorScheme: 'light' | 'dark'
  BackButton: { show: () => void; hide: () => void; onClick: (callback: () => void) => void; offClick: (callback: () => void) => void }
  MainButton: { setText: (text: string) => void; setParams: (params: { color: string; text_color: string }) => void; show: () => void; hide: () => void; enable: () => void; disable: () => void; onClick: (callback: () => void) => void }
  HapticFeedback: { impactOccurred: (style: 'light') => void }
  enableClosingConfirmation: () => void
  disableClosingConfirmation: () => void
  addToHomeScreen: () => void
  checkHomeScreenStatus: (callback: (status: string) => void) => void
  onEvent: (event: string, callback: () => void) => void
  offEvent: (event: string, callback: () => void) => void
  CloudStorage: { getItem: (key: string, callback: (error: string | null, value?: string) => void) => void; setItem: (key: string, value: string) => void }
}

const webApp = (window as { Telegram?: { WebApp?: WebApp } }).Telegram?.WebApp

const launchParams = new URLSearchParams(window.location.hash.slice(1))

export const telegramInitData = launchParams.get('tgWebAppData')

export const telegramClient = {
  version: launchParams.get('tgWebAppVersion') || webApp?.version || '',
  platform: launchParams.get('tgWebAppPlatform') || webApp?.platform || 'unknown',
}

export const inTelegram = !!(telegramInitData || webApp?.initData)

export function setupAppearance() {
  const systemTheme = window.matchMedia('(prefers-color-scheme: dark)')
  const syncAppearance = () => {
    const theme = webApp && inTelegram ? webApp.colorScheme : systemTheme.matches ? 'dark' : 'light'
    document.documentElement.dataset.theme = theme
    document.documentElement.style.colorScheme = theme
    if (webApp && inTelegram && webApp.isVersionAtLeast('6.1')) {
      const background = getComputedStyle(document.documentElement).getPropertyValue('--app-background').trim()
      webApp.setHeaderColor(webApp.isVersionAtLeast('6.9') ? background : 'secondary_bg_color')
      webApp.setBackgroundColor(background)
    }
  }
  syncAppearance()
  systemTheme.addEventListener('change', syncAppearance)
  if (webApp && inTelegram) webApp.onEvent('themeChanged', syncAppearance)
}

export function setupTelegram() {
  if (!webApp || !inTelegram) return
  webApp.ready()
  webApp.expand()
  if (webApp.isVersionAtLeast('7.7')) webApp.disableVerticalSwipes()
  document.documentElement.classList.toggle('tg-pages', hasBackButton)
  if (webApp.isVersionAtLeast('6.2')) {
    const forms = '.modal, .receipt-form'
    document.addEventListener('input', event => {
      if (event.target instanceof Element && event.target.closest(forms)) webApp.enableClosingConfirmation()
    })
    new MutationObserver(() => {
      if (!document.querySelector(forms)) webApp.disableClosingConfirmation()
    }).observe(document.body, { childList: true, subtree: true })
  }
  watchMainButton(webApp)
}

function watchMainButton(app: WebApp) {
  let submit: HTMLButtonElement | null = null
  let shown = ''
  app.MainButton.onClick(() => submit?.form?.requestSubmit(submit))
  const sync = () => {
    submit = document.querySelector<HTMLButtonElement>('form.modal button[type="submit"]')
    const state = submit ? `${submit.textContent ?? ''}|${submit.disabled}` : ''
    if (state === shown) return
    shown = state
    document.documentElement.classList.toggle('tg-main-button', !!submit)
    if (!submit) {
      app.MainButton.hide()
      return
    }
    app.MainButton.setText(submit.textContent || 'Сохранить')
    const styles = getComputedStyle(document.documentElement)
    const buttonColor = styles.getPropertyValue('--app-button').trim() || '#332553'
    const textColor = styles.getPropertyValue('--app-button-text').trim() || '#FFFDF9'
    app.MainButton.setParams({ color: buttonColor, text_color: textColor })
    if (submit.disabled) app.MainButton.disable()
    else app.MainButton.enable()
    app.MainButton.show()
  }
  new MutationObserver(sync).observe(document.body, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['disabled'] })
}

export function watchHomeScreen(callback: (canAdd: boolean) => void) {
  if (!webApp || !inTelegram || !webApp.isVersionAtLeast('8.0')) return
  webApp.checkHomeScreenStatus(status => callback(status === 'missed'))
  webApp.onEvent('homeScreenAdded', () => callback(false))
}

export function addToHomeScreen() {
  webApp?.addToHomeScreen()
}

export function onTelegramActivated(callback: () => void) {
  if (!webApp || !inTelegram || !webApp.isVersionAtLeast('8.0')) return
  webApp.onEvent('activated', callback)
  return () => webApp.offEvent('activated', callback)
}

export function loadSetting(key: string, callback: (value: string) => void) {
  if (webApp && inTelegram && webApp.isVersionAtLeast('6.9')) {
    webApp.CloudStorage.getItem(key, (error, value) => { if (!error && value) callback(value) })
    return
  }
  try {
    const value = window.localStorage.getItem(key)
    if (value) callback(value)
  } catch {
    return
  }
}

export function saveSetting(key: string, value: string) {
  if (webApp && inTelegram && webApp.isVersionAtLeast('6.9')) {
    webApp.CloudStorage.setItem(key, value)
    return
  }
  try {
    window.localStorage.setItem(key, value)
  } catch {
    return
  }
}

let lastHaptic = 0

export function hapticSelection() {
  const now = Date.now()
  if (!webApp || !inTelegram || !webApp.isVersionAtLeast('6.1') || now - lastHaptic < 35) return
  lastHaptic = now
  webApp.HapticFeedback.impactOccurred('light')
}

export function confirmAction(message: string): Promise<boolean> {
  if (webApp && inTelegram && webApp.isVersionAtLeast('6.2')) return new Promise(resolve => webApp.showConfirm(message, resolve))
  return Promise.resolve(window.confirm(message))
}

const hasBackButton = !!webApp && inTelegram && webApp.isVersionAtLeast('6.1')

const pushBackButton = webApp && hasBackButton ? backStack(webApp.BackButton) : undefined

export function showBackButton(onBack: () => void) {
  return pushBackButton?.(onBack)
}

export function openReceiptInBot(event: { preventDefault: () => void }, id: string) {
  if (!webApp || !inTelegram) return
  event.preventDefault()
  api.receiptTelegram(id)
    .then(({ link }) => webApp.openTelegramLink(link))
    .catch(() => window.location.assign(`/api/receipts/${encodeURIComponent(id)}/telegram`))
}
