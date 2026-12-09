import { useCallback, useEffect, useMemo, useState } from 'react'
import { ArrowLeft, ClipboardList, ExternalLink, Link2 } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { agentColor, agoText, clientLabel, clock, dayKey, dayLabel, folderOf, latestRepo, shortDuration, shortId, stateText, stateTone } from './agents'
import { ModalClose } from './modalClose'
import type { AgentEvent, AgentSession, AgentState, BoardConversation, BoardItem, PhaseDuration, TimelineEntry, WorkAgent, WorkBoard, WorkItemConversation, WorkItemDetail, WorkPhase } from './types'
import { button, buttonPrimary, buttonDangerSubtle, cn } from './ui'

const mono = 'font-mono'

// ---- Yardımcılar ----

// createTrailingThrottle sık gelen sinyalleri tek bir geç çağrıya toplar: ilk sinyal `ms` sonra fn'i çalıştırır, o arada gelenler aynı çağrıya katılır.
export function createTrailingThrottle(fn: () => void, ms: number) {
  let timer: ReturnType<typeof setTimeout> | undefined
  return {
    call() { if (timer === undefined) timer = setTimeout(() => { timer = undefined; fn() }, ms) },
    cancel() { if (timer !== undefined) clearTimeout(timer); timer = undefined },
  }
}

// workItemSuggestions tahtadaki maddeleri "Maddeye bağla" önerileri olarak düzleştirir (çocuklar üst kartın altında olduğu için yalnız kartlar).
export function workItemSuggestions(board: WorkBoard | null): { key: string; title: string }[] {
  return (board?.groups ?? []).flatMap(group => group.items.map(item => ({ key: item.key, title: item.title })))
}

const WORK_PHASES: [WorkPhase, string][] = [['development', 'Geliştirme'], ['review', 'Code Review'], ['testing', 'Testing'], ['uat', 'UAT'], ['live', 'Canlı']]

export interface PhaseSegment { phase: WorkPhase; label: string; state: 'done' | 'current' | 'todo'; seconds?: number }

// phaseBar beş aşamalı faz çubuğunu kurar: şu anki aşamadan öncekiler tamam, şu anki turuncu, sonrakiler boş. Canlıdaki madde tamamen tamamdır;
// Yapılacak ve Durum bilinmiyor aşamasındaki madde tamamen boştur (nötr). Süreler API'nin faz sürelerinden gelir.
export function phaseBar(phase: WorkPhase, durations: PhaseDuration[] = []): PhaseSegment[] {
  const current = WORK_PHASES.findIndex(([id]) => id === phase)
  return WORK_PHASES.map(([id, label], index) => {
    const seconds = durations.find(item => item.phase === id)?.seconds
    const state = phase === 'live' ? 'done' : index < current ? 'done' : index === current ? 'current' : 'todo'
    return { phase: id, label, state, ...(seconds ? { seconds } : {}) }
  })
}

const segmentTone = { done: 'bg-green', current: 'bg-amber', todo: 'bg-inset' }

function PhaseBar({ phase, durations, labels = false }: { phase: WorkPhase; durations?: PhaseDuration[]; labels?: boolean }) {
  const segments = phaseBar(phase, durations)
  return <div data-testid="phase-bar">
    <div className={cn('flex', labels ? 'gap-[3px]' : 'gap-0.5')}>{segments.map(segment => <i key={segment.phase} data-testid={`phase-${segment.phase}`} data-state={segment.state} className={cn('h-1 flex-1 rounded-sm', segmentTone[segment.state])} />)}</div>
    {labels && <div className="mt-1 flex text-[11px] text-muted">{segments.map(segment => <span key={segment.phase} data-testid={`phase-label-${segment.phase}`} className={cn('flex-1', segment.state === 'current' && 'font-semibold text-amber-text')}>{segment.label}{segment.seconds ? ` · ${shortDuration(segment.seconds * 1000, true)}` : ''}</span>)}</div>}
  </div>
}

