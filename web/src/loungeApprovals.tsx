import { useState } from 'react'
import type { RefObject } from 'react'
import { Check, ShieldQuestion, X } from 'lucide-react'
import { shortDuration } from './agents'
import type { AgentShellApi } from './api/client'
import { inApp, openInApp } from './chatApp'
import { ChatLink } from './chatLink'
import { tildePath } from './chatPanel'
import { GUARD_MS } from './loungeQuestions'
import type { ChatApp, LoungeMember, PermissionAsk } from './types'
import { useReadDelay } from './readDelay'
import { button, buttonDanger, buttonPrimary, buttonSmall, chip, cn } from './ui'

const toolName = (tool: string) => tool.startsWith('mcp__') ? tool.split('__').slice(2).join('__') || tool : tool

// ApprovalButton iznin verileceği yeri açar: sohbetin uygulaması ya da panel. Yer bilinmiyorsa çizilmez.
function ApprovalButton({ id, place, className, onOpenChat }: { id: string; place?: 'web' | ChatApp; className: string; onOpenChat: (id: string) => void }) {
  if (!place) return null
  return <button type="button" className={cn(button, buttonSmall, buttonPrimary, className)} onClick={() => place === 'web' ? onOpenChat(id) : openInApp(id, place)}>{place === 'web' ? 'İzin ver' : `${inApp(place)} izin ver`}</button>
}

type PermissionApi = Pick<AgentShellApi, 'decidePermission'>

const SHORT_LINES = 10, SHORT_CHARS = 600

// needsApp iznin sohbetin kendi penceresinde verilmesi gerektiğini söyler.
const needsApp = (approval: LoungeMember['approval']) => !approval?.requests?.length || approval.requests.some(ask => ask.hidden)

