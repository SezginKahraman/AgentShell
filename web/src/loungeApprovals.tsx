import { useEffect, useRef, useState } from 'react'
import type { RefObject } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronRight, ShieldQuestion, X } from 'lucide-react'
import { usePrefersReducedMotion } from './agentBot'
import { shortDuration } from './agents'
import type { AgentShellApi } from './api/client'
import { inApp, openInApp } from './chatApp'
import { ChatLink } from './chatLink'
import { tildePath } from './chatPanel'
import { useSettled } from './readDelay'
import type { ChatApp, LoungeMember, PermissionAsk } from './types'
import { button, buttonDanger, buttonPrimary, buttonSmall, chip, cn, iconButtonGhost, modalScrim, modalShell } from './ui'

const toolName = (tool: string) => tool.startsWith('mcp__') ? tool.split('__').slice(2).join('__') || tool : tool

// AppButton sohbetin kendi penceresini açar: uygulaması ya da panel. Yer bilinmiyorsa çizilmez.
// only başka düğme olmadığını söyler: o zaman öne çıkar.
function AppButton({ id, place, only, onOpenChat }: { id: string; place?: 'web' | ChatApp; only?: boolean; onOpenChat: (id: string) => void }) {
  if (!place) return null
  return <button type="button" className={cn(button, buttonSmall, 'text-[15px]', only && place === 'web' && buttonPrimary)} onClick={() => place === 'web' ? onOpenChat(id) : openInApp(id, place)}>{place === 'web' ? 'Sohbeti aç' : `${inApp(place)} gör`}</button>
}

type PermissionApi = Pick<AgentShellApi, 'decidePermission' | 'permissionText'>

const SHORT_LINES = 10, SHORT_CHARS = 600

// WINDOW_ONLY evet/hayır ile cevaplanmayan pencerelerdir: soru ve plan.
const WINDOW_ONLY: Record<string, string> = { AskUserQuestion: 'Sana soru sordu', ExitPlanMode: 'Planını onayına sundu' }

