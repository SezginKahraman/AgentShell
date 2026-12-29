import { useCallback, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { ArrowLeft, Pencil, Plus } from 'lucide-react'
import { shortDuration } from './agents'
import type { AgentShellApi } from './api/client'
import { inApp, openInApp } from './chatApp'
import type { OpenChat } from './types'
import { button, buttonSmall, cn, field, iconButtonGhost } from './ui'

const folder = (path: string) => path.split('/').filter(Boolean).at(-1) ?? path
const fold = (text: string) => text.toLocaleLowerCase('tr')
const nameOf = (chat: OpenChat) => chat.name || 'Adsız sohbet'

type ChatApi = Pick<AgentShellApi, 'addLoungeMember' | 'loungeChats' | 'renameLounge'>

// AddChats ajan listesinin üstündeki "Sohbet ekle"dir. Açılınca listenin yerine eklenebilecek sohbetler gelir; sohbete komut yazmak gerekmez.
export function AddChats({ waiting, api, now, onAdded, children }: { waiting: number; api: ChatApi; now: number; onAdded?: () => void; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  if (open) return <ChatPicker api={api} now={now} onAdded={onAdded} onClose={() => setOpen(false)} />
  return <>
    <button type="button" className="mb-1 flex min-h-9 w-full cursor-pointer items-center gap-1.5 rounded-lg border-0 bg-transparent px-2 text-left text-[15px] font-semibold text-blue-text hover:bg-hover [&_svg]:size-4" onClick={() => setOpen(true)}><Plus />Sohbet ekle{waiting > 0 && <span className="font-normal text-muted">{waiting} açık sohbet listede yok</span>}</button>
    {children}
  </>
}

function ChatPicker({ api, now, onAdded, onClose }: { api: ChatApi; now: number; onAdded?: () => void; onClose: () => void }) {
  const [chats, setChats] = useState<OpenChat[] | null>(null)
  const [query, setQuery] = useState('')
  // names kullanıcının ekleme sırasında verdiği adlardır; editing adı yazılmakta olan sohbettir.
  const [names, setNames] = useState<Record<string, string>>({})
  const [editing, setEditing] = useState('')
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState('')
  const [error, setError] = useState('')
  const load = useCallback(async () => {
    try { setChats(await api.loungeChats()) } catch (cause) { setChats(current => current ?? []); setError(cause instanceof Error ? cause.message : 'Sohbetler okunamadı') }
  }, [api])
  useEffect(() => { void load() }, [load])
  const add = async (list: OpenChat[]) => {
    setBusy(true); setError(''); setNote('')
    try {
      for (const chat of list) {
        const { opened } = await api.addLoungeMember(chat.id)
        const name = names[chat.id]?.trim()
        if (name && name !== chat.name) await api.renameLounge(chat.id, name)
        if (!opened) { openInApp(chat.id, chat.app); setNote(`${name || nameOf(chat)} ${inApp(chat.app)} açılıyor, açılınca listeye gelir.`) }
      }
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Sohbet eklenemedi') }
    await load()
    setBusy(false); setEditing('')
    onAdded?.()
  }
  const wanted = fold(query.trim())
  const shown = (chats ?? []).filter(chat => fold(`${nameOf(chat)} ${names[chat.id] ?? ''} ${chat.cwd}`).includes(wanted))
  const groups = [{ title: 'Açık', items: shown.filter(chat => !chat.closed) }, { title: 'Kapalı', items: shown.filter(chat => chat.closed) }]
  return <div data-testid="chat-picker" data-unsaved={chats?.some(chat => names[chat.id]) || undefined}>
    <div className="mb-2 flex items-center gap-1"><button type="button" aria-label="Listeye dön" title="Listeye dön (Esc)" className={iconButtonGhost} onClick={onClose}><ArrowLeft /></button>
      <input autoFocus aria-label="Sohbet ara" value={query} placeholder="Ada ya da klasöre göre ara" className={cn(field, 'h-9 min-w-0 flex-1 px-2.5 text-[15px]')} onChange={event => setQuery(event.target.value)} onKeyDown={event => { if (event.key === 'Escape') onClose() }} />
    </div>
    {note && <p role="status" className="mx-2 mt-0 mb-2 text-[14px] leading-5 text-green-strong">{note}</p>}
    {error && <p role="alert" className="mx-2 mt-0 mb-2 text-[14px] leading-5 text-red-text">{error}</p>}
    {!chats && <p className="mx-2 my-0 text-[15px] text-muted">Sohbetler okunuyor…</p>}
    {chats && !shown.length && <p className="mx-2 my-0 text-[15px] text-muted">{wanted ? 'Bu ada uyan sohbet yok.' : 'Bütün sohbetler zaten listede.'}</p>}
    {groups.map(({ title, items }) => items.length > 0 && <section key={title}>
      <div className="flex min-h-9 items-center justify-between px-2 text-[14px] font-bold text-muted"><span>{title} <span className="font-normal">{items.length}</span></span>{title === 'Açık' && items.length > 1 && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[14px] font-semibold text-blue-text hover:underline" disabled={busy} onClick={() => void add(items)}>Hepsini ekle</button>}</div>
      <ul className="m-0 list-none p-0">{items.map(chat => <li key={chat.id} data-testid="chat-choice" className="group/choice flex items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-hover">
        <div className="min-w-0 flex-1">
          {editing === chat.id
            ? <input autoFocus aria-label="Listede görünecek ad" maxLength={60} value={names[chat.id] ?? chat.name} className={cn(field, 'h-8 w-full px-2 text-[15px]')} onFocus={event => event.target.select()} onChange={event => setNames({ ...names, [chat.id]: event.target.value })} onKeyDown={event => { if (event.key === 'Enter') void add([chat]); if (event.key === 'Escape') { event.stopPropagation(); setNames({ ...names, [chat.id]: '' }); setEditing('') } }} />
            : <div className="flex items-start gap-1"><strong title={chat.name} className="line-clamp-2 min-w-0 text-[15px] leading-5 text-strong [overflow-wrap:anywhere]">{names[chat.id]?.trim() || nameOf(chat)}</strong><button type="button" aria-label={`${nameOf(chat)} için ad yaz`} title="Ad yaz" className="cursor-pointer rounded border-0 bg-transparent p-0.5 text-muted opacity-0 group-hover/choice:opacity-100 hover:text-strong focus-visible:opacity-100 max-[1000px]:opacity-100 [&_svg]:size-3.5" onClick={() => setEditing(chat.id)}><Pencil /></button></div>}
          <div className="truncate text-[13px] leading-[18px] text-muted" title={chat.cwd}>{folder(chat.cwd)}{chat.closed && chat.last_at && ` · ${shortDuration(now - Date.parse(chat.last_at), true)} önce`}</div>
        </div>
        <button type="button" aria-label={`${nameOf(chat)} ${chat.closed ? 'aç ve ekle' : 'ekle'}`} title={chat.closed ? `${inApp(chat.app)} açar ve listeye ekler` : undefined} className={cn(button, buttonSmall, 'shrink-0')} disabled={busy} onClick={() => void add([chat])}>{chat.closed ? 'Aç ve ekle' : 'Ekle'}</button>
      </li>)}</ul>
    </section>)}
  </div>
}
