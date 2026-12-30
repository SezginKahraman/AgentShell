import { useEffect, useRef, useState } from 'react'
import type { RefObject } from 'react'
import { Check, ChevronRight, MessageSquareReply, PencilLine, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { AnswerBox, quoteText, useAttachments, withFiles } from './attachments'
import { shortDuration } from './agents'
import { GUARD_MS } from './loungeQuestions'
import type { LoungeReply, ReplyPriority } from './types'
import { READ_MS, useReadDelay } from './readDelay'
import { button, buttonDangerSubtle, buttonPrimary, buttonSmall, card, chip, cn, field, fieldSmall, iconButtonGhost, modalScrim, modalShell } from './ui'

// STUCK_MS sunucudaki ReplyStuckAfter ile aynıdır: ondan önce gönderilmekte olan kart için karar verilemez.
const STUCK_MS = 10 * 60_000
const UNCOLLECTED_MS = 2 * 60_000
const clock = (at: string) => new Date(at).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })
const age = (reply: LoungeReply, now: number) => now - Date.parse(reply.updated_at)

// replyStateText kartın durumunu kullanıcının anlayacağı bir cümleyle söyler.
export function replyStateText(reply: LoungeReply, now = Date.now()): string {
  switch (reply.status) {
    case 'drafting': return 'Ajan taslağı hazırlıyor'
    case 'ready': return 'Onayını bekliyor'
    case 'revise': return `Düzeltme istedin: ${quoteText(reply.note ?? '')}${age(reply, now) > STUCK_MS ? ' · yeni taslak hâlâ gelmedi' : ''}`
    case 'approved': return age(reply, now) > UNCOLLECTED_MS ? 'Onayladın ama Slack ajanı almadı. Slack sohbetinin açık ve beklemede olduğuna bak.' : 'Onayladın, Slack ajanının almasını bekliyor'
    case 'sending': return age(reply, now) > STUCK_MS ? "Slack ajanı aldı ama sonucu bildirmedi. Slack'e bak; gitmediyse yeniden gönder." : 'Slack ajanı gönderiyor'
    case 'sent': return 'Gönderildi'
    case 'failed': return `Gönderilemedi: ${reply.note}`
    case 'withdrawn': return `Vazgeçildi, gönderilmedi: ${reply.note}`
    default: return 'Reddettin, gönderilmeyecek'
  }
}

export const isOpenReply = (reply: LoungeReply) => reply.status !== 'sent' && reply.status !== 'rejected' && reply.status !== 'withdrawn'
// needsUser kartta sıranın kullanıcıda olduğunu söyler.
export const needsUser = (reply: LoungeReply, now = Date.now()) => reply.status === 'ready' || reply.status === 'failed' || (reply.status === 'sending' && age(reply, now) > STUCK_MS) || (reply.status === 'approved' && age(reply, now) > UNCOLLECTED_MS)

type ReplyApi = Pick<AgentShellApi, 'decideLoungeReply' | 'uploadFile' | 'setReplyPriority'>
type Decision = 'approve' | 'revise' | 'reject'

const PRIORITIES: { id: ReplyPriority; label: string; bar: string; text: string }[] = [
  { id: 'high', label: 'Yüksek', bar: 'shadow-[inset_3px_0_0_var(--red)]', text: 'text-red-text' },
  { id: 'medium', label: 'Orta', bar: 'shadow-[inset_3px_0_0_var(--amber)]', text: 'text-amber-text' },
  { id: 'low', label: 'Düşük', bar: 'shadow-[inset_3px_0_0_var(--line-strong)]', text: 'text-muted' },
]
export const priorityOf = (reply: LoungeReply): ReplyPriority => reply.priority || 'medium'
const rank = (reply: LoungeReply) => PRIORITIES.findIndex(item => item.id === priorityOf(reply))

