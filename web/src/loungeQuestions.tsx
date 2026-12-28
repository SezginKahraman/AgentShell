import { useState } from 'react'
import type { RefObject } from 'react'
import { Check, Send } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { AttachButton, AttachmentTray, DropHint, quoteText, takesFiles, useAttachments, withFiles } from './attachments'
import { shortDuration } from './agents'
import { inApp, openInApp } from './chatApp'
import { ChatLink } from './chatLink'
import type { ChatApp, LoungeMessage } from './types'
import { button, buttonPrimary, buttonSmall, chip, cn, field } from './ui'

type QuestionApi = Pick<AgentShellApi, 'answerQuestion' | 'uploadFile'>

// GUARD_MS cevaptan sonra düğmelerin kapalı kaldığı süredir: kart listeden düşünce alttaki imlecin altına gelir, çift tık okunmamış soruyu cevaplamasın.
export const GUARD_MS = 1000

// QuestionActions sorunun düğmeleridir; cevaplanınca cevabı gösterir. Cevap doğrudan soran ajana gider ve geri alınamaz, bu yüzden çift tık tek cevaptır.
export function QuestionActions({ item, app, api, lastAnswer, onDone }: { app?: ChatApp; lastAnswer: RefObject<number>; item: LoungeMessage; api: QuestionApi; onDone?: () => void }) {
  const [writing, setWriting] = useState(false)
  const [text, setText] = useState('')
  const [sent, setSent] = useState('')
  const [error, setError] = useState('')
  const [told, setTold] = useState<'' | 'copied' | 'manual'>('')
  const attachments = useAttachments(file => api.uploadFile(file))
  const question = item.question
  if (!question) return null
  if (question.status === 'withdrawn') return <p className="mt-1 mb-0 text-[14px] leading-5 text-muted">Soru kapandı, cevap gerekmiyor.</p>
  const say = question.say_in_chat
  // sayIt cümleyi kopyalar ve sohbeti öne getirir. Cevap iletilmez: izin, kullanıcı cümleyi sohbete kendisi gönderince geçerlidir, kart o zaman kapanır.
  const sayIt = async () => {
    if (Date.now() - lastAnswer.current < GUARD_MS) return
    let copied = true
    try { await navigator.clipboard.writeText(say!) } catch { copied = false }
    setTold(copied ? 'copied' : 'manual')
    if (inApp(app)) openInApp(item.session_id!, app)
  }
  const answer = question.status === 'answered' ? question.answer : sent
  if (answer) return <p className="mt-1 mb-0 flex items-start gap-1.5 text-[15px] leading-6 font-semibold text-green-strong [&_svg]:mt-1 [&_svg]:size-4 [&_svg]:shrink-0"><Check /><span className="min-w-0 [overflow-wrap:anywhere]">Cevabın: {quoteText(answer)}</span></p>
  const send = async (value: string) => {
    if (!value.trim() || Date.now() - lastAnswer.current < GUARD_MS) return
    lastAnswer.current = Date.now()
    setSent(value.trim()); setError('')
    try { await api.answerQuestion(item.id, value.trim()) } catch (cause) { lastAnswer.current = 0; setSent(''); setError(cause instanceof Error ? cause.message : 'Cevap gönderilemedi') }
    onDone?.()
  }
  const written = withFiles(text, attachments.files)
  const write = () => { if (!attachments.uploading) void send(written) }
  return <div className="mt-2 whitespace-normal" data-testid={`question-actions-${item.id}`}>
    {item.block && <dl className="mt-0 mb-2 grid max-h-[24vh] gap-2 overflow-y-auto rounded-lg bg-inset px-3 py-2 text-[14px] leading-5 [&_dd]:m-0 [&_dd]:whitespace-pre-wrap [&_dd]:[overflow-wrap:anywhere] [&_dt]:font-semibold [&_dt]:text-muted">
      {item.block.earlier && <div><dt>Giden mesaj</dt><dd>{item.block.earlier}</dd></div>}
      <div><dt>Durdurulan mesaj</dt><dd>{item.block.now}</dd></div>
    </dl>}
    {say && <div className="mb-2 rounded-lg bg-inset px-3 py-2 text-[14px] leading-5"><span className="font-semibold text-muted">Sohbete göndereceğin cümle</span><p className="m-0 select-all text-strong [overflow-wrap:anywhere]">{say}</p></div>}
    {told && <p role="status" className="mt-0 mb-2 text-[14px] leading-5 font-semibold text-green-strong">{told === 'copied' ? `Kopyalandı. ${inApp(app) ? 'Açılan sohbette' : 'Sohbetin penceresinde'} ⌘V yap, Enter'a bas.` : "Kopyalanamadı. Cümleyi seçip kopyala, sohbete yapıştır, Enter'a bas."} İzin o zaman geçerli olur.</p>}
    {writing
      ? <form {...attachments.zone} className="relative flex flex-col gap-2" onSubmit={event => { event.preventDefault(); write() }}>
        <DropHint attachments={attachments} />
        <AttachmentTray attachments={attachments} />
        <div className="flex items-end gap-2">
          <AttachButton attachments={attachments} className="size-9 shrink-0" />
          <textarea {...takesFiles} autoFocus rows={1} aria-label="Cevabın" value={text} placeholder="Cevabını yaz, görsel yapıştırabilirsin" className={cn(field, 'h-auto max-h-[30vh] min-h-9 min-w-0 flex-1 resize-none px-2.5 py-1.5 text-[15px] leading-[22px] [field-sizing:content]')} onChange={event => setText(event.target.value)} onKeyDown={event => { if (event.key === 'Escape') { event.stopPropagation(); setWriting(false) } if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); write() } }} />
          <button type="submit" aria-label="Cevabı gönder" className={cn(button, buttonSmall, buttonPrimary, 'min-h-9')} disabled={!written || attachments.uploading}><Send /></button>
        </div>
      </form>
      : <div className="flex flex-wrap gap-2">
        {question.options.map((option, index) => <button key={option} type="button" className={cn(button, buttonSmall, 'text-[15px]', index === 0 && buttonPrimary)} onClick={() => void (say && index === 0 ? sayIt() : send(option))}>{option}</button>)}
        <button type="button" className={cn(button, buttonSmall, 'text-[15px]')} onClick={() => setWriting(true)}>Yaz</button>
      </div>}
    {error && <p role="alert" className="mt-1.5 mb-0 text-[14px] text-red-text">{error}</p>}
  </div>
}

