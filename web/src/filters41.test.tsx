import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { defaultSprint } from './sprints'
import { itemMatches, readBoardFilter, WorkBoardPage } from './workitems'
import type { AgentState, BoardItem, WorkAgent, WorkBoard } from './types'

beforeEach(() => { window.history.replaceState(null, '', '/work-items'); window.localStorage.setItem('agentshell.work.view2', 'cards'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { window.history.replaceState(null, '', '/'); window.localStorage.clear(); cleanup(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const conversation = (id: string, state: AgentState) => ({ id, title: id, short_id: id, state, color: 0 })
const card = (key: string, patch: Partial<BoardItem> = {}): BoardItem => ({ key, title: `${key} başlığı`, status: 'Testing', phase: 'testing', jira_phase: 'testing', children: [], blocked: false, last_milestone: null, conversations: [], ...patch })
const agent = (id: string, state: AgentState): WorkAgent => ({ id, short_id: id, client: 'claude-code', title: id, worktree: false, state, state_since: minutesAgo(30), started_at: minutesAgo(300), last_event_at: minutesAgo(2), effective_state: state, color: 0, tracked: true })

// 6 madde: HOT-1 bloklu, HOT-2 çalışan chat, HOT-3 sessiz chat, HOT-4 bekleyen, HOT-5 çalışan + bekleyen, HOT-6 hiçbiri; maddesiz bir çalışan ve bir sessiz konuşma.
const board = (patch: Partial<WorkBoard> = {}): WorkBoard => ({
  groups: [
    { id: 'blocked', label: 'Bloklu', items: [card('HOT-1', { blocked: true, waiting_reason: 'Bloklu' })] },
    { id: 'testing', label: 'Testing', items: [
      card('HOT-2', { conversations: [conversation('c2', 'working')] }), card('HOT-3', { conversations: [conversation('c3', 'stale')] }),
      card('HOT-4', { waiting_reason: 'Onay bekleyen chat' }), card('HOT-5', { conversations: [conversation('c5', 'working'), conversation('c5b', 'needs_approval')], waiting_reason: 'Onay bekleyen chat' }), card('HOT-6'),
    ] },
  ],
  unlinked: [agent('u1', 'working'), agent('u2', 'stale')], waiting_count: 99, sprints: [defaultSprint('2026-12')], ...patch,
})
const renderBoard = (value: WorkBoard = board(), extra: Partial<Parameters<typeof WorkBoardPage>[0]> = {}) => render(<WorkBoardPage board={value} sprint="current" onSprint={() => undefined} onOpen={() => undefined} onLink={() => undefined} now={now} {...extra} />)
const rows = () => screen.queryAllByTestId(/^work-row-/).map(node => node.getAttribute('data-testid')?.replace('work-row-', ''))
const unlinked = () => screen.queryAllByTestId(/^work-unlinked-/).map(node => node.getAttribute('data-testid')?.replace('work-unlinked-', ''))

describe('summary counts as filters (cards view)', () => {
  it('shows the totals of the scope on the chips, not the filtered subset, and waiting counts the shown cards', () => {
    renderBoard()
    const text = (id: string) => screen.getByTestId(`work-filter-${id}`).textContent
    expect(text('total')).toBe('6 madde')
    expect(text('blocked')).toBe('1 bloklu')
    expect(text('working')).toBe('3 sohbet çalışıyor') // HOT-2, HOT-5 ve maddesiz u1
    expect(text('quiet')).toBe('2 sessiz') // HOT-3 ve maddesiz u2
    expect(text('waiting')).toBe('3 senden bekleyen') // sunucunun waiting_count'u (99) değil, kapsamdaki kartlar
    fireEvent.click(screen.getByTestId('work-filter-blocked'))
    expect(text('total')).toBe('6 madde')
    expect(text('working')).toBe('3 sohbet çalışıyor')
  })

  it.each([
    ['blocked', ['HOT-1'], []],
    ['working', ['HOT-2', 'HOT-5'], ['u1']],
    ['quiet', ['HOT-3'], ['u2']],
    ['waiting', ['HOT-1', 'HOT-4', 'HOT-5'], []],
  ])('"%s" shows only its items, one at a time, and clicking it again clears it', (id, keys, loose) => {
    renderBoard()
    expect(rows()).toHaveLength(6)
    const chip = screen.getByTestId(`work-filter-${id}`)
    fireEvent.click(chip)
    expect(chip).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('work-filter-total')).toHaveAttribute('aria-pressed', 'false')
    expect(rows().sort()).toEqual(keys)
    expect(unlinked()).toEqual(loose)
    expect(window.location.search).toBe(`?f=${id}`)
    // Bir seferde biri: başka çipe geçmek öncekini bırakır.
    const other = ['blocked', 'working', 'quiet', 'waiting'].find(candidate => candidate !== id) as string
    fireEvent.click(screen.getByTestId(`work-filter-${other}`))
    expect(chip).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByTestId(`work-filter-${other}`)).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByTestId(`work-filter-${other}`))
    fireEvent.click(chip)
    fireEvent.click(chip)
    expect(chip).toHaveAttribute('aria-pressed', 'false')
    expect(rows()).toHaveLength(6)
    expect(window.location.search).toBe('')
  })

  it('"madde" clears the filter', () => {
    renderBoard()
    fireEvent.click(screen.getByTestId('work-filter-quiet'))
    expect(rows()).toEqual(['HOT-3'])
    fireEvent.click(screen.getByTestId('work-filter-total'))
    expect(rows()).toHaveLength(6)
    expect(screen.getByTestId('work-filter-total')).toHaveAttribute('aria-pressed', 'true')
  })

  it('disables a chip whose count is 0', () => {
    renderBoard(board({ groups: [{ id: 'testing', label: 'Testing', items: [card('HOT-6')] }], unlinked: [] }))
    for (const id of ['blocked', 'working', 'quiet', 'waiting']) expect(screen.getByTestId(`work-filter-${id}`)).toBeDisabled()
    expect(screen.getByTestId('work-filter-total')).toBeEnabled()
    expect(screen.getByTestId('work-filter-blocked').textContent).toBe('0 bloklu')
  })

  it('says "Bu filtreye uyan madde yok" with a "Filtreyi kaldır" button when the filter leaves nothing, and keeps the selector and the counts', () => {
    // Çipin sayısı var ama süzgeç sonucu boş olabilir (yalnız maddesiz konuşma çalışıyor ve süzgeç "bloklu" iken URL'den geldi): kapsamda bloklu madde yok.
    window.history.replaceState(null, '', '/work-items?f=blocked')
    renderBoard(board({ groups: [{ id: 'testing', label: 'Testing', items: [card('HOT-6')] }], unlinked: [] }))
    expect(screen.getByTestId('work-filter-blocked')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('work-filter-empty')).toHaveTextContent('Bu filtreye uyan madde yok')
    expect(rows()).toEqual([])
    expect(screen.getByTestId('work-sprint')).toBeInTheDocument()
    expect(screen.getByTestId('work-filter-total').textContent).toBe('1 madde')
    fireEvent.click(screen.getByTestId('work-filter-clear'))
    expect(screen.queryByTestId('work-filter-empty')).not.toBeInTheDocument()
    expect(rows()).toEqual(['HOT-6'])
    expect(window.location.search).toBe('')
  })

  it('reads the filter from ?f= on load (a reload keeps it) and ignores unknown values', () => {
    window.history.replaceState(null, '', '/work-items?f=waiting')
    expect(readBoardFilter()).toBe('waiting')
    renderBoard()
    expect(rows().sort()).toEqual(['HOT-1', 'HOT-4', 'HOT-5'])
    cleanup()
    window.history.replaceState(null, '', '/work-items?f=bozuk')
    expect(readBoardFilter()).toBeNull()
    renderBoard()
    expect(rows()).toHaveLength(6)
  })

  it('keeps the filter when the view switches between Kart and Liste', () => {
    renderBoard()
    fireEvent.click(screen.getByTestId('work-filter-working'))
    fireEvent.click(screen.getByTestId('work-view-list'))
    expect(screen.getByTestId('work-stat-working')).toHaveAttribute('aria-pressed', 'true')
    expect(rows().sort()).toEqual(['HOT-2', 'HOT-5'])
    fireEvent.click(screen.getByTestId('work-view-cards'))
    expect(screen.getByTestId('work-filter-working')).toHaveAttribute('aria-pressed', 'true')
    expect(rows().sort()).toEqual(['HOT-2', 'HOT-5'])
  })
})

describe('summary counts as filters (list view)', () => {
  beforeEach(() => window.localStorage.setItem('agentshell.work.view2', 'list'))

  it('turns the stat cards into the same toggle filters, with totals unchanged and a combined phase tab', () => {
    renderBoard()
    expect(screen.getByTestId('work-stat-total')).toHaveTextContent('6')
    expect(screen.getByTestId('work-stat-quiet')).toHaveTextContent('2')
    fireEvent.click(screen.getByTestId('work-stat-waiting'))
    expect(screen.getByTestId('work-stat-waiting')).toHaveAttribute('aria-pressed', 'true')
    expect(rows().sort()).toEqual(['HOT-1', 'HOT-4', 'HOT-5'])
    expect(screen.getByTestId('work-stat-total')).toHaveTextContent('6')
    // Faz sekmesiyle birleşir: bekleyen ∩ Testing.
    fireEvent.click(screen.getByTestId('work-tab-testing'))
    expect(rows().sort()).toEqual(['HOT-4', 'HOT-5'])
    // Tekrar tıklamak süzgeci kaldırır, sekme kalır.
    fireEvent.click(screen.getByTestId('work-stat-waiting'))
    expect(rows()).toHaveLength(5)
    // Sıfır sayılı kart soluk ve tıklanmaz.
    cleanup()
    renderBoard(board({ groups: [{ id: 'testing', label: 'Testing', items: [card('HOT-6')] }], unlinked: [] }))
    expect(screen.getByTestId('work-stat-blocked')).toBeDisabled()
    expect(screen.getByTestId('work-stat-total')).toBeEnabled()
  })

  it('shows the empty-filter message in the list view too', () => {
    window.history.replaceState(null, '', '/work-items?f=quiet')
    renderBoard(board({ groups: [{ id: 'testing', label: 'Testing', items: [card('HOT-6')] }], unlinked: [] }))
    expect(within(screen.getByTestId('work-filter-empty')).getByTestId('work-filter-clear')).toBeInTheDocument()
  })
})

describe('itemMatches', () => {
  it('uses the same definitions as the counts: blocked, a working conversation, a stale conversation, a waiting reason', () => {
    expect(itemMatches(card('A', { blocked: true }), 'blocked')).toBe(true)
    expect(itemMatches(card('A'), 'blocked')).toBe(false)
    expect(itemMatches(card('A', { conversations: [conversation('x', 'working')] }), 'working')).toBe(true)
    expect(itemMatches(card('A', { conversations: [conversation('x', 'needs_approval')] }), 'working')).toBe(false)
    expect(itemMatches(card('A', { conversations: [conversation('x', 'stale')] }), 'quiet')).toBe(true)
    expect(itemMatches(card('A', { conversations: [conversation('x', 'dormant')] }), 'quiet')).toBe(false)
    expect(itemMatches(card('A', { waiting_reason: 'x' }), 'waiting')).toBe(true)
    expect(itemMatches(card('A'), 'waiting')).toBe(false)
  })
})
