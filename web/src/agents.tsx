import { useCallback, useEffect, useState } from 'react'
import { Bot, FileDiff, RefreshCw, Trash2 } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { diffLines } from './lineDiff'
import { ModalClose } from './modalClose'
import type { AgentEvent, AgentSession, AgentState, ClaudeCodeIntegration } from './types'
import { button, buttonPrimary, buttonDanger, cn } from './ui'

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

const agoText = (iso: string, now: Date) => {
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

const stateTone = (state: AgentState) =>
  state === 'working' ? 'text-green'
  : state === 'needs_approval' ? 'text-amber-text'
  : state === 'your_turn' ? 'text-blue-text'
  : state === 'stale' ? 'text-amber-text'
  : 'text-muted'

const stateEdge = (state: AgentState) =>
  state === 'working' ? 'border-l-green'
  : state === 'needs_approval' || state === 'stale' ? 'border-l-amber'
  : state === 'your_turn' ? 'border-l-blue'
  : 'border-l-transparent'

// activeAgentCount bitmemiş ve uykuya dalmamış konuşmaları sayar (kenar çubuğundaki rozet).
export const activeAgentCount = (agents: AgentSession[]) => agents.filter(agent => agent.effective_state !== 'ended' && agent.effective_state !== 'dormant').length

const shortId = (id: string) => id.slice(0, 8)
const baseName = (path?: string) => (path ?? '').replace(/\/+$/, '').split('/').pop() ?? ''
const clientLabel = (client: string) => client === 'claude-code' ? 'Claude Code' : client

// latestRepo oturumun en son dokunduğu repo (API repoları son görülene göre sıralı verir).
const latestRepo = (agent: AgentSession) => agent.repos?.[0] ?? (agent.repo_root ? { repo_root: agent.repo_root, branch: agent.branch, worktree: agent.worktree, last_seen_at: agent.last_event_at } : undefined)
const folderOf = (agent: AgentSession) => baseName(latestRepo(agent)?.repo_root) || baseName(agent.cwd)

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

const dashRow = 'flex min-h-14 items-stretch border-t border-line border-l-[3px] hover:bg-hover'
const mono = 'font-mono'

function AgentRow({ agent, onOpen, now }: { agent: AgentSession; onOpen: (agent: AgentSession) => void; now: Date }) {
  const repo = latestRepo(agent)
  const others = (agent.repos ?? []).slice(1)
  const activeSubagents = agent.effective_state === 'ended' ? [] : (agent.subagents ?? []).filter(sub => !sub.stopped_at)
  return <div>
    <button type="button" data-testid={`agent-row-${agent.id}`} className={cn(dashRow, stateEdge(agent.effective_state), 'w-full cursor-pointer gap-3 border-y-0 border-r-0 bg-transparent px-3 py-2 text-left text-inherit')} onClick={() => onOpen(agent)}>
      <span className="mt-1.5 size-2.5 shrink-0 rounded-full" style={{ backgroundColor: agentColor(agent) }} aria-hidden="true" />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13px]"><strong className="font-semibold text-strong">{agentTitle(agent)}</strong></span>
        <span className="block truncate text-[12px] text-muted">
          {clientLabel(agent.client)} · <span className={mono}>{shortId(agent.id)}</span>
          {folderOf(agent) && <> · {folderOf(agent)}</>}
          {repo?.branch && <> · <span title={others.length ? `Diğer repolar: ${others.map(item => `${baseName(item.repo_root)}${item.branch ? ` (${item.branch})` : ''}`).join(', ')}` : undefined} className={others.length ? 'underline decoration-dotted' : undefined}>{repo.branch}</span></>}
        </span>
      </span>
      <span className="flex shrink-0 flex-col items-end justify-center gap-0.5 text-right">
        <span className={cn('text-[12px] font-medium', stateTone(agent.effective_state))}>{stateText(agent, now)}</span>
        <span className="text-[11px] text-muted">{agoText(agent.last_event_at, now)}{agent.work_item && <> · <span className={cn(mono, 'text-ink')}>{agent.work_item}</span></>}</span>
      </span>
    </button>
    {activeSubagents.map(sub => <div key={sub.agent_id} className="border-l-[3px] border-l-transparent py-1 pr-3 pl-[38px] text-[11px] text-muted">└ alt ajan <strong className="font-semibold text-ink">{sub.agent_type || sub.agent_id}</strong> · {sub.tool_count} araç çağrısı</div>)}
  </div>
}

