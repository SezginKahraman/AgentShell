import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Undo2, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { buildFeed } from './loungeFeed'
import type { LoungeMessage } from './types'
import { button, buttonSmall, cn, field, iconButtonGhost, modalScrim, modalShell } from './ui'

const PAGE = 100
const stamp = (at: string) => new Date(at).toLocaleString('tr-TR', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })

// DoneDialog "bakıldı" diye akıştan ayrılan konuşmaları yeniden eskiye gösterir. from doluysa o mesajdan başlar (favoriden açılan mesaj). line bir satırı akıştaki gibi çizer.
export function DoneDialog({ api, from, line, onClose, onBack }: { api: Pick<AgentShellApi, 'loungeDone' | 'markLoungeDone'>; from?: number; line: (item: LoungeMessage, nested: boolean) => ReactNode; onClose: () => void; onBack: () => void }) {
  const [messages, setMessages] = useState<LoungeMessage[] | null>(null)
  const [more, setMore] = useState(false)
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  const dialog = useRef<HTMLDivElement>(null), close = useRef(onClose)
  close.current = onClose
  const failed = (cause: unknown) => setError(cause instanceof Error ? cause.message : 'Bakılanlar okunamadı')
  const wanted = query.trim()
  // Arama sunucudadır, yüklenmemiş eskileri de bulur. from ile açılınca o mesaja kadar olan sayfalar birlikte yüklenir ki cevapları da görünsün.
  useEffect(() => {
    let live = true
    const read = async () => {
      try {
        let list = await api.loungeDone(undefined, wanted), full = !wanted && list.length >= PAGE
        while (live && !wanted && from && full && list[0].id > from) {
          const older = await api.loungeDone(list[0].id)
          full = older.length >= PAGE
          list = [...older, ...list]
        }
        if (live) { setMessages(list); setMore(full); setError('') }
      } catch (cause) { if (live) failed(cause) }
    }
    const timer = window.setTimeout(() => void read(), wanted ? 250 : 0)
    return () => { live = false; window.clearTimeout(timer) }
  }, [api, from, wanted])
  const loadOlder = async () => {
    try {
      const older = await api.loungeDone(messages?.[0]?.id)
      setMessages(current => [...older, ...current ?? []])
      setMore(older.length >= PAGE)
    } catch (cause) { failed(cause) }
  }
  // Favoriden açılan mesaj ekrana getirilir.
  const shown = !!messages
  useEffect(() => { if (shown && from) dialog.current?.querySelector(`[data-message="${from}"]`)?.scrollIntoView?.({ block: 'center' }) }, [shown, from])
  useEffect(() => {
    dialog.current?.focus()
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') close.current() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
  const restore = async (id: number, ids: number[]) => {
    try {
      await api.markLoungeDone([id], true)
      setMessages(current => current?.filter(item => !ids.includes(item.id)) ?? null)
      onBack()
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Geri alınamadı') }
  }
  const talks = buildFeed(messages ?? [], { steps: false }).flatMap(block => block.kind === 'talk' ? [{ root: block.root, all: [block.root, ...block.replies] }] : []).reverse()
  return createPortal(<>
    <button type="button" className={modalScrim} aria-label="Pencereyi kapat" onClick={onClose} />
    <div ref={dialog} tabIndex={-1} className={cn(modalShell, 'flex max-h-[92vh] w-[min(1080px,calc(100vw-28px))] flex-col overflow-hidden outline-none max-[600px]:p-4')} role="dialog" aria-modal="true" aria-labelledby="lounge-done-title" data-testid="lounge-done">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={onClose}><X /></button>
      <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2 pr-10">
        <h2 className="m-0 mr-auto text-[20px] leading-7 font-bold" id="lounge-done-title">Bakılanlar</h2>
        <input type="search" aria-label="Bakılanlarda ara" placeholder="Ajan, madde ya da kelime ara" value={query} className={cn(field, 'h-9 min-w-0 flex-[0_1_300px] text-[15px]')} onChange={event => setQuery(event.target.value)} />
      </div>
      {error && <p role="alert" className="mt-0 text-[15px] text-red-text">{error}</p>}
      <div className="min-h-0 flex-1 overflow-y-auto">
        {!messages && !error && <p className="text-[15px] text-muted">Yükleniyor…</p>}
        {messages && !talks.length && <p className="text-[15px] text-muted">{wanted ? 'Eşleşen konuşma yok.' : 'Bakıldı diye ayrılan konuşma yok.'}</p>}
        {talks.map(({ root, all }) => <section key={root.id} className="border-0 border-b border-solid border-line-soft py-2 last:border-b-0" data-testid="lounge-done-talk">
          <div className="flex items-center justify-between gap-3 px-4 text-[14px] text-muted"><span>{stamp(root.at)} · bakıldı: {root.done_by || 'Sen'}{root.done_at && `, ${stamp(root.done_at)}`}</span>
            <button type="button" className={cn(button, buttonSmall)} onClick={() => void restore(root.id, all.map(item => item.id))}><Undo2 /> Akışa geri al</button></div>
          {all.map(item => line(item, item !== root))}
        </section>)}
        {more && <div className="py-3 text-center"><button type="button" className="cursor-pointer border-0 bg-transparent text-[15px] font-semibold text-blue-text hover:underline" onClick={() => void loadOlder()}>Daha eskiler</button></div>}
      </div>
    </div>
  </>, document.body)
}
