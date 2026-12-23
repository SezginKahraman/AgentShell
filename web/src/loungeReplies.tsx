import { useEffect, useRef, useState } from 'react'
import { Check, MessageSquareReply, PencilLine, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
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

// RepliesView pencerede ne göründüğüdür: tek kart, bütün kartlar ya da hiçbiri (pencere kapalı).
export type RepliesView = number | 'all' | null

// repliesSummary sohbet başlığındaki düğmenin yazısıdır: sırası kullanıcıda olmayan açık kartların ne durumda olduğunu söyler.
export function repliesSummary(replies: LoungeReply[], now = Date.now()): string {
  const moving = replies.filter(reply => isOpenReply(reply) && !needsUser(reply, now))
  const writing = moving.filter(reply => reply.status === 'drafting' || reply.status === 'revise').length, sending = moving.length - writing
  return ['Slack cevapları', writing && `${writing} hazırlanıyor`, sending && `${sending} gönderiliyor`].filter(Boolean).join(' · ')
}

// RepliesDialog Slack kartlarını sohbetin yerini daraltmadan ortada açar. Kapalıyken de bağlı kalır ki yarım kalan düzeltme kaybolmasın.
export function RepliesDialog({ view, replies, api, nameOf, onOpenItem, onRefused, onClose }: { view: RepliesView; replies: LoungeReply[]; api: Pick<AgentShellApi, 'decideLoungeReply'>; nameOf: (id?: string) => string | undefined; onOpenItem: (key: string) => void; onRefused?: () => void; onClose: () => void }) {
  const [closed, setClosed] = useState(false)
  const dialog = useRef<HTMLDivElement>(null)
  const visible = view === 'all' || replies.some(reply => reply.id === view)
  useEffect(() => {
    if (!visible) return
    dialog.current?.focus()
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [visible, onClose])
  const open = replies.filter(isOpenReply), done = replies.filter(reply => !isOpenReply(reply))
  const showDone = closed || !open.length
  const shows = (reply: LoungeReply) => view === 'all' ? isOpenReply(reply) || showDone : reply.id === view
  return <>
    {visible && <button type="button" className={modalScrim} aria-label="Pencereyi kapat" onClick={onClose} />}
    <div ref={dialog} tabIndex={-1} className={cn(modalShell, 'w-[min(820px,calc(100vw-28px))] outline-none', !visible && 'hidden')} role="dialog" aria-modal="true" aria-labelledby="slack-replies-title" data-testid="lounge-replies">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={onClose}><X /></button>
      <h2 className="m-0 mb-4 pr-10 text-[18px] leading-7 font-bold" id="slack-replies-title">{view === 'all' ? 'Slack cevapları' : 'Slack cevabı'}</h2>
      <div className="flex flex-col gap-3">
        {[...open, ...done].map(reply => <div key={reply.id} className={shows(reply) ? undefined : 'hidden'}><ReplyCard reply={reply} author={nameOf(reply.session_id)} onRefused={onRefused} api={api} onOpenItem={onOpenItem} /></div>)}
        {view === 'all' && open.length > 0 && done.length > 0 && <button type="button" className="cursor-pointer self-start border-0 bg-transparent p-0 text-[15px] font-semibold text-blue-text hover:underline" onClick={() => setClosed(value => !value)}>{closed ? 'Kapananları gizle' : `Kapananlar (${done.length})`}</button>}
      </div>
    </div>
  </>
}
