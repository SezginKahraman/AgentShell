import { effectiveAgentState } from '../agents'
import type { AgentEvent, AgentEventKind, AgentSession, BoardConversation, BoardGroup, BoardItem, PhaseDuration, TimelineEntry, TimelinePage, WorkAgent, WorkBoard, WorkGroupID, WorkItem, WorkItemConversation, WorkItemDetail, WorkPhase } from '../types'

// Demo iş maddesi verisi: iki onaylı taslağı (tahta ve madde sayfası) yansıtır. Tüm zamanlar `now`a göredir.

export type DemoSession = Omit<AgentSession, 'effective_state'>

export interface DemoWorkItem {
  key: string
  title: string
  status: string
  phase: WorkPhase
  blocked?: boolean
  blocked_reason?: string
  // last_milestone `minutes` dakika önce `summary` ile gerçekleşmiştir.
  milestone?: { minutes: number; kind: AgentEventKind; summary: string; ok?: boolean }
}

export const demoWorkItems: DemoWorkItem[] = [
  { key: 'HOT-39734', title: 'NEXO webhook', status: 'Development', phase: 'development', blocked: true, blocked_reason: 'DevOps SQL Request bekliyor' },
  { key: 'HOT-40480', title: 'White label affiliate', status: 'Code Review', phase: 'review', milestone: { minutes: 60, kind: 'mr', summary: 'MR !7861 açıldı' } },
  { key: 'HOT-40093', title: 'Alt bölge vitrin sıralaması', status: 'In Development', phase: 'development', milestone: { minutes: 20, kind: 'browser_test', summary: 'Playwright 5/5 ✓' } },
  { key: 'HOT-38017', title: 'Yatak tipi ve adedi', status: 'Testing', phase: 'testing', milestone: { minutes: 180, kind: 'deploy', summary: "stage'e deploy · v16.3.42-stage" } },
  { key: 'HOT-40499', title: 'Misafir badge', status: 'UAT', phase: 'uat', milestone: { minutes: 1500, kind: 'deploy', summary: 'canlıda · v14.112.0' } },
  { key: 'HOT-39880', title: 'Kampanya e-posta şablonu', status: '', phase: 'unknown' },
  { key: 'HOT-39200', title: 'Dil seçici düzeltmesi', status: 'Done', phase: 'live', milestone: { minutes: 3 * 24 * 60, kind: 'deploy', summary: 'canlıda · v14.109.2' } },
]

const session = (id: string, title: string, state: AgentSession['state'], minutes: number, color: number, repo: string, branch: string): DemoSession => ({
  id, client: 'claude-code', title, title_source: 'ai', cwd: '/Users/dev/projects', repo_root: `/Users/dev/projects/${repo}`, branch, worktree: false, model: 'claude-sonnet-5-5',
  state, state_since: new Date(Date.now() - minutes * 60_000).toISOString(), started_at: new Date(Date.now() - (minutes + 240) * 60_000).toISOString(),
  last_event_at: new Date(Date.now() - minutes * 60_000).toISOString(), color, tracked: true,
  repos: [{ repo_root: `/Users/dev/projects/${repo}`, branch, worktree: false, last_seen_at: new Date(Date.now() - minutes * 60_000).toISOString() }],
})

// Panodaki diğer maddelerin konuşmalarıdır. Agents listesinde görünmez; yalnız tahtada ve madde sayfasında yer alır.
export const demoWorkSessions: DemoSession[] = [
  session('c0ffee01-0000-4000-8000-000000000001', 'NEXO webhook mutabakatı', 'your_turn', 50 * 60, 4, 'hotel', 'feature/HOT-39734'),
  session('c0ffee02-0000-4000-8000-000000000002', 'White label affiliate · backend', 'working', 3, 5, 'hotel', 'feature/HOT-40480'),
  session('c0ffee03-0000-4000-8000-000000000003', 'White label affiliate · Next', 'working', 6, 6, 'hotel-next-js', 'feature/HOT-40480'),
  session('c0ffee04-0000-4000-8000-000000000004', 'Alt bölge vitrin sıralaması', 'working', 2, 7, 'hotel-search-core', 'feature/HOT-40093'),
]

