export function createUpdateCheck(current: string, readVersion: () => Promise<string>, canReload: () => boolean, reload: () => void) {
  let checking = false
  let reloading = false
  return async () => {
    if (checking || reloading || !current || !canReload()) return
    checking = true
    try {
      const latest = await readVersion()
      if (latest && latest !== current && canReload()) {
        reloading = true
        reload()
      }
    } catch {
      return
    } finally {
      checking = false
    }
  }
}

function assets(page: Document) {
  const scripts = Array.from(page.querySelectorAll<HTMLScriptElement>('script[type="module"][src]'))
    .map(script => script.getAttribute('src') ?? '')
    .filter(src => src.startsWith('/assets/'))
  if (!scripts.length) return ''
  const styles = Array.from(page.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"][href]'))
    .map(link => link.getAttribute('href') ?? '')
    .filter(href => href.startsWith('/assets/'))
  return JSON.stringify([...scripts, ...styles].sort())
}

export function setupAppUpdate(onActivated: (callback: () => void) => void) {
  const canReload = () => document.visibilityState === 'visible'
    && !document.querySelector('form, .modal, .receipt-form, .receipt-editor, [aria-busy="true"]')
    && !document.activeElement?.matches('input, textarea, select, [contenteditable="true"]')
  const check = createUpdateCheck(assets(document), async () => {
    const controller = new AbortController()
    const timeout = window.setTimeout(() => controller.abort(), 10000)
    try {
      const response = await fetch('/index.html', { cache: 'no-store', signal: controller.signal })
      if (!response.ok || !response.headers.get('content-type')?.includes('text/html')) return ''
      return assets(new DOMParser().parseFromString(await response.text(), 'text/html'))
    } finally {
      window.clearTimeout(timeout)
    }
  }, canReload, () => window.location.reload())
  document.addEventListener('visibilitychange', check)
  window.addEventListener('pageshow', check)
  onActivated(check)
  void check()
}
