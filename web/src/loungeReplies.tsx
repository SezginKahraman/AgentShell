import { useEffect, useState } from 'react'
import { Check, MessageSquareReply, PencilLine, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import type { LoungeReply } from './types'
import { button, buttonDangerSubtle, buttonPrimary, buttonSmall, card, chip, cn, field } from './ui'

const STUCK_MS = 10 * 60_000

// replyStateText kartın durumunu kullanıcının anlayacağı bir cümleyle söyler.
export function replyStateText(reply: LoungeReply, now = Date.now()): string {
  switch (reply.status) {
    case 'drafting': return 'Ajan taslağı hazırlıyor'
    case 'ready': return 'Onayını bekliyor'
    case 'revise': return `Düzeltme istedin: ${reply.note}`
    case 'approved': return 'Onayladın, Slack ajanının almasını bekliyor'
    case 'sending': return now - Date.parse(reply.updated_at) > STUCK_MS ? "Slack ajanı aldı ama sonucu bildirmedi. Slack'e bak; gitmediyse yeniden gönder." : 'Slack ajanı gönderiyor'
    case 'sent': return 'Gönderildi'
    case 'failed': return `Gönderilemedi: ${reply.note}`
    default: return 'Reddettin, gönderilmeyecek'
  }
}

export const isOpenReply = (reply: LoungeReply) => reply.status !== 'sent' && reply.status !== 'rejected'
// needsUser kartta sıranın kullanıcıda olduğunu söyler.
export const needsUser = (reply: LoungeReply, now = Date.now()) => reply.status === 'ready' || reply.status === 'failed' || (reply.status === 'sending' && now - Date.parse(reply.updated_at) > STUCK_MS)

// ReplyCard Slack mesajını ve cevap taslağını gösterir. Metin burada düzeltilir; Slack'e yalnız "Onayla ve gönder" sonrası, kutudaki hâliyle gider.
export function ReplyCard({ reply, author, api, onOpenItem }: { reply: LoungeReply; author?: string; api: Pick<AgentShellApi, 'decideLoungeReply'>; onOpenItem: (key: string) => void }) {
  const [text, setText] = useState(reply.draft ?? '')
  const [edited, setEdited] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  // Taslak bekleyen kart tek satırdır; kullanıcı beklemeden kendisi yazmak isterse açılır.
  const [own, setOwn] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // Yeni taslak gelince kutu yenilenir; kullanıcının elle değiştirdiği metin ezilmez.
  useEffect(() => { if (!edited) setText(reply.draft ?? '') }, [reply.draft, edited])
  const act = async (action: 'approve' | 'revise' | 'reject', input: { text?: string; note?: string } = {}) => {
    setBusy(true); setError('')
    try { await api.decideLoungeReply(reply.id, action, input); setNote(null); setEdited(false) } catch (cause) { setError(cause instanceof Error ? cause.message : 'İşlem tamamlanamadı') } finally { setBusy(false) }
  }
  const editable = reply.status === 'drafting' || reply.status === 'ready' || reply.status === 'revise' || reply.status === 'failed' || needsUser(reply)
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
      <strong className="text-[16px] text-strong">{reply.person || 'Slack'}</strong>{reply.channel && <span>{reply.channel}</span>}
      {reply.work_item && <button type="button" className={cn(chip, 'cursor-pointer px-2 py-0 text-[13px]')} onClick={() => onOpenItem(reply.work_item!)}>{reply.work_item}</button>}
      <span className="ml-auto font-semibold" data-testid="reply-state">{replyStateText(reply)}</span>
    </header>
    <blockquote className="my-3 border-0 border-l-[3px] border-solid border-line-strong pl-3 text-[15px] leading-6 whitespace-pre-wrap text-secondary [overflow-wrap:anywhere]">{reply.message}</blockquote>
    {editable ? <>
      <textarea aria-label={`${reply.person || 'Slack'} için cevap`} rows={2} maxLength={4000} value={text} placeholder="Ajanın taslağını bekle ya da cevabı kendin yaz" className={cn(field, 'h-auto max-h-[40vh] min-h-[70px] w-full py-2.5 text-[16px] leading-6 [field-sizing:content]')} onChange={event => { setText(event.target.value); setEdited(true) }} />
      {newDraft && <button type="button" className="mt-1 cursor-pointer border-0 bg-transparent p-0 text-[14px] font-semibold text-blue-text hover:underline" onClick={() => setEdited(false)}>Ajan yeni taslak yazdı, onu göster</button>}
      {note != null && <input autoFocus aria-label="Ne değişsin?" value={note} maxLength={1000} placeholder="Ne değişsin? Örnek: daha kısa yaz, tarih verme" className={cn(field, 'mt-2 w-full text-[15px]')} onChange={event => setNote(event.target.value)} onKeyDown={event => { if (event.key === 'Enter' && note.trim()) void act('revise', { note }); if (event.key === 'Escape') setNote(null) }} />}
      <footer className="mt-3 flex flex-wrap items-center gap-2">
        <button type="button" className={cn(button, buttonPrimary)} disabled={busy || !text.trim()} onClick={() => void act('approve', { text })}><Check />{reply.status === 'failed' || reply.status === 'sending' ? 'Yeniden gönder' : 'Onayla ve gönder'}</button>
        {(reply.status === 'ready' || reply.status === 'revise' || reply.status === 'failed') && <button type="button" className={button} disabled={busy || (note != null && !note.trim())} onClick={() => note == null ? setNote('') : void act('revise', { note })}><PencilLine />{note == null ? 'Düzelttir' : 'Ajana yolla'}</button>}
        <button type="button" className={cn(button, buttonDangerSubtle)} disabled={busy} onClick={() => void act('reject')}><X />Cevap verme</button>
        {author && <span className="ml-auto text-[14px] text-muted">Taslak: {author}</span>}
      </footer>
    </> : reply.draft && <p className="m-0 text-[16px] leading-6 whitespace-pre-wrap [overflow-wrap:anywhere]">{reply.draft}</p>}
    {error && <p role="alert" className="mt-2 mb-0 text-[14px] text-red-text">{error}</p>}
  </article>
}
