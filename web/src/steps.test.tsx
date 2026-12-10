import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { journeyLanes, refTreeOrder } from './workNetwork'
import { RecordRefs, StepsBar, WorkBoardPage, WorkItemPage } from './workitems'
import type { BoardItem, WorkItemDetail, WorkItemPatch, WorkRef, WorkStep } from './types'

beforeEach(() => { window.localStorage.setItem('agentshell.work.view', 'list'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { window.localStorage.clear(); cleanup(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const steps: WorkStep[] = [
  { id: '1', position: 1, title: 'SQL Request 1', status: 'done', done_at: minutesAgo(100) },
  { id: '2', position: 2, title: 'Deployment', status: 'current', url: 'https://jenkins.example.com/job/1' },
  { id: '3', position: 3, title: 'SQL Request 2', status: 'todo', note: 'Prod için' },
]

describe('stepper', () => {
  it('shows the steps in order with the current one highlighted and links the step that has an address', () => {
    render(<StepsBar steps={steps} />)
    const items = within(screen.getByTestId('work-steps')).getAllByRole('listitem')
    expect(items.map(item => item.getAttribute('data-status'))).toEqual(['done', 'current', 'todo'])
    expect(items[1]).toHaveAttribute('aria-current', 'step')
    expect(items[0]).not.toHaveAttribute('aria-current')
    expect(screen.getByTestId('work-steps-summary')).toHaveTextContent('Adım 2/3 · Deployment')
    expect(within(items[1]).getByRole('link', { name: /Deployment/ })).toHaveAttribute('href', 'https://jenkins.example.com/job/1')
    expect(within(items[1]).getByRole('link')).toHaveAttribute('rel', 'noopener noreferrer')
    expect(items[2]).toHaveAttribute('title', 'Prod için')
    expect(within(items[0]).getByText('✓')).toBeInTheDocument()
  })

  it('renders nothing for an item without a plan and never links a non-http address', () => {
    const { container } = render(<StepsBar steps={[]} />)
    expect(container).toBeEmptyDOMElement()
    cleanup()
    render(<StepsBar steps={[{ id: '1', position: 1, title: 'Tuzak', status: 'current', url: 'javascript:alert(1)' }]} />)
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  const detail = (patch: Partial<WorkItemDetail> = {}): WorkItemDetail => ({
    item: { key: 'HOT-40093', title: 'Vitrin', status: 'In Development', blocked: false, hidden: false, in_notes: true, source: 'manual', updated_at: minutesAgo(1), phase: 'development', phase_label: 'Geliştirme' },
    children: [], conversations: [], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, refs: [], updates: [], steps, ...patch,
  })

  it('puts the stepper under the phase bar on the item page and the current step in Yolculuk', async () => {
    const value = detail()
    render(<WorkItemPage api={{ getWorkItem: async () => value, updateWorkItem: async () => value, workItemTimeline: async () => ({ entries: [], next_cursor: '' }) }} itemKey="HOT-40093" onBack={() => undefined} now={now} />)
    const bar = await screen.findByTestId('work-steps')
    expect(screen.getByTestId('phase-bar').compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    const lane = screen.getByTestId('journey-step')
    expect(lane).toHaveTextContent('Adım 2/3 · Deployment')
    expect(lane).toHaveTextContent('Sıradaki: SQL Request 2')
    expect(within(lane).getByTestId('journey-step-link')).toHaveAttribute('href', 'https://jenkins.example.com/job/1')
  })

  it('words the Yolculuk lane for finished and stalled plans, and has none without a plan', () => {
    const lane = (list: WorkStep[]) => journeyLanes({ item: { status: 'x', blocked: false }, refs: [], blockedBy: '', steps: list, now }).find(entry => entry.id === 'step')
    expect(lane([])).toBeUndefined()
    expect(lane(steps.map(step => ({ ...step, status: 'done' as const })))).toMatchObject({ mark: '✓', title: '3/3 adım tamam' })
    expect(lane([{ ...steps[0] }, { ...steps[2] }])).toMatchObject({ mark: '–', title: 'Şu anki adım yok · 1/2 tamam', meta: 'Sıradaki: SQL Request 2' })
  })

  it('shows "Adım 2/3 · Deployment" on the board card only when the item has a plan and a current step', () => {
    const card = (key: string, patch: Partial<BoardItem> = {}): BoardItem => ({ key, title: `${key} başlığı`, status: 'In Development', phase: 'development', jira_phase: 'development', children: [], blocked: false, last_milestone: null, conversations: [], ...patch })
    render(<WorkBoardPage board={{ groups: [{ id: 'development', label: 'Geliştirme', items: [card('HOT-1', { steps_total: 3, step_index: 2, step_title: 'Deployment' }), card('HOT-2', { steps_total: 2 }), card('HOT-3')] }], unlinked: [], waiting_count: 0 }} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    expect(within(screen.getByTestId('work-row-HOT-1')).getByTestId('step-chip')).toHaveTextContent('Adım 2/3 · Deployment')
    expect(within(screen.getByTestId('work-row-HOT-2')).queryByTestId('step-chip')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('work-row-HOT-3')).queryByTestId('step-chip')).not.toBeInTheDocument()
  })
})

describe('nested links in Linkler', () => {
  const ref = (id: string, patch: Partial<WorkRef> = {}): WorkRef => ({ ref_id: id, key: 'HOT-40093', url: `https://jira.example.com/browse/${id}`, label: id, kind: 'jira', relation: 'related', added_at: minutesAgo(100), ...patch })

  it('orders children under their parent with a depth and keeps unreachable links', () => {
    const order = refTreeOrder([ref('C', { parent: 'B' }), ref('A'), ref('B', { parent: 'A' }), ref('D'), ref('X', { parent: 'Y' }), ref('Y', { parent: 'X' })])
    expect(order.map(entry => `${entry.ref.ref_id}:${entry.depth}`)).toEqual(['A:0', 'B:1', 'C:2', 'D:0', 'X:0', 'Y:1'])
  })

  it('indents children in the list and sends parent from the "Bağlı olduğu" select', async () => {
    const save = vi.fn(async (_patch: WorkItemPatch) => undefined)
    render(<RecordRefs refs={[ref('HOT-41748'), ref('HOT-36500', { parent: 'HOT-41748' })]} save={save} />)
    const rows = screen.getAllByTestId('record-ref-row')
    expect(rows.map(row => row.getAttribute('data-depth'))).toEqual(['0', '1'])
    expect(rows[1].style.paddingLeft).toBe('24px')
    fireEvent.click(screen.getByTestId('record-refs-add'))
    fireEvent.change(screen.getByTestId('ref-url-input'), { target: { value: 'https://jira.example.com/browse/HOT-5' } })
    fireEvent.change(screen.getByTestId('ref-label-input'), { target: { value: 'HOT-5' } })
    fireEvent.change(screen.getByTestId('ref-parent-select'), { target: { value: 'HOT-41748' } })
    fireEvent.click(screen.getByTestId('ref-save'))
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1))
    expect(save.mock.calls[0][0].add_refs?.[0]).toMatchObject({ url: 'https://jira.example.com/browse/HOT-5', label: 'HOT-5', parent: 'HOT-41748' })
  })
})
