import { useCallback, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Bot, Check, Clock, FileDiff, Folder, GitBranch, MessageSquare, MessageSquarePlus, Power, Puzzle, RefreshCw, ShieldQuestion, Trash2 } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { diffLines } from './lineDiff'
import { ModalClose } from './modalClose'
import type { AgentEvent, AgentSession, AgentState, ClaudeCLIInfo, ClaudeCodeIntegration } from './types'
import { button, buttonPrimary, buttonDanger, buttonSmall, card, cn, field, modalCopy, modalFoot, modalIcon, modalIconSafe, modalScrim, modalShell as baseModalShell, modalTitle, rowDivider, segmentItem, segmentItemActive, segmented } from './ui'

// Konuşma renkleri: açık ve koyu temada ayırt edilen sekiz ton. API'nin `color` dizini bu paleti seçer.
export const AGENT_COLORS = ['#7c6bd6', '#0f9d9d', '#d6498a', '#e08a2e', '#3b82c4', '#5fa84a', '#a1745a', '#c4564a']

export const agentColor = (agent: Pick<AgentSession, 'color'>) => AGENT_COLORS[((agent.color % AGENT_COLORS.length) + AGENT_COLORS.length) % AGENT_COLORS.length]

const STALE_AFTER_MS = 30 * 60_000
const DORMANT_AFTER_MS = 24 * 3600_000

// effectiveAgentState sunucudaki domain.EffectiveAgentState ile aynı kuralı uygular (demo verisi için de gerekir).
export function effectiveAgentState(session: { state: AgentState; last_event_at: string }, now: Date): AgentState {
  const silent = now.getTime() - new Date(session.last_event_at).getTime()
  if (session.state !== 'ended' && silent >= DORMANT_AFTER_MS) return 'dormant'
  if (session.state === 'working' && silent >= STALE_AFTER_MS) return 'stale'
  return session.state
}

// shortDuration süreyi kısa Türkçe metne çevirir: "40 dk", "1 sa 40 dk", "2 gün". coarse açıkken saatten sonra dakika yazılmaz.
export function shortDuration(ms: number, coarse = false): string {
  const minutes = Math.floor(Math.max(0, ms) / 60_000)
  if (minutes < 1) return "1 dk'dan az"
  if (minutes < 60) return `${minutes} dk`
  const hours = Math.floor(minutes / 60)
  if (hours >= 24) return `${Math.floor(hours / 24)} gün`
  const rest = minutes % 60
  return coarse || rest === 0 ? `${hours} sa` : `${hours} sa ${rest} dk`
}

export const agoText = (iso: string, now: Date) => {
  const ms = now.getTime() - new Date(iso).getTime()
  return ms < 60_000 ? 'az önce' : `${shortDuration(ms, true)} önce`
}

// stateText durumu satırın sağında gösterilen Türkçe metne çevirir.
export function stateText(agent: AgentSession, now: Date): string {
  const since = (iso: string) => shortDuration(now.getTime() - new Date(iso).getTime(), true)
  switch (agent.effective_state) {
    case 'working': return 'çalışıyor'
    case 'needs_approval': return 'onay bekliyor'
    case 'your_turn': return `sırada sende · ${since(agent.state_since)}`
    case 'stale': return `sessiz · ${since(agent.last_event_at)}`
    case 'dormant': return 'uykuda'
    default: return 'bitti'
  }
}

export const stateTone = (state: AgentState) =>
  state === 'working' ? 'text-green'
  : state === 'needs_approval' ? 'text-amber-text'
  : state === 'your_turn' ? 'text-blue-text'
  : state === 'stale' ? 'text-amber-text'
  : 'text-muted'

// activeAgentCount bitmemiş ve uykuya dalmamış konuşmaları sayar (kenar çubuğundaki rozet).
export const activeAgentCount = (agents: AgentSession[]) => agents.filter(agent => agent.effective_state !== 'ended' && agent.effective_state !== 'dormant').length

export const shortId = (id: string) => id.slice(0, 8)
export const baseName = (path?: string) => (path ?? '').replace(/\/+$/, '').split('/').pop() ?? ''
export const clientLabel = (client: string) => client === 'claude-code' ? 'Claude Code' : client

// latestRepo oturumun en son dokunduğu repo (API repoları son görülene göre sıralı verir).
export const latestRepo = (agent: AgentSession) => agent.repos?.[0] ?? (agent.repo_root ? { repo_root: agent.repo_root, branch: agent.branch, worktree: agent.worktree, last_seen_at: agent.last_event_at } : undefined)
export const folderOf = (agent: AgentSession) => baseName(latestRepo(agent)?.repo_root) || baseName(agent.cwd)

// agentTitle başlık boşsa kısa kimliği ve klasörü gösterir.
export function agentTitle(agent: AgentSession): string {
  if (agent.title.trim()) return agent.title
  const folder = folderOf(agent)
  return folder ? `${shortId(agent.id)} · ${folder}` : shortId(agent.id)
}

type Filter = 'active' | 'approval' | 'ended'
const filterMatch: Record<Filter, (agent: AgentSession) => boolean> = {
  active: agent => agent.effective_state !== 'ended' && agent.effective_state !== 'dormant',
  approval: agent => agent.effective_state === 'needs_approval',
  ended: agent => agent.effective_state === 'ended' || agent.effective_state === 'dormant',
}
const filterLabels: [Filter, string][] = [['active', 'Aktif'], ['approval', 'Onay bekleyen'], ['ended', 'Biten']]