export const demoWorkLinks = (): Map<string, string> => new Map([
  ['3f9c21ab-5d7e-4c1a-9b0e-0a1b2c3d4e5f', 'HOT-38017'], ['b71e04d2-8a31-4f6b-a2c4-1d2e3f405162', 'HOT-38017'], ['5713d0cc-423c-4903-b705-e36d5ee087ac', 'HOT-38017'],
  ['c0ffee01-0000-4000-8000-000000000001', 'HOT-39734'], ['c0ffee02-0000-4000-8000-000000000002', 'HOT-40480'], ['c0ffee03-0000-4000-8000-000000000003', 'HOT-40480'],
  ['c0ffee04-0000-4000-8000-000000000004', 'HOT-40093'],
])

const shortId = (id: string) => id.slice(0, 8)

const groupOf = (item: DemoWorkItem): WorkGroupID => {
  if (item.phase === 'live') return 'done'
  if (item.blocked) return 'blocked'
  switch (item.phase) {
    case 'development': case 'review': return 'development'
    case 'testing': return 'testing'
    case 'uat': return 'uat'
    case 'unknown': return 'unknown'
    default: return 'todo'
  }
}

const groupLabels: [WorkGroupID, string][] = [['blocked', 'Bloklu'], ['development', 'Geliştirme · Code Review'], ['testing', 'Testing'], ['uat', 'UAT · Canlıda'], ['unknown', 'Durum bilinmiyor'], ['todo', 'Yapılacak'], ['done', 'Tamamlananlar']]

const withEffective = (item: DemoSession, now: Date): AgentSession => ({ ...item, effective_state: effectiveAgentState(item, now) })
const workAgent = (item: DemoSession, now: Date): WorkAgent => ({ ...withEffective(item, now), short_id: shortId(item.id) })

const conversationOf = (item: AgentSession): BoardConversation => ({ id: item.id, title: item.title, short_id: shortId(item.id), state: item.effective_state, color: item.color })

// demoBoard bağlara göre tahtayı kurar: onay bekleyen konuşma, bloklu madde ve sessiz madde bekleme nedenidir (sunucudaki v1 kuralları).
export function demoBoard(items: DemoWorkItem[], sessions: DemoSession[], links: Map<string, string>, now: Date): WorkBoard {
  const effective = sessions.map(item => withEffective(item, now))
  const groups: BoardGroup[] = groupLabels.map(([id, label]) => ({ id, label, items: [] }))
  let waiting = 0
  for (const item of [...items].sort((a, b) => a.key.localeCompare(b.key))) {
    const mine = effective.filter(candidate => links.get(candidate.id) === item.key)
    const live = mine.filter(candidate => candidate.state !== 'ended')
    const card: BoardItem = {
      key: item.key, title: item.title, status: item.status, phase: item.phase, children: [], blocked: !!item.blocked, blocked_reason: item.blocked_reason,
      url: `https://jira.example.com/browse/${item.key}`,
      last_milestone: item.milestone ? { at: new Date(now.getTime() - item.milestone.minutes * 60_000).toISOString(), kind: item.milestone.kind, summary: item.milestone.summary, ok: item.milestone.ok ?? true } : null,
      conversations: live.map(conversationOf),
    }
    const group = groupOf(item)
    if (group !== 'done') {
      if (mine.some(candidate => candidate.effective_state === 'needs_approval')) card.waiting_reason = 'Onay bekleyen chat'
      else if (item.blocked) card.waiting_reason = item.blocked_reason || 'Bloklu'
      else if (mine.length && mine.every(candidate => now.getTime() - new Date(candidate.last_event_at).getTime() >= 48 * 3600_000)) card.waiting_reason = '2 gündür sessiz'
      if (card.waiting_reason) waiting++
    }
    groups.find(entry => entry.id === group)?.items.push(card)
  }
  const unlinked = effective.filter(candidate => candidate.state !== 'ended' && !links.has(candidate.id))
  return { groups, unlinked: unlinked.map(candidate => ({ ...candidate, short_id: shortId(candidate.id) })), waiting_count: waiting }
}