// AgentsPage her konuşmayı bir satırda listeler; Aktif, Onay bekleyen ve Biten süzgeçleri vardır.
export function AgentsPage({ agents, onOpen, now = new Date() }: { agents: AgentSession[]; onOpen: (agent: AgentSession) => void; now?: Date }) {
  const [filter, setFilter] = useState<Filter>('active')
  const shown = agents.filter(filterMatch[filter])
  return <section className="mb-4 overflow-hidden rounded-[7px] border border-line bg-glass shadow-card" data-testid="agents-page">
    <header className="flex min-h-11 flex-wrap items-center gap-2 px-[15px] py-2">
      <h2 className="m-0 mr-2 text-[13px]">Conversations</h2>
      {filterLabels.map(([id, label]) => <button key={id} type="button" data-testid={`agents-filter-${id}`} aria-pressed={filter === id} className={cn('cursor-pointer rounded-full border border-line bg-chip px-2.5 py-1 text-[12px] text-muted hover:text-strong', filter === id && 'border-green-border bg-green-soft text-green-strong')} onClick={() => setFilter(id)}>{label} {agents.filter(filterMatch[id]).length}</button>)}
    </header>
    {shown.length
      ? shown.map(agent => <AgentRow key={agent.id} agent={agent} onOpen={onOpen} now={now} />)
      : <div className="flex min-h-40 flex-col items-center justify-center gap-1.5 text-faint [&_svg]:size-5" data-testid="agents-empty"><Bot /><strong className="text-[12px] text-ink">{agents.length ? 'No conversations in this filter' : 'No agent conversations yet'}</strong><span className="text-[12px]">{agents.length ? 'Pick another filter.' : 'Install the Claude Code hooks in Settings to see your conversations here.'}</span></div>}
  </section>
}

// ---- Zaman çizelgesi ----

export type TimelineRow =
  | { type: 'event'; event: AgentEvent }
  | { type: 'activity'; events: AgentEvent[]; label: string }
export interface TimelineDay { key: string; label: string; rows: TimelineRow[] }

const dayKey = (date: Date) => `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`
const dayLabel = (date: Date, now: Date) => {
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

const clock = (iso: string) => new Date(iso).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })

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
    <span className={cn('text-[12px] font-medium', stateTone(agent.effective_state))}>{stateText(agent, now)}</span>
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

// ---- Settings > Claude Code ----

const modalScrim = 'modal-scrim fixed inset-0 z-[49] border-0 bg-overlay-strong'
const modalShell = 'fixed top-1/2 left-1/2 z-50 max-h-[86vh] w-[min(760px,calc(100vw-28px))] -translate-x-1/2 -translate-y-1/2 overflow-auto rounded-[10px] border border-line-strong bg-raised p-[25px] shadow-[0_24px_80px_var(--shadow-color-strong)]'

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

export function HookDiffDialog({ mode, before, after, busy, onCancel, onConfirm }: { mode: 'install' | 'uninstall'; before: string; after: string; busy: boolean; onCancel: () => void; onConfirm: () => void }) {
  const unchanged = before === after
  const lines = diffView(before, after)
  return <><button className={modalScrim} aria-label="Cancel" onClick={onCancel} /><section className={modalShell} role="dialog" aria-modal="true" aria-labelledby="claude-code-diff-title" data-testid="claude-code-diff"><ModalClose />
    <span className="flex size-[42px] items-center justify-center rounded-lg border border-green-border bg-green-soft text-green [&_svg]:h-5 [&_svg]:w-auto"><FileDiff /></span>
    <h2 className="mt-[18px] mb-2 text-[18px]" id="claude-code-diff-title">{mode === 'install' ? 'Install Claude Code hooks?' : 'Remove Claude Code hooks?'}</h2>
    <p className="m-0 text-[11px] leading-[1.6] text-muted">{unchanged ? 'Nothing would change.' : 'This is the change AgentShell will write to your Claude Code settings. A timestamped backup is saved next to the file first.'}</p>
    <pre className="mt-4 max-h-[46vh] overflow-auto rounded-md border border-line bg-inset p-3 font-mono text-[12px] leading-[1.6]" data-testid="claude-code-diff-lines">{lines.map((line, index) => <span key={index} className={cn('block whitespace-pre-wrap', line.kind === 'added' && 'bg-green-soft text-green-strong', line.kind === 'removed' && 'bg-red-soft text-red-text', line.kind === 'gap' && 'text-faint')}>{line.kind === 'added' ? '+ ' : line.kind === 'removed' ? '- ' : '  '}{line.text || ' '}</span>)}</pre>
    <footer className="mt-[22px] flex justify-end gap-2"><button className={button} data-testid="claude-code-diff-cancel" onClick={onCancel} disabled={busy}>Cancel</button><button className={cn(button, mode === 'install' ? buttonPrimary : buttonDanger)} data-testid="claude-code-diff-confirm" onClick={onConfirm} disabled={busy || unchanged}>{mode === 'install' ? 'Install' : 'Remove'}</button></footer>
  </section></>
}

type SettingsApi = Pick<AgentShellApi, 'claudeCodeIntegration' | 'installClaudeCodeHooks' | 'uninstallClaudeCodeHooks'>