const mono = 'font-mono'

// Durum hapı: çalışıyor yeşil (halkalı nokta), onay/sessiz amber, sırada sende mavi, kalanı nötr.
const statePill = (state: AgentState) =>
  state === 'working' ? { pill: 'bg-green-soft text-green-strong', dot: 'bg-accent shadow-[0_0_0_3px_var(--green-glow)]' }
  : state === 'needs_approval' || state === 'stale' ? { pill: 'bg-amber-soft text-amber-text', dot: 'bg-amber' }
  : state === 'your_turn' ? { pill: 'bg-blue-soft text-blue-text', dot: 'bg-blue' }
  : { pill: 'bg-chip text-muted', dot: 'bg-faint' }

export const StatePill = ({ state, children }: { state: AgentState; children: ReactNode }) => {
  const tone = statePill(state)
  return <span className={cn('inline-flex shrink-0 items-center gap-1.5 rounded-full px-2.5 py-[3px] text-[12px] leading-[18px] font-bold', tone.pill)}><span className={cn('size-[7px] rounded-full', tone.dot)} aria-hidden="true" />{children}</span>
}

function AgentRow({ agent, onOpen, now }: { agent: AgentSession; onOpen: (agent: AgentSession) => void; now: Date }) {
  const repo = latestRepo(agent)
  const others = (agent.repos ?? []).slice(1)
  const folder = folderOf(agent)
  const color = agentColor(agent)
  const activeSubagents = agent.effective_state === 'ended' ? [] : (agent.subagents ?? []).filter(sub => !sub.stopped_at)
  return <article className={cn(card, 'flex min-w-0 flex-col transition-colors hover:border-line-strong')}>
    <button type="button" data-testid={`agent-row-${agent.id}`} className="flex w-full min-w-0 cursor-pointer flex-col gap-3.5 rounded-xl border-0 bg-transparent p-4 text-left text-inherit" onClick={() => onOpen(agent)}>
      <span className="flex items-start gap-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-[10px] [&_svg]:size-[18px]" style={{ backgroundColor: `color-mix(in srgb, ${color} 16%, transparent)`, color }} aria-hidden="true"><Bot /></span>
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <strong className="line-clamp-2 text-[15px] leading-[21px] font-bold text-strong">{agentTitle(agent)}</strong>
          <span className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[12px] leading-[18px] text-muted">
            <span className="rounded bg-chip px-1.5 font-bold text-secondary">{clientLabel(agent.client)}</span>
            <span className={mono}>{shortId(agent.id)}</span>
            {folder && <span className="inline-flex items-center gap-1 [&_svg]:size-[13px]"><Folder aria-hidden="true" />{folder}</span>}
            {repo?.branch && <span title={others.length ? `Diğer repolar: ${others.map(item => `${baseName(item.repo_root)}${item.branch ? ` (${item.branch})` : ''}`).join(', ')}` : undefined} className={cn('inline-flex items-center gap-1 font-mono [&_svg]:size-[13px]', others.length > 0 && 'underline decoration-dotted')}><GitBranch aria-hidden="true" />{repo.branch}</span>}
          </span>
        </span>
        <StatePill state={agent.effective_state}>{stateText(agent, now)}</StatePill>
      </span>
      {agent.work_item && <span className="flex items-center gap-2 rounded-[10px] border border-line-soft bg-raised px-3 py-2.5">
        <span className="text-[11px] leading-[18px] font-bold tracking-[.04em] text-muted uppercase">Madde</span>
        <span className="rounded bg-blue-soft px-1.5 font-mono text-[12px] leading-[18px] font-bold text-blue-text">{agent.work_item}</span>
      </span>}
      <span className="flex items-center justify-between gap-2">
        <span className="inline-flex items-center gap-1.5 text-[12px] leading-[18px] text-muted [&_svg]:size-[13px]"><Clock aria-hidden="true" />Son hareket {agoText(agent.last_event_at, now)}</span>
        <span className={cn(button, buttonSmall, 'pointer-events-none')}><MessageSquare aria-hidden="true" />Chat'i aç</span>
      </span>
    </button>
    {activeSubagents.map(sub => <div key={sub.agent_id} className={cn('border-t px-4 py-2 text-[12px] text-muted', rowDivider)}>└ alt ajan <strong className="font-semibold text-strong">{sub.agent_type || sub.agent_id}</strong> · {sub.tool_count} araç çağrısı</div>)}
  </article>
}

