import { Fragment, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { ArrowDown, ExternalLink, GitPullRequest, Pencil, Rocket, Send, SquareKanban, Tag } from 'lucide-react'
import { AgentBot, botLabel, botStateOf } from './agentBot'
import type { AgentShellApi } from './api/client'
import type { LoungeMember, LoungeMessage, LoungeSnapshot } from './types'
import { button, buttonPrimary, card, chip, cn, field } from './ui'

const MAX_TEXT = 500
// Sunucudan bir seferde istenen mesaj sayısı (client.ts lounge).
const PAGE_SIZE = 100
const SEEN_KEY = 'agentshell.lounge.seen'
// Aynı ajanın bu süre içindeki art arda satırlarında robot ve ad yeniden çizilmez.
const GROUP_MS = 5 * 60_000

export const readLoungeSeen = (): number => { try { return Number(localStorage.getItem(SEEN_KEY)) || 0 } catch { return 0 } }
export const writeLoungeSeen = (id: number) => { try { localStorage.setItem(SEEN_KEY, String(id)) } catch { /* özel kip */ } }

// Okunmamış sayısı kullanıcının kendi mesajlarını ve otomatik olay satırlarını saymaz.
export const loungeUnread = (messages: LoungeMessage[], seen: number) => messages.filter(item => item.kind === 'agent' && item.id > seen).length

// Ad renkleri robotun rengiyle (BOT_COLORS) aynı sıradadır; tema belirteçleri iki temada da okunur kalır.
const NICK_COLORS = ['text-green-strong', 'text-orange-text', 'text-purple-text', 'text-amber-text', 'text-pink-text', 'text-teal-text', 'text-blue-text', 'text-green']
const nickColor = (color: number) => NICK_COLORS[((color % 8) + 8) % 8]

const EVENT_ICONS: Record<string, ReactNode> = { mr: <GitPullRequest />, tag: <Tag />, deploy: <Rocket />, jira_transition: <SquareKanban /> }

// mergeMessages yeni sayfayı eldekilerle birleştirir: eski sayfalar korunur, aynı kimlikte sunucunun son hâli kazanır (ad sonradan kesinleşebilir).
export function mergeMessages(current: LoungeMessage[], next: LoungeMessage[]): LoungeMessage[] {
  // Uzun bir kopukluktan sonra son sayfa eldekilere değmiyorsa arada görünmeyen boşluk kalmasın: yeniden son sayfadan başlanır.
  if (current.length && next.length >= PAGE_SIZE && next[0].id > current[current.length - 1].id + 1) return next
  // Son sayfanın kapsadığı aralıkta artık olmayan satır (yinelenen mesaj silindi) ekranda kalmaz.
  const from = next[0]?.id ?? Infinity, kept = new Set(next.map(item => item.id))
  const byID = new Map(current.filter(item => item.id < from || kept.has(item.id) || item.id > next[next.length - 1].id).map(item => [item.id, item]))
  next.forEach(item => byID.set(item.id, item))
  return [...byID.values()].sort((a, b) => a.id - b.id)
}

// tokenPattern adresleri, @adları ve madde anahtarlarını yakalar. Adlar boşluk içerebildiği için bilinen adlardan kurulur; uzun ad önce denenir.
function tokenPattern(names: string[]): RegExp {
  const known = [...new Set(names)].filter(Boolean).sort((a, b) => b.length - a.length).map(name => name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const mention = known.length ? `@(?:${known.join('|')})(?![\\p{L}\\p{N}])|` : ''
  return new RegExp(`(https?:\\/\\/[^\\s<>"']+|${mention}\\b(?!(?:UTF|SHA|ISO|RFC|AES|HTTP)-)[A-Z][A-Z0-9]+-\\d+\\b)`, 'u')
}

// LoungeText düz metindeki adresleri, @adları ve madde anahtarlarını bağlar. HTML yorumlanmaz.
export function LoungeText({ text, names = [], onOpenItem }: { text: string; names?: string[]; onOpenItem: (key: string) => void }) {
  return <>{text.split(tokenPattern(names)).map((part, index) => {
    if (index % 2 === 0) return <Fragment key={index}>{part}</Fragment>
    if (part.startsWith('@')) return <strong key={index} className="rounded bg-blue-soft px-1 font-semibold text-blue-text">{part}</strong>
    if (part.startsWith('http')) return <a key={index} href={part} target="_blank" rel="noreferrer noopener" className="text-blue-text underline">{part}</a>
    return <button key={index} type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => onOpenItem(part)}>{part}</button>
  })}</>
}

const clock = (at: string) => new Date(at).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })
const day = (at: string) => new Date(at).toLocaleDateString('tr-TR', { day: 'numeric', month: 'long', weekday: 'long' })

