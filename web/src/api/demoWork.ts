import { effectiveAgentState } from '../agents'
import { dateKey, sprintRange } from '../sprints'
import type { DayAlarm, DayLane, DayTurn, DayWork, WorkDay, JourneyEvent, WorkJourney, AgentEvent, AgentEventKind, AgentSession, BoardConversation, BoardGroup, BoardItem, PhaseDuration, TimelineEntry, TimelinePage, WorkAgent, WorkBoard, WorkFieldChange, WorkGroupID, WorkItem, WorkItemConversation, WorkItemDetail, WorkItemPatch, WorkPhase, WorkRecord, WorkRef, WorkSprint, WorkStep, WorkStepStatus, WorkUpdate } from '../types'

// Demo iş maddesi verisi: iki onaylı taslağı (tahta ve madde sayfası) yansıtır. Tüm zamanlar `now`a göredir.

export type DemoSession = Omit<AgentSession, 'effective_state'>

export interface DemoWorkItem {
  key: string
  title: string
  status: string
  // phase Jira durumundan türeyen fazdır; agentshellPhase kullanıcının seçtiği fazdır (doluysa tahta onu kullanır).
  phase: WorkPhase
  agentshellPhase?: WorkPhase | ''
  blocked?: boolean
  blocked_reason?: string
  // Madde kaydından gelen kart alanları (demoyu kuran DemoApi doldurur).
  statusNote?: string
  blockedBy?: string
  // parent üst maddenin anahtarı (sayfada üst madde ve kardeş düğümü); journey Yolculuk panelinin son MR/deploy olayları.
  parent?: string
  journey?: WorkJourney
  // last_milestone `minutes` dakika önce `summary` ile gerçekleşmiştir.
  // Tarihler (kaç gün önce): başlangıç, bitiş ve bloklu dönemler (endDaysAgo yoksa dönem sürüyor). Sprint süzgeci ve madde sayfasındaki tarihler bunlardan gelir.
  startedDaysAgo?: number
  liveDaysAgo?: number
  doneDaysAgo?: number
  // explicit hangi tarihlerin elle yazıldığını söyler (madde sayfası "elle yazıldı" der).
  explicit?: { started?: boolean; live?: boolean; done?: boolean }
  blockedPeriods?: { startDaysAgo: number; endDaysAgo?: number }[]
  milestone?: { minutes: number; kind: AgentEventKind; summary: string; ok?: boolean }
}

