import { useState } from 'react'
import { Plus, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import type { OpenChat } from './types'
import { button, buttonSmall, cn } from './ui'

const folder = (path: string) => path.split('/').filter(Boolean).at(-1) ?? path

// AddChats VS Code'da ya da terminalde açık olup listede olmayan sohbetleri tek tıkla ekler; sohbete komut yazmak gerekmez.
export function AddChats({ chats, api, onAdded }: { chats: OpenChat[]; api: Pick<AgentShellApi, 'addLoungeMember'>; onAdded?: () => void }) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const add = async (list: OpenChat[]) => {
    setBusy(true); setError('')
    try { for (const chat of list) await api.addLoungeMember(chat.id) } catch (cause) { setError(cause instanceof Error ? cause.message : 'Sohbet eklenemedi') }
    setBusy(false)
    onAdded?.()
  }
  return <div className="mb-1">
    <button type="button" aria-expanded={open} className="flex min-h-9 w-full cursor-pointer items-center gap-1.5 rounded-lg border-0 bg-transparent px-2 text-left text-[15px] font-semibold text-blue-text hover:bg-hover [&_svg]:size-4" onClick={() => setOpen(!open)}>{open ? <X /> : <Plus />}Sohbet ekle{chats.length > 0 && <span className="font-normal text-muted">{chats.length} açık sohbet listede yok</span>}</button>
    {open && <div className="mx-2 mb-2 rounded-lg bg-inset px-3 py-2" data-testid="open-chats">
      {!chats.length && <p className="m-0 text-[14px] leading-5 text-muted">Açık sohbetlerin hepsi zaten listede.</p>}
      <ul className="m-0 max-h-[40vh] list-none overflow-y-auto p-0">{chats.map(chat => <li key={chat.id} className="flex items-center gap-2 py-1">
        <span className="min-w-0 flex-1" title={chat.cwd}><span className="block truncate text-[15px] leading-5 font-semibold text-strong">{chat.name || 'Adsız sohbet'}</span><span className="block truncate text-[13px] leading-[18px] text-muted">{folder(chat.cwd)}</span></span>
        <button type="button" aria-label={`${chat.name || 'Adsız sohbet'} ekle`} className={cn(button, buttonSmall)} disabled={busy} onClick={() => void add([chat])}>Ekle</button>
      </li>)}</ul>
      {chats.length > 1 && <button type="button" className={cn(button, buttonSmall, 'mt-1 w-full')} disabled={busy} onClick={() => void add(chats)}>Hepsini ekle ({chats.length})</button>}
      {error && <p role="alert" className="mt-1 mb-0 text-[14px] text-red-text">{error}</p>}
    </div>}
  </div>
}
