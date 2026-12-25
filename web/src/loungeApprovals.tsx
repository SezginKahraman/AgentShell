import { ShieldQuestion } from 'lucide-react'
import { shortDuration } from './agents'
import { inApp, openInApp } from './chatApp'
import { ChatLink } from './chatLink'
import type { ChatApp, LoungeMember } from './types'
import { button, buttonPrimary, buttonSmall, chip, cn } from './ui'

const toolName = (tool: string) => tool.startsWith('mcp__') ? tool.split('__').slice(2).join('__') || tool : tool

// ApprovalButton iznin verileceği yeri açar: sohbetin uygulaması ya da panel. Yer bilinmiyorsa çizilmez.
function ApprovalButton({ id, place, className, onOpenChat }: { id: string; place?: 'web' | ChatApp; className: string; onOpenChat: (id: string) => void }) {
  if (!place) return null
  return <button type="button" className={cn(button, buttonSmall, buttonPrimary, className)} onClick={() => place === 'web' ? onOpenChat(id) : openInApp(id, place)}>{place === 'web' ? 'İzin ver' : `${inApp(place)} izin ver`}</button>
}

// ApprovalInbox izin bekleyen ajanlardır: hangi araç için, ne zamandır ve izin nerede verilecek. En uzun bekleyen üstte.
export function ApprovalInbox({ members, now, onOpenItem, onOpenChat }: { members: LoungeMember[]; now: number; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void }) {
  return <ul className="m-0 min-h-0 flex-1 list-none overflow-y-auto p-0 max-[1000px]:flex-none" data-testid="approval-inbox">
    {members.map(({ session_id: id, nickname, work_item: item, state_since: since, last_event_at: last, approval }) => <li key={id} className="border-0 border-b border-solid border-line-soft px-4 py-3 shadow-[inset_3px_0_0_var(--red)] last:border-b-0" data-testid={`approval-${id}`}>
      <div className="flex items-center gap-2">
        <ChatLink id={id} name={nickname} onOpenChat={onOpenChat} className="min-w-0 flex-1 truncate text-[15px] leading-6 font-bold text-strong">{nickname}</ChatLink>
        {item && <button type="button" className={cn(chip, 'shrink-0 cursor-pointer px-2 py-0 text-[13px]')} onClick={() => onOpenItem(item)}>{item}</button>}
        <time dateTime={since ?? last} className="shrink-0 text-[13px] text-muted tabular-nums">{shortDuration(now - Date.parse(since ?? last), true)}</time>
      </div>
      <p className="m-0 flex items-start gap-1.5 text-[15px] leading-6 text-strong [&_svg]:mt-1 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-red-text"><ShieldQuestion aria-hidden="true" /><span className="min-w-0 [overflow-wrap:anywhere]">{approval?.tool ? <><strong>{toolName(approval.tool)}</strong> için izin istiyor</> : 'İzin istiyor'}</span></p>
      {approval?.detail && <p className="mt-1 mb-0 line-clamp-3 rounded-md bg-inset px-2 py-1 text-[14px] leading-5 text-secondary [overflow-wrap:anywhere]" title={approval.detail}>{approval.detail}</p>}
      <div className="mt-2 flex flex-wrap gap-2">
        <ApprovalButton id={id} place={approval?.place} className="text-[15px]" onOpenChat={onOpenChat} />
        {approval?.place !== 'web' && <button type="button" className={cn(button, buttonSmall, 'text-[15px]')} title="Konuşmayı burada okursun; izin sohbetin kendi penceresinde verilir" onClick={() => onOpenChat(id)}>Sohbeti oku</button>}
      </div>
    </li>)}
  </ul>
}

// BlockedNote izin penceresinde duran ajana yazılınca çıkar: mesaj izin yerine geçmez, izin düğmesi penceresini açar.
export function BlockedNote({ member: { session_id: id, nickname, approval }, onOpenChat }: { member: LoungeMember; onOpenChat: (id: string) => void }) {
  return <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-[14px] leading-5 whitespace-normal text-red-text" data-testid="blocked-note">
    <span>{nickname} izin penceresinde bekliyor. Buraya yazdığın izin sayılmaz, mesajını izinden sonra okur.</span>
    <ApprovalButton id={id} place={approval?.place} className="min-h-8 px-2.5" onOpenChat={onOpenChat} />
    {!approval?.place && <button type="button" className={cn(button, buttonSmall, 'min-h-8 px-2.5')} onClick={() => onOpenChat(id)}>Sohbeti aç</button>}
  </div>
}