const dotTone = (state: AgentState) => state === 'working' ? 'bg-green' : state === 'needs_approval' || state === 'your_turn' || state === 'stale' ? 'bg-amber' : 'border border-line bg-inset'

const stateWord: Record<AgentState, string> = { working: 'çalışıyor', needs_approval: 'onay bekliyor', your_turn: 'sırada sende', stale: 'sessiz', dormant: 'uykuda', ended: 'bitti' }

// conversationSummary tahta satırındaki konuşma özetidir: "chat yok", "2 chat çalışıyor", "3 chat · 1 çalışıyor · 1 onay bekliyor · 1 uykuda".
export function conversationSummary(conversations: BoardConversation[]): string {
  if (!conversations.length) return 'chat yok'
  const counts = new Map<AgentState, number>()
  for (const item of conversations) counts.set(item.state, (counts.get(item.state) ?? 0) + 1)
  if (counts.size === 1) return `${conversations.length} chat ${stateWord[conversations[0].state]}`
  return `${conversations.length} chat · ${[...counts].map(([state, count]) => `${count} ${stateWord[state]}`).join(' · ')}`
}

const secHead = 'mt-[18px] mb-1.5 flex items-center gap-2 text-[11px] font-semibold tracking-[.05em] text-muted uppercase'
const itemRow = 'grid w-full cursor-pointer grid-cols-[minmax(0,1fr)_150px_250px] items-center gap-3.5 border-0 border-t border-line bg-transparent px-1 py-[9px] text-left text-inherit hover:bg-hover max-[760px]:grid-cols-1 max-[760px]:gap-1.5'

// ---- Tahta ----

function BoardRow({ item, onOpen, now }: { item: BoardItem; onOpen: (key: string) => void; now: Date }) {
  const blockedReason = item.blocked ? (item.blocked_reason || 'Bloklu') : ''
  return <button type="button" data-testid={`work-row-${item.key}`} className={itemRow} onClick={() => onOpen(item.key)}>
    <span className="min-w-0">
      <span className="block truncate text-[13px]"><strong className="font-semibold text-strong">{item.key}</strong> {item.title}</span>
      {blockedReason
        ? <span className="block text-[11px] font-semibold text-red-text" data-testid="work-blocked">{blockedReason}</span>
        : item.last_milestone && <span className="block truncate text-[11px] text-muted" data-testid="work-milestone">son: {item.last_milestone.summary} · {agoText(item.last_milestone.at, now)}</span>}
    </span>
    <PhaseBar phase={item.phase} />
    <span className="flex min-w-0 flex-wrap items-center gap-1 text-[11px] text-muted">
      {item.conversations.map(conversation => <span key={conversation.id} data-testid={`work-dot-${conversation.id}`} title={`${conversation.title} · ${stateWord[conversation.state]}`} className={cn('inline-block size-[9px] rounded-full', dotTone(conversation.state))} />)}
      <span>{conversationSummary(item.conversations)}</span>
      {item.waiting_reason && !item.blocked && <span className="text-amber-text" data-testid="work-waiting">· {item.waiting_reason}</span>}
    </span>
  </button>
}

function UnlinkedRow({ agent, onLink, now }: { agent: WorkAgent; onLink: (agent: WorkAgent) => void; now: Date }) {
  const repo = latestRepo(agent)
  return <div data-testid={`work-unlinked-${agent.id}`} className={cn(itemRow, 'cursor-default hover:bg-transparent')}>
    <span className="min-w-0 truncate text-[13px]"><strong className="font-semibold text-strong">{agent.title.trim() || `${agent.short_id}`}</strong> <span className="text-muted">· {clientLabel(agent.client)} · <span className={mono}>{agent.short_id}</span>{folderOf(agent) && <> · {folderOf(agent)}</>}{repo?.branch && <> / {repo.branch}</>}</span></span>
    <span />
    <span className="flex items-center gap-1.5 text-[11px] text-muted"><span className={cn('inline-block size-[9px] rounded-full', dotTone(agent.effective_state))} /> <span className={stateTone(agent.effective_state)}>{stateText(agent, now)}</span> · <button type="button" data-testid={`link-work-item-${agent.id}`} className="cursor-pointer border-0 bg-transparent p-0 text-[11px] text-blue-text underline" onClick={() => onLink(agent)}>maddeye bağla</button></span>
  </div>
}

