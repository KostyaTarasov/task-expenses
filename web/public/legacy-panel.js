(() => {
  const { pathname, search, hash } = window.location
  if (pathname === '/' && new URLSearchParams(hash.slice(1)).get('tgWebAppData')) {
    window.location.replace('/app' + search + hash)
  }
})()