// QuestionInbox cevap bekleyen sorulardır; en eski üstte durur.
export function QuestionInbox({ items, appOf, api, lastAnswer, now, onDone, onOpenItem, onOpenChat }: { appOf: (sessionID?: string) => ChatApp | undefined; lastAnswer: RefObject<number>; items: LoungeMessage[]; api: QuestionApi; now: number; onDone?: () => void; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void }) {
  return <ul className="m-0 min-h-0 flex-1 list-none overflow-y-auto p-0 max-[1000px]:flex-none" data-testid="question-inbox">
    {!items.length && <li className="px-4 py-3 text-[15px] text-muted">Cevap bekleyen soru yok.</li>}
    {items.map(item => <li key={item.id} className="border-0 border-b border-solid border-line-soft px-4 py-3 last:border-b-0" data-testid={`question-${item.id}`}>
      <div className="flex items-center gap-2">
        <ChatLink id={item.session_id} name={item.nickname} onOpenChat={onOpenChat} className="min-w-0 flex-1 truncate text-[15px] leading-6 font-bold text-strong">{item.nickname}</ChatLink>
        {item.work_item && <button type="button" className={cn(chip, 'shrink-0 cursor-pointer px-2 py-0 text-[13px]')} onClick={() => onOpenItem(item.work_item!)}>{item.work_item}</button>}
        <time dateTime={item.at} className="shrink-0 text-[13px] text-muted tabular-nums">{shortDuration(now - Date.parse(item.at), true)}</time>
      </div>
      <p className="m-0 text-[15px] leading-6 whitespace-pre-wrap text-strong [overflow-wrap:anywhere]">{item.text}</p>
      <QuestionActions item={item} app={appOf(item.session_id)} api={api} lastAnswer={lastAnswer} onDone={onDone} />
    </li>)}
  </ul>
}