// ReplyCard Slack mesajını ve cevap taslağını gösterir. locked kart kendiliğinden geldiğinde kısa süre açıktır: çift tık okunmamış cevabı onaylamasın. Metin burada düzeltilir; Slack'e yalnız "Onayla ve gönder" sonrası, kutudaki hâliyle gider.
export function ReplyCard({ reply, author, api, locked = false, onOpenItem, onRefused, onDecided }: { reply: LoungeReply; author?: string; locked?: boolean; onRefused?: () => void; onDecided?: (action: Decision) => void; api: ReplyApi; onOpenItem: (key: string) => void }) {
  const [text, setText] = useState(reply.draft ?? '')
  const [edited, setEdited] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  const attachments = useAttachments(file => api.uploadFile(file))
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
  const act = async (action: Decision, input: { text?: string; note?: string; known?: number } = {}) => {
    if (busy || locked) return
    setDecided(reply.updated_at); setError('')
    try { await api.decideLoungeReply(reply.id, action, { seen: reply.updated_at, ...input }); setNote(null); if (action === 'revise') { setEdited(false); attachments.clear() } onDecided?.(action) } catch (cause) { setDecided(''); onRefused?.(); setError(cause instanceof Error ? cause.message : 'İşlem tamamlanamadı') }
  }
  const wish = withFiles(note ?? '', attachments.files)
  const wishReady = !!wish && !attachments.uploading
  const revise = () => { if (wishReady) void act('revise', { note: wish, text }) }
  const editable = reply.status === 'drafting' || reply.status === 'ready' || reply.status === 'revise' || reply.status === 'failed' || (reply.status === 'sending' && needsUser(reply))
  if (reply.status === 'drafting' && !own) return <article className={cn(card, 'flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-[15px] leading-6')} data-testid={`reply-card-${reply.id}`} data-status={reply.status}>
    <MessageSquareReply className="size-[18px] text-muted" aria-hidden="true" /><strong>{reply.person || 'Slack'}</strong>{reply.channel && <span className="text-secondary">{reply.channel}</span>}
    <span className="min-w-0 flex-[1_1_200px] truncate text-secondary" title={reply.message}>{reply.message}</span>
    <span className="text-muted" data-testid="reply-state">{replyStateText(reply)}</span>
    <button type="button" className={cn(button, buttonSmall)} onClick={() => setOwn(true)}>Kendim yazayım</button>
  </article>
  const recent = reply.recent ?? [], known = Math.max(0, ...recent.map(send => send.id))
  const newDraft = edited && !!reply.draft && reply.draft !== text && reply.status === 'ready'
  return <article className={cn(card, 'p-4', needsUser(reply) && 'border-amber-border bg-amber-soft')} data-testid={`reply-card-${reply.id}`} data-status={reply.status}>
    <header className="flex flex-wrap items-center gap-2 text-[14px] leading-5 text-secondary">
      <MessageSquareReply className="size-[18px]" aria-hidden="true" />
      <strong className="text-[16px] text-strong">{reply.person || 'Slack'}</strong>{reply.channel && <span>{reply.channel}</span>}<span className="text-muted" title="Cevabın gideceği Slack kanalı ve konuşma">{reply.channel_id}{reply.thread_ts ? ' · ileti dizisi' : ''}</span>
      {reply.work_item && <button type="button" className={cn(chip, 'cursor-pointer px-2 py-0 text-[13px]')} onClick={() => onOpenItem(reply.work_item!)}>{reply.work_item}</button>}
      {isOpenReply(reply) && <select aria-label="Öncelik" title="Öncelik: listedeki yerini belirler" value={priorityOf(reply)} className={cn(field, fieldSmall, 'h-8 w-auto px-2 text-[14px] font-semibold', PRIORITIES[rank(reply)].text)} onChange={event => { setError(''); api.setReplyPriority(reply.id, event.target.value as ReplyPriority).catch((cause: unknown) => setError(cause instanceof Error ? cause.message : 'Öncelik değiştirilemedi')) }}>{PRIORITIES.map(item => <option key={item.id} value={item.id}>{item.label}</option>)}</select>}
      <span className="ml-auto font-semibold" data-testid="reply-state">{replyStateText(reply)}</span>
    </header>
    <blockquote className="my-3 max-h-[20vh] overflow-y-auto border-0 border-l-[3px] border-solid border-line-strong pl-3 text-[15px] leading-6 whitespace-pre-wrap text-secondary [overflow-wrap:anywhere]">{reply.message}</blockquote>
    {editable ? <>
      <textarea aria-label={`${reply.person || 'Slack'} için cevap`} rows={2} maxLength={4000} value={text} placeholder="Ajanın taslağını bekle ya da cevabı kendin yaz" className={cn(field, 'h-auto max-h-[32vh] min-h-[70px] w-full py-2.5 text-[16px] leading-6 [field-sizing:content]')} onChange={event => { setText(event.target.value); setEdited(true) }} />
      {recent.length > 0 && <div role="alert" data-testid="reply-recent" className="mt-2 rounded-lg border border-solid border-red-border bg-red-soft px-3 py-2 text-[15px] leading-6 text-red-text">
        <strong>Bu konuşmaya zaten yazıldı.</strong> Göndermeden önce oku.
        <ul className="m-0 mt-1 max-h-[18vh] list-none overflow-y-auto p-0">{recent.map(send => <li key={send.id} className="[overflow-wrap:anywhere]"><strong>{clock(send.at)}, {send.by}:</strong> {send.text}</li>)}</ul>
      </div>}
      {newDraft && <button type="button" className="mt-1 cursor-pointer border-0 bg-transparent p-0 text-[14px] font-semibold text-blue-text hover:underline" onClick={() => { shown.current = ''; setEdited(false) }}>Ajan yeni taslak yazdı, onu göster</button>}
      {note != null && <div className="mt-2"><AnswerBox label="Ne değişsin?" placeholder="Ne değişsin? Örnek: daha kısa yaz, tarih verme. Görsel yapıştırabilirsin." value={note} onChange={setNote} attachments={attachments} onSend={revise} onCancel={() => setNote(null)} /></div>}
      <footer className="mt-3 flex flex-wrap items-center gap-2">
        <button type="button" className={cn(button, buttonPrimary)} data-approve disabled={busy || locked || fresh || !text.trim()} onClick={() => void act('approve', { text, known })}><Check />{locked ? 'Yeni cevap, önce oku' : fresh ? 'Yeni taslak geldi, oku' : recent.length ? 'Yine de gönder' : reply.status === 'failed' || reply.status === 'sending' ? 'Yeniden gönder' : 'Onayla ve gönder'}</button>
        {(reply.status === 'ready' || reply.status === 'revise' || reply.status === 'failed') && <button type="button" className={button} disabled={busy || (note != null && !wishReady)} onClick={() => note == null ? setNote('') : revise()}><PencilLine />{note == null ? 'Düzelttir' : 'Ajana yolla'}</button>}
        <button type="button" className={cn(button, buttonDangerSubtle)} disabled={busy || locked} onClick={() => void act('reject')}><X />Cevap verme</button>
        {author && <span className="ml-auto text-[14px] text-muted">Taslak: {author}</span>}
      </footer>
    </> : reply.draft && <p className="m-0 text-[16px] leading-6 whitespace-pre-wrap [overflow-wrap:anywhere]">{reply.draft}</p>}
    {reply.status === 'approved' && <footer className="mt-3"><button type="button" className={button} disabled={busy} onClick={() => void act('reject')}><X />Göndermekten vazgeç</button></footer>}
    {error && <p role="alert" className="mt-2 mb-0 text-[14px] text-red-text">{error}</p>}
  </article>
}