const DAY = 24 * 60

// durations HOT-38017 için taslaktaki süreleri (2 gün, 5 sa, 3 sa), diğer maddeler için yalnız içinde bulundukları fazı verir.
const demoDurations = (item: DemoWorkItem): PhaseDuration[] => {
  if (item.key === 'HOT-38017') {
    return [
      { phase: 'development', label: 'Geliştirme', seconds: 2 * DAY * 60, current: false },
      { phase: 'review', label: 'Code Review', seconds: 5 * 3600, current: false },
      { phase: 'testing', label: 'Testing', seconds: 3 * 3600, current: true },
    ]
  }
  const labels: Record<WorkPhase, string> = { unknown: 'Durum bilinmiyor', todo: 'Yapılacak', development: 'Geliştirme', review: 'Code Review', testing: 'Testing', uat: 'UAT', live: 'Canlı' }
  return item.phase === 'todo' || item.phase === 'unknown' ? [] : [{ phase: item.phase, label: labels[item.phase], seconds: 6 * 3600, current: true }]
}

export function demoDetail(item: DemoWorkItem, sessions: DemoSession[], links: Map<string, string>, board: WorkBoard, now: Date): WorkItemDetail {
  const card = board.groups.flatMap(group => group.items).find(entry => entry.key === item.key)
  const mine: WorkItemConversation[] = sessions.filter(candidate => links.get(candidate.id) === item.key).map(candidate => ({
    agent: workAgent(candidate, now),
    links: [{ id: 1, session_id: candidate.id, key: item.key, source: 'branch', from: candidate.started_at, ...(candidate.state === 'ended' ? { to: candidate.ended_at } : {}) }],
  }))
  // Etkin olanlar önce, sonra son olaya göre yeniden eskiye.
  mine.sort((a, b) => Number(a.agent.effective_state === 'ended') - Number(b.agent.effective_state === 'ended') || b.agent.last_event_at.localeCompare(a.agent.last_event_at))
  const phase = item.phase
  const phaseLabel = { unknown: 'Durum bilinmiyor', todo: 'Yapılacak', development: 'Geliştirme', review: 'Code Review', testing: 'Testing', uat: 'UAT', live: 'Canlı' }[phase]
  const work: WorkItem = {
    key: item.key, title: item.title, status: item.status, blocked: !!item.blocked, blocked_reason: item.blocked_reason, hidden: false, in_notes: true, source: 'note',
    updated_at: now.toISOString(), phase, phase_label: phaseLabel, url: `https://jira.example.com/browse/${item.key}`,
  }
  return { item: work, children: [], conversations: mine, phase_durations: demoDurations(item), ...(card?.waiting_reason ? { waiting_reason: card.waiting_reason } : {}) }
}

