import { Undo2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { agentTitle } from './agents'
import { ModalClose } from './modalClose'
import type { AgentSession } from './types'
import { button, buttonPrimary, cn, modalFoot, modalScrim, modalShell, modalTitle } from './ui'

// Hızlı "Takipten çıkar": boşta, uyuyan ya da biten agent hemen bırakılır (onaysız) ve "Geri al" bildirimi çıkar; çalışan ya da onay bekleyen agent küçük bir onay ister.
// Bırakmak kalıcı silme değildir: konuşma dosyası ve veritabanı satırları durur, yalnız takip bayrağı kalkar; geri alma aynı uç ile yeniden takibe alır.

// UntrackOptions bırakma isteğinin seçenekleridir: stop açıksa panelden çalıştırılan ve çalışan konuşmaların turu da durdurulur.
export interface UntrackOptions { stop: boolean }
export type UntrackFn = (agents: AgentSession[], options: UntrackOptions) => Promise<void>

// isBusy agent'ın şu an çalıştığını ya da kullanıcıdan onay beklediğini söyler (bırakmadan önce onay gerekir).
export const isBusy = (agent: Pick<AgentSession, 'effective_state'>) => agent.effective_state === 'working' || agent.effective_state === 'needs_approval'
// ownsProcess AgentShell'in kendi sohbet sürecinin çalıştırdığı (web_run) ve şu an meşgul olan agent'tır; "Çalışmayı da durdur" yalnız bunlar için anlamlıdır.
export const ownsProcess = (agent: Pick<AgentSession, 'effective_state' | 'web_run'>) => isBusy(agent) && !!agent.web_run

// UntrackConfirm çalışan agent'ı bırakmadan önce sorar. Birden çok agent'ta (toplu) kural aynıdır: içlerinden biri meşgulse sorulur.
export function UntrackConfirm({ agents, onCancel, onConfirm }: { agents: AgentSession[]; onCancel: () => void; onConfirm: (options: UntrackOptions) => void }) {
  const busy = agents.filter(isBusy)
  const stoppable = agents.filter(ownsProcess)
  const [stop, setStop] = useState(true)
  const single = agents.length === 1
  return <><button type="button" className={modalScrim} aria-label="Vazgeç" onClick={onCancel} />
    <section className={cn(modalShell, 'w-[min(440px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="untrack-confirm-title" data-testid="untrack-confirm"><ModalClose />
      <h2 className={modalTitle} id="untrack-confirm-title">{single ? 'Bu agent şu an çalışıyor. Takipten çıkarılsın mı?' : `Seçili agent'lardan ${busy.length} tanesi şu an çalışıyor. Takipten çıkarılsın mı?`}</h2>
      <p className="m-0 text-[13px] leading-5 text-muted">{single ? agentTitle(agents[0]) : agents.map(agentTitle).join(', ')} takipten çıkarılır; konuşma kaydı silinmez ve istediğin zaman geri alabilirsin.</p>
      {stoppable.length > 0 && <label className="mt-4 flex cursor-pointer items-center gap-2 text-[13px] font-semibold text-strong"><input type="checkbox" className="size-4 accent-accent" checked={stop} onChange={event => setStop(event.target.checked)} data-testid="untrack-stop" />Çalışmayı da durdur</label>}
      <footer className={modalFoot}><button type="button" className={button} data-testid="untrack-confirm-cancel" onClick={onCancel}>Vazgeç</button><button type="button" className={cn(button, buttonPrimary)} data-testid="untrack-confirm-ok" onClick={() => onConfirm({ stop: stoppable.length > 0 && stop })}>Takipten çıkar</button></footer>
    </section></>
}

// useUntrackFlow bırakma isteğini yönetir: meşgul agent yoksa hemen bırakır, varsa onay penceresini açar. dialog çağıranın çizeceği pencere öğesidir.
export function useUntrackFlow(onUntrack?: UntrackFn): { request: (agents: AgentSession[]) => void; dialog: ReactNode } {
  const [pending, setPending] = useState<AgentSession[] | null>(null)
  const run = (agents: AgentSession[], options: UntrackOptions) => { void onUntrack?.(agents, options) }
  return {
    request: agents => {
      if (!agents.length || !onUntrack) return
      if (agents.some(isBusy)) setPending(agents)
      else run(agents, { stop: false })
    },
    dialog: pending && <UntrackConfirm agents={pending} onCancel={() => setPending(null)} onConfirm={options => { const list = pending; setPending(null); run(list, options) }} />,
  }
}

export interface UndoState { ids: string[]; text: string }
export const UNDO_MS = 6000

// UndoToast bırakmanın "Geri al" bildirimidir: 6 saniye görünür; Geri al aynı agent'ları yeniden takibe alır.
export function UndoToast({ undo, onUndo, onDismiss }: { undo: UndoState; onUndo: () => void; onDismiss: () => void }) {
  useEffect(() => {
    const timer = window.setTimeout(onDismiss, UNDO_MS)
    return () => window.clearTimeout(timer)
  }, [undo, onDismiss])
  return <div className="fixed bottom-5 left-1/2 z-[60] flex -translate-x-1/2 items-center gap-3 rounded-xl bg-hero py-2.5 pr-2.5 pl-4 text-[13px] font-semibold text-white shadow-[0_12px_32px_-8px_rgba(0,0,0,.4)]" role="status" data-testid="untrack-toast">
    <span data-testid="untrack-toast-text">{undo.text}</span>
    <button type="button" className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border-0 bg-white/15 px-3 text-[13px] font-bold text-white hover:bg-white/25 [&_svg]:size-3.5" data-testid="untrack-undo" onClick={onUndo}><Undo2 aria-hidden="true" />Geri al</button>
  </div>
}