// AgentsPage her konuşmayı bir kartta listeler; Aktif, Onay bekleyen ve Biten süzgeçleri vardır.
export function AgentsPage({ agents, onOpen, onNewChat, now = new Date() }: { agents: AgentSession[]; onOpen: (agent: AgentSession) => void; onNewChat?: () => void; now?: Date }) {
  const [filter, setFilter] = useState<Filter>('active')
  const shown = agents.filter(filterMatch[filter])
  const approvals = agents.filter(filterMatch.approval).length
  return <section className="flex flex-col gap-6" data-testid="agents-page">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className={segmented} role="group" aria-label="Konuşmalar">
        {filterLabels.map(([id, label]) => {
          const active = filter === id
          return <button key={id} type="button" data-testid={`agents-filter-${id}`} aria-pressed={active} className={cn(segmentItem, active && segmentItemActive)} onClick={() => setFilter(id)}>
            {active && <span className="size-2 rounded-full bg-accent" aria-hidden="true" />}{label}{' '}
            <span className={cn('rounded-full px-[7px] text-[12px] font-semibold', active ? 'bg-green-soft text-green-strong' : 'bg-line text-secondary')}>{agents.filter(filterMatch[id]).length}</span>
          </button>
        })}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {approvals === 0
          ? <span className="inline-flex items-center gap-2 rounded-full bg-green-soft px-3.5 py-1.5 text-[13px] leading-5 text-green-strong [&_svg]:size-[15px]" data-testid="agents-approval-note"><Check aria-hidden="true" />Senden onay bekleyen agent yok</span>
          : <span className="inline-flex items-center gap-2 rounded-full bg-amber-soft px-3.5 py-1.5 text-[13px] leading-5 font-semibold text-amber-text [&_svg]:size-[15px]" data-testid="agents-approval-note"><ShieldQuestion aria-hidden="true" />{approvals} agent senden onay bekliyor</span>}
        {onNewChat && <button type="button" className={cn(button, buttonPrimary)} data-testid="agents-new-chat" onClick={onNewChat}><MessageSquarePlus /> Yeni sohbet</button>}
      </div>
    </div>
    {shown.length
      ? <div className="grid grid-cols-[repeat(auto-fill,minmax(min(400px,100%),1fr))] gap-4">{shown.map(agent => <AgentRow key={agent.id} agent={agent} onOpen={onOpen} now={now} />)}</div>
      : <div className={cn(card, 'flex min-h-40 flex-col items-center justify-center gap-1.5 text-faint [&_svg]:size-5')} data-testid="agents-empty"><Bot />
          <strong className="text-[13px] text-ink">{agents.length ? 'Bu süzgeçte sohbet yok' : 'Henüz takip edilen sohbet yok'}</strong>
          {agents.length
            ? <span className="text-[13px]">Başka bir süzgeç seç.</span>
            : <span className="text-[13px]" data-testid="agents-empty-hint">Takip etmek istediğin sohbete <code className="rounded bg-inset px-1 py-0.5 font-mono text-ink">/agentshell:track</code> yaz.</span>}
        </div>}
  </section>
}

// ---- Zaman çizelgesi ----

export type TimelineRow =
  | { type: 'event'; event: AgentEvent }
  | { type: 'activity'; events: AgentEvent[]; label: string }
export interface TimelineDay { key: string; label: string; rows: TimelineRow[] }

export const dayKey = (date: Date) => `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`
export const dayLabel = (date: Date, now: Date) => {
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1)
  if (dayKey(date) === dayKey(now)) return 'Bugün'
  if (dayKey(date) === dayKey(yesterday)) return 'Dün'
  return date.toLocaleDateString('tr-TR', { day: 'numeric', month: 'long' })
}

// timelineDays yeniden eskiye sıralı olayları günlere böler ve ardışık activity olaylarını tek satıra toplar.
export function timelineDays(events: AgentEvent[], now: Date): TimelineDay[] {
  const days: TimelineDay[] = []
  for (const event of events) {
    const date = new Date(event.at)
    const key = dayKey(date)
    let day = days[days.length - 1]
    if (!day || day.key !== key) {
      day = { key, label: dayLabel(date, now), rows: [] }
      days.push(day)
    }
    const last = day.rows[day.rows.length - 1]
    const run = event.kind === 'activity' ? (last?.type === 'activity' ? last.events : last?.type === 'event' && last.event.kind === 'activity' ? [last.event] : null) : null
    if (run) {
      const events = [...run, event]
      day.rows[day.rows.length - 1] = { type: 'activity', events, label: activityLabel(events) }
    } else {
      day.rows.push({ type: 'event', event })
    }
  }
  return days
}

const activityLabel = (events: AgentEvent[]) => {
  const times = events.map(event => new Date(event.at).getTime())
  return `${events.length} okuma ve düzenleme · ${shortDuration(Math.max(...times) - Math.min(...times))}`
}

export const clock = (iso: string) => new Date(iso).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })

const defaultScreenshotHref = (event: AgentEvent) => `/api/agents/${encodeURIComponent(event.session_id)}/events/${encodeURIComponent(event.id)}/screenshot`

function EventRow({ agent, event, screenshotHref }: { agent: AgentSession; event: AgentEvent; screenshotHref: (event: AgentEvent) => string }) {
  const sub = event.agent_id ? (agent.subagents ?? []).find(item => item.agent_id === event.agent_id) : undefined
  const screenshot = typeof event.refs?.screenshot === 'string' ? event.refs.screenshot : ''
  return <div data-testid={`agent-event-${event.id}`} className={cn('grid grid-cols-[44px_3px_minmax(0,1fr)] gap-3 py-1', !event.ok && '[&_.ev-text]:text-red-text')}>
    <span className={cn(mono, 'pt-px text-right text-[11px] text-muted')}>{clock(event.at)}</span>
    <span className="rounded-sm" style={{ backgroundColor: agentColor(agent) }} />
    <span className="ev-text min-w-0 text-[12px] leading-[1.5] [overflow-wrap:anywhere]">
      {event.agent_id && <span className="mr-1 text-[11px] text-muted">alt ajan {sub?.agent_type || event.agent_id} ·</span>}
      {event.summary || event.tool_name}
      {event.mcp_server && <span className="ml-1 text-[11px] text-muted">· {event.mcp_server}</span>}
      {screenshot && <a className="ml-1 text-[11px] text-blue-text underline" href={screenshotHref(event)} target="_blank" rel="noreferrer">ekran görüntüsü</a>}
    </span>
  </div>
}