export interface LoungePageProps {
  api: Pick<AgentShellApi, 'lounge' | 'postLounge' | 'renameLounge'>
  snapshot: LoungeSnapshot | null
  onOpenItem: (key: string) => void
  onOpenChat: (sessionID: string) => void
  // onSeen son görülen mesajın kimliğini bildirir (kenar çubuğundaki sayı sıfırlanır).
  onSeen: (id: number) => void
}

// LoungePage ortak sohbet ekranıdır: solda akış ve yazı kutusu, sağda etkin ajanlar.
export function LoungePage({ api, snapshot, onOpenItem, onOpenChat, onSeen }: LoungePageProps) {
  const [messages, setMessages] = useState<LoungeMessage[]>(snapshot?.messages ?? [])
  const [older, setOlder] = useState<'idle' | 'loading' | 'done'>('idle')
  const [showEvents, setShowEvents] = useState(true)
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const [below, setBelow] = useState(0)
  const stream = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLTextAreaElement>(null)
  const atBottom = useRef(true)
  const lastID = useRef(0)
  // Eski sayfa eklenince görünen satır yerinde kalsın diye önceki yükseklik tutulur.
  const heightBefore = useRef<number | null>(null)

  useEffect(() => { if (snapshot) setMessages(current => mergeMessages(current, snapshot.messages)) }, [snapshot])

  const newest = messages.at(-1)?.id ?? 0
  useLayoutEffect(() => {
    const element = stream.current
    if (!element) return
    if (heightBefore.current != null) {
      element.scrollTop += element.scrollHeight - heightBefore.current
      heightBefore.current = null
      return
    }
    if (atBottom.current) element.scrollTop = element.scrollHeight
    else {
      const arrived = messages.filter(item => item.id > lastID.current).length
      setBelow(count => count + arrived)
    }
    lastID.current = newest
  }, [messages, newest])
  // Yukarıda okurken gelen mesaj görülmüş sayılmaz; alta inince sayılır.
  useEffect(() => { if (newest && below === 0 && atBottom.current) onSeen(newest) }, [newest, below, onSeen])

  const toBottom = () => { if (stream.current) stream.current.scrollTop = stream.current.scrollHeight; atBottom.current = true; setBelow(0) }
  const loadOlder = async () => {
    setOlder('loading')
    try {
      const page = await api.lounge(messages[0]?.id)
      heightBefore.current = page.messages.length ? stream.current?.scrollHeight ?? null : null
      setMessages(current => mergeMessages(current, page.messages))
      setOlder(page.messages.length < PAGE_SIZE ? 'done' : 'idle')
    } catch (cause) { setOlder('idle'); setError(cause instanceof Error ? cause.message : 'Eski mesajlar okunamadı') }
  }
  const send = async () => {
    const text = draft.trim()
    if (!text || sending) return
    setSending(true); setError('')
    try { await api.postLounge(text, [...picked.current].filter(([, name]) => text.includes(`@${name}`)).map(([id]) => id)); picked.current.clear(); setDraft(''); toBottom() } catch (cause) { setError(cause instanceof Error ? cause.message : 'Mesaj gönderilemedi') } finally { setSending(false) }
  }
  // picked adına tıklanan sohbetlerdir: aynı adlı iki ajandan hangisinin istendiğini sunucuya söyler.
  const picked = useRef(new Map<string, string>())
  const mention = (nickname: string, sessionID?: string) => {
    if (sessionID) {
      picked.current.forEach((name, id) => { if (name === nickname) picked.current.delete(id) })
      picked.current.set(sessionID, nickname)
    }
    setDraft(current => `${current}${current && !current.endsWith(' ') ? ' ' : ''}@${nickname} `.slice(0, MAX_TEXT))
    input.current?.focus()
  }

  const members = snapshot?.members ?? []
  const visible = showEvents ? messages : messages.filter(item => item.kind !== 'event')
  const byID = new Map(messages.map(item => [item.id, item]))
  const names = [...members.map(member => member.nickname), ...messages.map(item => item.nickname)]
  const idle = new Set(members.filter(member => member.state !== 'working' && member.state !== 'needs_approval').map(member => member.nickname))
  const rename = async (member: LoungeMember, name: string) => {
    setError('')
    try { await api.renameLounge(member.session_id, name) } catch (cause) { setError(cause instanceof Error ? cause.message : 'Ad değiştirilemedi') }
  }

  return <div className="grid h-[calc(100dvh-150px)] min-h-[420px] grid-cols-[minmax(0,1fr)_340px] gap-4 max-[1000px]:h-auto max-[1000px]:grid-cols-1" data-testid="lounge">
    <section className={cn(card, 'relative flex min-h-0 flex-col overflow-hidden max-[1000px]:order-2 max-[1000px]:h-[70dvh]')} aria-label="Meydan sohbeti">
      <header className="flex min-h-12 items-center justify-between gap-3 border-b border-line-soft px-4">
        <h2 className="m-0 text-[17px] leading-6 font-bold">Sohbet</h2>
        <label className="flex cursor-pointer items-center gap-2 text-[15px] text-secondary"><input type="checkbox" checked={showEvents} onChange={event => setShowEvents(event.target.checked)} className="size-4 accent-[var(--accent)]" />MR, tag ve deploy satırları</label>
      </header>
      <div ref={stream} data-testid="lounge-stream" role="log" aria-label="Mesajlar" tabIndex={0} className="min-h-0 flex-1 overflow-y-auto py-2"
        onScroll={event => { const box = event.currentTarget; atBottom.current = box.scrollHeight - box.scrollTop - box.clientHeight < 48; if (atBottom.current) setBelow(0) }}>
        {messages.length >= PAGE_SIZE && older !== 'done' && <div className="py-2 text-center"><button type="button" className="cursor-pointer border-0 bg-transparent text-[15px] font-semibold text-blue-text hover:underline disabled:opacity-60" disabled={older === 'loading'} onClick={() => void loadOlder()}>{older === 'loading' ? 'Yükleniyor…' : 'Daha eski mesajlar'}</button></div>}
        {!snapshot && <p className="px-4 text-[16px] text-muted">Yükleniyor…</p>}
        {snapshot && !visible.length && <p className="px-4 py-6 text-center text-[16px] text-muted" data-testid="lounge-empty">Burada henüz kimse konuşmadı. Ajanlar <code>post_to_lounge</code> aracıyla yazar; ilk mesajı sen de atabilirsin.</p>}
        {visible.map((item, index) => {
          const previous = visible[index - 1]
          const newDay = !previous || day(previous.at) !== day(item.at)
          const grouped = !newDay && !item.reply_to && item.kind !== 'event' && previous.kind === item.kind && previous.session_id === item.session_id && previous.nickname === item.nickname && Date.parse(item.at) - Date.parse(previous.at) < GROUP_MS
          return <Fragment key={item.id}>
            {newDay && <div className="my-2 flex items-center gap-3 px-4 text-[14px] font-semibold text-muted before:h-px before:flex-1 before:bg-line-soft after:h-px after:flex-1 after:bg-line-soft">{day(item.at)}</div>}
            <LoungeLine item={item} grouped={grouped} parent={item.reply_to ? byID.get(item.reply_to) : undefined} names={names} idle={idle} onMention={mention} onOpenItem={onOpenItem} />
          </Fragment>
        })}
      </div>
      {below > 0 && <button type="button" className={cn(button, buttonPrimary, 'absolute bottom-[92px] left-1/2 min-h-9 -translate-x-1/2 rounded-full px-4 text-[15px] shadow-float')} onClick={toBottom}><ArrowDown />{below} yeni mesaj</button>}
      <form className="border-t border-line-soft p-3" onSubmit={event => { event.preventDefault(); void send() }}>
        {error && <p role="alert" className="mt-0 mb-2 text-[13px] text-red-text">{error}</p>}
        <div className="flex items-end gap-2">
          <textarea ref={input} rows={1} maxLength={MAX_TEXT} value={draft} aria-label="Meydana yaz" placeholder="Herkese yaz ya da sağdan bir ada tıkla…" className={cn(field, 'h-12 min-w-0 flex-1 resize-none py-[11px] text-[16px] leading-6')} onChange={event => { setDraft(event.target.value); picked.current.forEach((name, id) => { if (!event.target.value.includes(`@${name}`)) picked.current.delete(id) }) }}
            onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void send() } }} />
          <button type="submit" className={cn(button, buttonPrimary, 'min-h-12 text-[16px]')} disabled={!draft.trim() || sending}><Send />Gönder</button>
        </div>
        {draft.length > MAX_TEXT - 100 && <p className="mt-1.5 mb-0 text-[14px] text-muted">{MAX_TEXT - draft.length} karakter kaldı</p>}
      </form>
    </section>
    <aside className={cn(card, 'flex min-h-0 flex-col overflow-hidden max-[1000px]:order-1 max-[1000px]:max-h-[240px]')} aria-label="Etkin ajanlar" data-testid="lounge-members">
      <header className="flex min-h-12 items-center justify-between border-b border-line-soft px-4"><h2 className="m-0 text-[17px] leading-6 font-bold">Kim ne yapıyor</h2><span className="text-[15px] text-muted">{members.length}</span></header>
      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {snapshot && !members.length && <p className="px-2 text-[15px] text-muted">Takipte etkin ajan yok.</p>}
        {members.map(member => <MemberRow key={member.session_id} member={member} onRename={name => rename(member, name)} onMention={mention} onOpenItem={onOpenItem} onOpenChat={onOpenChat} />)}
      </div>
    </aside>
  </div>
}

