(() => {
  const { pathname, search, hash } = window.location
  if (pathname !== '/') return
  const query = new URLSearchParams(search)
  const fragment = new URLSearchParams(hash.slice(1))
  const receiptID = /^[a-f0-9]{32}$/
  const legacyPanelLink = fragment.get('tgWebAppData') ||
    receiptID.test(fragment.get('receipt') ?? '') ||
    receiptID.test(query.get('receipt') ?? '') ||
    ['expired', 'telegram-unavailable'].includes(query.get('login')) ||
    ['operations', 'finances', 'settlements'].includes(query.get('tab')) ||
    /^[ei][1-9][0-9]{0,18}$/.test(query.get('operation') ?? '')
  if (legacyPanelLink) window.location.replace('/app' + search + hash)
})()
