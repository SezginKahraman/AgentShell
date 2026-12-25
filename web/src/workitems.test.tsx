import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { buildTimeline, conversationSummary, CreateWorkItemDialog, createTrailingThrottle, ItemTimeline, LinkWorkItemDialog, linkErrorText, phaseBar, transitionText, updateActor, WorkBoardPage, WorkItemPage } from './workitems'
import type { AgentEvent, AgentSession, BoardGroup, BoardItem, TimelineEntry, WorkAgent, WorkBoard, WorkItemConversation, WorkItemDetail, WorkItemPatch } from './types'

// Sayfa düğmeleri kabuk başlığındaki yuvaya basılır; testte yuvayı biz koyarız.
// Çoğu test listeyi sınar: varsayılan Kart olduğundan görünümü açıkça Liste'ye alır; varsayılan ve kalıcılık ayrı bir testte sınanır.
beforeEach(() => { window.localStorage.setItem('agentshell.work.view2', 'list'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { window.localStorage.clear(); cleanup(); vi.useRealTimers(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 9, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()

const card = (key: string, patch: Partial<BoardItem> = {}): BoardItem => ({
  key, title: `${key} başlığı`, status: 'Testing', phase: 'testing', children: [], blocked: false, last_milestone: null, conversations: [], ...patch,
})
const group = (id: BoardGroup['id'], label: string, items: BoardItem[]): BoardGroup => ({ id, label, items })
const board = (patch: Partial<WorkBoard> = {}): WorkBoard => ({
  groups: [
    group('blocked', 'Bloklu', [card('HOT-1', { blocked: true, blocked_reason: 'DevOps SQL Request bekliyor', phase: 'development', waiting_reason: 'DevOps SQL Request bekliyor' })]),
    group('development', 'Geliştirme · Code Review', [
      card('HOT-2', { phase: 'review', last_milestone: { at: minutesAgo(60), summary: 'MR !7861 açıldı', kind: 'mr', ok: true }, conversations: [{ id: 'c1', title: 'Bir', short_id: 'c1', state: 'working', color: 0 }, { id: 'c2', title: 'İki', short_id: 'c2', state: 'working', color: 1 }] }),
      card('HOT-3', { phase: 'development' }),
    ]),
    group('testing', 'Testing', [card('HOT-4', { waiting_reason: 'Onay bekleyen chat', conversations: [{ id: 'c3', title: 'Üç', short_id: 'c3', state: 'needs_approval', color: 2 }] })]),
    group('uat', 'UAT · Canlıda', []),
    group('todo', 'Yapılacak', []),
    group('done', 'Tamamlananlar', [card('HOT-9', { phase: 'live' })]),
  ],
  unlinked: [], waiting_count: 2, ...patch,
})

const workAgent = (id: string, patch: Partial<WorkAgent> = {}): WorkAgent => ({
  id, short_id: id.slice(0, 8), client: 'claude-code', title: `Konuşma ${id}`, worktree: false, state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(300),
  last_event_at: minutesAgo(2), effective_state: 'working', color: 0, tracked: true, repos: [{ repo_root: '/work/hotel', branch: 'feature/HOT-1', worktree: false, last_seen_at: minutesAgo(2) }], ...patch,
})

describe('work board', () => {
  it('lists the groups in order with their counts, hides empty groups and keeps Tamamlananlar collapsed', () => {
    render(<WorkBoardPage board={board({ unlinked: [workAgent('aaaaaaaa-1')] })} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    const order = Array.from(document.querySelectorAll('[data-testid^="work-group-"]')).map(node => node.getAttribute('data-testid'))
    expect(order).toEqual(['work-group-blocked', 'work-group-development', 'work-group-testing', 'work-group-unlinked', 'work-group-done'])
    expect(screen.getByTestId('work-count-blocked')).toHaveTextContent('1')
    expect(screen.getByTestId('work-count-development')).toHaveTextContent('2')
    expect(screen.getByTestId('work-count-testing')).toHaveTextContent('1')
    expect(screen.getByTestId('work-count-unlinked')).toHaveTextContent('1')
    expect(screen.getByTestId('work-count-done')).toHaveTextContent('1')
    expect(screen.queryByTestId('work-group-uat')).not.toBeInTheDocument()
    expect(screen.queryByTestId('work-row-HOT-9')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('work-done-toggle'))
    expect(screen.getByTestId('work-row-HOT-9')).toBeInTheDocument()
  })

  it('puts items with an unknown status in their own group between UAT and Yapılacak, with a hint, instead of under Yapılacak', () => {
    const withUnknown = board({ groups: [
      group('uat', 'UAT · Canlıda', [card('HOT-4', { phase: 'uat' })]),
      group('unknown', 'Durum bilinmiyor', [card('HOT-7', { phase: 'unknown', status: '' })]),
      group('todo', 'Yapılacak', [card('HOT-8', { phase: 'todo' })]),
    ] })
    render(<WorkBoardPage board={withUnknown} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    const order = Array.from(document.querySelectorAll('[data-testid^="work-group-"]')).map(node => node.getAttribute('data-testid'))
    expect(order).toEqual(['work-group-uat', 'work-group-unknown', 'work-group-todo'])
    const unknown = screen.getByTestId('work-group-unknown')
    expect(unknown).toHaveTextContent('Durum bilinmiyor')
    expect(within(unknown).getByTestId('work-unknown-hint')).toHaveTextContent("Bir chat bu maddeyi Jira'da okuyunca durumu dolar.")
    expect(within(unknown).getByTestId('work-row-HOT-7')).toBeInTheDocument()
    const bar = within(screen.getByTestId('work-row-HOT-7')).getByTestId('phase-bar')
    for (const phase of ['development', 'review', 'testing', 'uat', 'live']) expect(within(bar).getByTestId(`phase-${phase}`)).toHaveAttribute('data-state', 'todo')
  })

  it('shows the last milestone with its age, the blocked reason, the dots and the waiting text', () => {
    render(<WorkBoardPage board={board()} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(screen.getByTestId('work-row-HOT-2')).toHaveTextContent('son: MR !7861 açıldı · 1 sa önce')
    expect(screen.getByTestId('work-row-HOT-2')).toHaveTextContent('2 chat çalışıyor')
    expect(screen.getByTestId('work-dot-c1')).toBeInTheDocument()
    expect(within(screen.getByTestId('work-row-HOT-1')).getByTestId('work-blocked')).toHaveTextContent('DevOps SQL Request bekliyor')
    expect(within(screen.getByTestId('work-row-HOT-1')).queryByTestId('work-waiting')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('work-row-HOT-4')).getByTestId('work-waiting')).toHaveTextContent('Onay bekleyen chat')
    expect(screen.getByTestId('work-row-HOT-3')).toHaveTextContent('chat yok')
    // Faz çubuğu: Code Review'daki maddede Geliştirme tamam, Code Review turuncu.
    const bar = within(screen.getByTestId('work-row-HOT-2')).getByTestId('phase-bar')
    expect(within(bar).getByTestId('phase-development')).toHaveAttribute('data-state', 'done')
    expect(within(bar).getByTestId('phase-review')).toHaveAttribute('data-state', 'current')
    expect(within(bar).getByTestId('phase-testing')).toHaveAttribute('data-state', 'todo')
  })

  it('opens the item page from a row and offers "maddeye bağla" for conversations without an item', () => {
    const onOpen = vi.fn()
    const onLink = vi.fn()
    const loose = workAgent('aaaaaaaa-1', { title: 'AgentShell' })
    render(<WorkBoardPage board={board({ unlinked: [loose] })} onOpen={onOpen} onLink={onLink} now={now} />)
    fireEvent.click(screen.getByTestId('work-row-HOT-4'))
    expect(onOpen).toHaveBeenCalledWith('HOT-4')
    const row = screen.getByTestId('work-unlinked-aaaaaaaa-1')
    expect(row).toHaveTextContent('AgentShell')
    expect(row).toHaveTextContent('aaaaaaaa')
    fireEvent.click(within(row).getByRole('button', { name: 'maddeye bağla' }))
    expect(onLink).toHaveBeenCalledWith(loose)
  })

  it('says there are no items when the board is empty', () => {
    render(<WorkBoardPage board={{ groups: [], unlinked: [], waiting_count: 0 }} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(screen.getByTestId('work-empty')).toHaveTextContent("Henüz madde yok. Bir sohbette 'HOT-123'ü AgentShell'e al' de ya da Madde ekle bağlantısını kullan.")
  })

  it('summarizes conversations by state', () => {
    const c = (state: BoardItem['conversations'][number]['state']) => ({ id: state, title: state, short_id: state, state, color: 0 })
    expect(conversationSummary([])).toBe('chat yok')
    expect(conversationSummary([c('working'), c('working')])).toBe('2 chat çalışıyor')
    expect(conversationSummary([c('working'), c('needs_approval'), c('dormant')])).toBe('3 chat · 1 çalışıyor · 1 onay bekliyor · 1 uykuda')
  })
})

describe('phase bar', () => {
  it('marks earlier phases done, the current one orange and carries the time spent in each phase', () => {
    const segments = phaseBar('testing', [
      { phase: 'development', label: 'Geliştirme', seconds: 2 * 86400, current: false },
      { phase: 'review', label: 'Code Review', seconds: 5 * 3600, current: false },
      { phase: 'testing', label: 'Testing', seconds: 3 * 3600, current: true },
    ])
    expect(segments.map(segment => segment.state)).toEqual(['done', 'done', 'current', 'todo', 'todo'])
    expect(segments.map(segment => segment.seconds)).toEqual([172800, 18000, 10800, undefined, undefined])
    expect(phaseBar('todo').every(segment => segment.state === 'todo')).toBe(true)
    expect(phaseBar('unknown').every(segment => segment.state === 'todo' && segment.seconds === undefined)).toBe(true)
    expect(phaseBar('live').every(segment => segment.state === 'done')).toBe(true)
  })
})

const event = (id: string, session: string, minutes: number, patch: Partial<AgentEvent> = {}): TimelineEntry => ({
  type: 'event', id: `e:${id}`, at: minutesAgo(minutes), event: { id, session_id: session, at: minutesAgo(minutes), ok: true, kind: 'commit', summary: `olay ${id}`, work_item: 'HOT-1', ...patch },
})
const transition = (id: number, minutes: number, patch: Partial<Extract<TimelineEntry, { type: 'transition' }>['transition']> = {}): TimelineEntry => ({
  type: 'transition', id: `t:${String(id).padStart(20, '0')}`, at: minutesAgo(minutes), transition: { id, key: 'HOT-1', at: minutesAgo(minutes), from_status: 'Code Review', to_status: 'Testing', source: 'observed', ...patch },
})

const titles: Record<string, string> = { s1: 'Birinci konuşma', s2: 'İkinci konuşma' }
const sessions = [workAgent('s1', { title: 'Birinci konuşma' }), workAgent('s2', { title: 'İkinci konuşma', color: 1 })]

describe('timeline', () => {
  it('writes the conversation title only when the speaker changes and ignores transitions between speakers', () => {
    const entries = [event('a', 's1', 10), transition(1, 11), event('b', 's1', 12), event('c', 's2', 13), event('d', 's1', 14)]
    const days = buildTimeline(entries, 'HOT-1', id => titles[id], now)
    expect(days).toHaveLength(1)
    const whos = days[0].rows.map(row => row.type === 'transition' ? '-' : row.who ?? '')
    expect(whos).toEqual(['Birinci konuşma', '-', '', 'İkinci konuşma', 'Birinci konuşma'])
    render(<ItemTimeline entries={entries} itemKey="HOT-1" agents={sessions} now={now} />)
    expect(screen.getAllByTestId('timeline-who').map(node => node.textContent)).toEqual(['Birinci konuşma', 'İkinci konuşma', 'Birinci konuşma'])
  })

  it('splits days into Bugün and Dün and starts every day with a title again', () => {
    const entries = [event('a', 's1', 10), event('b', 's1', 20), event('c', 's1', 24 * 60 + 10), event('d', 's1', 24 * 60 + 20)]
    const days = buildTimeline(entries, 'HOT-1', id => titles[id], now)
    expect(days.map(day => day.label)).toEqual(['Bugün', 'Dün'])
    expect(days[0].rows.map(row => row.type === 'event' ? row.who ?? '' : '')).toEqual(['Birinci konuşma', ''])
    expect(days[1].rows.map(row => row.type === 'event' ? row.who ?? '' : '')).toEqual(['Birinci konuşma', ''])
  })

  it('collapses consecutive activity of one conversation into a single expandable line and calls the oldest one "Başladı"', () => {
    const activity = (id: string, session: string, minutes: number) => event(id, session, minutes, { kind: 'activity', summary: `Read · ${id}.go` })
    // s1: yeni olay, üç okuma, daha eski bir olay; s2: bir olay, ondan eski tek okuma (s2'nin en eski satırı).
    const entries = [event('m', 's1', 5), activity('r1', 's1', 6), activity('r2', 's1', 7), activity('r3', 's1', 8), event('z', 's1', 9), event('n', 's2', 20), activity('x1', 's2', 21)]
    const days = buildTimeline(entries, 'HOT-1', id => titles[id], now)
    const rows = days[0].rows
    expect(rows.map(row => row.type)).toEqual(['event', 'activity', 'event', 'event', 'activity'])
    const run = rows[1]
    expect(run.type === 'activity' && run.events).toHaveLength(3)
    expect(run.type === 'activity' && run.label).toMatch(/^3 okuma ve düzenleme · /) // s1'in daha eski bir olayı var: başlangıç değil
    const started = rows[4]
    expect(started.type === 'activity' && started.label).toBe('Başladı · 1 okuma ve düzenleme')
    // Daha eski sayfa varken (complete=false) "Başladı" yazılmaz.
    const partial = buildTimeline(entries, 'HOT-1', id => titles[id], now, false)
    expect(partial[0].rows[4].type === 'activity' && partial[0].rows[4].label).toMatch(/^1 okuma ve düzenleme · /)

    render(<ItemTimeline entries={entries} itemKey="HOT-1" agents={sessions} now={now} />)
    expect(screen.getAllByTestId('timeline-activity')).toHaveLength(2)
    expect(screen.queryByText('Read · r1.go')).not.toBeInTheDocument()
    fireEvent.click(within(screen.getAllByTestId('timeline-activity')[0]).getByRole('button', { name: 'göster' }))
    expect(screen.getByText('Read · r1.go')).toBeInTheDocument()
    expect(screen.getByText('Read · r3.go')).toBeInTheDocument()
  })

  it('draws transitions blue with a dotted bar and words them like the mockup', () => {
    render(<ItemTimeline entries={[transition(1, 5), transition(2, 6, { from_status: '', to_status: 'Testing' }), transition(3, 7, { to_status: '' })]} itemKey="HOT-1" agents={sessions} now={now} />)
    const rows = screen.getAllByTestId('timeline-transition')
    expect(rows.map(row => row.textContent)).toEqual([expect.stringContaining('Jira: Code Review → Testing'), expect.stringContaining('Jira: Testing'), expect.stringContaining('Jira geçişi yapıldı')])
    for (const row of rows) {
      expect(within(row).getByTestId('timeline-transition-bar').className).toContain('border-dotted')
      expect(row.textContent).not.toBe('')
    }
    expect(rows[0].querySelector('.text-blue-text')).not.toBeNull()
    expect(transitionText({ from_status: 'A', to_status: 'B' })).toBe('Jira: A → B')
  })

  it('shows the child key on rows of a child item and colors a row by its conversation', () => {
    const entries = [event('a', 's1', 5, { work_item: 'HOT-2' }), event('b', 's1', 6), transition(1, 7, { key: 'HOT-2' })]
    render(<ItemTimeline entries={entries} itemKey="HOT-1" agents={sessions} now={now} />)
    expect(screen.getAllByTestId('timeline-child-key').map(node => node.textContent)).toEqual(['HOT-2 ·'])
    expect(within(screen.getByTestId('timeline-transition')).getByText(/HOT-2/)).toBeInTheDocument()
  })

  it('marks failed events red and links screenshots', () => {
    const entries = [event('a', 's1', 5, { ok: false, summary: 'Unit testler ✗' }), event('b', 's1', 6, { refs: { screenshot: '/x/y.png' }, summary: 'Playwright 3/3 ✓' })]
    render(<ItemTimeline entries={entries} itemKey="HOT-1" agents={sessions} now={now} screenshotHref={e => `/shot/${e.id}`} />)
    expect(screen.getByTestId('timeline-event-a').className).toContain('text-red-text')
    expect(screen.getByRole('link', { name: 'ekran görüntüsü' })).toHaveAttribute('href', '/shot/b')
  })
})

const conversation = (agent: WorkAgent): WorkItemConversation => ({ agent, links: [{ id: 1, session_id: agent.id, key: 'HOT-1', source: 'branch', from: agent.started_at }] })

function fakeApi(detail: WorkItemDetail, pages: Record<string, { entries: TimelineEntry[]; next_cursor: string }> = {}) {
  const timeline = vi.fn(async (_key: string, options: { cursor?: string; session?: string } = {}) => pages[`${options.session ?? ''}|${options.cursor ?? ''}`] ?? { entries: [], next_cursor: '' })
  const updateWorkItem = vi.fn(async (_key: string, _patch: WorkItemPatch) => detail)
  return { api: { getWorkItem: vi.fn(async () => detail), workItemTimeline: timeline, updateWorkItem }, timeline, updateWorkItem }
}

const detail = (patch: Partial<WorkItemDetail> = {}): WorkItemDetail => ({
  item: { key: 'HOT-1', title: 'Yatak tipi ve adedi', status: 'Testing', blocked: false, hidden: false, in_notes: true, source: 'note', updated_at: minutesAgo(1), phase: 'testing', phase_label: 'Testing' },
  children: [], conversations: [
    conversation(workAgent('s1', { title: 'Birinci konuşma', subagents: [{ agent_id: 'sub', agent_type: 'jira-takip', started_at: minutesAgo(5), tool_count: 2 }] })),
    conversation(workAgent('s2', { title: 'İkinci konuşma', state: 'ended', effective_state: 'ended', ended_at: new Date(2026, 11, 8, 10, 0).toISOString(), tracked: false })),
  ],
  phase_durations: [{ phase: 'development', label: 'Geliştirme', seconds: 2 * 86400, current: false }, { phase: 'review', label: 'Code Review', seconds: 5 * 3600, current: false }, { phase: 'testing', label: 'Testing', seconds: 3 * 3600, current: true }],
  record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [],
  ...patch,
})

describe('item page', () => {
  it('shows the header, the phase bar with the time spent, conversation rows and the Jira link only when the API gave a url', async () => {
    const withUrl = detail({ item: { ...detail().item, url: 'https://jira.example.com/browse/HOT-1' } })
    const { api } = fakeApi(withUrl)
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    expect(await screen.findByTestId('work-item-title')).toHaveTextContent('HOT-1 · Yatak tipi ve adedi')
    expect(screen.getByTestId('work-item-status')).toHaveTextContent('Testing')
    expect(screen.getByTestId('work-item-jira')).toHaveAttribute('href', 'https://jira.example.com/browse/HOT-1')
    expect(screen.getByTestId('phase-label-development')).toHaveTextContent('Geliştirme · 2 gün')
    expect(screen.getByTestId('phase-label-review')).toHaveTextContent('Code Review · 5 sa')
    expect(screen.getByTestId('phase-label-testing')).toHaveTextContent('Testing · 3 sa')
    expect(screen.getByTestId('phase-label-uat')).toHaveTextContent(/^UAT$/)
    expect(screen.getByTestId('work-conversation-s1')).toHaveTextContent('Claude Code')
    expect(screen.getByTestId('work-conversation-s1')).toHaveTextContent('feature/HOT-1')
    expect(screen.getByText(/alt ajan/)).toHaveTextContent('jira-takip')
    cleanup()
    const noUrl = fakeApi(detail())
    render(<WorkItemPage api={noUrl.api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('work-item-title')
    expect(screen.queryByTestId('work-item-jira')).not.toBeInTheDocument()
  })

  it('opens a conversation in the chat page from its row and offers "Yeni sohbet" for the item', async () => {
    const { api } = fakeApi(detail())
    const onOpenChat = vi.fn()
    const onNewChat = vi.fn()
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} onOpenChat={onOpenChat} onNewChat={onNewChat} now={now} />)
    await screen.findByTestId('work-conversation-s1')
    fireEvent.click(screen.getByTestId('chat-open-s1'))
    expect(onOpenChat).toHaveBeenCalledWith(expect.objectContaining({ id: 's1' }))
    fireEvent.click(screen.getByTestId('work-item-new-chat'))
    expect(onNewChat).toHaveBeenCalledTimes(1)
  })

  it('says "Durum bilinmiyor" in the header when the item has no status yet', async () => {
    const base = detail()
    const { api } = fakeApi({ ...base, item: { ...base.item, status: undefined, phase: 'unknown', phase_label: 'Durum bilinmiyor' } })
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    expect(await screen.findByTestId('work-item-status')).toHaveTextContent('Durum bilinmiyor')
  })

  it('labels ended conversations with their date and untracked ones with a small tag', async () => {
    const { api } = fakeApi(detail())
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('work-conversation-s2')
    expect(screen.getByTestId('work-conversation-s2')).toHaveTextContent('bitti · 08.12')
    expect(within(screen.getByTestId('work-conversation-s2')).getByTestId('work-untracked')).toHaveTextContent('takipte değil')
    expect(within(screen.getByTestId('work-conversation-s1')).queryByTestId('work-untracked')).not.toBeInTheDocument()
    expect(screen.getByTestId('work-conversation-s1')).toHaveTextContent('çalışıyor · 2 dk önce')
  })

  it('narrows the timeline to a conversation on click and clears the filter on the second click', async () => {
    const pages = {
      '|': { entries: [event('all-1', 's1', 5), event('all-2', 's2', 6)], next_cursor: '' },
      's2|': { entries: [event('only-2', 's2', 6)], next_cursor: '' },
    }
    const { api, timeline } = fakeApi(detail(), pages)
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('timeline-event-all-1')
    expect(screen.getByTestId('filter-conversation-s2')).toHaveAttribute('aria-pressed', 'false')
    fireEvent.click(screen.getByTestId('filter-conversation-s2'))
    await screen.findByTestId('timeline-event-only-2')
    expect(screen.queryByTestId('timeline-event-all-1')).not.toBeInTheDocument()
    expect(screen.getByTestId('filter-conversation-s2')).toHaveAttribute('aria-pressed', 'true')
    expect(timeline).toHaveBeenLastCalledWith('HOT-1', expect.objectContaining({ session: 's2' }))
    fireEvent.click(screen.getByTestId('filter-conversation-s2'))
    await screen.findByTestId('timeline-event-all-1')
    expect(screen.getByTestId('filter-conversation-s2')).toHaveAttribute('aria-pressed', 'false')
    expect(timeline).toHaveBeenLastCalledWith('HOT-1', expect.objectContaining({ session: undefined }))
  })

  it('pages older events by cursor', async () => {
    const pages = {
      '|': { entries: [event('new', 's1', 5)], next_cursor: 'e:new' },
      '|e:new': { entries: [event('old', 's1', 50)], next_cursor: '' },
    }
    const { api } = fakeApi(detail(), pages)
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('timeline-event-new')
    fireEvent.click(screen.getByTestId('work-events-more'))
    await screen.findByTestId('timeline-event-old')
    expect(screen.queryByTestId('work-events-more')).not.toBeInTheDocument()
  })

  it('refetches the item and the first page when the refresh token changes', async () => {
    const { api, timeline } = fakeApi(detail(), { '|': { entries: [event('a', 's1', 5)], next_cursor: '' } })
    const view = render(<WorkItemPage api={api} itemKey="HOT-1" refreshToken={0} onBack={() => undefined} now={now} />)
    await screen.findByTestId('timeline-event-a')
    expect(timeline).toHaveBeenCalledTimes(1)
    view.rerender(<WorkItemPage api={api} itemKey="HOT-1" refreshToken={1} onBack={() => undefined} now={now} />)
    await waitFor(() => expect(timeline).toHaveBeenCalledTimes(2))
    expect(api.getWorkItem).toHaveBeenCalledTimes(2)
  })
})

describe('trailing throttle', () => {
  it('collapses a burst of signals into one call one second after the first signal', () => {
    vi.useFakeTimers()
    const fn = vi.fn()
    const throttle = createTrailingThrottle(fn, 1000)
    throttle.call(); throttle.call()
    vi.advanceTimersByTime(400)
    throttle.call()
    expect(fn).not.toHaveBeenCalled()
    vi.advanceTimersByTime(600)
    expect(fn).toHaveBeenCalledTimes(1)
    throttle.call()
    vi.advanceTimersByTime(1000)
    expect(fn).toHaveBeenCalledTimes(2)
    throttle.call()
    throttle.cancel()
    vi.advanceTimersByTime(2000)
    expect(fn).toHaveBeenCalledTimes(2)
  })
})

describe('link dialog', () => {
  const agent: Pick<AgentSession, 'id' | 'title' | 'work_item'> = { id: 'aaaaaaaa-1', title: 'AgentShell' }
  const suggestions = [{ key: 'HOT-38017', title: 'Yatak tipi ve adedi' }, { key: 'HOT-40093', title: 'Alt bölge vitrin sıralaması' }]

  it('suggests board items, validates the key and links', async () => {
    const onLink = vi.fn(async () => undefined)
    const onClose = vi.fn()
    render(<LinkWorkItemDialog agent={agent} suggestions={suggestions} onClose={onClose} onLink={onLink} />)
    expect(screen.queryByTestId('link-remove')).not.toBeInTheDocument()
    fireEvent.change(screen.getByTestId('link-key-input'), { target: { value: 'vitrin' } })
    expect(within(screen.getByTestId('link-suggestions')).getAllByRole('button')).toHaveLength(1)
    fireEvent.click(within(screen.getByTestId('link-suggestions')).getByRole('button'))
    expect(screen.getByTestId('link-key-input')).toHaveValue('HOT-40093')
    fireEvent.change(screen.getByTestId('link-key-input'), { target: { value: 'bozuk' } })
    fireEvent.click(screen.getByTestId('link-submit'))
    expect(screen.getByTestId('link-error')).toHaveTextContent('HOT-123 biçiminde')
    expect(onLink).not.toHaveBeenCalled()
    fireEvent.change(screen.getByTestId('link-key-input'), { target: { value: 'hot-40093' } })
    fireEvent.click(screen.getByTestId('link-submit'))
    await waitFor(() => expect(onLink).toHaveBeenCalledWith('HOT-40093'))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
  })

  it('offers "Bağlantıyı kaldır" for a linked conversation and clears with an empty key', async () => {
    const onLink = vi.fn(async () => undefined)
    render(<LinkWorkItemDialog agent={{ ...agent, work_item: 'HOT-1' }} suggestions={suggestions} onClose={() => undefined} onLink={onLink} />)
    fireEvent.click(screen.getByTestId('link-remove'))
    await waitFor(() => expect(onLink).toHaveBeenCalledWith(''))
  })

  it('explains a 409 as "not tracked" and keeps the dialog open', async () => {
    const conflict = Object.assign(new Error('konuşma takipte değil'), { status: 409 })
    const onClose = vi.fn()
    render(<LinkWorkItemDialog agent={agent} suggestions={[]} onClose={onClose} onLink={async () => { throw conflict }} />)
    fireEvent.change(screen.getByTestId('link-key-input'), { target: { value: 'HOT-1' } })
    await act(async () => { fireEvent.click(screen.getByTestId('link-submit')) })
    expect(await screen.findByTestId('link-error')).toHaveTextContent('Bu sohbet takipte değil; önce /agentshell:track yaz.')
    expect(onClose).not.toHaveBeenCalled()
    expect(linkErrorText(new Error('başka'))).toBe('başka')
  })
})

const record = (patch: Partial<WorkItemDetail['record']> = {}) => ({ status_note: '', next_step: '', blocked_by: '', open_points: '', details: '', ...patch })
const update = (id: number, minutes: number, patch: Partial<Extract<TimelineEntry, { type: 'update' }>> = {}): TimelineEntry => ({
  type: 'update', id: `u:${String(id).padStart(20, '0')}`, at: minutesAgo(minutes), session: null, source: 'user', summary: 'Durum güncellendi',
  changes: [{ field: 'status_note', before: 'Eski durum', after: 'Yeni durum' }], ...patch,
})

describe('timeline update rows', () => {
  it('names the writer: conversation title, "Sen" or "Bir sohbet"', () => {
    expect(updateActor({ source: 'agent', session: { title: 'Birinci konuşma' } })).toBe('Birinci konuşma')
    expect(updateActor({ source: 'user', session: null })).toBe('Sen')
    expect(updateActor({ source: 'agent', session: null })).toBe('Bir sohbet')
    const entries = [
      update(4, 5, { source: 'agent', session: { id: 's1', title: 'Birinci konuşma', color: 2 } }),
      update(3, 6, { source: 'agent' }),
      update(2, 7),
      update(1, 8, { source: 'user', summary: 'Başlık, Durum güncellendi' }),
    ]
    render(<ItemTimeline entries={entries} itemKey="HOT-1" agents={sessions} now={now} />)
    expect(screen.getAllByTestId('timeline-who').map(node => node.textContent)).toEqual(['Birinci konuşma', 'Bir sohbet', 'Sen'])
    expect(screen.getAllByTestId('timeline-update-summary')[3]).toHaveTextContent('Başlık, Durum güncellendi') // aynı konuşan (Sen) için başlık bir kez yazılır
  })

  it('shows the conversation color on agent rows and expands to before and after per changed field', () => {
    const entry = update(1, 5, { source: 'agent', session: { id: 's2', title: 'İkinci konuşma', color: 1 }, changes: [
      { field: 'status_note', before: '', after: 'Testte' }, { field: 'refs', before: '2 link', after: '3 link' }, { field: 'blocked_by', before: 'DEV-1', after: '' },
    ] })
    render(<ItemTimeline entries={[entry]} itemKey="HOT-1" agents={sessions} now={now} />)
    const row = screen.getByTestId('timeline-update')
    expect(row).toHaveAttribute('data-source', 'agent')
    expect(within(row).getByTestId('timeline-bar').style.borderLeftColor).not.toBe('')
    expect(screen.queryByTestId('timeline-update-changes')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('timeline-update-toggle'))
    const changes = screen.getByTestId('timeline-update-changes')
    expect(changes).toHaveTextContent('Durum')
    expect(changes).toHaveTextContent('Linkler')
    expect(changes).toHaveTextContent('Kim blokluyor')
    expect(within(changes).getAllByTestId('update-before').map(node => node.textContent)).toEqual(['(boş)', '2 link', 'DEV-1'])
    expect(within(changes).getAllByTestId('update-after').map(node => node.textContent)).toEqual(['Testte', '3 link', '(boş)'])
    fireEvent.click(screen.getByTestId('timeline-update-toggle'))
    expect(screen.queryByTestId('timeline-update-changes')).not.toBeInTheDocument()
  })

  it('renders change text as plain text, never as markup', () => {
    const entry = update(1, 5, { changes: [{ field: 'details', before: '', after: '<img src=x onerror=alert(1)>' }] })
    const { container } = render(<ItemTimeline entries={[entry]} itemKey="HOT-1" agents={sessions} now={now} />)
    fireEvent.click(screen.getByTestId('timeline-update-toggle'))
    expect(container.querySelector('img')).toBeNull()
    expect(screen.getByTestId('update-after')).toHaveTextContent('<img src=x onerror=alert(1)>')
  })
})

describe('item record', () => {
  it('shows the full status as Markdown, the other sections and one-line hints for empty ones', async () => {
    const long = 'Birinci satır\n' + Array.from({ length: 30 }, (_, i) => `- madde ${i}`).join('\n')
    const { api } = fakeApi(detail({ record: record({ status_note: long, next_step: 'PM onayı', open_points: '- soru 1\n- soru 2', details: '## Ortam\nstage' }) }))
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    const status = await screen.findByTestId('record-status')
    expect(status).toHaveTextContent('Birinci satır')
    expect(status.querySelectorAll('li')).toHaveLength(30)
    expect(screen.getByTestId('record-next')).toHaveTextContent('PM onayı')
    expect(screen.getByTestId('record-open').querySelectorAll('li')).toHaveLength(2)
    // Ayrıntılar kapalı gelir, açılınca Markdown çizilir.
    expect(screen.getByTestId('record-details')).not.toHaveTextContent('Ortam')
    fireEvent.click(screen.getByTestId('record-details-toggle'))
    expect(screen.getByTestId('record-details')).toHaveTextContent('Ortam')
    // Bloklu olmayan maddede blokaj bandı yoktur; ipucu ⓘ içindedir.
    expect(screen.queryByTestId('record-blocked')).not.toBeInTheDocument()
    expect(screen.getByTestId('record-refs-empty')).toHaveTextContent("Sohbetten 'maddenin güncel halini AgentShell'e yaz' diyebilirsin.")
    expect(within(screen.getByTestId('record-refs-empty')).getByRole('button', { name: 'Linkler nasıl dolar' })).toBeInTheDocument()
  })

  it('shows the blocker band only when the item is blocked, and offers "+ Blokaj ekle" otherwise', async () => {
    const base = detail()
    const { api: free } = fakeApi({ ...base, item: { ...base.item, blocked: false, blocked_reason: undefined }, record: { ...base.record, blocked_by: '' } })
    render(<WorkItemPage api={free} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('record-refs')
    expect(screen.queryByTestId('record-blocked')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('record-blocked-add'))
    expect(screen.getByTestId('record-blocked-by-input')).toBeInTheDocument()
    cleanup()
    const { api: blocked } = fakeApi({ ...base, item: { ...base.item, blocked: true, blocked_reason: 'SQL bekliyor' }, record: { ...base.record, blocked_by: 'DEV-21407' } })
    render(<WorkItemPage api={blocked} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    expect(await screen.findByTestId('record-blocked-view')).toHaveTextContent('DEV-21407 · SQL bekliyor')
    expect(screen.queryByTestId('record-blocked-add')).not.toBeInTheDocument()
  })

  it('limits Linkler to five rows with "Tümünü göster (N)" and collapses again', async () => {
    const base = detail()
    const refs = Array.from({ length: 8 }, (_, i) => ({ key: 'HOT-1', url: `https://example.com/${i}`, label: `Link ${i}`, kind: 'doc' as const, note: '', added_at: new Date(now.getTime() - i * 60000).toISOString() }))
    const { api } = fakeApi({ ...base, refs })
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('record-refs')
    expect(screen.getAllByTestId('record-ref-row')).toHaveLength(5)
    fireEvent.click(screen.getByRole('button', { name: 'Tümünü göster (8)' }))
    expect(screen.getAllByTestId('record-ref-row')).toHaveLength(8)
    fireEvent.click(screen.getByRole('button', { name: 'Daha az göster' }))
    expect(screen.getAllByTestId('record-ref-row')).toHaveLength(5)
  })

  it('edits a section with Kaydet and puts the returned item on the page, or cancels with Vazgeç', async () => {
    const { api, updateWorkItem } = fakeApi(detail({ record: record({ status_note: 'Eski durum' }) }))
    const saved = detail({ record: record({ status_note: 'Yeni durum' }) })
    updateWorkItem.mockResolvedValueOnce(saved)
    const onChanged = vi.fn()
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} onChanged={onChanged} now={now} />)
    await screen.findByTestId('record-status')
    fireEvent.click(screen.getByTestId('record-status-edit'))
    expect(screen.getByTestId('record-status-input')).toHaveValue('Eski durum')
    fireEvent.click(screen.getByTestId('record-status-cancel'))
    expect(screen.queryByTestId('record-status-input')).not.toBeInTheDocument()
    expect(updateWorkItem).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('record-status-edit'))
    fireEvent.change(screen.getByTestId('record-status-input'), { target: { value: 'Yeni durum' } })
    fireEvent.click(screen.getByTestId('record-status-save'))
    await waitFor(() => expect(screen.getByTestId('record-status')).toHaveTextContent('Yeni durum'))
    expect(updateWorkItem).toHaveBeenCalledWith('HOT-1', { status_note: 'Yeni durum' })
    expect(onChanged).toHaveBeenCalled()
    expect(screen.queryByTestId('record-status-input')).not.toBeInTheDocument()
  })

  it('keeps the editor open and shows the error when saving fails', async () => {
    const { api, updateWorkItem } = fakeApi(detail())
    updateWorkItem.mockRejectedValueOnce(new Error('sunucu hatası'))
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('record-next')
    fireEvent.click(screen.getByTestId('record-next-edit'))
    fireEvent.change(screen.getByTestId('record-next-input'), { target: { value: 'x' } })
    fireEvent.click(screen.getByTestId('record-next-save'))
    expect(await screen.findByTestId('record-next-error')).toHaveTextContent('sunucu hatası')
    expect(screen.getByTestId('record-next-input')).toHaveValue('x')
  })

  it('edits "Kim blokluyor" with its reason and clears the block when both are emptied', async () => {
    const { api, updateWorkItem } = fakeApi(detail({ item: { ...detail().item, blocked: true, blocked_reason: 'SQL bekliyor' }, record: record({ blocked_by: 'DEV-21407' }) }))
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    expect(await screen.findByTestId('record-blocked-view')).toHaveTextContent('DEV-21407 · SQL bekliyor')
    fireEvent.click(screen.getByTestId('record-blocked-edit'))
    fireEvent.change(screen.getByTestId('record-blocked-by-input'), { target: { value: 'DevOps' } })
    fireEvent.click(screen.getByTestId('record-blocked-save'))
    await waitFor(() => expect(updateWorkItem).toHaveBeenLastCalledWith('HOT-1', { blocked_by: 'DevOps', blocked_reason: 'SQL bekliyor', blocked: true }))
    fireEvent.click(screen.getByTestId('record-blocked-edit'))
    fireEvent.change(screen.getByTestId('record-blocked-by-input'), { target: { value: '' } })
    fireEvent.change(screen.getByTestId('record-blocked-reason-input'), { target: { value: '' } })
    fireEvent.click(screen.getByTestId('record-blocked-save'))
    await waitFor(() => expect(updateWorkItem).toHaveBeenLastCalledWith('HOT-1', { blocked_by: '', blocked_reason: '', blocked: false }))
  })

  it('lists links with label, kind and note, shows local paths as code, adds and removes links', async () => {
    const refs = [
      { key: 'HOT-1', url: 'https://jira.example.com/browse/HOT-1', label: 'Jira HOT-1', kind: 'jira' as const, note: 'Epik', added_at: minutesAgo(10) },
      { key: 'HOT-1', url: '~/projects/.claude/lessons/a.md', label: 'a.md', kind: 'doc' as const, note: 'indeks nasıl çalışır', added_at: minutesAgo(9) },
      { key: 'HOT-1', url: 'javascript:alert(1)', label: 'kötü', kind: 'other' as const, note: '', added_at: minutesAgo(8) },
    ]
    const { api, updateWorkItem } = fakeApi(detail({ refs }))
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await screen.findByTestId('record-refs')
    const rows = screen.getAllByTestId('record-ref-row')
    expect(rows).toHaveLength(3)
    const link = within(rows[0]).getByRole('link', { name: 'Jira HOT-1' })
    expect(link).toHaveAttribute('href', 'https://jira.example.com/browse/HOT-1')
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    expect(within(rows[0]).getByTestId('ref-kind')).toHaveTextContent('Jira')
    expect(rows[0]).toHaveTextContent('Epik')
    expect(within(rows[1]).getByTestId('ref-path')).toHaveTextContent('~/projects/.claude/lessons/a.md')
    expect(within(rows[1]).queryByRole('link')).not.toBeInTheDocument()
    expect(within(rows[2]).queryByRole('link')).not.toBeInTheDocument()
    expect(within(rows[2]).getByTestId('ref-path')).toHaveTextContent('javascript:alert(1)')

    fireEvent.click(within(rows[1]).getByTestId('ref-remove'))
    await waitFor(() => expect(updateWorkItem).toHaveBeenLastCalledWith('HOT-1', { remove_refs: ['~/projects/.claude/lessons/a.md'] }))

    fireEvent.click(screen.getByTestId('record-refs-add'))
    fireEvent.click(screen.getByTestId('ref-save'))
    expect(screen.getByTestId('ref-error')).toHaveTextContent('Adres boş olamaz')
    fireEvent.change(screen.getByTestId('ref-url-input'), { target: { value: 'https://git.example.com/hotel/-/merge_requests/1' } })
    fireEvent.change(screen.getByTestId('ref-label-input'), { target: { value: 'hotel !1' } })
    fireEvent.change(screen.getByTestId('ref-kind-select'), { target: { value: 'mr' } })
    fireEvent.change(screen.getByTestId('ref-note-input'), { target: { value: 'Kod' } })
    fireEvent.click(screen.getByTestId('ref-save'))
    await waitFor(() => expect(updateWorkItem).toHaveBeenLastCalledWith('HOT-1', { add_refs: [{ url: 'https://git.example.com/hotel/-/merge_requests/1', label: 'hotel !1', kind: 'mr', note: 'Kod', relation: 'related' }] }))
  })
})

describe('board card record and board actions', () => {
  it('shows only the first line of Durum on a card, truncated, and "Kim blokluyor" on blocked cards', () => {
    const withRecord = board({ groups: [
      group('blocked', 'Bloklu', [card('HOT-1', { blocked: true, blocked_reason: 'SQL bekliyor', blocked_by: 'DEV-21407', status_note: 'Webhook tamam' })]),
      group('testing', 'Testing', [card('HOT-2', { status_note: 'Çok uzun bir durum cümlesi '.repeat(10) }), card('HOT-3')]),
    ] })
    render(<WorkBoardPage board={withRecord} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(within(screen.getByTestId('work-row-HOT-1')).getByTestId('work-status-note')).toHaveTextContent('Webhook tamam')
    expect(within(screen.getByTestId('work-row-HOT-1')).getByTestId('work-blocked-by')).toHaveTextContent('Kim blokluyor: DEV-21407')
    const note = within(screen.getByTestId('work-row-HOT-2')).getByTestId('work-status-note')
    expect(note.className).toContain('line-clamp-2')
    expect(note).toHaveAttribute('title', expect.stringContaining('Çok uzun'))
    expect(within(screen.getByTestId('work-row-HOT-3')).queryByTestId('work-status-note')).not.toBeInTheDocument()
  })

  it('makes "Yeni sohbet" the main action next to a secondary "Madde ekle"', () => {
    const onNewChat = vi.fn()
    const onOpenChat = vi.fn()
    const loose = workAgent('aaaaaaaa-1', { title: 'AgentShell' })
    render(<WorkBoardPage board={board({ unlinked: [loose] })} onOpen={() => undefined} onLink={() => undefined} onCreate={() => undefined} onNewChat={onNewChat} onOpenChat={onOpenChat} now={now} />)
    const main = screen.getByTestId('work-new-chat')
    expect(main).toHaveTextContent('Yeni sohbet')
    expect(main.className).toContain('bg-accent')
    expect(screen.getByTestId('work-create-open')).toHaveTextContent('Madde ekle')
    expect(screen.getByTestId('work-create-open').className).not.toContain('bg-accent')
    fireEvent.click(main)
    expect(onNewChat).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByTestId('chat-open-aaaaaaaa-1'))
    expect(onOpenChat).toHaveBeenCalledWith(loose)
  })

  it('offers "Madde ekle" and no notes import', () => {
    const onCreate = vi.fn()
    render(<WorkBoardPage board={board()} onOpen={() => undefined} onLink={() => undefined} onCreate={onCreate} now={now} />)
    fireEvent.click(screen.getByTestId('work-create-open'))
    expect(onCreate).toHaveBeenCalledTimes(1)
    expect(screen.queryByTestId('work-import-open')).not.toBeInTheDocument()
    expect(screen.queryByText(/Notlardan içe al/)).not.toBeInTheDocument()
  })
})

describe('create dialog', () => {
  it('validates the key and title and creates the item', async () => {
    const onCreate = vi.fn(async () => undefined)
    const onClose = vi.fn()
    render(<CreateWorkItemDialog onClose={onClose} onCreate={onCreate} />)
    fireEvent.change(screen.getByTestId('create-key-input'), { target: { value: 'bozuk' } })
    fireEvent.click(screen.getByTestId('create-submit'))
    expect(screen.getByTestId('create-error')).toHaveTextContent('HOT-123 biçiminde')
    fireEvent.change(screen.getByTestId('create-key-input'), { target: { value: 'hot-500' } })
    fireEvent.click(screen.getByTestId('create-submit'))
    expect(screen.getByTestId('create-error')).toHaveTextContent('Başlık boş olamaz')
    fireEvent.change(screen.getByTestId('create-title-input'), { target: { value: ' Yeni madde ' } })
    fireEvent.click(screen.getByTestId('create-submit'))
    await waitFor(() => expect(onCreate).toHaveBeenCalledWith('HOT-500', 'Yeni madde'))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
  })

  it('explains a 409 as "already on the board"', async () => {
    const conflict = Object.assign(new Error('madde zaten var'), { status: 409 })
    render(<CreateWorkItemDialog onClose={() => undefined} onCreate={async () => { throw conflict }} />)
    fireEvent.change(screen.getByTestId('create-key-input'), { target: { value: 'HOT-1' } })
    fireEvent.change(screen.getByTestId('create-title-input'), { target: { value: 'x' } })
    await act(async () => { fireEvent.click(screen.getByTestId('create-submit')) })
    expect(await screen.findByTestId('create-error')).toHaveTextContent('Bu madde zaten panoda.')
  })
})


describe('board view default and kanban layout', () => {
  it('opens in the Kart view when nothing is stored, and remembers a switch to Liste', () => {
    window.localStorage.clear()
    const { unmount } = render(<WorkBoardPage board={board()} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(screen.getByTestId('work-view-cards')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('work-kanban')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('work-view-list'))
    expect(screen.queryByTestId('work-kanban')).not.toBeInTheDocument()
    expect(window.localStorage.getItem('agentshell.work.view2')).toBe('list')
    unmount()
    render(<WorkBoardPage board={board()} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(screen.getByTestId('work-view-list')).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByTestId('work-view-cards'))
    expect(window.localStorage.getItem('agentshell.work.view2')).toBe('cards')
  })

  it('opens on the calendar when there is one; a filtered address and the blocked link open the cards', () => {
    window.localStorage.clear()
    const day = (_blocked: number, showBlocked: () => void) => <button onClick={showBlocked}>takvim</button>
    const page = () => render(<WorkBoardPage board={board()} day={day} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    const { unmount } = page()
    expect(screen.getByTestId('work-view-day')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByTestId('work-kanban')).not.toBeInTheDocument()
    fireEvent.click(screen.getByText('takvim'))
    expect(screen.getByTestId('work-filter-blocked')).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByTestId('work-view-day'))
    expect(window.location.search).toBe('')
    unmount()
    window.history.replaceState(null, '', '/work-items?f=blocked')
    page()
    expect(screen.getByTestId('work-view-cards')).toHaveAttribute('aria-pressed', 'true')
    window.history.replaceState(null, '', '/work-items')
  })

  it('draws the five design columns always, folds Tamamlananlar into "Canlıda" and keeps unknown and todo below the columns', () => {
    window.localStorage.clear()
    render(<WorkBoardPage board={board()} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    const kanban = screen.getByTestId('work-kanban')
    const ids = Array.from(kanban.children).map(node => node.getAttribute('data-testid'))
    expect(ids).toEqual(['work-group-blocked', 'work-group-development', 'work-group-testing', 'work-group-uat', 'work-group-done'])
    expect(within(screen.getByTestId('work-group-done')).getByRole('heading')).toHaveTextContent('Canlıda')
    expect(within(screen.getByTestId('work-group-uat')).getByRole('heading')).toHaveTextContent(/^UAT$/)
    expect(kanban.className).toContain('@[1000px]:grid-cols-5')
    expect(kanban.parentElement?.className).not.toContain('overflow-x')
  })
})