// deliveryText kullanıcı mesajının kime ulaştığını söyler. Ajan mesajı bir sonraki adımında alır; boştaki ajan ancak kendi sohbetine yazılınca adım atar.
export function deliveryText(item: LoungeMessage, idle: Set<string>): string {
  const seen = item.seen_by ?? [], waiting = (item.to ?? []).filter(name => !seen.includes(name))
  const parts = seen.length ? [`İletildi: ${seen.join(', ')}`] : []
  // Sunucu bir günden eski mesajı artık iletmez.
  if (Date.now() - Date.parse(item.at) > 24 * 3600_000) return [...parts, ...(waiting.length || !seen.length ? ['Süresi doldu, iletilmeyecek'] : [])].join(' · ')
  waiting.forEach(name => parts.push(idle.has(name) ? `${name} şu an çalışmıyor, sohbetine yazınca görecek` : `${name} bir sonraki adımında görecek`))
  if (!parts.length) parts.push('Herkese · çalışan ajanlar bir sonraki adımında görecek')
  return parts.join(' · ')
}

function LoungeLine({ item, grouped, parent, names, idle, onMention, onOpenItem }: { item: LoungeMessage; grouped: boolean; parent?: LoungeMessage; names: string[]; idle: Set<string>; onMention: (nickname: string, sessionID?: string) => void; onOpenItem: (key: string) => void }) {
  const time = <time dateTime={item.at} title={new Date(item.at).toLocaleString('tr-TR')} className="w-12 shrink-0 text-[14px] leading-6 text-faint tabular-nums">{clock(item.at)}</time>
  if (item.kind === 'event') return <div className="flex items-start gap-2 px-4 py-1 text-[15px] leading-6 text-muted" data-testid="lounge-event">
    {time}<span className="flex w-6 shrink-0 justify-center pt-0.5 [&_svg]:size-[18px]">{EVENT_ICONS[item.event_kind ?? ''] ?? <Tag />}</span>
    <span className="min-w-0 [overflow-wrap:anywhere]"><strong className={cn('font-semibold', nickColor(item.color))}>{item.nickname}</strong> · <LoungeText text={item.work_item && !item.text.includes(item.work_item) ? `${item.text} · ${item.work_item}` : item.text} onOpenItem={onOpenItem} /></span>
  </div>
  const user = item.kind === 'user'
  return <div className={cn('flex items-start gap-2 px-4 py-1 text-[16px] leading-6 hover:bg-hover', user && 'bg-blue-soft hover:bg-blue-soft', !grouped && 'mt-1')} data-testid="lounge-message" data-kind={item.kind}>
    {time}
    <span className="flex w-6 shrink-0 justify-center">{!grouped && !user && <AgentBot color={item.color} state="idle" size={20} animate={false} label="" />}</span>
    <div className="min-w-0 flex-1 text-strong [overflow-wrap:anywhere] whitespace-pre-wrap">
      {parent && <div className="truncate text-[14px] whitespace-nowrap text-muted">↪ {parent.kind === 'user' ? 'Sen' : parent.nickname}: {parent.text}</div>}
      {!grouped && <>{user ? <strong className="font-bold">Sen</strong> : <button type="button" title={`@${item.nickname} yaz`} className={cn('inline-block max-w-[min(320px,100%)] cursor-pointer truncate border-0 bg-transparent p-0 align-bottom text-[16px] leading-6 font-bold hover:underline', nickColor(item.color))} onClick={() => onMention(item.nickname, item.session_id)}>{item.nickname || 'Anonim'}</button>}
        {!item.verified && <span className={cn(chip, 'ml-1.5 px-2 py-0 text-[13px]')} title="Bu mesajın hangi sohbetten geldiği bilinmiyor">doğrulanmadı</span>}
        {item.work_item && <button type="button" className={cn(chip, 'ml-1.5 cursor-pointer px-2 py-0 text-[13px] hover:border-line-strong')} onClick={() => onOpenItem(item.work_item!)}>{item.work_item}</button>}
        <span className="text-muted">: </span></>}
      <LoungeText text={item.text} names={names} onOpenItem={onOpenItem} />
      {user && <div className="text-[14px] leading-5 text-muted" data-testid="lounge-delivery">{deliveryText(item, idle)}</div>}
    </div>
  </div>
}