// QUICK_CHARS'tan uzun mesaj ya da taslak tek tıkla onaylanmaz, önce açılır.
export const QUICK_CHARS = 600

// QuickReply cevabı bulunulan yerde bitirir: gelen mesaj ve taslak tam görünüyorsa tek tıkla onaylanır, düzeltilecekse kartın tamamı aynı yerde açılır. Taslak değişince
// düğme okunacak kadar kapalı bekler. lastAnswer listedeki öteki düğmelerle ortaktır.
export function QuickReply({ reply, author, api, lastAnswer, onOpenItem, onDone }: { reply: LoungeReply; author?: string; api: ReplyApi; lastAnswer: RefObject<number>; onOpenItem: (key: string) => void; onDone?: () => void }) {
  const [open, setOpen] = useState(false)
  const ready = useReadDelay(reply.updated_at)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  if (open) return <div className="mt-2"><ReplyCard reply={reply} author={author} api={api} onOpenItem={onOpenItem} onRefused={onDone} onDecided={onDone} /></div>
  const draft = reply.draft ?? '', quick = reply.status === 'ready' && !!draft.trim() && draft.length <= QUICK_CHARS && reply.message.length <= QUICK_CHARS && !reply.recent?.length
  const approve = async () => {
    if (Date.now() - lastAnswer.current < GUARD_MS) return
    lastAnswer.current = Date.now(); setBusy(true); setError('')
    try { await api.decideLoungeReply(reply.id, 'approve', { seen: reply.updated_at, text: draft, known: 0 }) } catch (cause) { lastAnswer.current = 0; setBusy(false); setError(cause instanceof Error ? cause.message : 'Cevap gönderilemedi') }
    onDone?.()
  }
  return <div className="mt-2" data-testid={`quick-reply-${reply.id}`}>
    <p className="mt-0 mb-1 text-[13px] leading-5 text-muted">Gideceği yer: {reply.channel || reply.channel_id}{reply.thread_ts ? ', konuşmanın altına' : ''}</p>
    {quick ? <p className="m-0 rounded-md bg-inset px-3 py-2 text-[15px] leading-6 whitespace-pre-wrap text-strong [overflow-wrap:anywhere]">{draft}</p> : reply.status !== 'ready' && <p className="m-0 text-[14px] leading-5 text-amber-text">{replyStateText(reply)}</p>}
    <div className="mt-2 flex flex-wrap gap-2">
      {quick && <button type="button" className={cn(button, buttonSmall, buttonPrimary, 'text-[15px]')} disabled={!ready || busy} onClick={() => void approve()}><Check />Onayla ve gönder</button>}
      <button type="button" className={cn(button, buttonSmall, 'text-[15px]')} onClick={() => setOpen(true)}><PencilLine />{quick ? 'Düzenle' : 'Oku ve cevapla'}</button>
    </div>
    {error && <p role="alert" className="mt-1.5 mb-0 text-[14px] text-red-text">{error}</p>}
  </div>
}