function ActivityRun({ agent, row, screenshotHref }: { agent: AgentSession; row: Extract<TimelineRow, { type: 'activity' }>; screenshotHref: (event: AgentEvent) => string }) {
  const [open, setOpen] = useState(false)
  return <div data-testid="agent-activity-run">
    <div className="grid grid-cols-[44px_3px_minmax(0,1fr)] gap-3 py-1">
      <span className={cn(mono, 'pt-px text-right text-[11px] text-muted')}>{clock(row.events[0].at)}</span>
      <span className="rounded-sm opacity-40" style={{ backgroundColor: agentColor(agent) }} />
      <span className="text-[12px] text-muted">{row.label} <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[12px] text-blue-text underline" onClick={() => setOpen(value => !value)}>{open ? 'gizle' : 'göster'}</button></span>
    </div>
    {open && row.events.map(event => <EventRow key={event.id} agent={agent} event={event} screenshotHref={screenshotHref} />)}
  </div>
}

// AgentHeading çekmecenin başlığıdır: renk noktası, başlık ve durum.
export function AgentHeading({ agent, now = new Date() }: { agent: AgentSession; now?: Date }) {
  return <div className="min-w-0 [&_h2]:m-0 [&_h2]:mb-2 [&_h2]:text-[15px]">
    <h2 className="flex items-center gap-2"><span className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: agentColor(agent) }} aria-hidden="true" /><span className="min-w-0 truncate">{agentTitle(agent)}</span></h2>
    <StatePill state={agent.effective_state}>{stateText(agent, now)}</StatePill>
  </div>
}

// demoScreenshotHref demo modunda ekran görüntüsü bağlantısı için küçük bir yer tutucu görüntü üretir.
export const demoScreenshotHref = () => `data:image/svg+xml;utf8,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360"><rect width="640" height="360" fill="#1f2937"/><text x="320" y="185" fill="#9ca3af" font-family="sans-serif" font-size="20" text-anchor="middle">demo screenshot</text></svg>')}`

// AgentDetail bir konuşmanın künyesini, alt ajanlarını ve gün gün zaman çizelgesini gösterir.
export function AgentDetail({ agent, events, now = new Date(), screenshotHref = defaultScreenshotHref, hasMore, onMore }: { agent: AgentSession; events: AgentEvent[]; now?: Date; screenshotHref?: (event: AgentEvent) => string; hasMore?: boolean; onMore?: () => void }) {
  const repo = latestRepo(agent)
  const days = timelineDays(events, now)
  const meta: [string, string][] = [
    ['Client', clientLabel(agent.client)], ['Conversation', shortId(agent.id)], ['Folder', agent.cwd || repo?.repo_root || '-'],
    ['Branch', repo?.branch ? `${repo.branch}${repo.worktree ? ' (worktree)' : ''}` : '-'], ['Work item', agent.work_item || '-'], ['Model', agent.model || '-'],
  ]
  return <div data-testid="agent-detail">
    <dl className="m-0">{meta.map(([key, value]) => <div className="mb-3 grid grid-cols-[105px_1fr]" key={key}><dt className="text-[12px] text-muted">{key}</dt><dd className="m-0 font-mono text-[12px] [overflow-wrap:anywhere]">{value}</dd></div>)}</dl>
    {(agent.repos?.length ?? 0) > 1 && <><h3>Repos ({agent.repos?.length})</h3><ul className="m-0 mb-4 list-none p-0 text-[12px]">{agent.repos?.map(item => <li className="py-0.5" key={item.repo_root}><span className={mono}>{baseName(item.repo_root)}</span> <span className="text-muted">· {item.branch || '-'}{item.worktree ? ' · worktree' : ''}</span></li>)}</ul></>}
    {!!agent.subagents?.length && <><h3>Subagents ({agent.subagents.length})</h3><ul className="m-0 mb-4 list-none p-0 text-[12px]">{agent.subagents.map(sub => <li className="py-0.5" key={sub.agent_id}><strong>{sub.agent_type || sub.agent_id}</strong> <span className="text-muted">· {sub.tool_count} araç çağrısı · {sub.stopped_at ? 'bitti' : 'çalışıyor'}</span></li>)}</ul></>}
    <h3>Timeline</h3>
    {days.length ? days.map(day => <div key={day.key}>
      <div className="mt-4 mb-1.5 text-[11px] font-semibold tracking-[.05em] text-muted uppercase">{day.label}</div>
      {day.rows.map(row => row.type === 'activity'
        ? <ActivityRun key={row.events[0].id} agent={agent} row={row} screenshotHref={screenshotHref} />
        : <EventRow key={row.event.id} agent={agent} event={row.event} screenshotHref={screenshotHref} />)}
    </div>) : <div className="py-6 text-center text-[12px] text-faint" data-testid="agent-timeline-empty">No events recorded yet.</div>}
    {hasMore && <button type="button" className={cn(button, 'mt-4')} data-testid="agent-events-more" onClick={onMore}>Older events</button>}
  </div>
}

// ---- Ayarlar > Claude Code ----

const modalShell = cn(baseModalShell, 'w-[min(760px,calc(100vw-28px))]')

