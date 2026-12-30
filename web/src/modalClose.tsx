import { X } from 'lucide-react'
import { cn, iconButtonGhost } from './ui'

// Penceredeki kapat düğmesi: örtünün (önceki kardeş) kendi iptal davranışını tetikler.
export function ModalClose() {
  return <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Pencereyi kapat" title="Kapat (Esc)" onClick={event => (event.currentTarget.closest('[role="dialog"]')?.previousElementSibling as HTMLElement | null)?.click()}><X /></button>
}