// RepliesView pencerede ne göründüğüdür: tek kart, kapanan kartlar ya da hiçbiri (pencere kapalı).
export type RepliesView = number | 'closed' | null

// inboxOrder açık kartları dizer: önce sırası kullanıcıda olanlar önceliğe göre, sonra ajanda olanlar; her öbekte yeni gelen üstte.
const inboxOrder = (replies: LoungeReply[], now: number) => replies.filter(isOpenReply).sort((a, b) => Number(needsUser(b, now)) - Number(needsUser(a, now)) || rank(a) - rank(b) || b.id - a.id)

// nextWaiting listede verilen karttan sonra gelen ve sırası kullanıcıda olan karttır; sona gelince başa döner.
export function nextWaiting(replies: LoungeReply[], after: number, now = Date.now()): LoungeReply | undefined {
  const order = inboxOrder(replies, now), at = order.findIndex(reply => reply.id === after)
  return [...order.slice(at + 1), ...order.slice(0, Math.max(at, 0))].find(reply => needsUser(reply, now))
}

const SHORT_STATE: Partial<Record<LoungeReply['status'], string>> = { drafting: 'taslak hazırlanıyor', revise: 'düzeltiliyor', approved: 'onaylandı, gönderilecek', sending: 'gönderiliyor', failed: 'gönderilemedi' }