let eventSeq = 0
let transitionSeq = 0
const ago = (now: Date, minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const eventEntry = (session: string, at: string, kind: AgentEventKind, summary: string, patch: Partial<AgentEvent> = {}): TimelineEntry => {
  const event: AgentEvent = { id: `demo-tl-${String(++eventSeq).padStart(4, '0')}`, session_id: session, at, ok: true, kind, summary, hook_event: 'PostToolUse', work_item: 'HOT-38017', ...patch }
  return { type: 'event', id: `e:${event.id}`, at, event }
}
const transitionEntry = (at: string, from: string, to: string, actor = ''): TimelineEntry => {
  const id = ++transitionSeq
  return { type: 'transition', id: `t:${String(id).padStart(20, '0')}`, at, transition: { id, key: 'HOT-38017', at, from_status: from, to_status: to, actor: actor || undefined, source: 'observed' } }
}

const CHAT1 = '3f9c21ab-5d7e-4c1a-9b0e-0a1b2c3d4e5f'
const CHAT2 = 'b71e04d2-8a31-4f6b-a2c4-1d2e3f405162'
const CHAT3 = '5713d0cc-423c-4903-b705-e36d5ee087ac'

// demoTimeline38017 taslaktaki sırayı kurar (en yeni önce): bugünkü deploy ve geçiş, dünkü pipeline, MR, test, migration ve
// ilk konuşmanın 126 okuma/düzenleme satırı.
export function demoTimeline38017(now: Date): TimelineEntry[] {
  eventSeq = 0
  transitionSeq = 0
  const y = 26 * 60 // "dün" satırlarının tabanı (dakika önce)
  const entries: TimelineEntry[] = [
    transitionEntry(ago(now, 25), 'Code Review', 'Testing'),
    eventEntry(CHAT1, ago(now, 55), 'deploy', "Stage'e deploy etti: v16.3.42-stage ✓", { tool_name: 'mcp__jenkins__getBuild', mcp_server: 'jenkins' }),
    eventEntry(CHAT1, ago(now, y), 'pipeline', "Pipeline sonarqube'da düştü, düzeltti ✓"),
    eventEntry(CHAT1, ago(now, y + 17), 'mr', 'MR açtı: hotel !7840', { tool_name: 'Bash' }),
    transitionEntry(ago(now, y + 17), 'Development', 'Code Review'),
    eventEntry(CHAT1, ago(now, y + 45), 'browser_test', 'Playwright testleri 3/3 ✓', { tool_name: 'mcp__plugin_playwright_playwright__browser_take_screenshot', mcp_server: 'plugin_playwright_playwright', refs: { screenshot: '/Users/dev/projects/.claude/screenshots/HOT-38017/yatak-secimi.png' } }),
    eventEntry(CHAT3, ago(now, y + 63), 'mr', 'MR açtı: hotel-next-js !2211', { tool_name: 'Bash' }),
    eventEntry(CHAT1, ago(now, y + 73), 'test_run', 'Unit testler ✓ · go test 412, phpunit 88', { tool_name: 'Bash' }),
    eventEntry(CHAT2, ago(now, y + 85), 'commit', 'Migration yazdı · SQL Request yok', { ok: false, tool_name: 'Bash' }),
    eventEntry(CHAT1, ago(now, y + 100), 'env_up', 'Lokal ortamı kaldırdı: Booking / Funnel hazır', { tool_name: 'mcp__agentshell__start_stack', mcp_server: 'agentshell' }),
  ]
  for (let i = 0; i < 126; i++) entries.push(eventEntry(CHAT1, ago(now, y + 110 + i), 'activity', i % 3 === 0 ? `Edit · internal/booking/file${i}.go` : `Read · internal/booking/file${i}.go`, { tool_name: i % 3 === 0 ? 'Edit' : 'Read' }))
  return entries
}

// pageTimeline demo zaman çizelgesini sunucudaki gibi süzer ve imleçle sayfalar: session o konuşmanın olaylarını ve onun yaptığı
// geçişleri (actor = kısa kimlik) bırakır; imleç son dönen satırın kimliğidir.
export function pageTimeline(all: TimelineEntry[], options: { cursor?: string; session?: string; limit?: number } = {}): TimelinePage {
  const limit = options.limit && options.limit > 0 ? Math.min(options.limit, 200) : 50
  const filtered = options.session
    ? all.filter(entry => entry.type === 'event' ? entry.event.session_id === options.session : entry.transition.actor === shortId(options.session ?? ''))
    : all
  const start = options.cursor ? filtered.findIndex(entry => entry.id === options.cursor) + 1 : 0
  const entries = filtered.slice(start, start + limit)
  return { entries, next_cursor: start + limit < filtered.length ? entries[entries.length - 1].id : '' }
}

// demoItemTimeline HOT-38017 dışındaki maddeler için son milestone'dan tek satırlık bir çizelge üretir.
export function demoItemTimeline(item: DemoWorkItem, sessionID: string, now: Date): TimelineEntry[] {
  if (!item.milestone) return []
  return [eventEntry(sessionID, ago(now, item.milestone.minutes), item.milestone.kind, item.milestone.summary, { ok: item.milestone.ok ?? true, work_item: item.key })]
}