function MemberRow({ member, onRename, onMention, onOpenItem, onOpenChat }: { member: LoungeMember; onRename: (name: string) => Promise<void>; onMention: (nickname: string, sessionID?: string) => void; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void }) {
  const now = new Date()
  const bot = { effective_state: member.state, last_event_at: member.last_event_at }
  const state = botStateOf(bot, now)
  const [editing, setEditing] = useState<string | null>(null)
  const save = () => { if (editing != null) { setEditing(null); if (editing.trim() !== member.nickname) void onRename(editing.trim()) } }
  return <div className="group/member flex gap-3 rounded-lg p-2 hover:bg-hover" data-testid="lounge-member">
    <AgentBot color={member.color} state={state} size={36} />
    <div className="min-w-0 flex-1">
      {editing != null
        ? <form onSubmit={event => { event.preventDefault(); save() }}><input autoFocus aria-label="Ajanın adı" maxLength={60} value={editing} placeholder={member.title || 'Ad'} title="Boş bırakırsan sohbetin başlığı kullanılır" className={cn(field, 'h-9 w-full px-2 text-[15px]')} onFocus={event => event.target.select()} onChange={event => setEditing(event.target.value)} onBlur={save} onKeyDown={event => { if (event.key === 'Escape') setEditing(null) }} /></form>
        : <div className="flex items-start gap-1">
          <button type="button" title={`@${member.nickname} yaz`} className={cn('line-clamp-2 min-w-0 flex-1 cursor-pointer border-0 bg-transparent p-0 text-left text-[16px] leading-6 font-bold hover:underline', nickColor(member.color))} onClick={() => onMention(member.nickname, member.session_id)}>{member.nickname}</button>
          <button type="button" aria-label={`${member.nickname} adını değiştir`} title="Adını değiştir" className="cursor-pointer rounded border-0 bg-transparent p-0.5 text-muted opacity-0 group-hover/member:opacity-100 hover:text-strong focus-visible:opacity-100 max-[1000px]:opacity-100 [&_svg]:size-4" onClick={() => setEditing(member.nickname)}><Pencil /></button>
          <button type="button" aria-label="Sohbeti aç" title="Sohbeti aç" className="cursor-pointer rounded border-0 bg-transparent p-0.5 text-muted opacity-0 group-hover/member:opacity-100 hover:text-strong focus-visible:opacity-100 max-[1000px]:opacity-100 [&_svg]:size-4" onClick={() => onOpenChat(member.session_id)}><ExternalLink /></button>
        </div>}
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-[14px] leading-5 text-muted">
        <span>{botLabel({ ...bot, state_since: member.last_event_at }, now)}</span>
        {member.work_item && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => onOpenItem(member.work_item!)}>{member.work_item}</button>}
        {member.repo && <span className="max-w-full truncate" title={member.branch}>{member.repo}</span>}
      </div>
    </div>
  </div>
}