// PermissionRequest istenen komutun kendisini gösterir; cevap sohbetin izin penceresini kapatır. lastAnswer listedeki düğmelerde ortaktır: verilen izin listeden düşünce çift tık alttakine de izin vermesin. Uzun metin sonuna kadar açılmadan izin düğmesi çıkmaz.
function PermissionRequest({ ask, api, lastAnswer, onDone }: { ask: PermissionAsk; api: PermissionApi; lastAnswer: RefObject<number>; onDone?: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [code, setCode] = useState('')
  const ready = useReadDelay()
  const lines = ask.text.split('\n')
  const [open, setOpen] = useState(lines.length <= SHORT_LINES && ask.text.length <= SHORT_CHARS)
  const decide = async (allow: boolean) => {
    if (allow && Date.now() - lastAnswer.current < GUARD_MS) return
    lastAnswer.current = Date.now()
    setBusy(true); setError('')
    try { await api.decidePermission(ask.id, allow, setCode) } catch (e) { setError(e instanceof Error ? e.message : 'Cevap gönderilemedi'); setBusy(false) }
    setCode('')
    onDone?.()
  }
  return <div className="mt-2 text-strong" role="group" aria-label={`${toolName(ask.tool)} izni`} data-testid="permission-request">
    <p className="m-0 text-[15px] leading-6 whitespace-normal"><strong className="[overflow-wrap:anywhere]">{ask.tool}</strong> için {ask.helper && 'alt ajan '}izin istiyor</p>
    {ask.stopped && <p className="m-0 text-[14px] leading-5 whitespace-normal text-amber-text">Claude Code'un otomatik kontrolü bunu durdurdu. İzin verirsen çalışır, son karar senin.</p>}
    {ask.note && <p className="m-0 text-[14px] leading-5 whitespace-normal text-secondary">{ask.note}</p>}
    <pre className="mt-1 mb-0 rounded-md bg-inset px-2 py-1.5 font-mono text-[13px] leading-5 whitespace-pre-wrap [overflow-wrap:anywhere]">{open ? ask.text : lines.slice(0, SHORT_LINES).join('\n').slice(0, SHORT_CHARS)}</pre>
    {ask.dir && <p className="mt-1 mb-0 text-[13px] leading-5 whitespace-normal text-muted [overflow-wrap:anywhere]">Klasör: {tildePath(ask.dir)}</p>}
    {ask.hidden && <p className="mt-1 mb-0 text-[14px] leading-5 whitespace-normal text-amber-text">{ask.hidden} İzni sohbetin kendi penceresinden verirsin.</p>}
    <div className="mt-2 flex flex-wrap gap-2">
      {!open && <button type="button" className={cn(button, buttonSmall, 'text-[15px]')} onClick={() => setOpen(true)}>Tamamını göster ({lines.length} satır)</button>}
      {open && !ask.hidden && <button type="button" className={cn(button, buttonSmall, buttonPrimary, 'text-[15px]')} disabled={busy || !ready} onClick={() => void decide(true)}><Check /> İzin ver</button>}
      <button type="button" className={cn(button, buttonSmall, buttonDanger, 'text-[15px]')} disabled={busy} onClick={() => void decide(false)}><X /> Reddet</button>
    </div>
    {code && <p className="mt-1 mb-0 text-[14px] leading-5 whitespace-normal text-amber-text" role="status">Mac'inde bir pencere açıldı. Orada <strong>{code}</strong> yazıyorsa Evet'e bas; bu yalnız bir kez sorulur.</p>}
    {error && <p className="mt-1 mb-0 text-[14px] leading-5 whitespace-normal text-red-text" role="alert">{error}</p>}
  </div>
}

// ApprovalActions izni bulunulan yerde verdirir; buradan cevaplanamayan istek sohbetin kendi penceresini açar.
export function ApprovalActions({ member: { session_id: id, approval }, api, lastAnswer, onDone, onOpenChat }: { member: LoungeMember; api: PermissionApi; lastAnswer: RefObject<number>; onDone?: () => void; onOpenChat: (id: string) => void }) {
  return <>
    {approval?.requests?.map(ask => <PermissionRequest key={ask.id} ask={ask} api={api} lastAnswer={lastAnswer} onDone={onDone} />)}
    {needsApp(approval) && approval?.place && <div className="mt-2"><ApprovalButton id={id} place={approval.place} className="text-[15px]" onOpenChat={onOpenChat} /></div>}
  </>
}

// ApprovalInbox izin bekleyen ajanlardır: hangi araç için, ne zamandır ve izin nerede verilecek. En uzun bekleyen üstte.
export function ApprovalInbox({ members, now, api, lastAnswer, onDone, onOpenItem, onOpenChat }: { members: LoungeMember[]; now: number; api: PermissionApi; lastAnswer: RefObject<number>; onDone?: () => void; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void }) {
  return <ul className="m-0 min-h-0 flex-1 list-none overflow-y-auto p-0 max-[1000px]:flex-none" data-testid="approval-inbox">
    {members.map(({ session_id: id, nickname, work_item: item, state_since: since, last_event_at: last, approval }) => <li key={id} className="border-0 border-b border-solid border-line-soft px-4 py-3 shadow-[inset_3px_0_0_var(--red)] last:border-b-0" data-testid={`approval-${id}`}>
      <div className="flex items-center gap-2">
        <ChatLink id={id} name={nickname} onOpenChat={onOpenChat} className="min-w-0 flex-1 truncate text-[15px] leading-6 font-bold text-strong">{nickname}</ChatLink>
        {item && <button type="button" className={cn(chip, 'shrink-0 cursor-pointer px-2 py-0 text-[13px]')} onClick={() => onOpenItem(item)}>{item}</button>}
        <time dateTime={since ?? last} className="shrink-0 text-[13px] text-muted tabular-nums">{shortDuration(now - Date.parse(since ?? last), true)}</time>
      </div>
      {!approval?.requests?.length && <p className="m-0 flex items-start gap-1.5 text-[15px] leading-6 text-strong [&_svg]:mt-1 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-red-text"><ShieldQuestion aria-hidden="true" /><span className="min-w-0 [overflow-wrap:anywhere]">{approval?.tool ? <><strong>{toolName(approval.tool)}</strong> için izin istiyor</> : 'İzin istiyor'}</span></p>}
      {approval?.requests?.map(ask => <PermissionRequest key={ask.id} ask={ask} api={api} lastAnswer={lastAnswer} onDone={onDone} />)}
      {approval?.detail && !approval.requests?.length && <p className="mt-1 mb-0 line-clamp-3 rounded-md bg-inset px-2 py-1 text-[14px] leading-5 text-secondary [overflow-wrap:anywhere]" title={approval.detail}>{approval.detail}</p>}
      <div className="mt-2 flex flex-wrap gap-2">
        {needsApp(approval) && <ApprovalButton id={id} place={approval?.place} className="text-[15px]" onOpenChat={onOpenChat} />}
        {approval?.place !== 'web' && <button type="button" className={cn(button, buttonSmall, 'text-[15px]')} title="Konuşmayı burada okursun" onClick={() => onOpenChat(id)}>Sohbeti oku</button>}
      </div>
    </li>)}
  </ul>
}

// BlockedNote izin penceresinde duran ajana yazılınca çıkar: mesaj izin yerine geçmez, izin altındaki düğmeyle verilir.
export function BlockedNote({ member: { session_id: id, nickname, approval }, api, lastAnswer, onDone, onOpenChat }: { member: LoungeMember; api: PermissionApi; lastAnswer: RefObject<number>; onDone?: () => void; onOpenChat: (id: string) => void }) {
  const requests = approval?.requests ?? []
  return <div className="mt-1 text-[14px] leading-5 whitespace-normal" data-testid="blocked-note">
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-red-text">
      <span>{requests.length && requests.every(ask => ask.helper) ? `${nickname} sohbetinin alt ajanı izin bekliyor. Buraya yazdığın izin sayılmaz.` : `${nickname} izin penceresinde bekliyor. Buraya yazdığın izin sayılmaz, mesajını izinden sonra okur.`}</span>
      {needsApp(approval) && <ApprovalButton id={id} place={approval?.place} className="min-h-8 px-2.5" onOpenChat={onOpenChat} />}
      {!approval?.place && !requests.length && <button type="button" className={cn(button, buttonSmall, 'min-h-8 px-2.5')} onClick={() => onOpenChat(id)}>Sohbeti aç</button>}
    </div>
    {requests.map(ask => <PermissionRequest key={ask.id} ask={ask} api={api} lastAnswer={lastAnswer} onDone={onDone} />)}
  </div>
}
