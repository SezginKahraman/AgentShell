import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mergeTimelineEntries, WorkItemPage } from './workitems'
import type { TimelineEntry, WorkAgent, WorkItemDetail } from './types'

afterEach(cleanup)

const entry = (id: string): TimelineEntry => ({ type: 'update', id, at: '2026-12-10T10:00:00Z', session: null, source: 'user', summary: id, changes: [] })

describe('mergeTimelineEntries', () => {
  // Aktivite sonraki sayfayı hem kaydırma hem otomatik doldurma hem düğme ile ister; render olmadan önce gelen ikinci istek eski imleçle aynı sayfayı bir daha getirebilir.
  it('appends a page but drops rows that are already shown, keeping the order', () => {
    const current = [entry('a'), entry('b')]
    expect(mergeTimelineEntries(current, [entry('c'), entry('d')]).map(row => row.id)).toEqual(['a', 'b', 'c', 'd'])
    expect(mergeTimelineEntries(current, [entry('b'), entry('c')]).map(row => row.id)).toEqual(['a', 'b', 'c'])
    const twice = mergeTimelineEntries(mergeTimelineEntries(current, [entry('c'), entry('d')]), [entry('c'), entry('d')])
    expect(twice.map(row => row.id)).toEqual(['a', 'b', 'c', 'd'])
  })

  it('returns the same list when the page brings nothing new', () => {
    const current = [entry('a')]
    expect(mergeTimelineEntries(current, [entry('a')])).toBe(current)
  })
})

describe('Aktivite paging', () => {
  const now = new Date(2026, 11, 10, 12, 0, 0)
  const iso = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
  const row = (id: string, minutes: number): TimelineEntry => ({ type: 'update', id, at: iso(minutes), session: null, source: 'user', summary: `satır ${id}`, changes: [] })
  const agent = (id: string): WorkAgent => ({ id, short_id: id.slice(0, 8), client: 'claude-code', title: `Sohbet ${id}`, worktree: false, state: 'working', state_since: iso(30), started_at: iso(300), last_event_at: iso(2), effective_state: 'working', color: 0, tracked: true })
  const detail: WorkItemDetail = {
    item: { key: 'HOT-1', title: 'Madde', status: 'Testing', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: iso(1), phase: 'testing', phase_label: 'Testing' },
    children: [], conversations: [{ agent: agent('chat-a'), links: [] }], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [],
  }
  const deferred = <T,>() => { let resolve!: (value: T) => void; const promise = new Promise<T>(done => { resolve = done }); return { promise, resolve } }
  type Page = { entries: TimelineEntry[]; next_cursor: string }

  it('keeps one request in flight and always asks for the cursor the last page returned', async () => {
    const pending: Record<string, ReturnType<typeof deferred<Page>>> = { c1: deferred<Page>(), c2: deferred<Page>() }
    const workItemTimeline = vi.fn(async (_key: string, options: { cursor?: string } = {}) => (options.cursor ? pending[options.cursor].promise : { entries: [row('a', 1), row('b', 2)], next_cursor: 'c1' }))
    const api = { getWorkItem: vi.fn(async () => detail), updateWorkItem: vi.fn(async () => detail), workItemTimeline }
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    const button = await screen.findByTestId('work-events-more')
    fireEvent.click(button)
    fireEvent.click(button)
    fireEvent.click(button)
    expect(workItemTimeline.mock.calls.filter(call => call[1]?.cursor).map(call => call[1]?.cursor)).toEqual(['c1'])
    pending.c1.resolve({ entries: [row('c', 3), row('d', 4)], next_cursor: 'c2' })
    await waitFor(() => expect(screen.getAllByTestId('timeline-update')).toHaveLength(4))
    fireEvent.click(screen.getByTestId('work-events-more'))
    pending.c2.resolve({ entries: [row('e', 5)], next_cursor: '' })
    await waitFor(() => expect(screen.getAllByTestId('timeline-update')).toHaveLength(5))
    expect(workItemTimeline.mock.calls.filter(call => call[1]?.cursor).map(call => call[1]?.cursor)).toEqual(['c1', 'c2'])
  })

  it('drops a late older page when the conversation filter changed meanwhile', async () => {
    const late = deferred<Page>()
    const workItemTimeline = vi.fn(async (_key: string, options: { cursor?: string; session?: string } = {}) => {
      if (options.cursor) return late.promise
      return options.session ? { entries: [row('f1', 1)], next_cursor: '' } : { entries: [row('a', 1)], next_cursor: 'c1' }
    })
    const api = { getWorkItem: vi.fn(async () => detail), updateWorkItem: vi.fn(async () => detail), workItemTimeline }
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    fireEvent.click(await screen.findByTestId('work-events-more'))
    fireEvent.click(await screen.findByTestId('activity-filter-chat-a')) // süzgeç değişti: liste yeniden yüklenir
    await waitFor(() => expect(screen.getByText('satır f1')).toBeInTheDocument())
    late.resolve({ entries: [row('old1', 9), row('old2', 10)], next_cursor: 'cX' })
    await new Promise(resolve => setTimeout(resolve, 20))
    expect(screen.queryByText('satır old1')).not.toBeInTheDocument()
    expect(screen.queryByText('satır old2')).not.toBeInTheDocument()
    expect(screen.queryByTestId('work-events-more')).not.toBeInTheDocument() // eski sayfanın imleci yeni listeye taşınmadı
  })
})