// Ayar satırları: 150px etiket + mono değer, satırlar line-soft ile ayrılır (tasarımdaki bilgi listesi).
const infoList = 'm-0 [&>div]:grid [&>div]:grid-cols-[150px_1fr] [&>div]:gap-x-3 [&>div]:border-t [&>div]:border-line-soft [&>div]:py-2.5 [&_dd]:m-0 [&_dd]:font-mono [&_dd]:text-[13px] [&_dd]:text-strong [&_dd]:[overflow-wrap:anywhere] [&_dt]:text-[13px] [&_dt]:font-semibold [&_dt]:text-muted max-[520px]:[&>div]:grid-cols-1'
// Anahtar (switch): gerçek onay kutusu, 44x26 hap olarak çizilir; açıkken yeşil.
const switchInput = "relative mt-0.5 h-[26px] w-11 shrink-0 cursor-pointer appearance-none rounded-full border-0 bg-line-strong transition-colors before:absolute before:top-[3px] before:left-[3px] before:size-5 before:rounded-full before:bg-white before:shadow-[0_1px_3px_rgba(0,0,0,.2)] before:transition-transform before:content-[''] checked:bg-accent checked:before:translate-x-[18px] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue disabled:cursor-not-allowed disabled:opacity-50"

// diffView değişen satırların etrafında iki satır bağlam bırakır, uzun aynı bölümleri "…" ile keser.
function diffView(before: string, after: string) {
  const ops = diffLines(before === '' ? [] : before.split('\n'), after === '' ? [] : after.split('\n'))
  const near = ops.map((_, index) => ops.slice(Math.max(0, index - 2), index + 3).some(op => op.kind !== 'same'))
  const out: { kind: 'same' | 'added' | 'removed' | 'gap'; text: string }[] = []
  ops.forEach((op, index) => {
    if (near[index]) out.push(op)
    else if (out[out.length - 1]?.kind !== 'gap') out.push({ kind: 'gap', text: '…' })
  })
  return out
}

// HookDiffDialog önceki kurulumdan kalan kanca girdilerinin kaldırılmasının farkını gösterir; yazma yalnız onayla yapılır.
export function HookDiffDialog({ before, after, busy, onCancel, onConfirm }: { before: string; after: string; busy: boolean; onCancel: () => void; onConfirm: () => void }) {
  const unchanged = before === after
  const lines = diffView(before, after)
  return <><button className={modalScrim} aria-label="Vazgeç" onClick={onCancel} /><section className={modalShell} role="dialog" aria-modal="true" aria-labelledby="claude-code-diff-title" data-testid="claude-code-diff"><ModalClose />
    <span className={cn(modalIcon, 'border-amber-border bg-amber-soft text-amber-text')}><FileDiff /></span>
    <h2 className={modalTitle} id="claude-code-diff-title">Eski kancalar kaldırılsın mı?</h2>
    <p className={modalCopy}>{unchanged ? 'Değişecek bir şey yok.' : 'AgentShell Claude Code ayar dosyanıza yalnızca bu değişikliği yazacak: önceki kurulumdan kalan AgentShell kancaları silinir, diğer ayarlar olduğu gibi kalır. Yazmadan önce dosyanın zaman damgalı bir yedeği alınır. Gizli değerler maskelenmiştir.'}</p>
    <pre className="mt-4 max-h-[46vh] overflow-auto rounded-lg border border-line bg-inset p-3 font-mono text-[12px] leading-[1.6]" data-testid="claude-code-diff-lines">{lines.map((line, index) => <span key={index} className={cn('block whitespace-pre-wrap', line.kind === 'added' && 'bg-green-soft text-green-strong', line.kind === 'removed' && 'bg-red-soft text-red-text', line.kind === 'gap' && 'text-faint')}>{line.kind === 'added' ? '+ ' : line.kind === 'removed' ? '- ' : '  '}{line.text || ' '}</span>)}</pre>
    <footer className={modalFoot}><button className={button} data-testid="claude-code-diff-cancel" onClick={onCancel} disabled={busy}>Vazgeç</button><button className={cn(button, buttonDanger)} data-testid="claude-code-diff-confirm" onClick={onConfirm} disabled={busy || unchanged}>Kaldır</button></footer>
  </section></>
}

