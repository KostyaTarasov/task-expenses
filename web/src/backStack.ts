type BackButton = { onClick: (callback: () => void) => void; offClick: (callback: () => void) => void; show: () => void; hide: () => void }

export function backStack(button: BackButton) {
  const handlers: (() => void)[] = []
  const goBack = () => handlers[handlers.length - 1]?.()
  return (onBack: () => void) => {
    handlers.push(onBack)
    button.offClick(goBack)
    button.onClick(goBack)
    button.show()
    return () => {
      handlers.splice(handlers.lastIndexOf(onBack), 1)
      if (handlers.length) return
      button.offClick(goBack)
      button.hide()
    }
  }
}