// WorkBoardPage maddeleri gruplara bölerek listeler; Tamamlananlar varsayılan kapalıdır. Boş gruplar gösterilmez.
export function WorkBoardPage({ board, onOpen, onLink, now = new Date() }: { board: WorkBoard | null; onOpen: (key: string) => void; onLink: (agent: WorkAgent) => void; now?: Date }) {
  const [doneOpen, setDoneOpen] = useState(false)
  if (!board) return <section className="rounded-[7px] border border-line bg-glass p-6 text-center text-[12px] text-muted shadow-card" data-testid="work-board">Yükleniyor…</section>
  const groups = board.groups.filter(group => group.items.length)
  const active = groups.filter(group => group.id !== 'done')
  const done = groups.find(group => group.id === 'done')
  const empty = !groups.length && !board.unlinked.length
  return <section className="mb-4 rounded-[7px] border border-line bg-glass px-[15px] pb-3 shadow-card" data-testid="work-board">
    {empty && <div className="flex min-h-40 flex-col items-center justify-center gap-1.5 text-faint [&_svg]:size-5" data-testid="work-empty"><ClipboardList /><strong className="text-[12px] text-ink">Henüz madde yok.</strong></div>}
    {active.map(group => <div key={group.id} data-testid={`work-group-${group.id}`}>
      <div className={secHead}>{group.label} <span className="font-normal" data-testid={`work-count-${group.id}`}>{group.items.length}</span></div>
      {group.id === 'unknown' && <p className="m-0 mb-1 text-[11px] normal-case text-faint" data-testid="work-unknown-hint">Bir chat bu maddeyi Jira'da okuyunca durumu dolar.</p>}
      {group.items.map(item => <BoardRow key={item.key} item={item} onOpen={onOpen} now={now} />)}
    </div>)}
    {board.unlinked.length > 0 && <div data-testid="work-group-unlinked">
      <div className={secHead}>Maddesiz chat'ler <span className="font-normal" data-testid="work-count-unlinked">{board.unlinked.length}</span></div>
      {board.unlinked.map(agent => <UnlinkedRow key={agent.id} agent={agent} onLink={onLink} now={now} />)}
    </div>}
    {done && <div data-testid="work-group-done">
      <button type="button" data-testid="work-done-toggle" aria-expanded={doneOpen} className={cn(secHead, 'cursor-pointer border-0 bg-transparent p-0')} onClick={() => setDoneOpen(open => !open)}>{doneOpen ? '▾' : '▸'} {done.label} <span className="font-normal" data-testid="work-count-done">{done.items.length}</span></button>
      {doneOpen && done.items.map(item => <BoardRow key={item.key} item={item} onOpen={onOpen} now={now} />)}
    </div>}
  </section>
}

// ---- Zaman çizelgesi ----

export type TimelineRowModel =
  | { type: 'transition'; key: string; at: string; text: string; childKey?: string }
  | { type: 'event'; key: string; at: string; event: AgentEvent; who?: string; childKey?: string }
  | { type: 'activity'; key: string; at: string; sessionID: string; events: AgentEvent[]; label: string; who?: string }
export interface TimelineDayModel { key: string; label: string; rows: TimelineRowModel[] }

export const transitionText = (transition: { from_status?: string; to_status: string }) =>
  !transition.to_status ? 'Jira geçişi yapıldı' : transition.from_status ? `Jira: ${transition.from_status} → ${transition.to_status}` : `Jira: ${transition.to_status}`

// buildTimeline yeniden eskiye sıralı satırları günlere böler. Konuşma başlığı yalnız konuşan değiştiğinde yazılır (geçiş satırları konuşanı
// değiştirmez, gün başında sıfırlanır); aynı konuşmanın ardışık activity olayları tek satıra toplanır. complete açıksa (daha eski sayfa yok) bir
// konuşmanın en eski satırı activity ise "Başladı" ile başlar. Çocuk maddenin satırları kendi anahtarını taşır.
export function buildTimeline(entries: TimelineEntry[], itemKey: string, titleOf: (sessionID: string) => string, now: Date, complete = true): TimelineDayModel[] {
  const days: TimelineDayModel[] = []
  let speaker = ''
  for (const entry of entries) {
    const date = new Date(entry.at)
    let day = days[days.length - 1]
    if (!day || day.key !== dayKey(date)) {
      day = { key: dayKey(date), label: dayLabel(date, now), rows: [] }
      days.push(day)
      speaker = ''
    }
    if (entry.type === 'transition') {
      day.rows.push({ type: 'transition', key: entry.id, at: entry.at, text: transitionText(entry.transition), ...(entry.transition.key !== itemKey ? { childKey: entry.transition.key } : {}) })
      continue
    }
    const event = entry.event
    const who = speaker === event.session_id ? undefined : titleOf(event.session_id)
    speaker = event.session_id
    const last = day.rows[day.rows.length - 1]
    if (event.kind === 'activity') {
      if (last?.type === 'activity' && last.sessionID === event.session_id) {
        last.events.push(event)
        continue
      }
      day.rows.push({ type: 'activity', key: entry.id, at: entry.at, sessionID: event.session_id, events: [event], label: '', ...(who ? { who } : {}) })
      continue
    }
    day.rows.push({ type: 'event', key: entry.id, at: entry.at, event, ...(who ? { who } : {}), ...(event.work_item && event.work_item !== itemKey ? { childKey: event.work_item } : {}) })
  }
  const oldest = new Map<string, TimelineRowModel>()
  for (const day of days) for (const row of day.rows) {
    if (row.type === 'event') oldest.set(row.event.session_id, row)
    else if (row.type === 'activity') oldest.set(row.sessionID, row)
  }
  for (const day of days) for (const row of day.rows) {
    if (row.type !== 'activity') continue
    const span = Math.max(...row.events.map(event => new Date(event.at).getTime())) - Math.min(...row.events.map(event => new Date(event.at).getTime()))
    const base = `${row.events.length} okuma ve düzenleme`
    row.label = complete && oldest.get(row.sessionID) === row ? `Başladı · ${base}` : `${base} · ${shortDuration(span)}`
  }
  return days
}

const rowGrid = 'grid grid-cols-[44px_3px_minmax(0,1fr)] gap-3 py-1'

function Who({ title, color }: { title: string; color: string }) {
  return <><span className="text-[11px]" data-testid="timeline-who" style={{ color }}>{title}</span><br /></>
}

function TimelineEvent({ event, who, childKey, color, screenshotHref }: { event: AgentEvent; who?: string; childKey?: string; color: string; screenshotHref: (event: AgentEvent) => string }) {
  const screenshot = typeof event.refs?.screenshot === 'string' ? event.refs.screenshot : ''
  return <div data-testid={`timeline-event-${event.id}`} className={cn(rowGrid, !event.ok && '[&_.ev-text]:text-red-text')}>
    <span className={cn(mono, 'pt-px text-right text-[11px] text-muted')}>{clock(event.at)}</span>
    <span className="rounded-sm" style={{ backgroundColor: color }} />
    <span className="ev-text min-w-0 text-[12px] leading-[1.5] [overflow-wrap:anywhere]">
      {who && <Who title={who} color={color} />}
      {childKey && <span className={cn(mono, 'mr-1 text-[11px] text-muted')} data-testid="timeline-child-key">{childKey} ·</span>}
      {event.summary || event.tool_name}
      {event.mcp_server && <span className="ml-1 text-[11px] text-muted">· {event.mcp_server}</span>}
      {screenshot && <a className="ml-1 text-[11px] text-blue-text underline" href={screenshotHref(event)} target="_blank" rel="noreferrer">ekran görüntüsü</a>}
    </span>
  </div>
}

function TimelineActivity({ row, color, screenshotHref }: { row: Extract<TimelineRowModel, { type: 'activity' }>; color: string; screenshotHref: (event: AgentEvent) => string }) {
  const [open, setOpen] = useState(false)
  return <div data-testid="timeline-activity">
    <div className={rowGrid}>
      <span className={cn(mono, 'pt-px text-right text-[11px] text-muted')}>{clock(row.events[row.events.length - 1].at)}</span>
      <span className="rounded-sm opacity-40" style={{ backgroundColor: color }} />
      <span className="text-[12px] text-muted">{row.who && <Who title={row.who} color={color} />}{row.label} <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[12px] text-blue-text underline" onClick={() => setOpen(value => !value)}>{open ? 'gizle' : 'göster'}</button></span>
    </div>
    {open && row.events.map(event => <TimelineEvent key={event.id} event={event} color={color} screenshotHref={screenshotHref} />)}
  </div>
}

// ItemTimeline günlere bölünmüş çizelgeyi çizer. Geçiş satırları mavi ve noktalı çubukludur.
export function ItemTimeline({ entries, itemKey, agents, now = new Date(), complete = true, screenshotHref }: { entries: TimelineEntry[]; itemKey: string; agents: AgentSession[]; now?: Date; complete?: boolean; screenshotHref?: (event: AgentEvent) => string }) {
  const bySession = useMemo(() => new Map(agents.map(agent => [agent.id, agent])), [agents])
  const hrefOf = screenshotHref ?? ((event: AgentEvent) => `/api/agents/${encodeURIComponent(event.session_id)}/events/${encodeURIComponent(event.id)}/screenshot`)
  const titleOf = (id: string) => { const agent = bySession.get(id); return agent ? (agent.title.trim() || shortId(agent.id)) : shortId(id) }
  const colorOf = (id: string) => { const agent = bySession.get(id); return agent ? agentColor(agent) : agentColor({ color: 0 }) }
  const days = buildTimeline(entries, itemKey, titleOf, now, complete)
  if (!days.length) return <div className="py-6 text-center text-[12px] text-faint" data-testid="work-timeline-empty">Bu görünümde olay yok.</div>
  return <div data-testid="work-timeline">{days.map(day => <div key={day.key}>
    <div className="mt-[18px] mb-1.5 text-[11px] font-semibold tracking-[.05em] text-muted uppercase">{day.label}</div>
    {day.rows.map(row => {
      if (row.type === 'transition') {
        return <div key={row.key} data-testid="timeline-transition" className={rowGrid}>
          <span className={cn(mono, 'pt-px text-right text-[11px] text-muted')}>{clock(row.at)}</span>
          <span data-testid="timeline-transition-bar" className="border-l-[3px] border-dotted border-blue-text" />
          <span className="text-[12px] leading-[1.5] text-blue-text">{row.childKey && <span className={cn(mono, 'mr-1 text-[11px]')}>{row.childKey} ·</span>}{row.text}</span>
        </div>
      }
      const sessionID = row.type === 'activity' ? row.sessionID : row.event.session_id
      return row.type === 'activity'
        ? <TimelineActivity key={row.key} row={row} color={colorOf(sessionID)} screenshotHref={hrefOf} />
        : <TimelineEvent key={row.key} event={row.event} who={row.who} childKey={row.childKey} color={colorOf(sessionID)} screenshotHref={hrefOf} />
    })}
  </div>)}</div>
}

// ---- Madde sayfası ----

// endedDate "08.12" biçimindedir (gün.ay); toLocaleDateString ortama göre / ya da . koyduğu için elle yazılır.
const endedDate = (agent: AgentSession) => { const date = new Date(agent.ended_at ?? agent.last_event_at); return `${String(date.getDate()).padStart(2, '0')}.${String(date.getMonth() + 1).padStart(2, '0')}` }

function conversationStatus(agent: AgentSession, now: Date): { text: string; tone: string } {
  if (agent.effective_state === 'ended') return { text: `bitti · ${endedDate(agent)}`, tone: 'text-muted' }
  if (agent.effective_state === 'working') return { text: `çalışıyor · ${agoText(agent.last_event_at, now)}`, tone: stateTone('working') }
  if (agent.effective_state === 'needs_approval') return { text: `onay bekliyor · ${shortDuration(now.getTime() - new Date(agent.state_since).getTime(), true)}`, tone: stateTone('needs_approval') }
  return { text: stateText(agent, now), tone: stateTone(agent.effective_state) }
}

function ConversationRow({ conversation, selected, onToggle, now }: { conversation: WorkItemConversation; selected: boolean; onToggle: (id: string) => void; now: Date }) {
  const agent = conversation.agent
  const repo = latestRepo(agent)
  const status = conversationStatus(agent, now)
  const subagents = agent.effective_state === 'ended' ? [] : (agent.subagents ?? []).filter(sub => !sub.stopped_at)
  return <div>
    <button type="button" data-testid={`work-conversation-${agent.id}`} aria-pressed={selected} className={cn('grid w-full cursor-pointer grid-cols-[minmax(0,1fr)_auto] gap-3 border-0 border-b border-line bg-transparent px-1 py-[7px] text-left text-[12px] text-inherit hover:bg-hover', selected && 'bg-selected')} onClick={() => onToggle(agent.id)}>
      <span className="min-w-0 truncate"><span className="mr-1.5 inline-block size-2 rounded-full align-[1px]" style={{ backgroundColor: agentColor(agent) }} aria-hidden="true" /><strong className="font-semibold text-strong">{agent.title.trim() || agent.short_id}</strong> <span className="text-muted">· {clientLabel(agent.client)} · <span className={mono}>{agent.short_id}</span>{folderOf(agent) && <> · {folderOf(agent)}</>}{repo?.branch && <> · {repo.branch}</>}</span>{agent.tracked === false && <span className="ml-2 rounded border border-line px-1.5 py-px text-[10px] text-muted" data-testid="work-untracked">takipte değil</span>}</span>
      <span className={cn('whitespace-nowrap', status.tone)}>{status.text}</span>
    </button>
    {subagents.map(sub => <div key={sub.agent_id} className="border-b border-line py-1 pr-1 pl-[22px] text-[11px] text-muted">└ alt ajan <strong className="font-semibold text-ink">{sub.agent_type || sub.agent_id}</strong> · {sub.tool_count} araç çağrısı</div>)}
  </div>
}

const TIMELINE_PAGE = 50

// WorkItemPage madde sayfasıdır: başlık, faz çubuğu, konuşma satırları (tıklayınca çizelgeyi o konuşmaya daraltır, yeniden tıklayınca kaldırır) ve gün gün çizelge.
// refreshToken değişince (agent olayları) madde ve çizelgenin ilk sayfası yeniden okunur.
export function WorkItemPage({ api, itemKey, refreshToken = 0, onBack, now = new Date(), screenshotHref }: { api: Pick<AgentShellApi, 'getWorkItem' | 'workItemTimeline'>; itemKey: string; refreshToken?: number; onBack: () => void; now?: Date; screenshotHref?: (event: AgentEvent) => string }) {
  const [detail, setDetail] = useState<WorkItemDetail | null>(null)
  const [entries, setEntries] = useState<TimelineEntry[]>([])
  const [next, setNext] = useState('')
  const [session, setSession] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    api.getWorkItem(itemKey).then(value => { if (!cancelled) { setDetail(value); setError('') } }).catch((reason: unknown) => { if (!cancelled) setError(reason instanceof Error ? reason.message : 'Madde okunamadı') })
    return () => { cancelled = true }
  }, [api, itemKey, refreshToken])
  useEffect(() => {
    let cancelled = false
    api.workItemTimeline(itemKey, { session: session || undefined, limit: TIMELINE_PAGE }).then(page => { if (!cancelled) { setEntries(page.entries); setNext(page.next_cursor) } }).catch(() => undefined)
    return () => { cancelled = true }
  }, [api, itemKey, session, refreshToken])
  const more = useCallback(() => api.workItemTimeline(itemKey, { cursor: next, session: session || undefined, limit: TIMELINE_PAGE }).then(page => { setEntries(current => [...current, ...page.entries]); setNext(page.next_cursor) }).catch(() => undefined), [api, itemKey, next, session])
  const toggle = (id: string) => setSession(current => current === id ? '' : id)
  const agents = useMemo(() => (detail?.conversations ?? []).map(conversation => conversation.agent), [detail])
  if (!detail) return <section className="rounded-[7px] border border-line bg-glass p-6 text-center text-[12px] text-muted shadow-card" data-testid="work-item-page">{error || 'Yükleniyor…'}<div className="mt-3"><button type="button" className={button} onClick={onBack}><ArrowLeft /> Work items</button></div></section>
  const item = detail.item
  const meta = [item.parent_key && `üst madde ${item.parent_key}`, detail.children.length > 0 && `alt maddeler ${detail.children.join(', ')}`].filter(Boolean)
  return <section className="mb-4 rounded-[7px] border border-line bg-glass px-[18px] py-4 shadow-card" data-testid="work-item-page">
    <button type="button" className="mb-3 inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[12px] text-muted hover:text-strong [&_svg]:size-3.5" data-testid="work-item-back" onClick={onBack}><ArrowLeft /> Work items</button>
    <div className="flex items-baseline justify-between gap-3">
      <div className="min-w-0">
        <div className="text-[16px] font-semibold text-strong" data-testid="work-item-title">{item.key} · {item.title || 'Başlıksız madde'}</div>
        <div className="mt-0.5 flex flex-wrap items-center gap-x-2 text-[12px] text-muted">
          {meta.map(part => <span key={String(part)}>{part}</span>)}
          {item.blocked && <span className="font-semibold text-red-text">{item.blocked_reason || 'Bloklu'}</span>}
          {!item.blocked && detail.waiting_reason && <span className="text-amber-text" data-testid="work-item-waiting">{detail.waiting_reason}</span>}
          {item.url && <a className="inline-flex items-center gap-1 text-blue-text underline [&_svg]:size-3" href={item.url} target="_blank" rel="noreferrer" data-testid="work-item-jira">Jira'da aç <ExternalLink /></a>}
        </div>
      </div>
      <span className={cn('shrink-0 rounded-[5px] px-2 py-0.5 text-[12px] font-semibold', item.status ? 'bg-amber-soft text-amber-text' : 'bg-inset text-muted')} data-testid="work-item-status">{item.status || 'Durum bilinmiyor'}</span>
    </div>
    <div className="mt-3.5"><PhaseBar phase={item.phase} durations={detail.phase_durations} labels /></div>
    <div className="mt-4 mb-1.5 border-t border-line" data-testid="work-conversations">
      {detail.conversations.length
        ? detail.conversations.map(conversation => <ConversationRow key={conversation.agent.id} conversation={conversation} selected={session === conversation.agent.id} onToggle={toggle} now={now} />)
        : <div className="py-3 text-[12px] text-faint">Bu maddeye bağlı konuşma yok.</div>}
    </div>
    <ItemTimeline entries={entries} itemKey={itemKey} agents={agents} now={now} complete={!next} screenshotHref={screenshotHref} />
    {next && <button type="button" className={cn(button, 'mt-4')} data-testid="work-events-more" onClick={() => void more()}>Daha eski olaylar</button>}
  </section>
}

