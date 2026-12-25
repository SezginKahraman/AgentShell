import type { ReactNode } from 'react'
import { AtSign } from 'lucide-react'
import { cn } from './ui'

// ChatLink ajanın robotu ya da adıdır; tıklayınca sohbeti açar. Hangi sohbetten geldiği bilinmeyen ad düz yazı kalır. hidden, adın yanındaki robotu klavye ve
// ekran okuyucu için ikinci kez saymaz.
export function ChatLink({ id, name, onOpenChat, color, className, hidden, children }: { id?: string; name: string; onOpenChat: (id: string) => void; color?: string; className?: string; hidden?: boolean; children: ReactNode }) {
  if (!id) return <span className={className} style={{ color }}>{children}</span>
  return <button type="button" title={`${name} sohbetini aç`} aria-hidden={hidden || undefined} tabIndex={hidden ? -1 : undefined} style={{ color }} className={cn('cursor-pointer border-0 bg-transparent p-0 text-left hover:underline', className)} onClick={() => onOpenChat(id)}>{children}</button>
}

// rowAction ajan satırındaki küçük simge düğmelerinin görünümüdür.
export const rowAction = 'cursor-pointer rounded border-0 bg-transparent p-0.5 text-muted hover:text-strong [&_svg]:size-4'

// MentionButton ajanın adını yazı kutusuna koyar.
export function MentionButton({ name, onClick }: { name: string; onClick: () => void }) {
  return <button type="button" aria-label={`@${name} yaz`} title={`@${name} yaz`} className={rowAction} onClick={onClick}><AtSign /></button>
}
