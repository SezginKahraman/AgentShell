import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { journeyLanes, journeySummary, JourneyPanel } from './workNetwork'
import { ItemTimeline, PhaseMapSetting, phaseMapProblem, requestJiraRead, UNREAD_REASON, WorkBoardPage, WorkItemPage } from './workitems'
import type { AgentEvent, AgentSession, BoardItem, TimelineEntry, WorkBoard, WorkItemDetail, WorkJourney, WorkRef, WorkspaceSettings } from './types'

beforeEach(() => { window.localStorage.setItem('agentshell.work.view2', 'list'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { window.localStorage.clear(); cleanup(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const ref = (label: string, kind: WorkRef['kind'], minutes: number, url = `https://git.example.com/${label.replace(/\W+/g, '-')}`): WorkRef => ({ ref_id: label, key: 'HOT-41171', url, label, kind, relation: 'related', added_at: minutesAgo(minutes) })
const item = { status: 'Doğrulamaya Hazır', blocked: false as boolean, blocked_reason: undefined }

// HOT-41171'in canlıdaki biçimi: yedi MR linki ve iki ortam linki var, hiç MR/deploy olayı görülmemiş.
const hot41171 = [
  ref('b2b-ots-api !8', 'mr', 9000), ref('b2b-ots-api !9', 'mr', 8000), ref('b2b-ots-ui !8', 'mr', 7000), ref('b2b-ots-ui !9', 'mr', 6000),
  ref('mcp-hub !262', 'mr', 5000), ref('mcp-hub !268', 'mr', 4000), ref('mcp-hub !294', 'mr', 100),
  ref('hot-b2b-ots stage', 'env', 4500, 'https://hot-b2b-ots.example.com'), ref('mcp-hub stage', 'env', 3000, 'https://mcp-hub.example.com'),
]

describe('Yolculuk from links', () => {
  it('fills the Kod lane from mr links when no MR event was seen: count, newest by added_at, link', () => {
    const lanes = Object.fromEntries(journeyLanes({ item, refs: hot41171, blockedBy: '', now }).map(lane => [lane.id, lane]))
    expect(lanes.code).toMatchObject({ mark: '…', title: '7 MR bağlı', meta: 'MR olayı gelmedi; durum ajanların yazdığı linklerden' })
    expect(lanes.code.refs).toHaveLength(7)
    expect(lanes.code.refs?.[0].label).toBe('mcp-hub !294')
    expect(lanes.stage).toMatchObject({ mark: '–', title: 'Deploy görülmedi' })
    expect(lanes.env).toMatchObject({ lane: 'Ortam', title: '2 ortam bağlı', meta: 'mcp-hub stage · hot-b2b-ots stage' })
  })

  it('lets events win over links and sorts build links into stage and prod lanes', () => {
    const journey: WorkJourney = { mr: { at: minutesAgo(30), summary: 'MR açtı: hotel !7840', ok: true, url: 'https://git.example.com/hotel/-/merge_requests/7840' } }
    const refs = [...hot41171, ref('stage-deployer #12', 'build', 50), ref('prod-deployer #3', 'build', 20), ref('misc #1', 'build', 10)]
    const lanes = Object.fromEntries(journeyLanes({ item, refs, blockedBy: '', journey, now }).map(lane => [lane.id, lane]))
    expect(lanes.code).toMatchObject({ mark: '✓', title: 'MR açtı: hotel !7840', link: { text: 'Aç' } })
    expect(lanes.stage).toMatchObject({ mark: '…', title: '2 build bağlı', link: { text: 'misc #1' } })
    expect(lanes.prod).toMatchObject({ mark: '…', title: '1 build bağlı', link: { text: 'prod-deployer #3' } })
    expect(journeySummary(journey, refs)).toBe('MR var · deploy var')
    expect(journeySummary(undefined, hot41171)).toBe('MR var · deploy görülmedi')
    expect(journeySummary()).toBe('MR görülmedi · deploy görülmedi')
  })

  it('says "görülmedi" without events or links, and never links a non-http url', () => {
    const lanes = Object.fromEntries(journeyLanes({ item, refs: [ref('yerel', 'mr', 5, '/Users/x/diff.patch')], blockedBy: '', now }).map(lane => [lane.id, lane]))
    expect(lanes.code).toMatchObject({ title: '1 MR bağlı' })
    expect(lanes.code.link).toBeUndefined()
    expect(lanes.env).toBeUndefined()
    const none = Object.fromEntries(journeyLanes({ item, refs: [], blockedBy: '', now }).map(lane => [lane.id, lane]))
    expect(none.code.title).toBe('MR görülmedi')
  })

  it('renders the link in the panel', () => {
    render(<JourneyPanel lanes={journeyLanes({ item, refs: hot41171, blockedBy: '', now })} summary={journeySummary(undefined, hot41171)} />)
    expect(screen.getByTestId('journey-code')).toHaveTextContent('7 MR bağlı')
    expect(screen.getByTestId('journey-code-refs')).toHaveTextContent('mcp-hub !294 · mcp-hub !268 · mcp-hub !262')
    expect(screen.getByTestId('journey-env')).toHaveTextContent('2 ortam bağlı')
  })
})

const agent = (id: string): AgentSession => ({ id, client: 'claude-code', title: `Sohbet ${id}`, worktree: false, state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(300), last_event_at: minutesAgo(2), effective_state: 'working', color: 0, tracked: true }) as AgentSession
const event = (id: string, kind: AgentEvent['kind'], minutes: number, patch: Partial<AgentEvent> = {}): TimelineEntry => ({ type: 'event', id, at: minutesAgo(minutes), event: { id, session_id: 's1', at: minutesAgo(minutes), ok: true, kind, summary: `${kind} özeti`, ...patch } })

describe('Aktivite colours', () => {
  it('paints the icon chip by type: grey read, orange record update, blue Jira, green git, teal test, indigo deploy, red failure', () => {
    const entries: TimelineEntry[] = [
      event('a', 'activity', 1), event('b', 'mr', 2), event('c', 'test_run', 3), event('d', 'deploy', 4), event('e', 'pipeline', 5, { ok: false }),
      { type: 'transition', id: 't', at: minutesAgo(6), transition: { id: 1, key: 'HOT-1', at: minutesAgo(6), from_status: 'A', to_status: 'B', source: 'jira' } },
      { type: 'update', id: 'u', at: minutesAgo(7), session: null, source: 'user', summary: 'Durum güncellendi', changes: [] },
    ]
    render(<ItemTimeline entries={entries} itemKey="HOT-1" agents={[agent('s1')]} now={now} />)
    const chip = (testId: string) => within(screen.getByTestId(testId)).getAllByTestId(/^timeline-icon-/)[0]
    expect(chip('timeline-event-b').className).toContain('bg-green-soft')
    expect(chip('timeline-event-c').className).toContain('bg-teal-soft')
    expect(chip('timeline-event-d').className).toContain('bg-indigo-soft')
    expect(chip('timeline-event-e').className).toContain('bg-red-soft')
    expect(chip('timeline-event-e')).toHaveAttribute('data-failed', 'true')
    expect(chip('timeline-transition').className).toContain('bg-blue-soft')
    expect(chip('timeline-update').className).toContain('bg-orange-soft')
    expect(screen.getByTestId('timeline-activity').querySelector('[data-testid="timeline-icon-neutral"]')?.className).toContain('bg-chip')
    // Konuşmanın rengi sol çubukta kalır (kim), tür rengi simge kutusundadır (ne).
    expect(within(screen.getByTestId('timeline-event-b')).getByTestId('timeline-bar').style.borderLeftColor).not.toBe('')
    for (const header of screen.getAllByTestId('timeline-day-header')) expect(header.className).toContain('sticky')
  })
})

describe('Aktivite scroll', () => {
  const detail: WorkItemDetail = {
    item: { key: 'HOT-1', title: 'Madde', status: 'Testing', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: minutesAgo(1), phase: 'testing', phase_label: 'Testing' },
    children: [], conversations: [], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: hot41171, updates: [],
  }
  it('keeps the rows in a scroll area at the Yolculuk height and the paging button below it', async () => {
    const api = {
      getWorkItem: vi.fn(async () => detail), updateWorkItem: vi.fn(async () => detail),
      workItemTimeline: vi.fn(async () => ({ entries: [event('a', 'commit', 5)], next_cursor: 'c1' })),
    }
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    const activity = await screen.findByTestId('work-activity')
    const scroll = within(activity).getByTestId('work-activity-scroll')
    expect(scroll.className).toContain('overflow-y-auto')
    expect(activity.className).toContain('@[880px]:h-0')
    await waitFor(() => expect(within(scroll).getByTestId('work-timeline')).toBeInTheDocument())
    const more = within(activity).getByTestId('work-events-more')
    expect(scroll.contains(more)).toBe(false)
    expect(screen.getByTestId('journey-code')).toHaveTextContent('7 MR bağlı')
  })
})

describe('status map setting', () => {
  const settings = (map: Record<string, string>): WorkspaceSettings => ({ http_history_limit: 10, work_item_phase_map: map })
  const apiFor = (map: Record<string, string>) => {
    let current = map
    return {
      getSettings: vi.fn(async () => settings(current)),
      updateSettings: vi.fn(async (input: Partial<WorkspaceSettings>) => { current = input.work_item_phase_map ?? current; return settings(current) }),
    }
  }

  it('lists the seeded map by phase, edits, adds and removes rows and saves the whole map', async () => {
    const api = apiFor({ Backlog: 'todo', Testing: 'testing', 'Doğrulamaya Hazır': 'uat' })
    render(<PhaseMapSetting api={api} />)
    const names = async () => (await screen.findAllByTestId('phase-map-name')).map(input => (input as HTMLInputElement).value)
    expect(await names()).toEqual(['Backlog', 'Testing', 'Doğrulamaya Hazır'])
    expect(screen.getByTestId('phase-map-save')).toBeDisabled()
    fireEvent.click(screen.getAllByTestId('phase-map-remove')[0])
    fireEvent.click(screen.getByTestId('phase-map-add'))
    const rows = screen.getAllByTestId('phase-map-row')
    fireEvent.change(within(rows[rows.length - 1]).getByTestId('phase-map-name'), { target: { value: 'Kontrol Bekliyor' } })
    fireEvent.change(within(rows[rows.length - 1]).getByTestId('phase-map-phase'), { target: { value: 'review' } })
    fireEvent.click(screen.getByTestId('phase-map-save'))
    await waitFor(() => expect(api.updateSettings).toHaveBeenCalledWith({ work_item_phase_map: { Testing: 'testing', 'Doğrulamaya Hazır': 'uat', 'Kontrol Bekliyor': 'review' } }))
    expect(await screen.findByTestId('phase-map-message')).toHaveTextContent('Eşleme kaydedildi')
    expect(screen.getByTestId('phase-map-save')).toBeDisabled()
  })

  it('refuses empty and duplicate names before saving', async () => {
    const api = apiFor({ Backlog: 'todo' })
    render(<PhaseMapSetting api={api} />)
    await screen.findByDisplayValue('Backlog')
    fireEvent.click(screen.getByTestId('phase-map-add'))
    expect(screen.getByTestId('phase-map-problem')).toHaveTextContent('Durum adı boş olamaz')
    fireEvent.change(screen.getAllByTestId('phase-map-name')[1], { target: { value: ' backlog ' } })
    expect(screen.getByTestId('phase-map-problem')).toHaveTextContent('iki kez yazılmış')
    expect(screen.getByTestId('phase-map-save')).toBeDisabled()
    expect(phaseMapProblem([{ name: 'A' }, { name: 'B' }])).toBe('')
  })
})

describe('unknown status chip', () => {
  const card = (patch: Partial<BoardItem> = {}): BoardItem => ({ key: 'HOT-9', title: 'Madde', status: 'Kontrol Bekliyor', phase: 'development', children: [], blocked: false, last_milestone: null, conversations: [], status_unmapped: true, ...patch })
  const board = (items: BoardItem[]): WorkBoard => ({ groups: [{ id: 'development', label: 'Geliştirme · Code Review', items }], unlinked: [], waiting_count: 0 })

  it('shows "Bilinmeyen statü: X · eşle" on the card and opens the setting without opening the item', () => {
    const onMapStatus = vi.fn()
    const onOpen = vi.fn()
    render(<WorkBoardPage board={board([card(), card({ key: 'HOT-10', status_unmapped: false, status: 'Testing' })])} onOpen={onOpen} onLink={() => undefined} onMapStatus={onMapStatus} now={now} />)
    const chip = within(screen.getByTestId('work-row-HOT-9')).getByTestId('status-unmapped')
    expect(chip).toHaveTextContent('Bilinmeyen statü: Kontrol Bekliyor · eşle')
    fireEvent.click(chip)
    expect(onMapStatus).toHaveBeenCalledTimes(1)
    expect(onOpen).not.toHaveBeenCalled()
    expect(within(screen.getByTestId('work-row-HOT-10')).queryByTestId('status-unmapped')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('work-row-HOT-10'))
    expect(onOpen).toHaveBeenCalledWith('HOT-10')
  })

  it('shows the chip in the item header too', async () => {
    const detail: WorkItemDetail = {
      item: { key: 'HOT-9', title: 'Madde', status: 'Kontrol Bekliyor', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: minutesAgo(1), phase: 'development', phase_label: 'Geliştirme', status_unmapped: true },
      children: [], conversations: [], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [],
    }
    const onMapStatus = vi.fn()
    render(<WorkItemPage api={{ getWorkItem: async () => detail, updateWorkItem: async () => detail, workItemTimeline: async () => ({ entries: [], next_cursor: '' }) }} itemKey="HOT-9" onBack={() => undefined} onMapStatus={onMapStatus} now={now} />)
    fireEvent.click(await screen.findByTestId('status-unmapped'))
    expect(onMapStatus).toHaveBeenCalled()
  })
})

describe('Jira\'yı oku', () => {
  const unknown = (conversations: BoardItem['conversations'] = []): BoardItem => ({ key: 'HOT-7', title: 'Okunmamış', status: '', phase: 'unknown', children: [], blocked: false, last_milestone: null, conversations })
  const conversation = (patch: Partial<BoardItem['conversations'][number]> = {}) => ({ id: 'c1', title: 'Sohbet', short_id: 'c1', state: 'your_turn' as const, color: 0, web_run: true, ...patch })

  it('says the reason on an unknown-status card and asks for a read through the handler', async () => {
    const onReadJira = vi.fn(async () => 'İstek panoya kopyalandı')
    render(<WorkBoardPage board={{ groups: [{ id: 'unknown', label: 'Durum bilinmiyor', items: [unknown(), { ...unknown(), key: 'HOT-8', phase: 'todo', status: 'Backlog' }] }], unlinked: [], waiting_count: 0 }} onOpen={() => undefined} onLink={() => undefined} onReadJira={onReadJira} now={now} />)
    const row = screen.getByTestId('work-row-HOT-7')
    expect(within(row).getByTestId('work-unread-reason')).toHaveTextContent(UNREAD_REASON)
    expect(within(screen.getByTestId('work-row-HOT-8')).queryByTestId('work-unread')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('work-read-jira-HOT-7'))
    await waitFor(() => expect(onReadJira).toHaveBeenCalledTimes(1))
    expect(await screen.findByTestId('work-notice')).toHaveTextContent('İstek panoya kopyalandı')
  })

  it('sends the request through the chat runner for a web-run idle conversation, otherwise copies it', async () => {
    const text = "HOT-7'i jira_get_issue ile oku ve AgentShell'e statüsünü yaz"
    for (const state of ['your_turn', 'ended', 'dormant'] as const) {
      const send = vi.fn(async () => undefined)
      const copy = vi.fn(async () => undefined)
      expect(await requestJiraRead(unknown([conversation({ state })]), send, copy)).toContain('sohbetine gönderildi')
      expect(send).toHaveBeenCalledWith('c1', text)
      expect(copy).not.toHaveBeenCalled()
    }
    // Çalışan konuşma, web'den olmayan konuşma ya da konuşmasız madde: panoya.
    for (const conversations of [[conversation({ state: 'working' })], [conversation({ web_run: false })], []]) {
      const send = vi.fn(async () => undefined)
      const copy = vi.fn(async () => undefined)
      expect(await requestJiraRead(unknown(conversations), send, copy)).toContain('panoya kopyalandı')
      expect(send).not.toHaveBeenCalled()
      expect(copy).toHaveBeenCalledWith(text)
    }
    // Gönderim başarısızsa (ör. tur sürüyor) pano yedeği çalışır; pano da yoksa söyler.
    const failing = vi.fn(async () => { throw new Error('meşgul') })
    const copy = vi.fn(async () => undefined)
    expect(await requestJiraRead(unknown([conversation()]), failing, copy)).toContain('panoya kopyalandı')
    expect(await requestJiraRead(unknown(), failing, async () => { throw new Error('yok') })).toContain('Pano kullanılamadı')
  })
})

describe('Aktivite fills its area', () => {
  // jsdom yerleşim yapmaz: kayan alanın yüksekliğini 500, içeriğin yüksekliğini olay satırı başına 120 px diye taklit ederiz.
  const originalClient = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientHeight')
  const originalScroll = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollHeight')
  beforeEach(() => {
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, get() { return (this as HTMLElement).dataset.testid === 'work-activity-scroll' ? 500 : 0 } })
    Object.defineProperty(HTMLElement.prototype, 'scrollHeight', { configurable: true, get() { return (this as HTMLElement).dataset.testid === 'work-activity-scroll' ? (this as HTMLElement).querySelectorAll('[data-testid^="timeline-event-"]').length * 120 : 0 } })
  })
  afterEach(() => {
    if (originalClient) Object.defineProperty(HTMLElement.prototype, 'clientHeight', originalClient); else delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientHeight
    if (originalScroll) Object.defineProperty(HTMLElement.prototype, 'scrollHeight', originalScroll); else delete (HTMLElement.prototype as unknown as Record<string, unknown>).scrollHeight
  })

  const detail: WorkItemDetail = {
    item: { key: 'HOT-1', title: 'Madde', status: 'Testing', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: minutesAgo(1), phase: 'testing', phase_label: 'Testing' },
    children: [], conversations: [], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [],
  }
  // Her sayfa iki olay taşır; olaylar günlere yayılır (bugünden geriye), toplam on iki olay.
  const pages = Array.from({ length: 6 }, (_, page) => ({
    entries: [event(`e${page * 2}`, 'commit', page * 1500 + 10), event(`e${page * 2 + 1}`, 'commit', page * 1500 + 20)],
    next_cursor: page === 5 ? '' : `c${page + 1}`,
  }))
  const apiFor = () => ({
    getWorkItem: vi.fn(async () => detail), updateWorkItem: vi.fn(async () => detail),
    workItemTimeline: vi.fn(async (_key: string, options: { cursor?: string } = {}) => pages[options.cursor ? Number(options.cursor.slice(1)) : 0]),
  })

  it('keeps fetching older pages without a click until the area is full, then stops', async () => {
    const api = apiFor()
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    // 500 px alan, olay başına 120 px: içerik alt kenara 240 px'ten uzak olana (en az 740 px, yani yedi olay) kadar okunur; sayfalar iki olay taşır, dört sayfa.
    await waitFor(() => expect(api.workItemTimeline).toHaveBeenCalledTimes(4))
    await waitFor(() => expect(screen.getAllByTestId(/^timeline-event-/)).toHaveLength(8))
    await new Promise(resolve => setTimeout(resolve, 100))
    expect(api.workItemTimeline).toHaveBeenCalledTimes(4)
    // Daha eski günler tıklamadan görünür (olaylar birden çok güne yayılır) ve yedek düğme hâlâ altta durur.
    expect(screen.getAllByTestId('timeline-day').length).toBeGreaterThan(1)
    expect(screen.getByTestId('work-events-more')).toBeInTheDocument()
  })

  it('loads the next page when the user scrolls near the bottom, and the button works as a fallback', async () => {
    const api = apiFor()
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await waitFor(() => expect(api.workItemTimeline).toHaveBeenCalledTimes(4))
    const area = screen.getByTestId('work-activity-scroll')
    Object.defineProperty(area, 'scrollTop', { configurable: true, value: 300 }) // 960 - 300 - 500 = 160 < 240
    fireEvent.scroll(area)
    await waitFor(() => expect(api.workItemTimeline).toHaveBeenCalledTimes(5))
    // Geçmiş bitene kadar sürer (yedek düğme de çalışır); sonunda düğme kaybolur.
    fireEvent.click(await screen.findByTestId('work-events-more'))
    await waitFor(() => expect(screen.queryByTestId('work-events-more')).not.toBeInTheDocument())
    expect(screen.getAllByTestId(/^timeline-event-/)).toHaveLength(12)
  })

  it('stops when a page comes back empty even though a cursor is given', async () => {
    const api = { ...apiFor(), workItemTimeline: vi.fn(async (_key: string, options: { cursor?: string } = {}) => (options.cursor ? { entries: [], next_cursor: 'c-loop' } : { entries: [event('only', 'commit', 10)], next_cursor: 'c-loop' })) }
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    await waitFor(() => expect(api.workItemTimeline).toHaveBeenCalledTimes(2))
    await new Promise(resolve => setTimeout(resolve, 100))
    expect(api.workItemTimeline).toHaveBeenCalledTimes(2)
    expect(screen.queryByTestId('work-events-more')).not.toBeInTheDocument()
  })
})