// ReplyInbox Slack kartlarının kapalı hâlidir: gelen kutusu gibi kim, ne zaman, ne yazmış. Tıklanan kart pencerede açılır.
export function ReplyInbox({ replies, now, onOpen }: { replies: LoungeReply[]; now: number; onOpen: (view: RepliesView) => void }) {
  const open = inboxOrder(replies, now), closed = replies.filter(reply => !isOpenReply(reply)).length
  return <div className="flex min-h-0 flex-1 flex-col max-[1000px]:flex-none" data-testid="reply-inbox">
    <ul className="m-0 min-h-0 flex-1 list-none overflow-y-auto p-0 max-[1000px]:flex-none">
      {!open.length && <li className="px-4 py-3 text-[15px] text-muted">Bekleyen Slack cevabı yok.</li>}
      {open.map((reply, index) => {
        const group = (item: LoungeReply) => needsUser(item, now) ? PRIORITIES[rank(item)].label : 'Ajanda'
        const heading = (index === 0 || group(open[index - 1]) !== group(reply)) && group(reply)
        const mine = needsUser(reply, now), state = reply.status === 'ready' ? '' : mine && reply.status !== 'failed' ? 'gönderilmemiş olabilir' : SHORT_STATE[reply.status] ?? ''
        return <li key={reply.id} className="border-0 border-b border-solid border-line-soft last:border-b-0">{heading && <div className={cn('sticky top-0 z-10 flex justify-between border-0 border-b border-solid border-line-soft bg-raised px-4 py-1 text-[14px] leading-5 font-bold', mine ? PRIORITIES[rank(reply)].text : 'text-muted')} data-testid="inbox-group">{heading}<span className="font-normal">{open.filter(item => group(item) === heading).length}</span></div>}<button type="button" data-testid={`inbox-${reply.id}`} className={cn('flex w-full cursor-pointer flex-col gap-0.5 border-0 bg-transparent py-2.5 pr-4 pl-3 text-left hover:bg-hover', mine ? PRIORITIES[rank(reply)].bar : 'opacity-75')} onClick={() => onOpen(reply.id)}>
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
const DONE_TEXT: Record<Decision, string> = { approve: 'onaylandı, gönderiliyor', revise: 'düzeltme ajana gitti', reject: 'cevap verilmeyecek' }

// doneText karar verilen kartın son hâlidir: onaylanan cevap gidince ya da gidemeyince değişir.
const doneText = (action: Decision, reply?: LoungeReply) => action !== 'approve' || !reply ? DONE_TEXT[action] : reply.status === 'sent' ? "Slack'e gönderildi" : reply.status === 'failed' ? 'gönderilemedi' : reply.status === 'withdrawn' ? `gönderilmedi, ${reply.note}` : DONE_TEXT.approve

export function RepliesDialog({ view, replies, api, nameOf, now, onOpenItem, onRefresh, onView }: { view: RepliesView; replies: LoungeReply[]; now: number; api: ReplyApi; nameOf: (id?: string) => string | undefined; onOpenItem: (key: string) => void; onRefresh?: () => void; onView: (view: RepliesView) => void }) {
  const dialog = useRef<HTMLDivElement>(null)
  const visible = view === 'closed' || replies.some(reply => reply.id === view)
  useEffect(() => {
    if (!visible) return
    dialog.current?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onView(null)
      // Basılı tutulan tuş sayılmaz: yoksa arka arkaya açılan kartlar okunmadan onaylanırdı.
      if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && !event.repeat) [...dialog.current?.querySelectorAll<HTMLButtonElement>('[data-approve]') ?? []].find(item => !item.closest('.hidden'))?.click()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [visible, onView])
  const next = typeof view === 'number' ? nextWaiting(replies, view, now) : undefined
  // arrived karardan sonra kendiliğinden açılan kart ve bir öncekine ne yapıldığıdır.
  const [arrived, setArrived] = useState<{ id: number; from: number; action: Decision } | null>(null)
  const [locked, setLocked] = useState(0)
  const shownView = useRef(view)
  shownView.current = view
  useEffect(() => {
    if (!locked) return
    const timer = window.setTimeout(() => setLocked(0), READ_MS)
    return () => window.clearTimeout(timer)
  }, [locked])
  // Karar verilince sıradaki kart açılır; sırada kart kalmadıysa pencere kapanır.
  const decided = (reply: LoungeReply, action: Decision) => {
    onRefresh?.() // olay beklenmez: yoksa kararı verilen kart bir süre daha sırada görünür
    if (shownView.current !== reply.id) return // kullanıcı bu arada başka karta geçti ya da pencereyi kapattı
    const following = nextWaiting(replies, reply.id, now)
    if (following) { setArrived({ id: following.id, from: reply.id, action }); setLocked(following.id) }
    onView(following?.id ?? null)
  }
  const done = arrived && arrived.id === view ? arrived : null
  const before = done ? replies.find(reply => reply.id === done.from) : undefined
  const failed = done?.action === 'approve' && (before?.status === 'failed' || before?.status === 'withdrawn')
  return <>
    {visible && <button type="button" className={modalScrim} aria-label="Pencereyi kapat" onClick={() => onView(null)} />}
    <div ref={dialog} tabIndex={-1} className={cn(modalShell, 'w-[min(820px,calc(100vw-28px))] outline-none', !visible && 'hidden')} role="dialog" aria-modal="true" aria-labelledby="slack-replies-title" data-testid="lounge-replies">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={() => onView(null)}><X /></button>
      {done && <p role="status" className={cn('-mx-6 -mt-6 mb-4 flex items-center gap-2 border-0 border-b border-solid py-3 pr-14 pl-6 text-[15px] leading-6 font-semibold [&_svg]:size-5', failed ? 'border-red-border bg-red-soft text-red-text' : 'border-green-border bg-green-soft text-green-strong')}>{failed ? <X /> : <Check />}{before?.person || 'Slack'}: {doneText(done.action, before)}</p>}
      <div className="mb-4 flex min-h-9 items-center gap-3 pr-10"><h2 className="m-0 flex-1 text-[18px] leading-7 font-bold" id="slack-replies-title">{view === 'closed' ? 'Kapanan Slack cevapları' : done ? `Sıradaki cevap: ${replies.find(reply => reply.id === view)?.person || 'Slack'}` : 'Slack cevabı'}</h2>{next && <button type="button" className={cn(button, buttonSmall, 'min-w-0')} onClick={() => onView(next.id)}><span className="truncate">Sıradaki: {next.person || 'Slack'}</span><ChevronRight /></button>}</div>
      <div className="flex flex-col gap-3">
        {replies.map(reply => <div key={reply.id} className={(view === 'closed' ? !isOpenReply(reply) : reply.id === view) ? done && 'reply-arrive' || undefined : 'hidden'}><ReplyCard reply={reply} author={nameOf(reply.session_id)} locked={locked === reply.id} onRefused={onRefresh} onDecided={action => decided(reply, action)} api={api} onOpenItem={onOpenItem} /></div>)}
      </div>
    </div>
  </>
}