// PermissionRequest istenen komutu gösterir; cevap sohbetin izin penceresini kapatır. lastAnswer listedeki düğmelerde ortaktır: verilen izin listeden düşünce çift tık alttakine de izin vermesin. Kısaltılmış ya da maskelenmiş komutun tamamı istenince açılır.
function PermissionRequest({ ask, current, moves = 0, onTurn, member: { session_id: id, approval }, api, lastAnswer, onDone, onOpenChat }: { ask: PermissionAsk; current?: string; moves?: number; onTurn?: (id: string) => void; member: LoungeMember; api: PermissionApi; lastAnswer: RefObject<number>; onDone?: () => void; onOpenChat: (id: string) => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [code, setCode] = useState('')
  const [full, setFull] = useState('')
  // Listede yalnız sıradaki istek parlar, tek başına duran istek hep sıradadır. Liste kayınca (moves) imlecin altına başka düğme gelmiş olabilir.
  const turn = current === undefined || current === ask.id, settled = useSettled(String(moves))
  const lines = ask.text.split('\n')
  const short = lines.length <= SHORT_LINES && ask.text.length <= SHORT_CHARS
  // run imzalı bir isteği gönderir: tarayıcı ilk kez kullanılıyorsa Mac'teki soruyla karşılaştırılacak kod görünür.
  const run = async (send: () => Promise<void>, failed: string) => {
    setBusy(true); setError('')
    try { await send(); return true } catch (e) { setError(e instanceof Error ? e.message : failed); return false } finally { setCode('') }
  }
  const decide = async (allow: boolean) => {
    // Düğmeler hemen basılabilir; yalnız kartın yeni geldiği andaki tık (çift tık, başka yere giden tık) sayılmaz.
    if (!settled() || Date.now() - lastAnswer.current < 400) return
    lastAnswer.current = Date.now()
    onTurn?.(ask.id)
    if (!await run(() => api.decidePermission(ask.id, allow, setCode), 'Cevap gönderilemedi')) setBusy(false)
    onDone?.()
  }
  const showAll = async () => {
    if (ask.hidden) await run(async () => setFull(await api.permissionText(ask.id, setCode)), 'Komutun tamamı alınamadı')
    else setFull(ask.text)
    setBusy(false)
  }
  return <div className="mt-2 text-strong" role="group" aria-current={current === ask.id || undefined} aria-label={`${toolName(ask.tool)} izni`} data-unsaved={busy || undefined} data-testid="permission-request">
    <p className="m-0 text-[15px] leading-6 whitespace-normal"><strong className="[overflow-wrap:anywhere]">{ask.tool}</strong> için {ask.helper && 'alt ajan '}izin istiyor</p>
    {ask.stopped && <p className="m-0 text-[14px] leading-5 whitespace-normal text-amber-text">Claude Code'un otomatik kontrolü bunu durdurdu. İzin verirsen çalışır, son karar senin.</p>}
    {ask.note && <p className="m-0 text-[14px] leading-5 whitespace-normal text-secondary">{ask.note}</p>}
    <pre className="mt-1 mb-0 rounded-md bg-inset px-2 py-1.5 font-mono text-[13px] leading-5 whitespace-pre-wrap [overflow-wrap:anywhere]">{full || (short ? ask.text : `${lines.slice(0, SHORT_LINES).join('\n').slice(0, SHORT_CHARS)}…`)}</pre>
    {(full || !short || ask.hidden) && <p className="mt-1 mb-0 flex flex-wrap items-center gap-x-2 text-[14px] leading-5 whitespace-normal text-amber-text">
      {!full && (ask.hidden || 'Komutun devamı var.')}
      <button type="button" className="min-h-8 cursor-pointer border-0 bg-transparent p-0 text-[14px] font-semibold text-blue-text underline" aria-expanded={!!full} disabled={busy} onClick={() => full ? setFull('') : void showAll()}>{full ? 'Kısalt' : 'Tamamını göster'}</button>
    </p>}
    {ask.extra && <p className="mt-1 mb-0 text-[13px] leading-5 whitespace-normal text-muted [overflow-wrap:anywhere]">Ayarlar: {ask.extra}</p>}
    {ask.dir && <p className="mt-1 mb-0 text-[13px] leading-5 whitespace-normal text-muted [overflow-wrap:anywhere]">Klasör: {tildePath(ask.dir)}</p>}
    <div className="mt-2 flex flex-wrap gap-2" data-ask={ask.id}>
      <button type="button" className={cn(button, buttonSmall, buttonPrimary, 'text-[15px]', turn && 'ask-ready')} disabled={busy} onClick={() => void decide(true)}><Check /> İzin ver</button>
      <button type="button" className={cn(button, buttonSmall, buttonDanger, 'text-[15px]')} disabled={busy} onClick={() => void decide(false)}><X /> Reddet</button>
      <AppButton id={id} place={approval?.place} onOpenChat={onOpenChat} />
    </div>
    {code && <p className="mt-1 mb-0 text-[14px] leading-5 whitespace-normal text-amber-text" role="status">Mac'inde bir pencere açıldı. Orada <strong>{code}</strong> yazıyorsa Evet'e bas; bu yalnız bir kez sorulur.</p>}
    {error && <p className="mt-1 mb-0 text-[14px] leading-5 whitespace-normal text-red-text" role="alert">{error}</p>}
  </div>
}

type ApprovalProps = { member: LoungeMember; current?: string; moves?: number; onTurn?: (id: string) => void; api: PermissionApi; lastAnswer: RefObject<number>; onDone?: () => void; onOpenChat: (id: string) => void }

// ApprovalActions izni bulunulan yerde verdirir; buradan cevaplanamayan istek sohbetin kendi penceresini açar.
export function ApprovalActions({ member, ...rest }: ApprovalProps) {
  const { session_id: id, approval } = member
  if (approval?.requests?.length) return <>{approval.requests.map(ask => <PermissionRequest key={ask.id} ask={ask} member={member} {...rest} />)}</>
  if (!approval?.place) return null
  return <div className="mt-2">
    {approval.place !== 'web' && <p className="mt-0 mb-2 text-[14px] leading-5 whitespace-normal text-muted">Bu istek panele ulaşmadı, yalnız sohbetin kendi penceresinden cevaplanır.</p>}
    <AppButton id={id} place={approval.place} only onOpenChat={rest.onOpenChat} />
  </div>
}

// reveal satırı kendi kutusunda görünür hâle kaydırır; scrollIntoView sayfayı da kaydırırdı. Dar ekranda listenin değil sütunun kaydırması vardır.
function reveal(row: Element | null | undefined, list: Element, calm: boolean) {
  const box = [list, list.closest('aside')].find(item => item && item.scrollHeight > item.clientHeight)
  if (!row || !box) return
  const at = row.getBoundingClientRect(), view = box.getBoundingClientRect()
  const below = at.bottom + 12 - view.bottom, above = at.top - 12 - view.top
  if (below > 0 || above < 0) box.scrollBy({ top: below > 0 ? below : above, behavior: calm ? 'auto' : 'smooth' })
}

// ApprovalInbox izin bekleyen ajanlardır: hangi araç için, ne zamandır ve cevabın düğmeleri. En uzun bekleyen üstte.
export function ApprovalInbox({ members, now, onOpenItem, ...rest }: Omit<ApprovalProps, 'member'> & { members: LoungeMember[]; now: number; onOpenItem: (key: string) => void }) {
  // current sıradaki ya da son cevaplanan istektir: düğmeleri görünür hâle kaydırılır. Listeden düşünce yerine gelen sıraya geçer; başka isteklerin gelmesi ve gitmesi okunanı kaydırmaz.
  const asks = members.flatMap(member => member.approval?.requests?.map(ask => ask.id) ?? [])
  const [current, setCurrent] = useState('')
  const [moves, setMoves] = useState(0)
  const calm = usePrefersReducedMotion(), list = useRef<HTMLUListElement>(null), listed = useRef<string[]>([])
  useEffect(() => {
    const at = Math.max(listed.current.indexOf(current), 0)
    if (listed.current.some(id => !asks.includes(id))) setMoves(count => count + 1)
    listed.current = asks
    if (!asks.length || asks.includes(current)) return
    const next = asks[Math.min(at, asks.length - 1)]
    setCurrent(next)
    if (list.current) reveal(list.current.querySelector(`[data-ask="${next}"]`), list.current, calm)
  }, [asks.join()])
  return <ul ref={list} className="m-0 min-h-0 flex-1 list-none overflow-y-auto p-0 max-[1000px]:flex-none" data-testid="approval-inbox">
    {members.map(member => {
      const { session_id: id, nickname, work_item: item, state_since: since, last_event_at: last, approval } = member
      return <li key={id} className="border-0 border-b border-solid border-line-soft px-4 py-3 shadow-[inset_3px_0_0_var(--red)] last:border-b-0" data-testid={`approval-${id}`}>
        <div className="flex items-center gap-2">
          <ChatLink id={id} name={nickname} onOpenChat={rest.onOpenChat} className="min-w-0 flex-1 truncate text-[15px] leading-6 font-bold text-strong">{nickname}</ChatLink>
          {item && <button type="button" className={cn(chip, 'shrink-0 cursor-pointer px-2 py-0 text-[13px]')} onClick={() => onOpenItem(item)}>{item}</button>}
          <time dateTime={since ?? last} className="shrink-0 text-[13px] text-muted tabular-nums">{shortDuration(now - Date.parse(since ?? last), true)}</time>
        </div>
        {!approval?.requests?.length && <>
          <p className="m-0 flex items-start gap-1.5 text-[15px] leading-6 text-strong [&_svg]:mt-1 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-red-text"><ShieldQuestion aria-hidden="true" /><span className="min-w-0 [overflow-wrap:anywhere]">{WINDOW_ONLY[approval?.tool ?? ''] ?? (approval?.tool ? <><strong>{toolName(approval.tool)}</strong> için izin istiyor</> : 'İzin istiyor')}</span></p>
          {approval?.detail && <p className="mt-1 mb-0 line-clamp-3 rounded-md bg-inset px-2 py-1 text-[14px] leading-5 text-secondary [overflow-wrap:anywhere]" title={approval.detail}>{approval.detail}</p>}
        </>}
        <ApprovalActions member={member} current={current} moves={moves} onTurn={setCurrent} {...rest} />
      </li>
    })}
  </ul>
}

// BlockedNote izin penceresinde duran ajana yazılınca çıkar: mesaj izin yerine geçmez, izin altındaki düğmeyle verilir.
export function BlockedNote({ member, ...rest }: ApprovalProps) {
  const { session_id: id, nickname, approval } = member, requests = approval?.requests ?? []
  return <div className="mt-1 text-[14px] leading-5 whitespace-normal" data-testid="blocked-note">
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-red-text">
      <span>{requests.length && requests.every(ask => ask.helper) ? `${nickname} sohbetinin alt ajanı izin bekliyor. Buraya yazdığın izin sayılmaz.` : `${nickname} izin penceresinde bekliyor. Buraya yazdığın izin sayılmaz, mesajını izinden sonra okur.`}</span>
      {!approval?.place && !requests.length && <button type="button" className={cn(button, buttonSmall, 'min-h-8 px-2.5')} onClick={() => rest.onOpenChat(id)}>Sohbeti aç</button>}
    </div>
    <ApprovalActions member={member} {...rest} />
  </div>
}

const CLOSED_KEY = 'agentshell.asks.closed'
const readClosed = (): string[] => { try { return JSON.parse(localStorage.getItem(CLOSED_KEY) ?? '[]') as string[] } catch { return [] } }

// ApprovalDialog gelen izni hangi sayfada olunursa olunsun en üstte açar; cevaplanınca sıradakine geçer. Kapatılan istekler İzinler'de bekler, pencere yalnız yeni istek gelince yeniden açılır.
export function ApprovalDialog({ members, now, api, onDone, onOpenItem, onOpenChat }: Pick<ApprovalProps, 'api' | 'onDone' | 'onOpenChat'> & { members: LoungeMember[]; now: number; onOpenItem: (key: string) => void }) {
  const [closed, setClosed] = useState(readClosed)
  const [current, setCurrent] = useState('')
  const lastAnswer = useRef(0), dialog = useRef<HTMLDivElement>(null)
  const all = members.flatMap(member => member.approval?.requests?.map(ask => ({ ask, member })) ?? [])
  const open = all.filter(({ ask }) => !closed.includes(ask.id))
  // Açık istek, araya yenisi girse de cevaplanana kadar yerinde kalır.
  const at = Math.max(open.findIndex(({ ask }) => ask.id === current), 0), shown = open.at(at), next = open[(at + 1) % open.length]
  const id = shown?.ask.id ?? '', settled = useSettled(id)
  useEffect(() => setCurrent(id), [id])
  const close = () => {
    const ids = all.map(({ ask }) => ask.id)
    setClosed(ids)
    try { localStorage.setItem(CLOSED_KEY, JSON.stringify(ids)) } catch { /* özel kip */ }
  }
  const closing = useRef(close)
  closing.current = close
  // Pencere açıkken arkadaki sayfa etkisizdir (inert): ne odak ne tık alır. Kapanınca imleç kaldığı kutuya döner.
  useEffect(() => {
    if (!id) return
    const before = document.activeElement as HTMLElement | null
    const behind = [...document.body.children].filter(item => !item.contains(dialog.current) && !item.hasAttribute('inert'))
    behind.forEach(item => item.setAttribute('inert', ''))
    // Sayfanın genel tuş dinleyicileri inert'ten etkilenmez: Esc arkadaki pencereyi de kapatır, ⌘Enter görünmeyen Slack cevabını gönderirdi.
    const onKey = (event: KeyboardEvent) => {
      const send = event.key === 'Enter' && (event.metaKey || event.ctrlKey)
      if (event.key !== 'Escape' && !send) return
      event.preventDefault(); event.stopImmediatePropagation()
      if (!send) closing.current()
    }
    window.addEventListener('keydown', onKey, true)
    return () => {
      window.removeEventListener('keydown', onKey, true)
      behind.forEach(item => item.removeAttribute('inert'))
      if (before?.isConnected) before.focus()
    }
  }, [!id])
  // Her istek baştan okunur: öncekinin kaydırması ve odağı taşınmaz.
  useEffect(() => { if (dialog.current) { dialog.current.scrollTop = 0; dialog.current.focus() } }, [id])
  if (!shown) return null
  const { ask, member } = shown, { nickname, work_item: item, state_since: since, last_event_at: last } = member
  const leave = <T,>(go: (value: T) => void) => (value: T) => { close(); go(value) }
  return createPortal(<div>
    <button type="button" className={cn(modalScrim, 'z-[94]')} aria-label="Pencereyi kapat" onClick={() => { if (settled()) close() /* arkadaki sayfaya giden tık yeni açılan pencereyi kapatmasın */ }} />
    <div ref={dialog} tabIndex={-1} className={cn(modalShell, 'z-[95] w-[min(720px,calc(100vw-28px))] outline-none')} role="dialog" aria-modal="true" aria-labelledby="approval-title" data-testid="approval-dialog">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={close}><X /></button>
      <div className="mb-3 flex min-h-9 flex-wrap items-center gap-x-3 gap-y-2 pr-10">
        <ShieldQuestion className="size-6 shrink-0 text-red-text" aria-hidden="true" />
        <h2 className="m-0 min-w-0 flex-[1_1_200px] truncate text-[18px] leading-7 font-bold" id="approval-title">{nickname} izin istiyor</h2>
        {open.length > 1 && <button type="button" className={cn(button, buttonSmall, 'min-w-0')} onClick={() => setCurrent(next.ask.id)}><span className="truncate">Sıradaki: {next.member.nickname}</span><ChevronRight /></button>}
      </div>
      <div key={id} className="reply-arrive [&_pre]:max-h-[42vh] [&_pre]:overflow-y-auto [&_pre]:text-[14px]">
        <p className="m-0 flex flex-wrap items-center gap-2 text-[14px] leading-5 text-muted">
          {item && <button type="button" className={cn(chip, 'cursor-pointer px-2 py-0 text-[13px]')} onClick={() => leave(onOpenItem)(item)}>{item}</button>}
          <span>{shortDuration(now - Date.parse(since ?? last), true)} bekliyor{open.length > 1 && `, toplam ${open.length} istek var`}</span>
        </p>
        <PermissionRequest ask={ask} member={member} api={api} lastAnswer={lastAnswer} onDone={onDone} onOpenChat={leave(onOpenChat)} />
      </div>
      <p className="mt-4 mb-0 text-[14px] leading-5 text-muted">Kapatırsan istek Meydan'daki İzinler sekmesinde bekler.</p>
    </div>
  </div>, document.body)
}
