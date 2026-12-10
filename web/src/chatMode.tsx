import { Check, ChevronDown } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ChatMode } from './types'
import { cn } from './ui'

// Sohbet izin kipleri. Claude Code 2.1.340 bu beşini hem --permission-mode ile hem set_permission_mode ile kabul eder (gerçek ikiliyle doğrulandı).
// bypassPermissions hiçbir yerde sunulmaz ve sunucu 400 verir: bu bir boşluk değil, ilke kararıdır.
export const PERMISSION_MODES: ChatMode[] = ['default', 'acceptEdits', 'plan', 'auto', 'dontAsk']
export const CHAT_MODE_LABEL: Record<ChatMode, string> = { default: 'Varsayılan', acceptEdits: 'Düzenlemeleri kabul et', plan: 'Plan', auto: 'Otomatik', dontAsk: 'Yalnız izinliler' }
// CHAT_MODE_HINT her kipin tek satırlık Türkçe açıklamasıdır.
export const CHAT_MODE_HINT: Record<ChatMode, string> = {
  default: 'Her işlem için sorar',
  acceptEdits: 'Dosya düzenlemelerini sormadan kabul eder',
  plan: 'Yalnız plan çıkarır, değişiklik yapmaz',
  auto: 'Güvenli görülen adımları kendisi onaylar',
  dontAsk: 'Sormaz; izin listendeki araçları çalıştırır, gerisini reddeder',
}
export const isChatMode = (value: unknown): value is ChatMode => typeof value === 'string' && (PERMISSION_MODES as string[]).includes(value)

// ModeMenu composer altbilgisindeki izin kipi seçicisidir: düğme geçerli kipi gösterir, açılan liste her kipi adı ve tek satırlık açıklamasıyla sunar.
export function ModeMenu({ mode, busy, onChange }: { mode: ChatMode; busy?: boolean; onChange: (mode: ChatMode) => void }) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const onDown = (event: MouseEvent) => { if (ref.current && !ref.current.contains(event.target as Node)) setOpen(false) }
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => { document.removeEventListener('mousedown', onDown); document.removeEventListener('keydown', onKey) }
  }, [open])
  return <div ref={ref} className="relative shrink-0">
    <button type="button" aria-haspopup="listbox" aria-expanded={open} aria-label="İzin modu" title={`İzin modu: ${CHAT_MODE_HINT[mode]}`} disabled={busy} data-testid="chat-mode" data-mode={mode}
      className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-line bg-surface px-2.5 text-[12px] font-semibold text-strong outline-none hover:bg-hover focus-visible:border-blue disabled:cursor-wait disabled:opacity-60 [&_svg]:size-3.5" onClick={() => setOpen(value => !value)}>
      {CHAT_MODE_LABEL[mode]}<ChevronDown aria-hidden="true" />
    </button>
    {open && <div role="listbox" aria-label="İzin modu" className="absolute bottom-full left-0 z-30 mb-1.5 w-[372px] max-w-[88vw] rounded-xl border border-line bg-surface p-1 shadow-card" data-testid="chat-mode-list">
      {PERMISSION_MODES.map(item => <button key={item} type="button" role="option" aria-selected={item === mode} data-testid={`chat-mode-option-${item}`}
        className={cn('flex w-full cursor-pointer items-start gap-2 rounded-lg border-0 px-2.5 py-2 text-left hover:bg-hover', item === mode ? 'bg-hover' : 'bg-transparent')} onClick={() => { setOpen(false); if (item !== mode) onChange(item) }}>
        <span className="mt-0.5 flex size-4 shrink-0 items-center justify-center text-green-strong [&_svg]:size-3.5">{item === mode && <Check aria-hidden="true" />}</span>
        <span className="flex min-w-0 flex-col gap-px"><span className="text-[13px] leading-[18px] font-bold text-strong">{CHAT_MODE_LABEL[item]}</span><span className="text-[12px] leading-4 text-muted">{CHAT_MODE_HINT[item]}</span></span>
      </button>)}
    </div>}
  </div>
}
