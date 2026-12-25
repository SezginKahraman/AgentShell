import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { journeyLanes, refTreeOrder } from './workNetwork'
import { groupSteps, RecordRefs, STEP_COLLAPSE_AFTER, StepsBar, WorkBoardPage, WorkItemPage } from './workitems'
import type { BoardItem, WorkItemDetail, WorkItemPatch, WorkRef, WorkStep } from './types'

beforeEach(() => { window.localStorage.setItem('agentshell.work.view2', 'list'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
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

describe('grouped stepper', () => {
  const step = (position: number, title: string, status: WorkStep['status'] = 'todo'): WorkStep => ({ id: String(position), position, title, status })

  it('splits titles on the first " · " into groups and strips the prefix', () => {
    const groups = groupSteps([step(1, 'Faz 1 · Branch sync · ve merge'), step(2, 'Faz 1 · Analiz'), step(3, 'Faz 2 · Deploy'), step(4, 'Faz 2 · Test')])
    expect(groups.map(group => group.name)).toEqual(['Faz 1', 'Faz 2'])
    expect(groups[0].rows.map(row => row.title)).toEqual(['Branch sync · ve merge', 'Analiz'])
    expect(groups[1].rows.map(row => row.index)).toEqual([2, 3])
  })

  it('keeps titles without a prefix flat, and a lone prefixed step keeps its full title', () => {
    expect(groupSteps([step(1, 'SQL Request 1'), step(2, 'Deployment')])).toEqual([expect.objectContaining({ name: '' })])
    const mixed = groupSteps([step(1, 'Hazırlık'), step(2, 'Faz 1 · A'), step(3, 'Faz 1 · B'), step(4, 'Tek · Başına'), step(5, 'Kapanış')])
    expect(mixed.map(group => [group.name, group.rows.map(row => row.title)])).toEqual([['', ['Hazırlık']], ['Faz 1', ['A', 'B']], ['', ['Tek · Başına', 'Kapanış']]])
    expect(groupSteps([step(1, ' · boş önek'), step(2, ' · boş önek')]).map(group => group.name)).toEqual([''])
  })

  const twelve: WorkStep[] = [
    ...Array.from({ length: 7 }, (_, i) => step(i + 1, `Faz 1 · Adım ${i + 1} çok uzun bir başlık ${'x'.repeat(i)}`, 'done')),
    step(8, 'Faz 2 · Prod SQL', 'done'), step(9, 'Faz 2 · Prod deploy', 'current'), step(10, 'Faz 2 · Doğrulama'), step(11, 'Faz 2 · Kapanış notu'), step(12, 'Faz 2 · Arşiv'),
  ]

  it('renders group headings with done counts, highlights the current step and keeps the summary header', () => {
    render(<StepsBar steps={twelve} />)
    const headings = screen.getAllByTestId('work-step-group-heading')
    expect(headings.map(heading => heading.textContent)).toEqual(['Faz 1 · 7/7', 'Faz 2 · 1/5'])
    expect(screen.getByTestId('work-steps-summary')).toHaveTextContent('Adım 9/12 · Faz 2 · Prod deploy')
    const now = screen.getByTestId('work-step-9')
    expect(now).toHaveAttribute('aria-current', 'step')
    expect(now).toHaveTextContent('Prod deploy')
    expect(now).not.toHaveTextContent('Faz 2')
    expect(within(now).getByTestId('work-step-now')).toHaveTextContent('şu an')
    expect(now.className).toContain('bg-orange-soft')
    expect(screen.getAllByTestId('work-step-now')).toHaveLength(1)
    expect(screen.getByTestId('work-step-10').className).not.toContain('bg-orange-soft')
    expect(screen.getByTestId('work-step-10')).toHaveAttribute('data-status', 'todo')
  })

  it('collapses more than three leading done steps of a group into one row and expands on click', () => {
    expect(STEP_COLLAPSE_AFTER).toBe(3)
    render(<StepsBar steps={twelve} />)
    // Faz 1: yedi tamamlanmış adım tek satırda; Faz 2'deki tamamlanmış adım olduğu gibi görünür.
    const toggle = screen.getByRole('button', { name: '7 adım tamamlandı' })
    expect(screen.queryByTestId('work-step-1')).not.toBeInTheDocument()
    expect(screen.getByTestId('work-step-8')).toBeInTheDocument()
    expect(screen.getByTestId('work-step-9')).toBeInTheDocument()
    fireEvent.click(toggle)
    for (let id = 1; id <= 7; id++) expect(screen.getByTestId(`work-step-${id}`)).toHaveAttribute('data-status', 'done')
    expect(screen.queryByRole('button', { name: '7 adım tamamlandı' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'tamamlananları gizle' }))
    expect(screen.queryByTestId('work-step-1')).not.toBeInTheDocument()
  })

  it('uses one native toggle button (Enter and Space activate it as a click) that keeps focus, mirrors its state in aria-expanded and points at the list it controls', () => {
    render(<StepsBar steps={twelve} />)
    const toggle = screen.getByRole('button', { name: '7 adım tamamlandı' })
    // Yerel <button type="button">: tarayıcı Enter ve Boşluk'u tıklamaya çevirir (jsdom bunu yapmaz, tıklama olayı burada onun yerine geçer).
    expect(toggle.tagName).toBe('BUTTON')
    expect(toggle).toHaveAttribute('type', 'button')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    const list = document.getElementById(toggle.getAttribute('aria-controls') as string)
    expect(list?.tagName).toBe('OL')
    toggle.focus()
    fireEvent.click(toggle)
    const open = screen.getByRole('button', { name: 'tamamlananları gizle' })
    expect(open).toBe(toggle) // aynı düğme, odak onda kalır
    expect(open).toHaveAttribute('aria-expanded', 'true')
    expect(document.activeElement).toBe(toggle)
    expect(list).toContainElement(screen.getByTestId('work-step-1'))
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(document.activeElement).toBe(toggle)
    expect(screen.queryByTestId('work-step-1')).not.toBeInTheDocument()
  })

  it('labels each group list with its heading, which is an h3', () => {
    render(<StepsBar steps={twelve} />)
    expect(screen.getByRole('heading', { level: 3, name: /^Faz 1\s*·\s*7\/7$/ })).toBeInTheDocument()
    expect(screen.getByRole('list', { name: /^Faz 2\s*·\s*1\/5$/ })).toBeInTheDocument()
    expect(screen.getByRole('list', { name: /^Faz 1\s*·\s*7\/7$/ })).toBeInTheDocument()
  })

  it('treats an unprefixed flat list as one implicit group: its leading done steps collapse too', () => {
    const flat = [step(1, 'a', 'done'), step(2, 'b', 'done'), step(3, 'c', 'done'), step(4, 'd', 'done'), step(5, 'e', 'current'), step(6, 'f')]
    render(<StepsBar steps={flat} />)
    expect(screen.queryByRole('heading')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '4 adım tamamlandı' })).toBeInTheDocument()
    expect(screen.queryByTestId('work-step-1')).not.toBeInTheDocument()
    expect(screen.getByTestId('work-step-5')).toBeInTheDocument()
  })

  it('draws no dangling connector under a collapsed last row (an all-done group), and joins rows once expanded', () => {
    const allDone = [step(1, 'Faz 1 · a', 'done'), step(2, 'Faz 1 · b', 'done'), step(3, 'Faz 1 · c', 'done'), step(4, 'Faz 1 · d', 'done'), step(5, 'Faz 1 · e', 'done')]
    render(<StepsBar steps={allDone} />)
    expect(screen.queryAllByTestId('work-step-connector')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: '5 adım tamamlandı' }))
    // toggle + beş satır = altı satır, altı satırın beşinde bağlayıcı (sonuncuda yok)
    expect(screen.getAllByTestId('work-step-connector')).toHaveLength(5)
    expect(screen.getAllByRole('listitem')).toHaveLength(6)
    fireEvent.click(screen.getByRole('button', { name: 'tamamlananları gizle' }))
    expect(screen.queryAllByTestId('work-step-connector')).toHaveLength(0)
  })

  it('handles a plan without a current step, a single step and an empty plan', () => {
    const { unmount } = render(<StepsBar steps={[step(1, 'a', 'done'), step(2, 'b'), step(3, 'c')]} />)
    expect(screen.queryByTestId('work-steps-summary')).not.toBeInTheDocument()
    expect(screen.queryByText('şu an')).not.toBeInTheDocument()
    expect(screen.queryByRole('listitem', { current: 'step' })).not.toBeInTheDocument()
    unmount()
    const single = render(<StepsBar steps={[step(1, 'Tek adım', 'current')]} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
    expect(screen.queryAllByTestId('work-step-connector')).toHaveLength(0)
    expect(screen.getByTestId('work-steps-summary')).toHaveTextContent('Adım 1/1 · Tek adım')
    single.unmount()
    const empty = render(<StepsBar steps={[]} />)
    expect(empty.container).toBeEmptyDOMElement()
  })

  it('shows the current-step tag with a readable colour pair (dark orange text on the soft orange token, not white on bright orange)', () => {
    render(<StepsBar steps={twelve} />)
    const tag = screen.getByText('şu an')
    expect(tag.className).toContain('text-orange-text')
    expect(tag.className).toContain('bg-orange-soft')
    expect(tag.className).not.toContain('text-on-primary')
  })

  it('does not collapse three or fewer done steps and shows future steps of the current group', () => {
    render(<StepsBar steps={[step(1, 'a', 'done'), step(2, 'b', 'done'), step(3, 'c', 'done'), step(4, 'd', 'current'), step(5, 'e')]} />)
    expect(screen.queryByTestId('work-steps-expand')).not.toBeInTheDocument()
    expect(screen.getAllByRole('listitem')).toHaveLength(5)
    expect(screen.queryByTestId('work-step-group-heading')).not.toBeInTheDocument()
  })

  it('has no inline dash connectors and wraps long titles inside their own row', () => {
    const { container } = render(<StepsBar steps={twelve} />)
    expect(container.querySelector('ol.flex-wrap')).toBeNull()
    expect(screen.getByTestId('work-step-9').className).toContain('pl-10')
    expect(screen.getByTestId('work-steps').className).toContain('max-w-[720px]')
  })
})
