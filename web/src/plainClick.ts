import type { MouseEvent } from 'react'

// plainClick bağlantıyı uygulama içinde açar; değiştirici tuşlu tık yeni sekme için bağlantıya bırakılır.
export const plainClick = (event: MouseEvent, open: () => void) => {
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.button !== 0) return
  event.preventDefault()
  open()
}
