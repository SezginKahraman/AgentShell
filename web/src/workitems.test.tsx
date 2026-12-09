import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { buildTimeline, conversationSummary, createTrailingThrottle, ItemTimeline, LinkWorkItemDialog, linkErrorText, phaseBar, transitionText, WorkBoardPage, WorkItemPage } from './workitems'
import type { AgentEvent, AgentSession, BoardGroup, BoardItem, TimelineEntry, WorkAgent, WorkBoard, WorkItemConversation, WorkItemDetail } from './types'

afterEach(() => { cleanup(); vi.useRealTimers() })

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
    expect(screen.getByTestId('work-empty')).toHaveTextContent('Henüz madde yok.')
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
  return { api: { getWorkItem: vi.fn(async () => detail), workItemTimeline: timeline }, timeline }
}

const detail = (patch: Partial<WorkItemDetail> = {}): WorkItemDetail => ({
  item: { key: 'HOT-1', title: 'Yatak tipi ve adedi', status: 'Testing', blocked: false, hidden: false, in_notes: true, source: 'note', updated_at: minutesAgo(1), phase: 'testing', phase_label: 'Testing' },
  children: [], conversations: [
    conversation(workAgent('s1', { title: 'Birinci konuşma', subagents: [{ agent_id: 'sub', agent_type: 'jira-takip', started_at: minutesAgo(5), tool_count: 2 }] })),
    conversation(workAgent('s2', { title: 'İkinci konuşma', state: 'ended', effective_state: 'ended', ended_at: new Date(2026, 11, 8, 10, 0).toISOString(), tracked: false })),
  ],
  phase_durations: [{ phase: 'development', label: 'Geliştirme', seconds: 2 * 86400, current: false }, { phase: 'review', label: 'Code Review', seconds: 5 * 3600, current: false }, { phase: 'testing', label: 'Testing', seconds: 3 * 3600, current: true }],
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
    expect(screen.getByTestId('work-conversation-s2')).toHaveAttribute('aria-pressed', 'false')
    fireEvent.click(screen.getByTestId('work-conversation-s2'))
    await screen.findByTestId('timeline-event-only-2')
    expect(screen.queryByTestId('timeline-event-all-1')).not.toBeInTheDocument()
    expect(screen.getByTestId('work-conversation-s2')).toHaveAttribute('aria-pressed', 'true')
    expect(timeline).toHaveBeenLastCalledWith('HOT-1', expect.objectContaining({ session: 's2' }))
    fireEvent.click(screen.getByTestId('work-conversation-s2'))
    await screen.findByTestId('timeline-event-all-1')
    expect(screen.getByTestId('work-conversation-s2')).toHaveAttribute('aria-pressed', 'false')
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
