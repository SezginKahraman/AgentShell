import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { ItemTimeline, itemDatesText, WorkBoardPage, WorkItemPage } from './workitems'
import { defaultSprint } from './sprints'
import type { BoardItem, TimelineEntry, WorkItemDetail, WorkItemPatch } from './types'

beforeEach(() => { window.localStorage.setItem('agentshell.work.view2', 'list'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { window.localStorage.clear(); cleanup(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const day = (d: number) => new Date(2026, 11, d, 12, 0, 0).toISOString()

describe('date block text', () => {
  it('shows Başladı, Canlıya çıktı, Jira Done and Bloklu toplam, with "—" for a missing one, never merging live and Jira Done', () => {
    expect(itemDatesText({ started_at: day(3), live_at: day(8), done_at: day(9), blocked_periods: [{ start: day(4), end: day(5), days: 1 }, { start: day(6), end: day(8), days: 2 }], blocked_total_days: 3 }, now)).toBe('Başladı 03.12 · Canlıya çıktı 08.12 · Jira Done 09.12 · Bloklu toplam 3 g (2 kez)')
    expect(itemDatesText({ started_at: day(3), done_at: day(9) }, now)).toBe('Başladı 03.12 · Canlıya çıktı — · Jira Done 09.12 · Bloklu toplam —')
    expect(itemDatesText({ live_at: day(8) }, now)).toBe('Başladı — · Canlıya çıktı 08.12 · Jira Done — · Bloklu toplam —')
    expect(itemDatesText({}, now)).toBe('Başladı — · Canlıya çıktı — · Jira Done — · Bloklu toplam —')
  })
})

const detail = (patch: Partial<WorkItemDetail> = {}): WorkItemDetail => ({
  item: { key: 'HOT-1', title: 'Madde', status: 'Done', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: minutesAgo(1), phase: 'live', phase_label: 'Canlı' },
  children: [], conversations: [], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [], ...patch,
})
const apiFor = (value: WorkItemDetail) => ({
  getWorkItem: vi.fn(async () => value),
  updateWorkItem: vi.fn(async (_key: string, _patch: WorkItemPatch) => value),
  workItemTimeline: vi.fn(async () => ({ entries: [], next_cursor: '' })),
})

describe('date block and inline editor', () => {
  it('shows the four dates in the header and marks explicit values', async () => {
    render(<WorkItemPage api={apiFor(detail({ started_at: day(3), live_at: day(8), live_explicit: true, done_at: day(9) }))} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    const dates = await screen.findByTestId('work-item-dates')
    expect(dates).toHaveTextContent('Başladı 03.12 · Canlıya çıktı 08.12 · Jira Done 09.12 · Bloklu toplam —')
    expect(dates).toHaveAttribute('title', 'Canlıya çıktı elle yazıldı')
    expect(screen.queryByTestId('work-item-dates-editor')).not.toBeInTheDocument()
  })

  it('writes one date at a time through the record endpoint and clears an explicit value with an empty string', async () => {
    const value = detail({ started_at: day(3), live_at: day(8), live_explicit: true, done_at: day(9) })
    const api = apiFor(value)
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    fireEvent.click(await screen.findByTestId('work-item-dates-edit'))
    const editor = screen.getByTestId('work-item-dates-editor')
    expect(within(editor).getByTestId('date-input-started_at')).toHaveValue('2026-12-03')
    expect(within(editor).getByTestId('date-input-live_at')).toHaveValue('2026-12-08')
    expect(within(editor).getByTestId('date-input-done_at')).toHaveValue('2026-12-09')
    // Yalnız elle yazılan alan temizlenebilir.
    expect(within(editor).getByTestId('date-clear-live_at')).toBeEnabled()
    expect(within(editor).getByTestId('date-clear-started_at')).toBeDisabled()
    expect(within(editor).getByTestId('date-clear-done_at')).toBeDisabled()
    fireEvent.change(within(editor).getByTestId('date-input-done_at'), { target: { value: '2026-12-10' } })
    await waitFor(() => expect(api.updateWorkItem).toHaveBeenCalledWith('HOT-1', { done_at: '2026-12-10' }))
    fireEvent.change(within(editor).getByTestId('date-input-live_at'), { target: { value: '2026-12-07' } })
    await waitFor(() => expect(api.updateWorkItem).toHaveBeenLastCalledWith('HOT-1', { live_at: '2026-12-07' }))
    fireEvent.click(within(editor).getByTestId('date-clear-live_at'))
    await waitFor(() => expect(api.updateWorkItem).toHaveBeenLastCalledWith('HOT-1', { live_at: '' }))
    // Boş girdi bir şey yazmaz.
    const calls = api.updateWorkItem.mock.calls.length
    fireEvent.change(within(editor).getByTestId('date-input-started_at'), { target: { value: '' } })
    expect(api.updateWorkItem.mock.calls.length).toBe(calls)
    // Kapat düzenleyiciyi gizler.
    fireEvent.click(screen.getByTestId('work-item-dates-edit'))
    expect(screen.queryByTestId('work-item-dates-editor')).not.toBeInTheDocument()
  })

  it('shows a write error in the editor', async () => {
    const api = apiFor(detail())
    api.updateWorkItem.mockRejectedValueOnce(new Error('geçersiz tarih'))
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    fireEvent.click(await screen.findByTestId('work-item-dates-edit'))
    fireEvent.change(screen.getByTestId('date-input-started_at'), { target: { value: '2026-12-01' } })
    expect(await screen.findByTestId('work-item-dates-error')).toHaveTextContent('geçersiz tarih')
  })

  it('records the change as a timeline row with the field names "Canlıya çıkış" and "Jira Done"', () => {
    const entry: TimelineEntry = { type: 'update', id: 'u1', at: minutesAgo(5), session: null, source: 'user', summary: 'Canlıya çıkış, Jira Done güncellendi', changes: [{ field: 'live_at', before: '', after: '2026-12-08' }, { field: 'done_at', before: '2026-12-09', after: '' }] }
    render(<ItemTimeline entries={[entry]} itemKey="HOT-1" agents={[]} now={now} />)
    fireEvent.click(screen.getByTestId('timeline-update-toggle'))
    const changes = screen.getByTestId('timeline-update-changes')
    expect(changes).toHaveTextContent('Canlıya çıkış')
    expect(changes).toHaveTextContent('Jira Done')
    expect(within(changes).getAllByTestId('update-before').map(node => node.textContent)).toEqual(['türetilen', '2026-12-09'])
    expect(within(changes).getAllByTestId('update-after').map(node => node.textContent)).toEqual(['2026-12-08', 'türetilen'])
  })
})

describe('cards', () => {
  const card = (key: string, patch: Partial<BoardItem> = {}): BoardItem => ({ key, title: `${key} başlığı`, status: 'Done', phase: 'live', jira_phase: 'live', children: [], blocked: false, last_milestone: null, conversations: [], ...patch })
  const sprints = [defaultSprint('2026-11'), { ...defaultSprint('2026-12'), current: true }]

  it('shows live first and Jira Done second, whichever exist, and does not repeat a dated event as a sprint chip', () => {
    render(<WorkBoardPage board={{ groups: [{ id: 'done', label: 'Tamamlananlar', items: [
      card('HOT-1', { live_at: day(8), done_at: day(9), sprint_events: ['started', 'live', 'done'] }), card('HOT-2', { done_at: day(9), sprint_events: ['live'] }), card('HOT-3', { live_at: day(8) }), card('HOT-4'),
    ] }], unlinked: [], waiting_count: 0, sprints }} sprint="current" onSprint={() => undefined} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    fireEvent.click(screen.getByTestId('work-done-toggle'))
    const first = screen.getByTestId('work-row-HOT-1')
    const chips = within(first).getAllByTestId(/^card-(live|done)$/).map(node => node.textContent)
    expect(chips).toEqual(['Canlıya çıktı 08.12', 'Jira Done 09.12'])
    expect(within(first).getAllByTestId(/^sprint-chip-/).map(node => node.textContent)).toEqual(['bu sprintte başladı'])
    expect(within(screen.getByTestId('work-row-HOT-2')).getByTestId('sprint-chip-live')).toHaveTextContent('bu sprintte canlıya çıktı')
    expect(within(screen.getByTestId('work-row-HOT-2')).queryByTestId('card-live')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('work-row-HOT-2')).getByTestId('card-done')).toHaveTextContent('Jira Done 09.12')
    expect(within(screen.getByTestId('work-row-HOT-3')).getByTestId('card-live')).toBeInTheDocument()
    expect(within(screen.getByTestId('work-row-HOT-3')).queryByTestId('card-done')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('work-row-HOT-4')).queryByTestId(/^card-/)).not.toBeInTheDocument()
  })
})