// ---- Maddeye bağla ----

const modalScrim = 'modal-scrim fixed inset-0 z-[49] border-0 bg-overlay-strong'
const modalShell = 'fixed top-1/2 left-1/2 z-50 max-h-[86vh] w-[min(460px,calc(100vw-28px))] -translate-x-1/2 -translate-y-1/2 overflow-auto rounded-[10px] border border-line-strong bg-raised p-[25px] shadow-[0_24px_80px_var(--shadow-color-strong)]'
const KEY_PATTERN = /^[A-Z][A-Z0-9]+-\d+$/

// linkErrorText 409'u kullanıcının yapacağı işle anlatır; diğer hatalar sunucunun mesajıyla gösterilir.
export function linkErrorText(error: unknown): string {
  if ((error as { status?: number } | null)?.status === 409) return 'Bu sohbet takipte değil; önce /agentshell:track yaz.'
  return error instanceof Error ? error.message : 'Bağlanamadı'
}

// LinkWorkItemDialog bir konuşmayı elle bir maddeye bağlar. Öneriler tahtadaki maddelerdir; canRemove açıkken "Bağlantıyı kaldır" açık bağı temizler.
export function LinkWorkItemDialog({ agent, suggestions, canRemove, onClose, onLink }: { agent: Pick<AgentSession, 'id' | 'title' | 'work_item'>; suggestions: { key: string; title: string }[]; canRemove?: boolean; onClose: () => void; onLink: (key: string) => Promise<void> }) {
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const key = value.trim().toUpperCase()
  const shown = suggestions.filter(item => !key || item.key.includes(key) || item.title.toLowerCase().includes(value.trim().toLowerCase())).slice(0, 6)
  const removable = canRemove ?? !!agent.work_item
  const submit = async (next: string) => {
    if (next && !KEY_PATTERN.test(next)) { setError('Madde anahtarı HOT-123 biçiminde olmalı.'); return }
    setBusy(true); setError('')
    try { await onLink(next); onClose() } catch (reason) { setError(linkErrorText(reason)); setBusy(false) }
  }
  return <><button className={modalScrim} aria-label="Vazgeç" onClick={onClose} /><form className={modalShell} role="dialog" aria-modal="true" aria-labelledby="link-work-title" data-testid="link-dialog" onSubmit={event => { event.preventDefault(); void submit(key) }}><ModalClose />
    <span className="flex size-[42px] items-center justify-center rounded-lg border border-green-border bg-green-soft text-green [&_svg]:h-5 [&_svg]:w-auto"><Link2 /></span>
    <h2 className="mt-[18px] mb-2 text-[18px]" id="link-work-title">Maddeye bağla</h2>
    <p className="m-0 text-[11px] leading-[1.6] text-muted"><strong className="text-ink">{agent.title.trim() || shortId(agent.id)}</strong> konuşmasının hangi maddeyle ilgili olduğunu yaz. Bağ, sen değiştirene kadar kalır.</p>
    <label className="mt-3 flex flex-col gap-1.5 text-[12px] text-muted">Madde anahtarı<input data-testid="link-key-input" className="h-9 rounded-md border border-line-strong bg-subtle px-2.5 font-mono text-[13px] text-strong outline-none focus:border-blue" value={value} placeholder="HOT-38017" autoFocus autoComplete="off" onChange={event => { setValue(event.target.value); setError('') }} /></label>
    {shown.length > 0 && <ul className="mt-2 mb-0 list-none rounded-md border border-line p-0" data-testid="link-suggestions">{shown.map(item => <li key={item.key}><button type="button" className="flex w-full cursor-pointer gap-2 border-0 border-b border-line bg-transparent px-2.5 py-1.5 text-left text-[12px] text-inherit last:border-b-0 hover:bg-hover" onClick={() => { setValue(item.key); setError('') }}><span className={cn(mono, 'font-semibold text-strong')}>{item.key}</span><span className="min-w-0 truncate text-muted">{item.title}</span></button></li>)}</ul>}
    {error && <div className="mt-2.5 rounded-[5px] border border-red-border bg-red-soft p-2 text-[12px] text-red-text" role="alert" data-testid="link-error">{error}</div>}
    <footer className="mt-[22px] flex items-center justify-end gap-2">
      {removable && <button type="button" className={cn(button, buttonDangerSubtle, 'mr-auto')} data-testid="link-remove" disabled={busy} onClick={() => void submit('')}>Bağlantıyı kaldır</button>}
      <button type="button" className={button} onClick={onClose} disabled={busy}>Vazgeç</button>
      <button type="submit" className={cn(button, buttonPrimary)} data-testid="link-submit" disabled={busy || !key}>Bağla</button>
    </footer>
  </form></>
}

