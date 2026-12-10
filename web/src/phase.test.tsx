import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { ItemTimeline, phaseMismatchText, WorkBoardPage, WorkItemPage } from './workitems'
import type { BoardItem, WorkAgent, WorkBoard, WorkItemDetail, WorkItemPatch } from './types'

beforeEach(() => { window.localStorage.setItem('agentshell.work.view', 'list'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { window.localStorage.clear(); cleanup(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const card = (key: string, patch: Partial<BoardItem> = {}): BoardItem => ({ key, title: `${key} başlığı`, status: 'Backlog', phase: 'todo', jira_phase: 'todo', children: [], blocked: false, last_milestone: null, conversations: [], ...patch })
const board = (items: BoardItem[]): WorkBoard => ({ groups: [{ id: 'development', label: 'Geliştirme · Code Review', items }], unlinked: [], waiting_count: 0 })
const agent: WorkAgent = { id: 'c1', short_id: 'c1', client: 'claude-code', title: 'Bir', worktree: false, state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(300), last_event_at: minutesAgo(2), effective_state: 'working', color: 0, tracked: true }

describe('AgentShell phase vs Jira phase', () => {
  it('shows both only when they are known and differ', () => {
    expect(phaseMismatchText({ agentshell_phase: 'development', jira_phase: 'todo', status: 'Backlog' })).toBe('AgentShell: Geliştirme · Jira: Backlog')
    expect(phaseMismatchText({ agentshell_phase: 'development', jira_phase: 'todo' })).toBe('AgentShell: Geliştirme · Jira: Yapılacak')
    expect(phaseMismatchText({ agentshell_phase: 'review', jira_phase: 'review', status: 'Code Review' })).toBe('')
    expect(phaseMismatchText({ agentshell_phase: '', jira_phase: 'todo', status: 'Backlog' })).toBe('')
    expect(phaseMismatchText({ jira_phase: 'todo' })).toBe('')
    expect(phaseMismatchText({ agentshell_phase: 'development', jira_phase: 'unknown' })).toBe('')
  })

  it('draws the chip on the board card only when the phases differ and the bar follows the effective phase', () => {
    render(<WorkBoardPage board={board([
      card('HOT-1', { phase: 'development', agentshell_phase: 'development' }),
      card('HOT-2', { phase: 'review', jira_phase: 'review', status: 'Code Review' }),
    ])} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(within(screen.getByTestId('work-row-HOT-1')).getByTestId('phase-mismatch')).toHaveTextContent('AgentShell: Geliştirme · Jira: Backlog')
    expect(within(screen.getByTestId('work-row-HOT-1')).getByTestId('phase-development')).toHaveAttribute('data-state', 'current')
    expect(within(screen.getByTestId('work-row-HOT-2')).queryByTestId('phase-mismatch')).not.toBeInTheDocument()
  })
})

const detail = (patch: Partial<WorkItemDetail['item']> = {}): WorkItemDetail => ({
  item: { key: 'HOT-1', title: 'Yatak tipi', status: 'Backlog', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: minutesAgo(1), phase: 'todo', phase_label: 'Yapılacak', jira_phase: 'todo', jira_phase_label: 'Yapılacak', ...patch },
  children: [], conversations: [{ agent, links: [{ id: 1, session_id: 'c1', key: 'HOT-1', source: 'branch', from: agent.started_at }] }], phase_durations: [],
  record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [],
})
const apiFor = (value: WorkItemDetail) => ({
  getWorkItem: vi.fn(async () => value),
  workItemTimeline: vi.fn(async () => ({ entries: [], next_cursor: '' })),
  updateWorkItem: vi.fn(async (_key: string, _patch: WorkItemPatch) => value),
})

describe('item page phase', () => {
  it('lets the effective phase win in the bar and shows both phases in the header when they differ', async () => {
    render(<WorkItemPage api={apiFor(detail({ phase: 'development', phase_label: 'Geliştirme', agentshell_phase: 'development' }))} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    expect(await screen.findByTestId('work-item-status')).toHaveTextContent('AgentShell: Geliştirme · Jira: Backlog')
    expect(screen.getByTestId('phase-development')).toHaveAttribute('data-state', 'current')
    expect(screen.getByTestId('work-phase-select')).toHaveValue('development')
  })

  it('falls back to the Jira phase when the AgentShell phase is empty', async () => {
    render(<WorkItemPage api={apiFor(detail({ phase: 'testing', phase_label: 'Testing', status: 'Testing', jira_phase: 'testing' }))} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    expect(await screen.findByTestId('work-item-status')).toHaveTextContent(/^Testing$/)
    expect(screen.getByTestId('phase-testing')).toHaveAttribute('data-state', 'current')
    expect(screen.getByTestId('work-phase-select')).toHaveValue('')
    expect(screen.queryByTestId('phase-mismatch')).not.toBeInTheDocument()
  })

  it('writes the chosen phase through the item PUT and clears it with the empty option', async () => {
    const api = apiFor(detail())
    render(<WorkItemPage api={api} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    const select = await screen.findByTestId('work-phase-select')
    expect(within(select).getAllByRole('option').map(option => option.textContent)).toEqual(["Jira'dan türet (Backlog · Yapılacak)", 'Yapılacak', 'Geliştirme', 'Code Review', 'Testing', 'UAT', 'Canlı'])
    fireEvent.change(select, { target: { value: 'testing' } })
    await waitFor(() => expect(api.updateWorkItem).toHaveBeenCalledWith('HOT-1', { phase: 'testing' }))
    fireEvent.change(screen.getByTestId('work-phase-select'), { target: { value: '' } })
    await waitFor(() => expect(api.updateWorkItem).toHaveBeenLastCalledWith('HOT-1', { phase: '' }))
  })

  it('puts Yolculuk left of Aktivite under the graph, two columns from 1200 px, and the record sections below', async () => {
    render(<WorkItemPage api={apiFor(detail())} itemKey="HOT-1" onBack={() => undefined} now={now} />)
    const pair = await screen.findByTestId('work-journey-activity')
    expect(pair.className).toContain('min-[1200px]:grid-cols-2')
    expect(Array.from(pair.children).map(child => child.getAttribute('data-testid'))).toEqual(['work-journey', 'work-activity'])
    const follows = (a: HTMLElement, b: HTMLElement) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING)
    expect(follows(screen.getByTestId('work-network'), pair)).toBe(true)
    for (const id of ['record-status', 'record-refs', 'work-conversations']) expect(follows(pair, screen.getByTestId(id)), id).toBe(true)
    expect(screen.getByTestId('work-journey').closest('aside')).toBeNull()
  })

  it('records phase changes as "Faz" with Turkish names', () => {
    const entry = { type: 'update' as const, id: 'u1', at: minutesAgo(5), session: null, source: 'user' as const, summary: 'Faz güncellendi', changes: [{ field: 'phase', before: '', after: 'development' }, { field: 'phase', before: 'development', after: '' }] }
    render(<ItemTimeline entries={[entry]} itemKey="HOT-1" agents={[]} now={now} />)
    fireEvent.click(screen.getByTestId('timeline-update-toggle'))
    const changes = screen.getByTestId('timeline-update-changes')
    expect(changes).toHaveTextContent('Faz')
    expect(within(changes).getAllByTestId('update-before').map(node => node.textContent)).toEqual(["Jira'dan", 'Geliştirme'])
    expect(within(changes).getAllByTestId('update-after').map(node => node.textContent)).toEqual(['Geliştirme', "Jira'dan"])
  })
})

describe('unknown item', () => {
  it('says "Madde bulunamadı" with a Work items button when the API answers 404', async () => {
    const missing = Object.assign(new Error('not found'), { status: 404 })
    const api = { ...apiFor(detail()), getWorkItem: vi.fn(async () => { throw missing }) }
    const onBack = vi.fn()
    render(<WorkItemPage api={api} itemKey="HOT-404" onBack={onBack} now={now} />)
    expect(await screen.findByTestId('work-item-missing')).toHaveTextContent('Madde bulunamadı: HOT-404')
    fireEvent.click(screen.getByRole('button', { name: /Work items/ }))
    expect(onBack).toHaveBeenCalled()
  })
})
