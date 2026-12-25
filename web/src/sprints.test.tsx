import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { defaultSprint, formatDay, sprintRange, sprintsAround } from './sprints'
import { buildItemNetwork, codeLine, journeyLanes } from './workNetwork'
import { itemDatesText, readWorkSprint, SprintSettings, sprintOverridesOf, WORK_SPRINT_KEY, WorkBoardPage, WorkItemPage, writeWorkSprint } from './workitems'
import type { BoardItem, WorkBoard, WorkItemDetail, WorkRef, WorkSprint } from './types'

beforeEach(() => { window.localStorage.setItem('agentshell.work.view2', 'list'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { window.localStorage.clear(); cleanup(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()

describe('sprint generation', () => {
  it('makes calendar months with Turkish names and local month boundaries', () => {
    expect(defaultSprint('2026-12')).toMatchObject({ name: 'Aralık 2026', start: '2026-12-01', end: '2026-12-31' })
    expect(defaultSprint('2028-02')).toMatchObject({ name: 'Şubat 2028', end: '2028-02-29' })
    const range = sprintRange(defaultSprint('2026-12'))
    expect(range.from).toEqual(new Date(2026, 11, 1))
    expect(range.to).toEqual(new Date(2027, 0, 1))
    // 31 Aralık 23:59 Aralık'a düşer, 1 Ocak 00:00 düşmez.
    expect(new Date(2026, 11, 31, 23, 59) < range.to).toBe(true)
    expect(new Date(2027, 0, 1, 0, 0) < range.to).toBe(false)
  })

  it('lists past, current and upcoming months across a year boundary and applies overrides', () => {
    const list = sprintsAround(new Date(2026, 0, 15), { '2026-01': { name: 'Ocak odak', end: '2026-02-02' }, '2025-12': { start: '2025-12-03' } }, 2, 1)
    expect(list.map(item => item.id)).toEqual(['2025-11', '2025-12', '2026-01', '2026-02'])
    expect(list[1]).toMatchObject({ overridden: true, start: '2025-12-03', end: '2025-12-31', name: 'Aralık 2025', current: false })
    expect(list[2]).toMatchObject({ overridden: true, name: 'Ocak odak', end: '2026-02-02', current: true })
    expect(list[0].overridden).toBe(false)
    expect(sprintsAround(new Date(2026, 11, 31), {}, 0, 1)[1]).toMatchObject({ id: '2027-01', name: 'Ocak 2027' })
  })

  it('formats days as dd.MM, with the year only when it differs', () => {
    expect(formatDay(new Date(2026, 11, 3), now)).toBe('03.12')
    expect(formatDay(new Date(2025, 10, 28), now)).toBe('28.11.25')
  })

  it('keeps only changed rows as overrides', () => {
    const rows = [{ id: '2026-12', name: 'Aralık 2026', start: '2026-12-01', end: '2026-12-31' }, { id: '2026-11', name: 'Odak', start: '2026-11-03', end: '2026-11-30' }]
    expect(sprintOverridesOf(rows)).toEqual({ '2026-11': { name: 'Odak', start: '2026-11-03' } })
  })
})

describe('sprint selector and chips', () => {
  const sprints: WorkSprint[] = ['2026-09', '2026-10', '2026-11', '2026-12'].map(id => ({ ...defaultSprint(id), current: id === '2026-12' }))
  const card = (key: string, patch: Partial<BoardItem> = {}): BoardItem => ({ key, title: `${key} başlığı`, status: 'Testing', phase: 'testing', jira_phase: 'testing', children: [], blocked: false, last_milestone: null, conversations: [], ...patch })
  const board = (items: BoardItem[], patch: Partial<WorkBoard> = {}): WorkBoard => ({ groups: [{ id: 'testing', label: 'Testing', items }], unlinked: [], waiting_count: 0, sprints, ...patch })

  it('offers Bu sprint, the previous months newest first and Tümü, marks the chosen one and reports the choice', () => {
    const onSprint = vi.fn()
    render(<WorkBoardPage board={board([card('HOT-1')], { sprint: sprints[3] })} sprint="current" onSprint={onSprint} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    const group = within(screen.getByTestId('work-sprint')).getByRole('group', { name: 'Sprint' })
    expect(within(group).getAllByRole('button').map(button => button.textContent)).toEqual(['Bu sprint', 'Kasım 2026', 'Ekim 2026', 'Eylül 2026', 'Tümü'])
    expect(screen.getByTestId('work-sprint-current')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('work-sprint-all')).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByTestId('work-sprint-range')).toHaveTextContent('Aralık 2026 · 01.12 – 31.12')
    fireEvent.click(screen.getByTestId('work-sprint-2026-11'))
    expect(onSprint).toHaveBeenCalledWith('2026-11')
    fireEvent.click(screen.getByTestId('work-sprint-all'))
    expect(onSprint).toHaveBeenLastCalledWith('all')
  })

  it('shows "bu sprintte başladı / bitti / bloklandı" chips only where the server sent them and counts follow the shown cards', () => {
    render(<WorkBoardPage board={board([card('HOT-1', { sprint_events: ['started', 'blocked'] }), card('HOT-2', { sprint_events: ['done'] }), card('HOT-3')])} sprint="current" onSprint={() => undefined} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    const first = screen.getByTestId('work-row-HOT-1')
    expect(within(first).getByTestId('sprint-chip-started')).toHaveTextContent('bu sprintte başladı')
    expect(within(first).getByTestId('sprint-chip-blocked')).toHaveTextContent('bu sprintte bloklandı')
    expect(within(screen.getByTestId('work-row-HOT-2')).getByTestId('sprint-chip-done')).toHaveTextContent('bu sprintte Jira Done oldu')
    expect(within(screen.getByTestId('work-row-HOT-3')).queryByTestId(/sprint-chip/)).not.toBeInTheDocument()
    expect(screen.getByTestId('work-stat-total')).toHaveTextContent('3')
  })

  it('says the sprint is empty instead of the first-run text when the filter hides everything', () => {
    render(<WorkBoardPage board={{ groups: [], unlinked: [], waiting_count: 0, sprints }} sprint="current" onSprint={() => undefined} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(screen.getByTestId('work-empty')).toHaveTextContent('Bu sprintte madde yok')
  })

  it('always puts the sprint selector and the summary before the empty state, in both views', () => {
    for (const view of ['list', 'cards']) {
      window.localStorage.setItem('agentshell.work.view2', view)
      window.history.replaceState(null, '', '/'); window.sessionStorage.clear() // tahta görünümü adrese yazar; bir önceki turun ?view= değeri bu turu ezmesin
      const { unmount } = render(<WorkBoardPage board={{ groups: [], unlinked: [], waiting_count: 0, sprints }} sprint="current" onSprint={() => undefined} onOpen={() => undefined} onLink={() => undefined} now={now} />)
      const selector = screen.getByTestId('work-sprint')
      const summary = screen.getByTestId(view === 'list' ? 'work-stat-total' : 'work-summary')
      const empty = screen.getByTestId('work-empty')
      const before = (a: HTMLElement, b: HTMLElement) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING)
      expect(before(selector, summary), `${view}: seçici özetten önce`).toBe(true)
      expect(before(summary, empty), `${view}: özet boş durumdan önce`).toBe(true)
      unmount()
    }
  })

  it('remembers the choice in localStorage and falls back to Bu sprint for a bad value', () => {
    expect(readWorkSprint()).toBe('current')
    writeWorkSprint('2026-11')
    expect(window.localStorage.getItem(WORK_SPRINT_KEY)).toBe('2026-11')
    expect(readWorkSprint()).toBe('2026-11')
    writeWorkSprint('all')
    expect(readWorkSprint()).toBe('all')
    window.localStorage.setItem(WORK_SPRINT_KEY, 'nisan')
    expect(readWorkSprint()).toBe('current')
  })
})

describe('item dates', () => {
  it('writes the compact header line', () => {
    expect(itemDatesText({ started_at: new Date(2026, 11, 3).toISOString(), blocked_periods: [{ start: minutesAgo(5000), end: minutesAgo(3000), days: 1.4 }, { start: minutesAgo(1000), days: 0.7 }], blocked_total_days: 2.1 }, now)).toBe('Başladı 03.12 · Canlıya çıktı — · Jira Done — · Bloklu toplam 2 g (2 kez)')
    expect(itemDatesText({}, now)).toBe('Başladı — · Canlıya çıktı — · Jira Done — · Bloklu toplam —')
    expect(itemDatesText({ done_at: new Date(2026, 11, 9).toISOString(), blocked_periods: [{ start: minutesAgo(900), days: 0.5 }], blocked_total_days: 0.5 }, now)).toBe('Başladı — · Canlıya çıktı — · Jira Done 09.12 · Bloklu toplam <1 g (1 kez)')
  })

  const detail = (patch: Partial<WorkItemDetail> = {}): WorkItemDetail => ({
    item: { key: 'HOT-1', title: 'Madde', status: 'Testing', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: minutesAgo(1), phase: 'testing', phase_label: 'Testing' },
    children: [], conversations: [], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [], ...patch,
  })

  it('shows the dates in the header and lists the blocked periods in the Blokaj lane', async () => {
    const value = detail({ started_at: new Date(2026, 11, 3).toISOString(), started_explicit: true, blocked_periods: [{ start: new Date(2026, 11, 3).toISOString(), end: new Date(2026, 11, 5).toISOString(), days: 2 }, { start: new Date(2026, 11, 8).toISOString(), days: 2.1 }], blocked_total_days: 4.1 })
    render(<WorkItemPage api={{ getWorkItem: async () => value, updateWorkItem: async () => value, workItemTimeline: async () => ({ entries: [], next_cursor: '' }) }} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    const dates = await screen.findByTestId('work-item-dates')
    expect(dates).toHaveTextContent('Başladı 03.12 · Canlıya çıktı — · Jira Done — · Bloklu toplam 4 g (2 kez)')
    expect(dates).toHaveAttribute('title', 'Başladı elle yazıldı')
    expect(within(screen.getByTestId('journey-blocker')).getAllByTestId('journey-blocked-period').map(node => node.textContent)).toEqual(['03.12 – 05.12 (2 g)', '08.12 – devam (2 g)'])
  })

  it('lists past periods even when the item is no longer blocked', () => {
    const lanes = journeyLanes({ item: { status: 'Testing', blocked: false }, refs: [], blockedBy: '', blockedPeriods: [{ start: new Date(2026, 11, 3).toISOString(), end: new Date(2026, 11, 5).toISOString(), days: 2 }], now })
    expect(lanes.find(lane => lane.id === 'blocker')).toMatchObject({ title: 'Blokaj yok', meta: 'Daha önce bloklandı', lines: ['03.12 – 05.12 (2 g)'] })
  })
})

describe('centre node code line', () => {
  const mr = (n: number): WorkRef => ({ ref_id: `m${n}`, key: 'HOT-41171', url: `https://git.example.com/mr/${n}`, label: `mr ${n}`, kind: 'mr', relation: 'related', added_at: minutesAgo(n * 10) })
  it('says "7 MR" instead of "kod yok" when the item has MR links, and events still win', () => {
    const refs = [1, 2, 3, 4, 5, 6, 7].map(mr)
    expect(codeLine(undefined, refs)).toBe('7 MR')
    expect(codeLine(undefined, [])).toBe('kod yok')
    expect(codeLine({ mr: { at: minutesAgo(1), summary: 'MR açtı: hotel !1', ok: true } }, refs)).toBe('MR açtı: hotel !1')
    const network = buildItemNetwork({ item: { key: 'HOT-41171', title: 'B2B OTS', status: 'Doğrulamaya Hazır', parent_key: undefined }, refs, conversations: [], children: [], siblings: [], now })
    render(<>{network.nodes.find(node => node.id === 'item')?.extra}</>)
    expect(screen.getByText(/7 MR/)).toBeInTheDocument()
    expect(screen.queryByText(/kod yok/)).not.toBeInTheDocument()
  })
})

describe('sprint settings', () => {
  const sprints = (overrides: Record<string, { name?: string; start?: string; end?: string }> = {}): WorkSprint[] => ['2026-11', '2026-12', '2027-01'].map(id => ({ ...defaultSprint(id), ...(overrides[id] ?? {}), overridden: !!overrides[id], current: id === '2026-12' }))

  it('lists the months, edits name and dates, resets a row and saves only the changes', async () => {
    let overrides: Record<string, { name?: string; start?: string; end?: string }> = {}
    const api = {
      workSprints: vi.fn(async () => sprints(overrides)),
      getSettings: vi.fn(async () => ({ http_history_limit: 10 })),
      updateSettings: vi.fn(async (input: { work_sprints?: typeof overrides }) => { overrides = input.work_sprints ?? {}; return { http_history_limit: 10 } }),
    }
    const onSaved = vi.fn()
    render(<SprintSettings api={api} onSaved={onSaved} />)
    const row = await screen.findByTestId('sprint-row-2026-12')
    expect(within(row).getByTestId('sprint-name')).toHaveValue('Aralık 2026')
    expect(within(row).getByText('bu sprint')).toBeInTheDocument()
    expect(screen.getByTestId('sprint-save')).toBeDisabled()
    fireEvent.change(within(row).getByTestId('sprint-name'), { target: { value: 'Yıl sonu' } })
    fireEvent.change(within(row).getByTestId('sprint-end'), { target: { value: '2027-01-03' } })
    fireEvent.click(screen.getByTestId('sprint-save'))
    await waitFor(() => expect(api.updateSettings).toHaveBeenCalledWith({ work_sprints: { '2026-12': { name: 'Yıl sonu', end: '2027-01-03' } } }))
    expect(await screen.findByTestId('sprint-message')).toHaveTextContent('Sprintler kaydedildi')
    expect(onSaved).toHaveBeenCalled()
    expect(within(await screen.findByTestId('sprint-row-2026-12')).getByTestId('sprint-name')).toHaveValue('Yıl sonu')
    // Varsayılana dönen satır değişiklik olarak gönderilmez.
    fireEvent.click(within(screen.getByTestId('sprint-row-2026-12')).getByTestId('sprint-reset'))
    fireEvent.click(screen.getByTestId('sprint-save'))
    await waitFor(() => expect(api.updateSettings).toHaveBeenLastCalledWith({ work_sprints: {} }))
  })

  it('refuses a start after the end', async () => {
    const api = { workSprints: async () => sprints(), getSettings: async () => ({ http_history_limit: 10 }), updateSettings: vi.fn(async () => ({ http_history_limit: 10 })) }
    render(<SprintSettings api={api} />)
    const row = await screen.findByTestId('sprint-row-2026-11')
    fireEvent.change(within(row).getByTestId('sprint-start'), { target: { value: '2026-12-20' } })
    expect(screen.getByTestId('sprint-problem')).toHaveTextContent('başlangıç bitişten sonra olamaz')
    expect(screen.getByTestId('sprint-save')).toBeDisabled()
  })
})