export const demoWorkItems: DemoWorkItem[] = [
  { key: 'HOT-39734', title: 'NEXO webhook', status: 'Development', phase: 'development', startedDaysAgo: 8, blockedPeriods: [{ startDaysAgo: 8, endDaysAgo: 6 }, { startDaysAgo: 2 }], blocked: true, blocked_reason: 'DevOps SQL Request bekliyor', parent: 'HOT-39700' },
  { key: 'HOT-40480', startedDaysAgo: 12, title: 'White label affiliate', status: 'Code Review', phase: 'review', milestone: { minutes: 60, kind: 'mr', summary: 'MR !7861 açıldı' } },
  { key: 'HOT-40093', startedDaysAgo: 5, title: 'Alt bölge vitrin sıralaması', status: 'In Development', phase: 'development', milestone: { minutes: 20, kind: 'browser_test', summary: 'Playwright 5/5 ✓' } },
  { key: 'HOT-38017', title: 'Yatak tipi ve adedi', status: 'Testing', phase: 'testing', startedDaysAgo: 3, milestone: { minutes: 180, kind: 'deploy', summary: "stage'e deploy · v16.3.42-stage" },
    journey: { mr: { at: new Date(Date.now() - 30 * 3600_000).toISOString(), summary: 'MR açtı: hotel !7840', ok: true, url: 'https://git.example.com/EnuygunCom/hotel/-/merge_requests/7840' }, deploy_stage: { at: new Date(Date.now() - 3 * 3600_000).toISOString(), summary: "Stage'e deploy etti: stage-deployer #1288 ✓", ok: true, version: 'v16.3.42-stage' } } },
  { key: 'HOT-40499', title: 'Misafir badge', status: 'UAT', phase: 'uat', milestone: { minutes: 1500, kind: 'deploy', summary: 'canlıda · v14.112.0' } },
  { key: 'HOT-41171', title: 'B2B OTS acente bildirimleri', status: 'Doğrulamaya Hazır', phase: 'uat', milestone: { minutes: 150, kind: 'commit', summary: 'mcp-hub: acente bildirim şablonu eklendi' } },
  { key: 'HOT-39100', title: 'Eski ekran düzeltmesi', status: 'Done', phase: 'live', startedDaysAgo: 60, doneDaysAgo: 45 },
  { key: 'HOT-39880', title: 'Kampanya e-posta şablonu', status: '', phase: 'unknown' },
  { key: 'HOT-39200', title: 'Dil seçici düzeltmesi', status: 'Done', phase: 'live', startedDaysAgo: 40, liveDaysAgo: 4, doneDaysAgo: 3, milestone: { minutes: 3 * 24 * 60, kind: 'deploy', summary: 'canlıda · v14.109.2' } },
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

// effectivePhase sunucudaki EffectivePhase gibi: AgentShell fazı doluysa o, değilse Jira fazı.
const effectivePhase = (item: DemoWorkItem): WorkPhase => item.agentshellPhase || item.phase

const groupOf = (item: DemoWorkItem): WorkGroupID => {
  const phase = effectivePhase(item)
  if (phase === 'live') return 'done'
  if (item.blocked) return 'blocked'
  switch (phase) {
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

const conversationOf = (item: AgentSession): BoardConversation => ({ id: item.id, title: item.title, short_id: shortId(item.id), state: item.effective_state, color: item.color, ...(item.web_run ? { web_run: true } : {}) })

// demoDefaultPhaseMap sunucudaki yerleşik durum eşlemesidir (Ayarlar'daki tablonun ilk hâli).
export const demoDefaultPhaseMap = (): Record<string, string> => ({
  Backlog: 'todo', 'To Do': 'todo', Open: 'todo', New: 'todo', Reopened: 'todo', 'Selected for Development': 'todo', 'Ready for Development': 'todo',
  Development: 'development', 'In Development': 'development', 'In Progress': 'development', 'Code Review': 'review', Testing: 'testing',
  UAT: 'uat', 'Ready for Deployment': 'uat', Control: 'uat', W4D: 'uat', 'Doğrulamaya Hazır': 'uat', Done: 'live', Closed: 'live', Resolved: 'live',
})

// demoBoard bağlara göre tahtayı kurar: onay bekleyen konuşma, bloklu madde ve sessiz madde bekleme nedenidir (sunucudaki v1 kuralları).
// stepCardOf kartın "Adım 2/3 · Deployment" alanlarıdır (planı ve current adımı varsa).
const stepCardOf = (steps: WorkStep[] = []) => {
  const current = steps.find(step => step.status === 'current')
  return steps.length && current ? { steps_total: steps.length, step_index: current.position, step_title: current.title } : {}
}

const DAY_MS = 24 * 3600_000
const daysAgo = (now: Date, days: number) => new Date(now.getTime() - days * DAY_MS)

// demoSprintMembership sunucudaki kuralı izler: aralıkta bir şey olduysa (kilometre taşı, başlangıç, bitiş, bloklanma) ya da madde o sırada açıksa üyedir.
function demoSprintCard(item: DemoWorkItem, range: { from: Date; to: Date }, now: Date): { member: boolean; events: ('started' | 'live' | 'done' | 'blocked')[] } {
  const inRange = (date?: Date) => !!date && date >= range.from && date < range.to
  const started = item.startedDaysAgo !== undefined ? daysAgo(now, item.startedDaysAgo) : undefined
  const done = item.doneDaysAgo !== undefined ? daysAgo(now, item.doneDaysAgo) : undefined
  const live = item.liveDaysAgo !== undefined ? daysAgo(now, item.liveDaysAgo) : undefined
  const events: ('started' | 'live' | 'done' | 'blocked')[] = []
  if (inRange(started)) events.push('started')
  if (inRange(live)) events.push('live')
  if (inRange(done)) events.push('done')
  if ((item.blockedPeriods ?? []).some(period => inRange(daysAgo(now, period.startDaysAgo)))) events.push('blocked')
  const milestone = item.milestone ? new Date(now.getTime() - item.milestone.minutes * 60_000) : undefined
  const firstSeen = started ?? daysAgo(now, 7)
  const open = firstSeen < range.to && (!done || done >= range.from)
  return { member: events.length > 0 || inRange(milestone) || open, events }
}

const demoHolder = (item: DemoWorkItem, now: Date): BoardItem['holder'] => {
  const since = (days: number) => daysAgo(now, days).toISOString()
  if (item.blocked) return { side: 'team', who: 'DevOps', since: since(8), why: item.blocked_reason }
  if (item.phase === 'testing') return { side: 'test', who: 'Test ekibi', since: since(1), why: item.status }
  if (item.phase === 'uat') return { side: 'product', who: 'Ürün', since: since(4), why: item.status }
  if (item.phase === 'review') return { side: 'review', who: 'Review', since: since(2), why: 'MR !7861 açık' }
  return { side: 'agent', who: 'Ajanda', since: since(0) }
}

export function demoBoard(items: DemoWorkItem[], sessions: DemoSession[], links: Map<string, string>, now: Date, mapped: (status: string) => boolean = () => true, sprint?: WorkSprint, stepsByKey: Record<string, WorkStep[]> = {}): WorkBoard {
  const effective = sessions.map(item => withEffective(item, now))
  const groups: BoardGroup[] = groupLabels.map(([id, label]) => ({ id, label, items: [] }))
  let waiting = 0
  const range = sprint ? sprintRange(sprint) : undefined
  for (const item of [...items].sort((a, b) => a.key.localeCompare(b.key))) {
    const sprintCard = range ? demoSprintCard(item, range, now) : undefined
    if (sprintCard && !sprintCard.member) continue
    const mine = effective.filter(candidate => links.get(candidate.id) === item.key)
    const live = mine.filter(candidate => candidate.state !== 'ended')
    const card: BoardItem = {
      key: item.key, title: item.title, status: item.status, phase: effectivePhase(item), jira_phase: item.phase, ...(item.agentshellPhase ? { agentshell_phase: item.agentshellPhase } : {}), children: [], blocked: !!item.blocked, blocked_reason: item.blocked_reason,
      url: `https://jira.example.com/browse/${item.key}`,
      ...(item.status && !mapped(item.status) ? { status_unmapped: true } : {}),
      ...stepCardOf(stepsByKey[item.key]),
      ...(sprintCard ? { ...(item.startedDaysAgo !== undefined ? { started_at: daysAgo(now, item.startedDaysAgo).toISOString() } : {}), ...(item.liveDaysAgo !== undefined ? { live_at: daysAgo(now, item.liveDaysAgo).toISOString() } : {}), ...(item.doneDaysAgo !== undefined ? { done_at: daysAgo(now, item.doneDaysAgo).toISOString() } : {}), ...(sprintCard.events.length ? { sprint_events: sprintCard.events } : {}) } : {}),
      ...(item.statusNote ? { status_note: item.statusNote.split('\n').find(line => line.trim())?.trim() ?? '' } : {}),
      ...(item.blockedBy ? { blocked_by: item.blockedBy } : {}),
      last_milestone: item.milestone ? { at: new Date(now.getTime() - item.milestone.minutes * 60_000).toISOString(), kind: item.milestone.kind, summary: item.milestone.summary, ok: item.milestone.ok ?? true } : null,
      conversations: live.map(conversationOf),
    }
    const group = groupOf(item)
    if (group !== 'done') card.holder = demoHolder(item, now)
    if (group !== 'done') {
      if (mine.some(candidate => candidate.effective_state === 'needs_approval')) card.waiting_reason = 'Onay bekleyen chat'
      else if (item.blocked) card.waiting_reason = item.blocked_reason || 'Bloklu'
      else if (mine.length && mine.every(candidate => now.getTime() - new Date(candidate.last_event_at).getTime() >= 48 * 3600_000)) card.waiting_reason = '2 gündür sessiz'
      if (card.waiting_reason) waiting++
    }
    groups.find(entry => entry.id === group)?.items.push(card)
  }
  const unlinked = effective.filter(candidate => candidate.state !== 'ended' && !links.has(candidate.id))
  return { groups, unlinked: unlinked.map(candidate => ({ ...candidate, short_id: shortId(candidate.id) })), waiting_count: waiting, jira_gaps: [{ key: 'HOT-40093', title: 'Alt bölge vitrin sıralaması', reason: "MR'lar birleşmiş ama Jira hâlâ In Development", session_id: demoWorkSessions[3].id }], ...(sprint ? { sprint } : {}) }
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

export interface DemoRecordState { record: WorkRecord; refs: WorkRef[]; updates: WorkUpdate[]; steps?: WorkStep[]; children?: string[] }

export function demoDetail(item: DemoWorkItem, sessions: DemoSession[], links: Map<string, string>, board: WorkBoard, now: Date, state: DemoRecordState, mapped: (status: string) => boolean = () => true): WorkItemDetail {
  const card = board.groups.flatMap(group => group.items).find(entry => entry.key === item.key)
  const mine: WorkItemConversation[] = sessions.filter(candidate => links.get(candidate.id) === item.key).map(candidate => ({
    agent: workAgent(candidate, now),
    links: [{ id: 1, session_id: candidate.id, key: item.key, source: 'branch', from: candidate.started_at, ...(candidate.state === 'ended' ? { to: candidate.ended_at } : {}) }],
  }))
  // Etkin olanlar önce, sonra son olaya göre yeniden eskiye.
  mine.sort((a, b) => Number(a.agent.effective_state === 'ended') - Number(b.agent.effective_state === 'ended') || b.agent.last_event_at.localeCompare(a.agent.last_event_at))
  const phaseLabels = { unknown: 'Durum bilinmiyor', todo: 'Yapılacak', development: 'Geliştirme', review: 'Code Review', testing: 'Testing', uat: 'UAT', live: 'Canlı' }
  const phase = effectivePhase(item)
  const phaseLabel = phaseLabels[phase]
  const work: WorkItem = {
    key: item.key, title: item.title, status: item.status, blocked: !!item.blocked, blocked_reason: item.blocked_reason, hidden: false, in_notes: true, source: 'note',
    updated_at: now.toISOString(), phase, phase_label: phaseLabel, jira_phase: item.phase, jira_phase_label: phaseLabels[item.phase], ...(item.agentshellPhase ? { agentshell_phase: item.agentshellPhase } : {}), ...(item.status && !mapped(item.status) ? { status_unmapped: true } : {}), url: `https://jira.example.com/browse/${item.key}`, ...(item.parent ? { parent_key: item.parent } : {}),
  }
  return {
    item: work, children: state.children ?? [], conversations: mine, phase_durations: demoDurations(item), ...(card?.waiting_reason ? { waiting_reason: card.waiting_reason } : {}),
    record: state.record, refs: state.refs, updates: state.updates.slice(0, 20), ...(item.journey ? { journey: item.journey } : {}),
    ...(item.startedDaysAgo !== undefined ? { started_at: daysAgo(now, item.startedDaysAgo).toISOString() } : {}), ...(item.liveDaysAgo !== undefined ? { live_at: daysAgo(now, item.liveDaysAgo).toISOString() } : {}), ...(item.doneDaysAgo !== undefined ? { done_at: daysAgo(now, item.doneDaysAgo).toISOString() } : {}),
    ...(item.explicit?.started ? { started_explicit: true } : {}), ...(item.explicit?.live ? { live_explicit: true } : {}), ...(item.explicit?.done ? { done_explicit: true } : {}),
    blocked_periods: (item.blockedPeriods ?? []).map(period => ({ start: daysAgo(now, period.startDaysAgo).toISOString(), ...(period.endDaysAgo !== undefined ? { end: daysAgo(now, period.endDaysAgo).toISOString() } : {}), days: Math.round(((period.endDaysAgo !== undefined ? daysAgo(now, period.endDaysAgo) : now).getTime() - daysAgo(now, period.startDaysAgo).getTime()) / DAY_MS * 10) / 10 })),
    steps: state.steps ?? [],
    blocked_total_days: (item.blockedPeriods ?? []).reduce((total, period) => total + (period.startDaysAgo - (period.endDaysAgo ?? 0)), 0),
    phase_history: [],
  }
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
    ? all.filter(entry => entry.type === 'event' ? entry.event.session_id === options.session : entry.type === 'update' ? entry.session?.id === options.session : entry.transition.actor === shortId(options.session ?? ''))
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

// ---- Madde kaydı (Durum, Sıradaki, Kim blokluyor, Açık konular, Ayrıntılar, Linkler) ve güncelleme satırları ----

export const emptyRecord = (): WorkRecord => ({ status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' })

// demoRefID sunucudaki kararlı ref_id'nin yerini tutar: anahtar ve kimlikten (adres, adressizde etiket) 12 karakterlik bir özet.
export const demoRefID = (key: string, identity: string) => {
  let hash = 5381
  for (const char of `${key}\u0000${identity}`) hash = ((hash << 5) + hash + char.charCodeAt(0)) >>> 0
  return hash.toString(16).padStart(8, '0') + (hash ^ 0x5bd1e995).toString(16).slice(-4).padStart(4, '0')
}
const refSeed = (key: string, url: string, label: string, kind: WorkRef['kind'], note: string, at: string, session = '', extra: Partial<WorkRef> = {}): WorkRef => ({ ref_id: demoRefID(key, url || `label:${label.toLowerCase()}`), key, url, label, kind, note, relation: 'related', added_at: at, ...(session ? { session_id: session } : {}), ...extra })

// demoRecords HOT-38017'nin dolu kaydını (taslaktaki yolculuk), HOT-39734'ün blokajını ve diğer maddelerin boş kaydını kurar.
export function demoRecords(now: Date): Map<string, DemoRecordState> {
  const at = (minutes: number) => ago(now, minutes)
  const states = new Map<string, DemoRecordState>()
  states.set('HOT-38017', {
    record: {
      status_note: "Testing'de: stage'e v16.3.42-stage deploy edildi, otomasyon geçti.\n- **Kalan:** UAT için PM onayı\n- **Dış bağımlılık:** [WSU-1127](https://jira.example.com/browse/WSU-1127) (yatak adedi) Wegsuite'te Backlog.",
      next_step: "PM onayı; ardından UAT'ye geçiş. Müşterinin yeni seçenekle yaptığı ilk prod rezervasyonunda admin \"İstekte bulunulan oda tipi\" sütunu kontrol edilecek.",
      blocked_by: '',
      open_points: '- Stage testi 2. tur: Wegsuite ödeme sayfası proxy 502 yüzünden kaldı\n- SQL Request DEV-21407 prod koşulumu doğrulanacak',
      details: '**Test ortamı:** stage (hot-core `v14.109.3-stage-php84.34`)\n**Claude oturumu:** bu oturum\n\n## Stage çıkışı\n| Repo | Branch | Tag |\n|---|---|---|\n| hotel (hot-core) | `stage-php84` | **v14.109.3-stage-php84.7** |\n| hotel-next-js | `stage` | v2.27.66-stage |\n\n```\ndoctrine:migrations:status\n```',
    },
    refs: [
      refSeed('HOT-38017', 'https://jira.example.com/browse/HOT-38017', 'Jira HOT-38017', 'jira', 'Epik, Testing', at(2000)),
      refSeed('HOT-38017', 'https://git.example.com/EnuygunCom/hotel/-/merge_requests/7840', 'hotel !7840', 'mr', 'Kod: master\'a merge edildi', at(1800), CHAT1),
      refSeed('HOT-38017', 'https://jenkins.example.com/job/stage-deployer/1288/', 'stage-deployer #1288', 'build', 'Stage deploy', at(60), CHAT1),
      refSeed('HOT-38017', '~/projects/.claude/lessons/search-indexes-how-it-works.md', 'search-indexes-how-it-works.md', 'doc', 'indeks nasıl çalışır', at(2000)),
      refSeed('HOT-38017', 'https://jira.example.com/browse/WSU-1127', 'Jira WSU-1127', 'jira', 'Wegsuite yatak adedi', at(1700)),
      refSeed('HOT-38017', 'https://git.example.com/EnuygunCom/hotel-next-js/-/merge_requests/2211', 'hotel-next-js !2211', 'mr', 'Detay sayfası yatak seçimi', at(1500), CHAT1),
      refSeed('HOT-38017', 'https://jenkins.example.com/job/stage-deployer/1301/', 'stage-deployer #1301', 'build', 'Next stage deploy', at(55), CHAT1),
      refSeed('HOT-38017', 'https://git.example.com/snippets/9511', 'snippet 9511', 'snippet', 'SQL Request: yatak kolonları', at(900)),
    ],
    updates: [
      { id: 3, key: 'HOT-38017', at: at(40), session_id: CHAT1, source: 'agent', summary: 'Durum, Sıradaki güncellendi', changes: [
        { field: 'status_note', before: "Code Review'da, MR !7840 açık.", after: "Testing'de: stage'e v16.3.42-stage deploy edildi, otomasyon geçti." },
        { field: 'next_step', before: 'MR onayı', after: "PM onayı; ardından UAT'ye geçiş." },
      ] },
      { id: 2, key: 'HOT-38017', at: at(26 * 60 - 20), source: 'user', summary: 'Açık konular güncellendi', changes: [{ field: 'open_points', before: '', after: '- Stage testi 2. tur: Wegsuite ödeme sayfası proxy 502 yüzünden kaldı' }] },
      { id: 1, key: 'HOT-38017', at: at(3 * 24 * 60), session_id: CHAT1, source: 'agent', summary: 'Başlık, Durum, Sıradaki, Ayrıntılar, Linkler güncellendi', changes: [
        { field: 'title', before: '', after: 'Yatak tipi ve adedi' }, { field: 'status_note', before: '', after: "Code Review'da, MR !7840 açık." }, { field: 'refs', before: '0 link', after: '4 link' },
      ] },
    ],
  })
  states.set('HOT-39734', {
    record: { ...emptyRecord(), status_note: 'Webhook gövdesi tamam; mutabakat tablosu için SQL bekleniyor.', blocked_by: 'DEV-21407' },
    refs: [
      refSeed('HOT-39734', '', 'DevOps SQL Request', 'external', "Slack'ten soruldu 02.12", at(8 * 24 * 60), CHAT1, { relation: 'blocked_by', owner: 'DevOps ekibi', since: '2026-12-02' }),
      refSeed('HOT-39734', 'https://jira.example.com/browse/AIHOT-912', 'AIHOT-912', 'analysis', 'AIDLC analiz kartı', at(9 * 24 * 60), '', { relation: 'related', status: 'in_review', title: 'NEXO analiz kartı' }),
      refSeed('HOT-39734', 'https://jira.example.com/browse/HOT-39741', 'HOT-39741', 'jira', 'Mutabakat tablosu işi', at(9 * 24 * 60), '', { relation: 'related', title: 'NEXO mutabakat tablosu' }),
      refSeed('HOT-39734', '~/projects/hotel/src/Nexo/WebhookHandler.php', 'WebhookHandler.php', 'doc', 'Webhook gövdesi buradan okundu', at(7 * 24 * 60), CHAT1, { relation: 'source' }),
      refSeed('HOT-39734', '~/projects/hotel/translations/sms.tr.yaml', 'sms.tr.yaml', 'doc', 'Bugünkü Türkçe metinler', at(7 * 24 * 60), CHAT1, { relation: 'source' }),
    ],
    updates: [],
  })
  // HOT-40093: kullanıcının anlattığı plan (SQL Request 1 tamam, Deployment şu an, SQL Request 2 sırada) ve iç içe linkler (HOT-36500, HOT-41748'in alt bileti).
  const ref40093 = (url: string, label: string, kind: WorkRef['kind'], note: string, minutes: number, extra: Partial<WorkRef> = {}) => refSeed('HOT-40093', url, label, kind, note, at(minutes), '', extra)
  const mainTicket = ref40093('https://jira.example.com/browse/HOT-41748', 'HOT-41748', 'jira', 'Ana bilet: eşleme', 3000, { title: 'Bölge eşleme' })
  // Sıralı plan: SQL Request 1 (DEV-22072) → Deployment → SQL Request 2 (DEV-22078); her adım kendi linkine bağlı.
  const sql1 = ref40093('https://jira.example.com/browse/DEV-22072', 'DEV-22072', 'jira', 'SQL Request Adım 1', 1300, { type: 'SQL Request' })
  const deployment = ref40093('', 'Deployment', 'external', 'Kod stage ve prod\'a çıkar', 1250, { type: 'Deployment', depends_on: [sql1.ref_id as string] })
  const sql2 = ref40093('https://jira.example.com/browse/DEV-22078', 'DEV-22078', 'jira', 'SQL Request Adım 2', 1200, { type: 'SQL Request', depends_on: [deployment.ref_id as string] })
  // Alt maddeler: biri link olarak da kayıtlı (tek düğüm "alt madde" kenarını taşır), HOT-41709 hiçbir yerde yok (okunur bir düğüm olarak çizilir).
  const childBackend = ref40093('https://jira.example.com/browse/HOT-41695', 'HOT-41695', 'jira', 'Backend işi: bölge ve tema vitrini + DS sıralaması, Done.', 1100, { type: 'BE Task' })
  const childTest = ref40093('https://jira.example.com/browse/HOT-41708', 'HOT-41708', 'jira', 'Manuel test alt görevi: bölge ve tema vitrini stage testi, Done.', 1000, { type: 'Test', status: 'Done' })
  states.set('HOT-40093', {
    record: { ...emptyRecord(), status_note: 'SQL Request 1 koştu; deployment bekleniyor.' },
    children: ['HOT-41695', 'HOT-41708', 'HOT-41709'],
    refs: [
      childBackend, childTest,
      mainTicket,
      ref40093('https://jira.example.com/browse/HOT-36500', 'HOT-36500', 'jira', 'Aynı kod yolu: ortak sınıf', 2900, { parent: mainTicket.ref_id, title: 'Ortak sınıf düzeltmesi' }),
      ref40093('https://git.example.com/EnuygunCom/hotel/-/merge_requests/7861', 'hotel !7861', 'mr', 'Vitrin sıralaması', 2000),
      ref40093('https://jira.example.com/browse/DEV-21407', 'DEV-21407', 'jira', 'SQL Request', 1500, { parent: mainTicket.ref_id }),
      sql1, deployment, sql2,
    ],
    updates: [],
    steps: [
      { id: '1', position: 1, title: 'SQL Request 1', status: 'done', done_at: at(1200), ref: sql1.ref_id },
      { id: '2', position: 2, title: 'Deployment', status: 'current', url: 'https://jenkins.example.com/job/stage-deployer/1301/', ref: deployment.ref_id },
      { id: '3', position: 3, title: 'SQL Request 2', status: 'todo', ref: sql2.ref_id },
    ],
  })
  // HOT-40480: iki fazlı, on iki adımlı plan ("Faz 1 · ..." / "Faz 2 · ..."); Faz 1 neredeyse bitti, şu anki adım Faz 2'de.
  const phase = (group: string, titles: string[], from: number, status: (index: number) => WorkStep['status']): WorkStep[] => titles.map((title, i) => ({ id: String(from + i), position: from + i, title: `${group} · ${title}`, status: status(from + i) }))
  states.set('HOT-40480', {
    record: emptyRecord(),
    refs: [],
    updates: [],
    steps: [
      ...phase('Faz 1', ['Branch master sync, yeni MR !1101, onaylar ve merge', 'Kök neden analizi', 'Affiliate kuralları şeması', 'Vault anahtarlarının eklenmesi', 'PHP tarafı: kayıt ve ödeme akışı', 'Next tarafı: landing middleware', 'Stage deploy ve duman testi'], 1, () => 'done'),
      ...phase('Faz 2', ['Prod SQL Request ve DevOps onayı', 'Prod deploy (hot-core, hot-next-js)', 'Meta kampanya bağlantılarının güncellenmesi, tüm landing adreslerinde etiket kontrolü', 'İlk gerçek rezervasyonda affiliate alanının doğrulanması', 'Kullanıcıya kapanış notu'], 8, position => (position < 9 ? 'done' : position === 9 ? 'current' : 'todo')),
    ],
  })
  // HOT-41171: MR ve ortam linkleri var ama hiç MR/deploy olayı görülmedi; Yolculuk şeritleri linklerden dolar.
  const mr = (repo: string, number: number, minutes: number, extra: Partial<WorkRef> = {}) => refSeed('HOT-41171', `https://git.example.com/EnuygunCom/${repo}/-/merge_requests/${number}`, `${repo} !${number}`, 'mr', `${repo} değişikliği`, at(minutes), '', extra)
  states.set('HOT-41171', {
    record: { ...emptyRecord(), status_note: 'Üç repoda MR açık; stage ortamında doğrulama bekleniyor.' },
    refs: [
      mr('b2b-ots-api', 8, 6 * 24 * 60), mr('b2b-ots-api', 9, 5 * 24 * 60), mr('b2b-ots-ui', 8, 4 * 24 * 60), mr('b2b-ots-ui', 9, 3 * 24 * 60),
      mr('mcp-hub', 262, 2 * 24 * 60), mr('mcp-hub', 268, 24 * 60), mr('mcp-hub', 294, 3 * 60, { status: 'Review bekliyor', owner: 'backend ekibi', title: 'Acente bildirim şablonu' }),
      refSeed('HOT-41171', 'https://hot-b2b-ots.example.com', 'hot-b2b-ots stage', 'env', 'Doğrulama ortamı', at(4 * 24 * 60)),
      refSeed('HOT-41171', 'https://mcp-hub.example.com', 'mcp-hub stage', 'env', 'MCP ortamı', at(2 * 24 * 60)),
      // Yedi MR ve dört Jira linki aynı ilişkide kümelenir; üçer doküman ve snippet ayrı düğüm kalır (ağ yine büyüktür).
      ...['DEV-22001', 'DEV-22002', 'WSU-1301', 'WSU-1302'].map((key, index) => refSeed('HOT-41171', `https://jira.example.com/browse/${key}`, key, 'jira', `${key} ile ilgili iş`, at((index + 1) * 600))),
      ...[1, 2, 3].map(number => refSeed('HOT-41171', `~/projects/.claude/lessons/ots-${number}.md`, `ots-${number}.md`, 'doc', 'Ders notu', at(number * 700))),
      ...[1, 2, 3].map(number => refSeed('HOT-41171', `https://git.example.com/snippets/${9600 + number}`, `snippet ${9600 + number}`, 'snippet', 'SQL Request', at(number * 800))),
    ],
    updates: [],
  })
  return states
}

const fieldLabels: [string, string][] = [['Başlık', 'title'], ['Faz', 'phase'], ['Adımlar', 'steps'], ['Başlangıç', 'started_at'], ['Canlıya çıkış', 'live_at'], ['Jira Done', 'done_at'], ['Durum', 'status_note'], ['Sıradaki', 'next_step'], ['Blokaj', 'blocked'], ['Kim blokluyor', 'blocked_by'], ['Açık konular', 'open_points'], ['Ayrıntılar', 'details'], ['Linkler', 'refs']]

const DEMO_REF_COLORS = ['blue', 'green', 'orange', 'purple', 'red', 'grey', 'teal', 'amber', 'pink', 'indigo']
const DEMO_REF_ICONS = ['db', 'rocket', 'test', 'bug', 'doc', 'link', 'flag', 'lock', 'clock']

// validateDemoRefStyle sunucudaki domain.ValidateRefStyle'ın aynısıdır: tür en çok 40 karakter, renk ve simge kapalı listeden ("none" temizler), hex yok.
function validateDemoRefStyle(type = '', color = '', icon = '') {
  if ([...type].length > 40) throw new Error('type en çok 40 karakter olabilir')
  if (color && color !== 'none' && !DEMO_REF_COLORS.includes(color)) throw new Error(`color "${color}" geçersiz: ${DEMO_REF_COLORS.join(', ')} adlarından biri olmalı (hex yok)`)
  if (icon && icon !== 'none' && !DEMO_REF_ICONS.includes(icon)) throw new Error(`icon "${icon}" geçersiz: ${DEMO_REF_ICONS.join(', ')} adlarından biri olmalı`)
}

// resolveDemoRef ham bir değeri maddenin bir linkine çözer (ref_id, etiket, adres, başlık, Jira anahtarı); self kendi ref_id'sidir ve kendine bağlanamaz.
function resolveDemoRef(raw: string, self: string, refs: WorkRef[], error: string): WorkRef {
  const value = raw.trim()
  const lower = value.toLowerCase()
  const found = refs.find(ref => ref.ref_id !== self && (ref.ref_id === value || (ref.label ?? '').toLowerCase() === lower || (/^[A-Z][A-Z0-9]+-\d+$/.test(value) && new RegExp(`/browse/${value}(?:[/?#]|$)`).test(ref.url)) || ref.url.toLowerCase() === lower || (ref.title ?? '').toLowerCase() === lower || (ref.kind === 'jira' && `${ref.label} ${ref.url}`.includes(value))))
  if (!found) throw new Error(`${error}: ${value} bu maddenin linkleri arasında yok`)
  return found
}

// hasDemoCycle bağımlılık grafında döngü ya da kendine bağ var mı (sunucudaki ValidateRefDeps).
function hasDemoCycle(refs: WorkRef[]): boolean {
  const byID = new Map(refs.map(ref => [ref.ref_id as string, ref]))
  const state = new Map<string, number>()
  const visit = (id: string): boolean => {
    if (state.get(id) === 1) return true
    if (state.get(id) === 2) return false
    state.set(id, 1)
    for (const dep of byID.get(id)?.depends_on ?? []) if (dep === id || visit(dep)) return true
    state.set(id, 2)
    return false
  }
  return refs.some(ref => visit(ref.ref_id as string))
}

// applyDemoPatch sunucudaki ApplyWorkItemRecord gibi tek işlemdir: hata olursa kayıt, linkler ve adımlar eski haline döner.
export function applyDemoPatch(state: DemoRecordState, patch: WorkItemPatch, title: { value: string }, at: string, key = '', agentPhase: { value: string } = { value: '' }, explicitDates: { value: Record<string, string> } = { value: {} }): WorkUpdate | null {
  const snapshot: { record: WorkRecord; refs: WorkRef[]; steps?: WorkStep[] } = JSON.parse(JSON.stringify({ record: state.record, refs: state.refs, steps: state.steps }))
  try { return applyDemoPatchInner(state, patch, title, at, key, agentPhase, explicitDates) } catch (error) {
    Object.assign(state.record, snapshot.record)
    state.refs.splice(0, state.refs.length, ...snapshot.refs)
    state.steps = snapshot.steps
    throw error
  }
}

// applyDemoPatchInner yalnız değişen alanları yazar, değişiklik listesini ve "<Alanlar> güncellendi" özetini döner.
function applyDemoPatchInner(state: DemoRecordState, patch: WorkItemPatch, title: { value: string }, at: string, key = '', agentPhase: { value: string } = { value: '' }, explicitDates: { value: Record<string, string> } = { value: {} }): WorkUpdate | null {
  const changes: WorkFieldChange[] = []
  // Açık tarihler (started_at, live_at, done_at): boş metin kaldırır ve türetilene döndürür.
  for (const field of ['started_at', 'live_at', 'done_at'] as const) {
    const value = patch[field]
    if (value === undefined) continue
    if (value !== '' && Number.isNaN(new Date(`${value}T12:00:00`).getTime())) throw new Error('geçersiz tarih: 2026-12-03 ya da RFC3339 olmalı')
    const before = explicitDates.value[field] ?? ''
    if (value === before) continue
    changes.push({ field, before, after: value })
    if (value) explicitDates.value[field] = value
    else delete explicitDates.value[field]
  }
  const text = (field: keyof WorkRecord, value: string | undefined) => {
    if (value === undefined) return
    const next = value.trim()
    if (next === state.record[field]) return
    changes.push({ field, before: state.record[field].slice(0, 300), after: next.slice(0, 300) })
    state.record[field] = next
  }
  if (patch.title !== undefined && patch.title.trim() !== title.value) { changes.push({ field: 'title', before: title.value, after: patch.title.trim() }); title.value = patch.title.trim() }
  if (patch.phase !== undefined && patch.phase !== agentPhase.value) { changes.push({ field: 'phase', before: agentPhase.value, after: patch.phase }); agentPhase.value = patch.phase }
  const before = state.refs.length
  let refsChanged = false
  const parentRaws = new Map<string, string>()
  const dependencyRaws = new Map<string, string[]>()
  let blockedByRef = ''
  // Stil alanları: boş değer saklananı korur, "none" temizler (sunucudaki kural).
  const styled = (next: string | undefined, stored: string | undefined) => (next === undefined || next.trim() === '' ? stored : next.trim() === 'none' ? undefined : next.trim())
  for (const add of patch.add_refs ?? []) {
    const url = add.url.trim()
    const label = (add.label ?? '').trim()
    if (!url && !(add.kind === 'external' && label)) continue
    validateDemoRefStyle(add.type?.trim(), add.color?.trim().toLowerCase(), add.icon?.trim().toLowerCase())
    const refID = demoRefID(key, url || `label:${label.toLowerCase()}`)
    const existing = state.refs.find(ref => ref.ref_id === refID)
    const clears = new Set(add.clear_fields ?? [])
    for (const name of clears) if (!['note', 'owner', 'since', 'status', 'title', 'type', 'color', 'icon'].includes(name)) throw new Error(`clear_fields "${name}" geçersiz: note, owner, since, status, title, type, color, icon adlarından biri olmalı`)
    const fields = { label, kind: add.kind ?? 'other', note: add.note ?? '' }
    if (add.parent) parentRaws.set(refID, add.parent)
    if (add.depends_on !== undefined) dependencyRaws.set(refID, add.depends_on)
    if (existing) {
      // Verilmeyen alan mevcut değeri korur (sunucudaki kural); açıkça boşaltmak için clear_fields.
      const kept = (name: string, value: string | undefined) => (clears.has(name) ? undefined : value)
      const next = { label: label || existing.label, kind: add.kind ?? existing.kind, note: kept('note', add.note || existing.note), relation: add.relation ?? existing.relation ?? 'related', owner: kept('owner', add.owner || existing.owner), since: kept('since', add.since || existing.since), status: kept('status', add.status || existing.status), title: kept('title', add.title || existing.title), type: kept('type', styled(add.type, existing.type)), color: kept('color', styled(add.color?.toLowerCase(), existing.color)), icon: kept('icon', styled(add.icon?.toLowerCase(), existing.icon)) }
      if (JSON.stringify(Object.entries(next).map(([k, v]) => [k, v ?? ''])) !== JSON.stringify(Object.entries(next).map(([k]) => [k, (existing as unknown as Record<string, unknown>)[k] ?? '']))) { Object.assign(existing, next); refsChanged = true }
    } else {
      state.refs.push({ ref_id: refID, key, url, ...fields, relation: add.relation ?? 'related', ...(add.owner ? { owner: add.owner } : {}), ...(add.since ? { since: add.since } : {}), ...(add.status ? { status: add.status } : {}), ...(add.title ? { title: add.title } : {}), ...(styled(add.type, undefined) ? { type: styled(add.type, undefined) } : {}), ...(styled(add.color?.toLowerCase(), undefined) ? { color: styled(add.color?.toLowerCase(), undefined) } : {}), ...(styled(add.icon?.toLowerCase(), undefined) ? { icon: styled(add.icon?.toLowerCase(), undefined) } : {}), added_at: at })
      refsChanged = true
      if (add.relation === 'blocked_by') blockedByRef = label || add.title || ''
    }
  }
  // Üst bağlar (sunucudaki çözümün sadeleştirilmişi): ref_id, etiket, adres ya da Jira anahtarı; "none" kaldırır.
  for (const [refID, raw] of parentRaws) {
    const target = state.refs.find(ref => ref.ref_id === refID)
    if (!target) continue
    if (raw.toLowerCase() === 'none') { if (target.parent) { delete target.parent; refsChanged = true } continue }
    const lower = raw.toLowerCase()
    const parent = state.refs.find(ref => ref.ref_id !== refID && (ref.ref_id === raw || (ref.label ?? '').toLowerCase() === lower || ref.url.toLowerCase() === lower || (ref.kind === 'jira' && `${ref.label} ${ref.url}`.includes(raw))))
    if (!parent) throw new Error(`geçersiz üst link: ${raw} bu maddenin linkleri arasında yok`)
    if (target.parent !== parent.ref_id) { target.parent = parent.ref_id; refsChanged = true }
  }
  // Bağımlılıklar: verilen liste eskinin yerine geçer (boş dizi temizler); hedefler aynı maddenin linkleridir, kendine bağ ve döngü reddedilir.
  for (const [refID, raws] of dependencyRaws) {
    const target = state.refs.find(ref => ref.ref_id === refID)
    if (!target) continue
    const ids = [...new Set(raws.map(raw => (resolveDemoRef(raw, refID, state.refs, 'geçersiz bağımlılık').ref_id as string)))]
    if (JSON.stringify(ids) === JSON.stringify(target.depends_on ?? [])) continue
    if (ids.length) target.depends_on = ids
    else delete target.depends_on
    refsChanged = true
  }
  if (hasDemoCycle(state.refs)) throw new Error('geçersiz bağımlılık: döngü ya da link kendisine bağlanamaz')
  for (const id of patch.remove_refs ?? []) {
    const index = state.refs.findIndex(ref => ref.ref_id === id || (ref.url !== '' && ref.url === id))
    if (index < 0) continue
    const [removed] = state.refs.splice(index, 1)
    // Silinen linkin bağımlılık okları ve adım bağı da düşer (sunucuda aynı işlemde).
    state.refs.forEach(ref => { if (ref.depends_on?.includes(removed.ref_id as string)) { ref.depends_on = ref.depends_on.filter(dep => dep !== removed.ref_id); if (!ref.depends_on.length) delete ref.depends_on } })
    state.steps = (state.steps ?? []).map(step => (step.ref === removed.ref_id ? { ...step, ref: undefined } : step))
    refsChanged = true
  }
  // Bloklayan bir bağ eklenince boş "kim blokluyor" metni bağın adıyla dolar (sunucudaki kural); bağı silmek blokajı kaldırmaz.
  if (blockedByRef && !state.record.blocked_by && patch.blocked_by === undefined) { changes.push({ field: 'blocked_by', before: '', after: blockedByRef }); state.record.blocked_by = blockedByRef }
  if (refsChanged) changes.push({ field: 'refs', before: `${before} link`, after: `${state.refs.length} link` })
  const stepSymbol: Record<WorkStepStatus, string> = { todo: '○', current: '●', done: '✓', skipped: '–', blocked: '!' }
  const stepsText = (list: WorkStep[]) => (list.length ? list.map(step => `${step.title} ${stepSymbol[step.status]}`).join(' · ') : '(adım yok)')
  if (patch.steps !== undefined || patch.step !== undefined) {
    const before = state.steps ?? []
    let next = [...before]
    if (patch.steps !== undefined) {
      next = patch.steps.map((input, index) => {
        const existing = before.find(step => step.id === input.id) ?? before.find(step => step.title.toLowerCase() === input.title.trim().toLowerCase())
        const status = input.status ?? 'todo'
        // Adımın linki: ref_id, etiket, adres ya da Jira anahtarı; "none" kaldırır, verilmezse eşleşen adımın eskisi kalır.
        const wanted = (input.ref ?? '').trim()
        const ref = wanted.toLowerCase() === 'none' ? undefined : wanted ? (resolveDemoRef(wanted, '', state.refs, 'geçersiz adım: adımın linki').ref_id as string) : existing?.ref
        return { id: existing?.id ?? String(Math.max(0, ...before.map(step => Number(step.id) || 0)) + index + 1), position: index + 1, title: input.title.trim(), status, ...(input.url ? { url: input.url } : {}), ...(input.note ? { note: input.note } : {}), ...(ref ? { ref } : {}), ...(status === 'done' ? { done_at: existing?.done_at ?? at } : {}) }
      })
    }
    if (patch.step) {
      const move = patch.step
      const found = next.findIndex(step => (move.id ? step.id === move.id : step.title.toLowerCase() === (move.title ?? '').trim().toLowerCase()))
      if (found < 0) throw new Error('geçersiz adım: adım bulunamadı')
      next = next.map((step, index) => index === found ? { ...step, status: move.status, ...(move.status === 'done' ? { done_at: step.done_at ?? at } : { done_at: undefined }) } : move.status === 'current' && step.status === 'current' ? { ...step, status: 'todo' as const } : step)
    }
    next = next.map((step, index) => ({ ...step, position: index + 1 }))
    if (stepsText(before) !== stepsText(next) || JSON.stringify(before.map(step => [step.id, step.url, step.note, step.ref])) !== JSON.stringify(next.map(step => [step.id, step.url, step.note, step.ref]))) {
      changes.push({ field: 'steps', before: stepsText(before).slice(0, 300), after: stepsText(next).slice(0, 300) })
      state.steps = next
    }
  }
  text('status_note', patch.status_note)
  text('next_step', patch.next_step)
  text('blocked_by', patch.blocked_by)
  text('open_points', patch.open_points)
  text('details', patch.details)
  if (!changes.length) return null
  const names = fieldLabels.filter(([, field]) => changes.some(change => change.field === field || (field === 'blocked' && change.field === 'blocked_reason'))).map(([label]) => label)
  return { id: 0, key: '', at, source: 'user', summary: `${names.join(', ')} güncellendi`, changes }
}

// demoUpdateEntries güncelleme satırlarını zaman çizelgesi satırlarına çevirir (konuşma başlığı ve rengi oturumdan gelir).
export function demoUpdateEntries(updates: WorkUpdate[], sessions: DemoSession[]): TimelineEntry[] {
  return updates.map(update => {
    const session = update.session_id ? sessions.find(candidate => candidate.id === update.session_id) : undefined
    return { type: 'update', id: `u:${String(update.id).padStart(20, '0')}`, at: update.at, session: session ? { id: session.id, title: session.title, color: session.color } : null, source: update.source, summary: update.summary, changes: update.changes }
  })
}

// demoDay takvimin deneme günüdür: bugün iki ajan çalışır, biri boştadır, birinin sohbeti kapalıdır; öteki günlerde yalnız hatırlatma vardır.
export function demoDay(date: string, sessions: DemoSession[], now: Date): WorkDay {
  const start = new Date(`${date}T00:00:00`), today = start.toDateString() === now.toDateString()
  const at = (minutes: number) => new Date(now.getTime() + minutes * 60_000).toISOString()
  const lane = (id: string, open: boolean, blocks: DayLane['blocks'], workItem?: string): DayLane => {
    const found = sessions.find(item => item.id === id)
    return { session_id: id, name: found?.title ?? id, state: open ? found?.state ?? 'your_turn' : 'ended', open, blocks, ...(workItem ? { work_item: workItem } : {}) }
  }
  const [nexo, backend, , region] = demoWorkSessions
  const alarms: DayAlarm[] = [
    { id: 'demo-hourly', session_id: backend.id, name: backend.title, open: true, key: 'HOT-40480', title: 'HOT-40480 saatlik takip', text: "HOT-40480 saatlik takip (salt okuma). MR'ın onaylarına ve pipeline'ına bak.", recurring: true, times: [at(20), at(80), at(140)], next: at(20) },
    { id: 'demo-once', session_id: nexo.id, name: nexo.title, open: false, key: 'HOT-39734', title: 'HOT-39734 mutabakat kontrolü', text: 'HOT-39734 mutabakat kontrolü: gece koşusu geldi mi?', times: [at(45)], next: at(45) },
    { id: 'demo-watch', session_id: region.id, name: region.title, open: true, title: 'Slack turu', text: 'Slack turu: yeni mesaj var mı?', recurring: true, times: [], every_minutes: 5, next: at(3) },
  ]
  const monday = new Date(start)
  monday.setDate(monday.getDate() - (monday.getDay() + 6) % 7)
  const week = Array.from({ length: 7 }, (_, index) => { const day = new Date(monday); day.setDate(day.getDate() + index); return { date: dateKey(day), alarms: day.toDateString() === now.toDateString() ? 2 : 0 } })
  if (!today) return { date, lanes: [], alarms: [], week }
  return { date, week, alarms, done: [{ key: 'HOT-39200', title: 'Dil seçici düzeltmesi', at: at(-90), what: 'Jira Done' }], lanes: [
    lane(backend.id, true, [{ key: 'HOT-40480', from: at(-150), to: at(-95) }, { key: 'HOT-40480', others: ['HOT-38017'], from: at(-60), to: at(-1) }], 'HOT-40480'),
    lane(region.id, true, [{ key: 'HOT-40093', from: at(-100), to: at(-1) }], 'HOT-40093'),
    lane(nexo.id, false, [{ key: 'HOT-39734', from: at(-120), to: at(-110) }], 'HOT-39734'),
  ] }
}

// demoDayWork deneme gününün bir parçasının içidir: uzun parçada birkaç konuşma, kısasında tek cevap vardır.
export function demoDayWork(from: string, to: string): DayWork {
  const start = Date.parse(from), span = Date.parse(to) - start, at = (part: number) => new Date(start + span * part).toISOString()
  const turns: DayTurn[] = [
    { at: at(0), from: 'user', ask: 'MR yorumlarını düzeltip pushlar mısın?', said: 'İki yorumu da düzelttim ve pushladım. Pipeline çalışıyor, bitince yazacağım.' },
    { at: at(0.3), said: 'Pipeline geçti. MR iki onay bekliyor.' },
    { at: at(0.5), from: 'agent', name: 'Nexo', ask: 'Bu değişiklik mutabakat ekranını etkiliyor mu?', said: 'Hayır, yalnız oda kartı değişti. Nexo\'ya da yazdım.' },
    { at: at(0.7), from: 'lounge', said: 'Stage tag\'ini attım, deploy sırada.' },
    { at: at(0.9), from: 'alarm', ask: 'HOT-40480 saatlik takip', said: 'Onaylar tamam, pipeline yeşil. Yeni bir şey yok.' },
  ]
  return span > 30 * 60_000 ? { turns, facts: ['2 commit', '3 test koşusu (1 başarısız)', "Stage'e deploy başlattı: stage-deployer"] } : { turns: turns.slice(0, 1), facts: ['1 commit'] }
}