// ActionsDialog kurulum ya da kaldırmanın çalıştıracağı komutları gösterir; çalıştırma yalnız onayla yapılır.
export function ActionsDialog({ mode, actions, busy, repair, onRepairChange, onCancel, onConfirm }: { mode: 'install' | 'update' | 'uninstall' | 'enable'; actions: string[]; busy: boolean; repair?: boolean; onRepairChange?: (value: boolean) => void; onCancel: () => void; onConfirm: () => void }) {
  const title = mode === 'uninstall' ? 'Eklenti kaldırılsın mı?' : mode === 'enable' ? 'Eklenti etkinleştirilsin mi?' : mode === 'update' ? 'Eklenti güncellensin mi?' : 'Eklenti kurulsun mu?'
  const confirm = mode === 'uninstall' ? 'Kaldır' : mode === 'enable' ? 'Etkinleştir' : mode === 'update' ? 'Güncelle' : 'Kur'
  return <><button className={modalScrim} aria-label="Vazgeç" onClick={onCancel} /><section className={modalShell} role="dialog" aria-modal="true" aria-labelledby="claude-code-actions-title" data-testid="claude-code-actions"><ModalClose />
    <span className={cn(modalIcon, modalIconSafe)}><Puzzle /></span>
    <h2 className={modalTitle} id="claude-code-actions-title">{title}</h2>
    <p className={modalCopy}>AgentShell şu işleri sırayla yapacak. Komutlar görünür birer AgentShell görevi olarak çalışır. Ayar dosyana (settings.json) AgentShell kendisi yazmaz, eklentiyi Claude Code'un kendi komutları kurar.</p>
    <ol className="mt-4 mb-0 list-none rounded-lg border border-line bg-inset p-3 font-mono text-[12px] leading-[1.7]" data-testid="claude-code-actions-list">{actions.map(action => <li key={action} className="[overflow-wrap:anywhere]">{action}</li>)}</ol>
    {(mode === 'install' || mode === 'update') && onRepairChange && <label className="mt-4 flex cursor-pointer items-start gap-2 text-[13px]"><input type="checkbox" data-testid="claude-code-actions-repair" className="mt-0.5 size-4 accent-accent" checked={!!repair} onChange={event => onRepairChange(event.target.checked)} disabled={busy} /><span><strong className="font-medium text-strong">Eklenti girdisi silinirse yeniden etkinleştir</strong><span className="block text-[12px] text-muted">Claude Code ayar dosyası başka bir süreç tarafından yeniden yazılıp eklenti girdisi kaybolursa AgentShell eklentiyi `claude plugin enable` ile açar (dakikada en çok bir, saatte en çok beş kez). Varsayılan kapalıdır; istediğin zaman Ayarlar'dan değiştirebilirsin.</span></span></label>}
    <footer className={modalFoot}><button className={button} data-testid="claude-code-actions-cancel" onClick={onCancel} disabled={busy}>Vazgeç</button><button className={cn(button, mode === 'uninstall' ? buttonDanger : buttonPrimary)} data-testid="claude-code-actions-confirm" onClick={onConfirm} disabled={busy}>{confirm}</button></footer>
  </section></>
}

type SettingsApi = Pick<AgentShellApi, 'claudeCodeIntegration' | 'installClaudeCodePlugin' | 'uninstallClaudeCodePlugin' | 'enableClaudeCodePlugin' | 'setClaudeCodeRepair' | 'removeOldClaudeCodeHooks'> & Partial<Pick<AgentShellApi, 'getSettings' | 'updateSettings'>>

const pluginStatusLabel = (info: ClaudeCodeIntegration) => {
  const plugin = info.plugin
  if (!plugin.installed) return { label: 'Kurulu değil', tone: 'text-muted' }
  if (plugin.enabled === 'unreadable') return { label: 'Ayar dosyası okunamıyor', tone: 'text-amber-text' }
  if (plugin.outdated) return { label: 'Güncelleme var', tone: 'text-amber-text' }
  if (plugin.enabled === 'false') return { label: 'Kapalı', tone: 'text-amber-text' }
  if (plugin.enabled === 'missing') return { label: 'Etkin değil', tone: 'text-amber-text' }
  return { label: 'Kurulu ve etkin', tone: 'text-green' }
}

type Dialog = { kind: 'install' | 'update' | 'uninstall' | 'enable'; actions: string[] } | { kind: 'old-hooks'; before: string; after: string; sha256: string }

const cliSourceLabel = (source: ClaudeCLIInfo['source']) => source === 'setting' ? 'ayardan' : source === 'vscode' ? 'VS Code eklentisinden' : "PATH'ten"

// ClaudeCLISetting web sohbetlerinin çalıştırdığı claude ikilisini gösterir (yol, kaynak, sürüm) ve claude_cli_path ayarını düzenletir.
// Boş bırakılırsa en yeni VS Code eklentisi, o da yoksa PATH'teki claude kullanılır.
export function ClaudeCLISetting({ cli, api, onChanged }: { cli: ClaudeCLIInfo; api: Partial<Pick<AgentShellApi, 'getSettings' | 'updateSettings'>>; onChanged: () => void }) {
  const [value, setValue] = useState('')
  const [saved, setSaved] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => { void api.getSettings?.().then(settings => { setValue(settings.claude_cli_path ?? ''); setSaved(settings.claude_cli_path ?? '') }).catch(() => undefined) }, [api])
  const save = async (next: string) => {
    if (!api.updateSettings) return
    setBusy(true); setError('')
    try {
      const settings = await api.updateSettings({ claude_cli_path: next })
      setValue(settings.claude_cli_path ?? ''); setSaved(settings.claude_cli_path ?? '')
      onChanged()
    } catch (e) { setError(e instanceof Error ? e.message : 'Kaydedilemedi') } finally { setBusy(false) }
  }
  return <div className="mt-5 border-t border-line-soft pt-5" data-testid="claude-cli">
    <strong className="text-[14px] text-strong">Sohbet çalıştırıcısı (claude ikilisi)</strong>
    <dl className={cn(infoList, 'mt-2 [&>div:first-child]:border-t-0')}>
      <div><dt>Çözülen yol</dt><dd data-testid="claude-cli-path">{cli.path || '—'}{cli.path && <span className="ml-1.5 font-sans text-[12px] text-muted">· {cliSourceLabel(cli.source)}</span>}</dd></div>
      <div><dt>Sürüm</dt><dd data-testid="claude-cli-version">{cli.version || '—'}</dd></div>
    </dl>
    {cli.error && <div className="mb-3 rounded-lg border border-amber-border bg-amber-soft p-2.5 text-[13px] text-amber-text" role="status" data-testid="claude-cli-error">{cli.error}</div>}
    {api.updateSettings && <form className="mt-1 flex flex-wrap items-center gap-2" onSubmit={event => { event.preventDefault(); void save(value.trim()) }}>
      <input className={cn(field, 'min-w-60 flex-1 font-mono text-[13px]')} aria-label="claude_cli_path" data-testid="claude-cli-input" placeholder="Boş: VS Code eklentisi ya da PATH" value={value} onChange={event => setValue(event.target.value)} />
      <button type="submit" className={cn(button, buttonPrimary)} data-testid="claude-cli-save" disabled={busy || value.trim() === saved}>Kaydet</button>
      <button type="button" className={button} data-testid="claude-cli-clear" disabled={busy || !saved} onClick={() => void save('')}>Temizle</button>
    </form>}
    {error && <div className="mt-2 text-[13px] text-red-text" role="alert" data-testid="claude-cli-save-error">{error}</div>}
  </div>
}

