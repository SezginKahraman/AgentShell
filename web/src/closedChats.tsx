import { useState } from 'react'
import { SquareArrowOutUpRight, X } from 'lucide-react'
import { shortDuration } from './agents'
import type { AgentShellApi } from './api/client'
import { ChatLink, MentionButton } from './chatLink'
import { openVSCode } from './loungeApprovals'
import type { LoungeMember } from './types'
import { cn } from './ui'

// SHOWN kapalı sohbetlerden başta görünenlerin sayısıdır; gerisi düğmeyle açılır ki etkin ajanlar aşağı itilmesin.
const SHOWN = 5
const action = 'cursor-pointer rounded border-0 bg-transparent p-0.5 text-muted opacity-0 group-hover/closed:opacity-100 hover:text-strong focus-visible:opacity-100 max-[1000px]:opacity-100 [&_svg]:size-4'

// ClosedChats hiçbir pencerede açık olmayan sohbetlerdir. Adı sohbeti açar; @ ile yazınca AgentShell sohbeti arka planda kaldığı yerden sürdürür.
export function ClosedChats({ chats, now, api, onMention, onOpenChat, onOpenItem, onChanged }: { chats: LoungeMember[]; now: number; api: Pick<AgentShellApi, 'untrackAgent'>; onMention: (nickname: string, sessionID?: string) => void; onOpenChat: (id: string) => void; onOpenItem: (key: string) => void; onChanged?: () => void }) {
  const [all, setAll] = useState(false)
  const [error, setError] = useState('')
  if (!chats.length) return null
  const remove = async (id: string) => {
    setError('')
    try { await api.untrackAgent(id); onChanged?.() } catch (cause) { setError(cause instanceof Error ? cause.message : 'Sohbet listeden çıkarılamadı') }
  }
  return <section aria-label="Kapalı sohbetler" className="mt-2 border-0 border-t border-solid border-line-soft pt-2" data-testid="closed-chats">
    <div className="px-2 pb-1 text-[14px] leading-5 text-muted"><strong>Kapalı {chats.length}</strong> · @ ile yaz, arka planda uyanır</div>
    <ul className="m-0 list-none p-0">{(all ? chats : chats.slice(0, SHOWN)).map(chat => <li key={chat.session_id} className="group/closed flex items-start gap-1 rounded-lg px-2 py-1 hover:bg-hover">
      <div className="min-w-0 flex-1">
        <ChatLink id={chat.session_id} name={chat.nickname} onOpenChat={onOpenChat} className="block w-full truncate text-[15px] leading-5 font-semibold text-muted hover:text-strong">{chat.nickname}</ChatLink>
        <div className="flex gap-x-2 text-[13px] leading-[18px] text-muted"><span>{shortDuration(now - Date.parse(chat.last_event_at), true)} önce</span>{chat.work_item && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-blue-text hover:underline" onClick={() => onOpenItem(chat.work_item!)}>{chat.work_item}</button>}</div>
      </div>
      <MentionButton name={chat.nickname} onClick={() => onMention(chat.nickname, chat.session_id)} />
      <button type="button" aria-label={`${chat.nickname} sohbetini VS Code'da aç`} title="VS Code'da aç" className={action} onClick={() => openVSCode(chat.session_id)}><SquareArrowOutUpRight /></button>
      <button type="button" aria-label={`${chat.nickname} sohbetini listeden çıkar`} title="Listeden çıkar; konuşma silinmez" className={cn(action, 'hover:text-red-text')} onClick={() => void remove(chat.session_id)}><X /></button>
    </li>)}</ul>
    {chats.length > SHOWN && <button type="button" className="min-h-8 w-full cursor-pointer border-0 bg-transparent px-2 text-left text-[14px] font-semibold text-blue-text hover:underline" onClick={() => setAll(!all)}>{all ? 'Daha az göster' : `Hepsini göster (${chats.length})`}</button>}
    {error && <p role="alert" className="mx-2 my-1 text-[14px] text-red-text">{error}</p>}
  </section>
}
