import { t } from './i18n.ts'
import { api } from './api'
import { backStack } from './backStack'

type WebApp = {
  initData: string
  version: string
  platform: string
  isVersionAtLeast: (version: string) => boolean
  ready: () => void
  close: () => void
  expand: () => void
  disableVerticalSwipes: () => void
  setHeaderColor: (color: string) => void
  setBackgroundColor: (color: string) => void
  openTelegramLink: (url: string) => void
  shareMessage?: (id: string, callback: (sent: boolean) => void) => void
  requestChat?: (id: string, callback: (sent: boolean) => void) => void
  switchInlineQuery?: (query: string, chatTypes: string[]) => void
  showConfirm: (message: string, callback: (ok: boolean) => void) => void
  colorScheme: 'light' | 'dark'
  BackButton: { show: () => void; hide: () => void; onClick: (callback: () => void) => void; offClick: (callback: () => void) => void }
  MainButton: { setText: (text: string) => void; setParams: (params: { color: string; text_color: string }) => void; show: () => void; hide: () => void; enable: () => void; disable: () => void; onClick: (callback: () => void) => void; showProgress: () => void; hideProgress: () => void }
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
const launchQuery = new URLSearchParams(window.location.search)

export const telegramInitData = launchParams.get('tgWebAppData') || webApp?.initData

export const panelToken = launchQuery.get('t') || ''

function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || ''
  } catch {
    return ''
  }
}

export const telegramClient = {
  version: launchParams.get('tgWebAppVersion') || webApp?.version || '',
  platform: launchParams.get('tgWebAppPlatform') || webApp?.platform || 'unknown',
  time_zone: browserTimeZone(),
}

export const inTelegram = !!(telegramInitData || panelToken)

export const sharePreparedMessage = webApp?.shareMessage && webApp.isVersionAtLeast('8.0')
  ? (id: string) => new Promise<boolean>(resolve => webApp.shareMessage!(id, resolve))
  : undefined

const webView = (window as { Telegram?: { WebView?: { receiveEvent: (event: string, data: object) => void } } }).Telegram?.WebView

export const requestReceiptContacts = webApp?.requestChat && webApp.isVersionAtLeast('9.6') && ['tdesktop', 'macos'].includes(telegramClient.platform)
  ? (id: string) => new Promise<boolean>(resolve => {
    webView?.receiveEvent('requested_chat_failed', {})
    webApp.requestChat!(id, resolve)
  })
  : undefined

export function openPrivateInlineQuery(query: string) {
  if (!webApp?.switchInlineQuery || !webApp.isVersionAtLeast('6.7')) return false
  try {
    webApp.switchInlineQuery(query, ['users'])
    return true
  } catch {
    return false
  }
}

export const closeTelegramApp = webApp && inTelegram ? () => {
  setClosingConfirmation(false)
  webApp.close()
} : undefined

export function setClosingConfirmation(enabled: boolean) {
  if (!webApp || !inTelegram || !webApp.isVersionAtLeast('6.2')) return
  if (enabled) webApp.enableClosingConfirmation()
  else webApp.disableClosingConfirmation()
}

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
    let modalDirty = false
    document.addEventListener('input', event => {
      if (!(event.target instanceof Element) || !event.target.closest('.modal')) return
      modalDirty = true
      setClosingConfirmation(true)
    })
    new MutationObserver(() => {
      if (!modalDirty || document.querySelector('.modal')) return
      modalDirty = false
      setClosingConfirmation(false)
    }).observe(document.body, { childList: true, subtree: true })
  }
  watchMainButton(webApp)
}

function watchMainButton(app: WebApp) {
  let submit: HTMLButtonElement | null = null
  let shown = ''
  app.MainButton.onClick(() => {
    if (!submit || submit.matches(':disabled')) return
    if (document.activeElement instanceof HTMLElement && submit.form?.contains(document.activeElement)) document.activeElement.blur()
    submit.form?.requestSubmit(submit)
  })
  const sync = () => {
    submit = document.querySelector<HTMLButtonElement>('form.modal button[type="submit"], .receipt-share-form button[type="submit"]')
    const disabled = submit?.matches(':disabled')
    const saving = submit?.form?.classList.contains('receipt-share-form') && submit.form.getAttribute('aria-busy') === 'true'
    const state = submit ? `${submit.textContent ?? ''}|${disabled}|${saving}` : ''
    if (state === shown) return
    shown = state
    document.documentElement.classList.toggle('tg-main-button', !!submit)
    if (!submit) {
      app.MainButton.hide()
      app.MainButton.hideProgress()
      return
    }
    app.MainButton.setText(submit.textContent || t('Сохранить'))
    const styles = getComputedStyle(document.documentElement)
    const buttonColor = styles.getPropertyValue('--app-button').trim() || '#332553'
    const textColor = styles.getPropertyValue('--app-button-text').trim() || '#FFFDF9'
    app.MainButton.setParams({ color: buttonColor, text_color: textColor })
    if (saving) app.MainButton.showProgress()
    else {
      app.MainButton.hideProgress()
      if (disabled) app.MainButton.disable()
      else app.MainButton.enable()
    }
    app.MainButton.show()
  }
  new MutationObserver(sync).observe(document.body, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['disabled', 'aria-busy'] })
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

export function openReceiptInBot(id: string): Promise<void> {
  if (!webApp || !inTelegram) return Promise.resolve()
  return api.receiptTelegram(id)
    .then(({ link }) => {
      webApp.openTelegramLink(link)
      if (closeTelegramApp) closeTelegramApp()
    })
    .catch(() => window.alert(t('Не удалось открыть карточку чека. Попробуй ещё раз.')))
}
