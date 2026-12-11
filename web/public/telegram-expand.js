(() => {
  const app = window.Telegram?.WebApp
  if (app?.initData || (app?.platform && app.platform !== 'unknown')) app.expand?.()
})()
