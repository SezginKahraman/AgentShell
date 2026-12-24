import { useEffect, useRef, useState } from 'react'
import { Check, ChevronRight, MessageSquareReply, PencilLine, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { shortDuration } from './agents'
import type { LoungeReply } from './types'
import { button, buttonDangerSubtle, buttonPrimary, buttonSmall, card, chip, cn, field, iconButtonGhost, modalScrim, modalShell } from './ui'

// STUCK_MS sunucudaki ReplyStuckAfter ile aynıdır: ondan önce gönderilmekte olan kart için karar verilemez.
const STUCK_MS = 10 * 60_000
const UNCOLLECTED_MS = 2 * 60_000
// Yeni taslak kutuya geldikten sonra onay düğmesi bu kadar kapalı kalır: okunmamış metin tıklamanın altına gelmesin.
const READ_MS = 1500
const age = (reply: LoungeReply, now: number) => now - Date.parse(reply.updated_at)

// replyStateText kartın durumunu kullanıcının anlayacağı bir cümleyle söyler.
export function replyStateText(reply: LoungeReply, now = Date.now()): string {
  switch (reply.status) {
    case 'drafting': return 'Ajan taslağı hazırlıyor'
    case 'ready': return 'Onayını bekliyor'
    case 'revise': return `Düzeltme istedin: ${reply.note}${age(reply, now) > STUCK_MS ? ' · yeni taslak hâlâ gelmedi' : ''}`
    case 'approved': return age(reply, now) > UNCOLLECTED_MS ? 'Onayladın ama Slack ajanı almadı. Slack sohbetinin açık ve beklemede olduğuna bak.' : 'Onayladın, Slack ajanının almasını bekliyor'
    case 'sending': return age(reply, now) > STUCK_MS ? "Slack ajanı aldı ama sonucu bildirmedi. Slack'e bak; gitmediyse yeniden gönder." : 'Slack ajanı gönderiyor'
    case 'sent': return 'Gönderildi'
    case 'failed': return `Gönderilemedi: ${reply.note}`
    default: return 'Reddettin, gönderilmeyecek'
  }
}

export const isOpenReply = (reply: LoungeReply) => reply.status !== 'sent' && reply.status !== 'rejected'
// needsUser kartta sıranın kullanıcıda olduğunu söyler.
export const needsUser = (reply: LoungeReply, now = Date.now()) => reply.status === 'ready' || reply.status === 'failed' || (reply.status === 'sending' && age(reply, now) > STUCK_MS) || (reply.status === 'approved' && age(reply, now) > UNCOLLECTED_MS)

// ReplyCard Slack mesajını ve cevap taslağını gösterir. Metin burada düzeltilir; Slack'e yalnız "Onayla ve gönder" sonrası, kutudaki hâliyle gider.
export function ReplyCard({ reply, author, api, onOpenItem, onRefused }: { reply: LoungeReply; author?: string; onRefused?: () => void; api: Pick<AgentShellApi, 'decideLoungeReply'>; onOpenItem: (key: string) => void }) {
  const [text, setText] = useState(reply.draft ?? '')
  const [edited, setEdited] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  // Taslak bekleyen kart tek satırdır; kullanıcı beklemeden kendisi yazmak isterse açılır.
  const [own, setOwn] = useState(false)
  // decided karar verilen hâlin zamanıdır: kart yenilenene dek düğmeler kapalı kalır, ikinci tık ikinci karar olmaz.
  const [decided, setDecided] = useState('')
  const [fresh, setFresh] = useState(false)
  const shown = useRef(reply.draft ?? '')
  const [error, setError] = useState('')
  // Yeni taslak gelince kutu yenilenir; kullanıcının elle değiştirdiği metin ezilmez.
  useEffect(() => {
    if (edited || shown.current === (reply.draft ?? '')) return
    shown.current = reply.draft ?? ''
    setText(shown.current)
    if (shown.current !== text) setFresh(true) // kullanıcının kendi metni geri geldiyse okunacak yeni bir şey yok
  }, [reply.draft, edited, text])
  useEffect(() => {
    if (!fresh) return
    const timer = window.setTimeout(() => setFresh(false), READ_MS)
    return () => window.clearTimeout(timer)
  }, [fresh, reply.draft])
  const busy = decided === reply.updated_at
  const act = async (action: 'approve' | 'revise' | 'reject', input: { text?: string; note?: string } = {}) => {
    if (busy) return
    setDecided(reply.updated_at); setError('')
    try { await api.decideLoungeReply(reply.id, action, { seen: reply.updated_at, ...input }); setNote(null); if (action === 'revise') setEdited(false) } catch (cause) { setDecided(''); onRefused?.(); setError(cause instanceof Error ? cause.message : 'İşlem tamamlanamadı') }
  }
  const editable = reply.status === 'drafting' || reply.status === 'ready' || reply.status === 'revise' || reply.status === 'failed' || (reply.status === 'sending' && needsUser(reply))
  if (reply.status === 'drafting' && !own) return <article className={cn(card, 'flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-[15px] leading-6')} data-testid={`reply-card-${reply.id}`} data-status={reply.status}>
    <MessageSquareReply className="size-[18px] text-muted" aria-hidden="true" /><strong>{reply.person || 'Slack'}</strong>{reply.channel && <span className="text-secondary">{reply.channel}</span>}
    <span className="min-w-0 flex-[1_1_200px] truncate text-secondary" title={reply.message}>{reply.message}</span>
    <span className="text-muted" data-testid="reply-state">{replyStateText(reply)}</span>
    <button type="button" className={cn(button, buttonSmall)} onClick={() => setOwn(true)}>Kendim yazayım</button>
  </article>
  const newDraft = edited && !!reply.draft && reply.draft !== text && reply.status === 'ready'
  return <article className={cn(card, 'p-4', needsUser(reply) && 'border-amber-border bg-amber-soft')} data-testid={`reply-card-${reply.id}`} data-status={reply.status}>
    <header className="flex flex-wrap items-center gap-2 text-[14px] leading-5 text-secondary">
      <MessageSquareReply className="size-[18px]" aria-hidden="true" />
      <strong className="text-[16px] text-strong">{reply.person || 'Slack'}</strong>{reply.channel && <span>{reply.channel}</span>}<span className="text-muted" title="Cevabın gideceği Slack kanalı ve konuşma">{reply.channel_id}{reply.thread_ts ? ' · thread' : ''}</span>
      {reply.work_item && <button type="button" className={cn(chip, 'cursor-pointer px-2 py-0 text-[13px]')} onClick={() => onOpenItem(reply.work_item!)}>{reply.work_item}</button>}
      <span className="ml-auto font-semibold" data-testid="reply-state">{replyStateText(reply)}</span>
    </header>
    <blockquote className="my-3 max-h-[20vh] overflow-y-auto border-0 border-l-[3px] border-solid border-line-strong pl-3 text-[15px] leading-6 whitespace-pre-wrap text-secondary [overflow-wrap:anywhere]">{reply.message}</blockquote>
    {editable ? <>
      <textarea aria-label={`${reply.person || 'Slack'} için cevap`} rows={2} maxLength={4000} value={text} placeholder="Ajanın taslağını bekle ya da cevabı kendin yaz" className={cn(field, 'h-auto max-h-[32vh] min-h-[70px] w-full py-2.5 text-[16px] leading-6 [field-sizing:content]')} onChange={event => { setText(event.target.value); setEdited(true) }} />
      {newDraft && <button type="button" className="mt-1 cursor-pointer border-0 bg-transparent p-0 text-[14px] font-semibold text-blue-text hover:underline" onClick={() => { shown.current = ''; setEdited(false) }}>Ajan yeni taslak yazdı, onu göster</button>}
      {note != null && <input autoFocus aria-label="Ne değişsin?" value={note} maxLength={1000} placeholder="Ne değişsin? Örnek: daha kısa yaz, tarih verme" className={cn(field, 'mt-2 w-full text-[15px]')} onChange={event => setNote(event.target.value)} onKeyDown={event => { if (event.key === 'Enter' && note.trim()) void act('revise', { note, text }); if (event.key === 'Escape') { event.stopPropagation(); setNote(null) } }} />}
      <footer className="mt-3 flex flex-wrap items-center gap-2">
        <button type="button" className={cn(button, buttonPrimary)} disabled={busy || fresh || !text.trim()} onClick={() => void act('approve', { text })}><Check />{fresh ? 'Yeni taslak geldi, oku' : reply.status === 'failed' || reply.status === 'sending' ? 'Yeniden gönder' : 'Onayla ve gönder'}</button>
        {(reply.status === 'ready' || reply.status === 'revise' || reply.status === 'failed') && <button type="button" className={button} disabled={busy || (note != null && !note.trim())} onClick={() => note == null ? setNote('') : void act('revise', { note, text })}><PencilLine />{note == null ? 'Düzelttir' : 'Ajana yolla'}</button>}
        <button type="button" className={cn(button, buttonDangerSubtle)} disabled={busy} onClick={() => void act('reject')}><X />Cevap verme</button>
        {author && <span className="ml-auto text-[14px] text-muted">Taslak: {author}</span>}
      </footer>
    </> : reply.draft && <p className="m-0 text-[16px] leading-6 whitespace-pre-wrap [overflow-wrap:anywhere]">{reply.draft}</p>}
    {reply.status === 'approved' && <footer className="mt-3"><button type="button" className={button} disabled={busy} onClick={() => void act('reject')}><X />Göndermekten vazgeç</button></footer>}
    {error && <p role="alert" className="mt-2 mb-0 text-[14px] text-red-text">{error}</p>}
  </article>
}

// RepliesView pencerede ne göründüğüdür: tek kart, kapanan kartlar ya da hiçbiri (pencere kapalı).
export type RepliesView = number | 'closed' | null

// nextWaiting verilen karttan sonra sırası kullanıcıda olan karttır: listedeki gibi yeniden eskiye, sona gelince başa döner.
export function nextWaiting(replies: LoungeReply[], after: number, now = Date.now()): LoungeReply | undefined {
  const queue = inboxOrder(replies, now).filter(reply => needsUser(reply, now) && reply.id !== after)
  return queue.find(reply => reply.id < after) ?? queue[0]
}

// inboxOrder açık kartları dizer: önce sırası kullanıcıda olanlar, her öbekte yeni gelen üstte.
const inboxOrder = (replies: LoungeReply[], now: number) => replies.filter(isOpenReply).sort((a, b) => Number(needsUser(b, now)) - Number(needsUser(a, now)) || b.id - a.id)

const SHORT_STATE: Partial<Record<LoungeReply['status'], string>> = { drafting: 'taslak hazırlanıyor', revise: 'düzeltiliyor', approved: 'onaylandı, gönderilecek', sending: 'gönderiliyor', failed: 'gönderilemedi' }

// ReplyInbox Slack kartlarının kapalı hâlidir: gelen kutusu gibi kim, ne zaman, ne yazmış. Tıklanan kart pencerede açılır.
export function ReplyInbox({ replies, now, onOpen }: { replies: LoungeReply[]; now: number; onOpen: (view: RepliesView) => void }) {
  const open = inboxOrder(replies, now), closed = replies.filter(reply => !isOpenReply(reply)).length
  return <div className="flex min-h-0 flex-1 flex-col max-[1000px]:flex-none" data-testid="reply-inbox">
    <ul className="m-0 min-h-0 flex-1 list-none overflow-y-auto p-0 max-[1000px]:flex-none">
      {!open.length && <li className="px-4 py-3 text-[15px] text-muted">Bekleyen Slack cevabı yok.</li>}
      {open.map(reply => {
        const mine = needsUser(reply, now), state = reply.status === 'ready' ? '' : mine && reply.status !== 'failed' ? 'gönderilmemiş olabilir' : SHORT_STATE[reply.status] ?? ''
        return <li key={reply.id} className="border-0 border-b border-solid border-line-soft last:border-b-0"><button type="button" data-testid={`inbox-${reply.id}`} className={cn('flex w-full cursor-pointer flex-col gap-0.5 border-0 bg-transparent py-2.5 pr-4 pl-3 text-left hover:bg-hover', mine ? 'shadow-[inset_3px_0_0_var(--amber)]' : 'opacity-75')} onClick={() => onOpen(reply.id)}>
          <span className="flex w-full items-baseline gap-2"><strong className="min-w-0 flex-1 truncate text-[15px] leading-6 text-strong">{reply.person || 'Slack'}</strong><time dateTime={reply.created_at} className="shrink-0 text-[13px] text-muted tabular-nums">{shortDuration(now - Date.parse(reply.created_at), true)}</time></span>
          <span className="line-clamp-2 text-[14px] leading-5 text-secondary [overflow-wrap:anywhere]">{reply.message}</span>
          <span className={cn('w-full truncate text-[13px] leading-[18px]', reply.status === 'failed' ? 'font-semibold text-red-text' : 'text-muted')}>{[state, reply.channel, reply.work_item].filter(Boolean).join(' · ')}</span>
        </button></li>
      })}
    </ul>
    {closed > 0 && <button type="button" className="min-h-11 cursor-pointer border-0 border-t border-solid border-line-soft bg-transparent px-4 text-left text-[14px] font-semibold text-blue-text hover:bg-hover" onClick={() => onOpen('closed')}>Kapananlar ({closed})</button>}
  </div>
}

// RepliesDialog Slack kartlarını sohbetin yerini daraltmadan ortada açar. Kapalıyken de bağlı kalır ki yarım kalan düzeltme kaybolmasın.
export function RepliesDialog({ view, replies, api, nameOf, now, onOpenItem, onRefused, onView }: { view: RepliesView; replies: LoungeReply[]; now: number; api: Pick<AgentShellApi, 'decideLoungeReply'>; nameOf: (id?: string) => string | undefined; onOpenItem: (key: string) => void; onRefused?: () => void; onView: (view: RepliesView) => void }) {
  const dialog = useRef<HTMLDivElement>(null)
  const visible = view === 'closed' || replies.some(reply => reply.id === view)
  useEffect(() => {
    if (!visible) return
    dialog.current?.focus()
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') onView(null) }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [visible, onView])
  const next = typeof view === 'number' ? nextWaiting(replies, view, now) : undefined
  return <>
    {visible && <button type="button" className={modalScrim} aria-label="Pencereyi kapat" onClick={() => onView(null)} />}
    <div ref={dialog} tabIndex={-1} className={cn(modalShell, 'w-[min(820px,calc(100vw-28px))] outline-none', !visible && 'hidden')} role="dialog" aria-modal="true" aria-labelledby="slack-replies-title" data-testid="lounge-replies">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={() => onView(null)}><X /></button>
      <div className="mb-4 flex min-h-9 items-center gap-3 pr-10"><h2 className="m-0 flex-1 text-[18px] leading-7 font-bold" id="slack-replies-title">{view === 'closed' ? 'Kapanan Slack cevapları' : 'Slack cevabı'}</h2>{next && <button type="button" className={cn(button, buttonSmall, 'min-w-0')} onClick={() => onView(next.id)}><span className="truncate">Sıradaki: {next.person || 'Slack'}</span><ChevronRight /></button>}</div>
      <div className="flex flex-col gap-3">
        {replies.map(reply => <div key={reply.id} className={(view === 'closed' ? !isOpenReply(reply) : reply.id === view) ? undefined : 'hidden'}><ReplyCard reply={reply} author={nameOf(reply.session_id)} onRefused={onRefused} api={api} onOpenItem={onOpenItem} /></div>)}
      </div>
    </div>
  </>
}