// ClaudeCodeSettings Claude Code eklentisinin durumunu gösterir ve kurulum, kaldırma, onarım ve eski kancaların
// temizliğini sunar. Kurulum ve kaldırma önce komutları listeler, eski kancalar önce farkı gösterir; hiçbiri onaysız çalışmaz.
export function ClaudeCodeSettings({ api }: { api: SettingsApi }) {
  const [info, setInfo] = useState<ClaudeCodeIntegration>()
  const [error, setError] = useState('')
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState('')
  const [installRepair, setInstallRepair] = useState(false)
  const load = useCallback(() => api.claudeCodeIntegration().then(value => { setInfo(value); setError('') }).catch((e: unknown) => setError(e instanceof Error ? e.message : 'Durum okunamadı')), [api])
  useEffect(() => { void load() }, [load])
  const fail = (e: unknown, fallback: string) => setError(e instanceof Error ? e.message : fallback)

  const previewPlugin = async (kind: 'install' | 'update' | 'uninstall' | 'enable') => {
    setBusy(true); setResult('')
    try {
      const preview = await (kind === 'uninstall' ? api.uninstallClaudeCodePlugin(false) : kind === 'enable' ? api.enableClaudeCodePlugin(false) : api.installClaudeCodePlugin(false))
      setInstallRepair(info?.repair.enabled ?? false)
      setDialog({ kind, actions: preview.actions })
    } catch (e) { fail(e, 'Yapılacaklar hazırlanamadı') } finally { setBusy(false) }
  }
  const previewOldHooks = async () => {
    setBusy(true); setResult('')
    try {
      const diff = await api.removeOldClaudeCodeHooks(true)
      setDialog({ kind: 'old-hooks', before: diff.before ?? '', after: diff.after ?? '', sha256: diff.after_sha256 ?? '' })
    } catch (e) { fail(e, 'Fark hazırlanamadı') } finally { setBusy(false) }
  }
  const confirm = async () => {
    if (!dialog) return
    setBusy(true)
    try {
      if (dialog.kind === 'old-hooks') {
        // Onay, gösterilen önizlemenin özetiyle gider: dosya o arada değiştiyse sunucu 409 ile reddeder.
        const applied = await api.removeOldClaudeCodeHooks(false, dialog.sha256)
        setResult(applied.backup ? `Yedek alındı: ${applied.backup}` : 'Tamamlandı. Yedeğe gerek kalmadı.')
      } else {
        await (dialog.kind === 'uninstall' ? api.uninstallClaudeCodePlugin(true) : dialog.kind === 'enable' ? api.enableClaudeCodePlugin(true) : api.installClaudeCodePlugin(true, installRepair))
        setResult('Tamamlandı.')
      }
      setDialog(null)
      await load()
    } catch (e) { fail(e, 'İşlem tamamlanamadı'); setDialog(null) } finally { setBusy(false) }
  }
  const toggleRepair = async () => {
    if (!info) return
    setBusy(true)
    try {
      const repair = await api.setClaudeCodeRepair(!info.repair.enabled)
      setInfo({ ...info, repair })
    } catch (e) { fail(e, 'Ayar kaydedilemedi') } finally { setBusy(false) }
  }

  const plugin = info?.plugin
  const status = info ? pluginStatusLabel(info) : undefined
  const last = info?.stats.last_event_at
  const band = status?.tone === 'text-green' ? 'border-green-border bg-green-soft' : status?.tone === 'text-amber-text' ? 'border-amber-border bg-amber-soft' : 'border-line-soft bg-raised'
  return <div className="px-6 pb-6 max-[620px]:px-4" data-testid="claude-code-settings">
    {error && <div className="mb-3 rounded-lg border border-red-border bg-red-soft p-2.5 text-[13px] text-red-text" role="alert">{error}</div>}
    {!info && !error && <div className="text-[13px] text-muted">Yükleniyor…</div>}
    {info && plugin && status && <>
      <div className={cn('mb-4 flex flex-wrap items-center justify-between gap-3 rounded-[10px] border px-4 py-3', band)}>
        <span className="inline-flex items-center gap-2 text-[14px] font-bold" data-testid="claude-code-status"><i className={cn('size-2 rounded-full bg-current', status.tone)} /><span className={status.tone}>{status.label}</span></span>
        {plugin.cli_found && <div className="flex flex-wrap gap-2">
          {plugin.installed && (plugin.enabled === 'missing' || plugin.enabled === 'false') && <button className={cn(button, buttonPrimary)} data-testid="claude-code-enable" onClick={() => void previewPlugin('enable')} disabled={busy}><Power /> Etkinleştir</button>}
          <button className={cn(button, buttonPrimary)} data-testid="claude-code-install" onClick={() => void previewPlugin(plugin.installed ? 'update' : 'install')} disabled={busy || (plugin.installed && !plugin.outdated)}><RefreshCw /> {plugin.installed ? 'Güncelle' : 'Kur'}</button>
          <button className={cn(button, buttonDanger)} data-testid="claude-code-uninstall" onClick={() => void previewPlugin('uninstall')} disabled={busy || !plugin.installed}><Trash2 /> Kaldır</button>
        </div>}
      </div>
      <dl className={cn(infoList, '[&>div:first-child]:border-t-0')}>
        <div><dt>claude komutu</dt><dd>{plugin.cli_found ? `bulundu · ${plugin.cli_version ?? ''}` : 'bulunamadı'}</dd></div>
        <div><dt>Eklenti</dt><dd>{plugin.installed ? `kurulu · ${plugin.installed_version ?? ''}${plugin.outdated ? ' · güncelleme var' : ''}` : 'kurulu değil'}</dd></div>
        <div><dt>Etkin</dt><dd>{plugin.enabled === 'true' ? 'evet' : plugin.enabled === 'false' ? 'hayır (kapatılmış)' : plugin.enabled === 'unreadable' ? 'okunamıyor' : 'girdi yok'}</dd></div>
        <div><dt>Takipteki sohbetler</dt><dd>{info.stats.tracked ?? 0}</dd></div>
        <div><dt>Alınan olaylar</dt><dd>{info.stats.received}{info.stats.dropped ? ` (${info.stats.dropped} düştü)` : ''}{info.stats.ignored ? ` · ${info.stats.ignored} yok sayıldı` : ''}{last ? ` · son ${agoText(last, new Date())}` : ' · henüz olay yok'}</dd></div>
        <div><dt>Kanca adresi</dt><dd>{info.hook_url}</dd></div>
      </dl>
      {!plugin.cli_found && <div className="mt-3 rounded-lg border border-amber-border bg-amber-soft p-2.5 text-[13px] text-amber-text" data-testid="claude-code-no-cli">claude komutu bulunamadı. Claude Code kurulu ve oturum açılan kabukta `claude` çalışıyor olmalı; o zamana kadar bu panel başka bir işlem sunmaz.</div>}
      {plugin.cli_found && <div className="mt-1 border-t border-line-soft pt-4">
        <label className="flex cursor-pointer items-start justify-between gap-4"><span className="flex flex-col gap-1"><strong className="text-[14px] leading-5 font-bold text-strong">Eklenti girdisi silinirse yeniden etkinleştir</strong><span className="text-[13px] leading-[19px] text-muted">Claude Code ayar dosyası başka bir süreç tarafından yeniden yazılıp eklenti girdisi kaybolursa AgentShell eklentiyi <code className="rounded bg-inset px-1 font-mono text-[12px]">claude plugin enable</code> ile açar (dakikada en çok bir kez). Bilerek kapattığın eklentiye dokunulmaz.</span></span><input type="checkbox" data-testid="claude-code-repair" className={switchInput} checked={info.repair.enabled} onChange={() => void toggleRepair()} disabled={busy} /></label>
        <div className="mt-2 text-[12px]" data-testid="claude-code-repair-recent">
          {info.repair.recent.length
            ? <ul className="m-0 list-none p-0">{info.repair.recent.map((item, index) => <li key={`${item.at}-${index}`} className={cn('py-0.5', item.ok ? 'text-muted' : 'text-red-text')}><span className="font-mono">{clock(item.at)}</span> · {item.ok ? '✓' : '✗'} {item.message}</li>)}</ul>
            : <span className="text-muted">Henüz onarım yapılmadı</span>}
        </div>
      </div>}
      {plugin.old_hooks && <div className="mt-4 rounded-[10px] border border-amber-border bg-amber-soft p-4" data-testid="claude-code-old-hooks">
        <strong className="text-[14px] text-amber-text">Eski kancalar</strong>
        <p className="mt-1 mb-3 text-[13px] leading-5 text-secondary">Ayar dosyanda önceki kurulumdan kalan AgentShell kancaları var; eklentiyle birlikte olaylar ikilenir. Önce farkı göster, onaylarsan kaldırılır.</p>
        <button className={button} data-testid="claude-code-remove-old" onClick={() => void previewOldHooks()} disabled={busy}><FileDiff /> Eski kancaları kaldır</button>
      </div>}
      {info.cli && <ClaudeCLISetting cli={info.cli} api={api} onChanged={() => void load()} />}
      {result && <div className="mt-3 rounded-lg border border-green-border bg-green-soft p-2.5 text-[13px] text-green-strong" data-testid="claude-code-result"><span data-testid="claude-code-backup">{result}</span></div>}
    </>}
    {dialog && dialog.kind !== 'old-hooks' && <ActionsDialog mode={dialog.kind} actions={dialog.actions} busy={busy} repair={installRepair} onRepairChange={setInstallRepair} onCancel={() => setDialog(null)} onConfirm={() => void confirm()} />}
    {dialog && dialog.kind === 'old-hooks' && <HookDiffDialog before={dialog.before} after={dialog.after} busy={busy} onCancel={() => setDialog(null)} onConfirm={() => void confirm()} />}
  </div>
}