const statusOf = (info: ClaudeCodeIntegration) =>
  info.status.outdated ? { label: 'Outdated', tone: 'text-amber-text' }
  : info.status.installed ? { label: 'Installed', tone: 'text-green' }
  : info.status.events.length ? { label: 'Partially installed', tone: 'text-amber-text' }
  : { label: 'Not installed', tone: 'text-muted' }

// ClaudeCodeSettings hook kurulumunu gösterir. Kurulum ve kaldırma her zaman önce kuru çalışır;
// dosyaya yalnız fark gösterildikten sonra onaylanırsa yazılır.
export function ClaudeCodeSettings({ api }: { api: SettingsApi }) {
  const [info, setInfo] = useState<ClaudeCodeIntegration>()
  const [error, setError] = useState('')
  const [dialog, setDialog] = useState<{ mode: 'install' | 'uninstall'; before: string; after: string; sha256: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState('')
  const load = useCallback(() => api.claudeCodeIntegration().then(value => { setInfo(value); setError('') }).catch((e: unknown) => setError(e instanceof Error ? e.message : 'Unable to read the hook status')), [api])
  useEffect(() => { void load() }, [load])
  const preview = async (mode: 'install' | 'uninstall') => {
    setBusy(true); setResult('')
    try {
      const diff = await (mode === 'install' ? api.installClaudeCodeHooks(true) : api.uninstallClaudeCodeHooks(true))
      setDialog({ mode, before: diff.before ?? '', after: diff.after ?? '', sha256: diff.after_sha256 ?? '' })
    } catch (e) { setError(e instanceof Error ? e.message : 'Unable to prepare the change') } finally { setBusy(false) }
  }
  const confirm = async () => {
    if (!dialog) return
    setBusy(true)
    try {
      // Onay, gösterilen önizlemenin özetiyle gider: dosya o arada değiştiyse sunucu 409 ile reddeder.
      const applied = await (dialog.mode === 'install' ? api.installClaudeCodeHooks(false, dialog.sha256) : api.uninstallClaudeCodeHooks(false, dialog.sha256))
      setDialog(null)
      setResult(applied.backup ? `Backup saved: ${applied.backup}` : 'Done. No backup was needed.')
      await load()
    } catch (e) { setError(e instanceof Error ? e.message : 'Unable to write the settings'); setDialog(null) } finally { setBusy(false) }
  }
  const status = info ? statusOf(info) : undefined
  const last = info?.stats.last_event_at
  return <div className="p-4" data-testid="claude-code-settings">
    {error && <div className="mb-3 rounded-md border border-red-border bg-red-soft p-2 text-[12px] text-red-text" role="alert">{error}</div>}
    {!info && !error && <div className="text-[12px] text-muted">Loading…</div>}
    {info && status && <>
      <div className="mb-4 flex items-center justify-between gap-3 border-b border-line pb-4">
        <div className="flex items-center gap-3"><span className="inline-flex items-center gap-1.5 text-[13px] font-medium" data-testid="claude-code-status"><i className={cn('size-1.5 rounded-full bg-current', status.tone)} /><span className={status.tone}>{status.label}</span></span><span className="text-[12px] text-muted">{info.status.events.length}/9 hook events</span></div>
        <div className="flex gap-2">
          <button className={cn(button, buttonPrimary)} data-testid="claude-code-install" onClick={() => void preview('install')} disabled={busy || (info.status.installed && !info.status.outdated)}><RefreshCw /> {info.status.outdated || info.status.events.length ? 'Update' : 'Install'}</button>
          <button className={cn(button)} data-testid="claude-code-uninstall" onClick={() => void preview('uninstall')} disabled={busy || (!info.status.installed && !info.status.outdated && !info.status.events.length)}><Trash2 /> Uninstall</button>
        </div>
      </div>
      <dl className="m-0 [&>div]:mb-3 [&>div]:grid [&>div]:grid-cols-[120px_1fr] [&_dd]:m-0 [&_dd]:font-mono [&_dd]:text-[12px] [&_dd]:[overflow-wrap:anywhere] [&_dt]:text-[12px] [&_dt]:text-muted">
        <div><dt>Settings file</dt><dd>{info.settings_path}</dd></div>
        <div><dt>Hook URL</dt><dd>{info.hook_url}</dd></div>
        <div><dt>Events received</dt><dd>{info.stats.received}{info.stats.dropped ? ` (${info.stats.dropped} dropped)` : ''}{last ? ` · last ${agoText(last, new Date())}` : ' · henüz olay yok'}</dd></div>
      </dl>
      {result && <div className="mt-2 rounded-md border border-green-border bg-green-soft p-2 text-[12px] text-green-strong" data-testid="claude-code-backup">{result}</div>}
    </>}
    {dialog && <HookDiffDialog mode={dialog.mode} before={dialog.before} after={dialog.after} busy={busy} onCancel={() => setDialog(null)} onConfirm={() => void confirm()} />}
  </div>
}
