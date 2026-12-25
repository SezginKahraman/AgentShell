import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PAGE_ACTIONS_ID } from './pageKit'
import { defaultSprint } from './sprints'
import { BOARD_QUERY_KEY, restoreBoardQuery, savedBoardQuery, WorkBoardPage } from './workitems'
import type { BoardItem, WorkBoard } from './types'

beforeEach(() => { window.history.replaceState(null, '', '/work-items'); window.localStorage.setItem('agentshell.work.view2', 'cards'); const host = document.createElement('div'); host.id = PAGE_ACTIONS_ID; document.body.appendChild(host) })
afterEach(() => { cleanup(); window.localStorage.clear(); document.getElementById(PAGE_ACTIONS_ID)?.remove() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const card = (key: string, patch: Partial<BoardItem> = {}): BoardItem => ({ key, title: `${key} başlığı`, status: 'Testing', phase: 'testing', jira_phase: 'testing', children: [], blocked: false, last_milestone: null, conversations: [], ...patch })
const board = (): WorkBoard => ({ groups: [{ id: 'blocked', label: 'Bloklu', items: [card('HOT-1', { blocked: true })] }, { id: 'testing', label: 'Testing', items: [card('HOT-2'), card('HOT-3')] }], unlinked: [], waiting_count: 0, sprints: [defaultSprint('2026-12')] })
const renderBoard = (extra: Partial<Parameters<typeof WorkBoardPage>[0]> = {}) => render(<WorkBoardPage board={board()} sprint="current" onSprint={() => undefined} onOpen={() => undefined} onLink={() => undefined} now={now} {...extra} />)
const rows = () => screen.queryAllByTestId(/^work-row-/).map(node => node.getAttribute('data-testid')?.replace('work-row-', '')).sort()

describe('board query survives opening an item', () => {
  it('writes filter, tab and view to the address bar and sessionStorage as the board changes', () => {
    renderBoard()
    expect(window.location.search).toBe('')
    expect(window.sessionStorage.getItem(BOARD_QUERY_KEY)).toBeNull()
    fireEvent.click(screen.getByTestId('work-filter-blocked'))
    expect(window.location.search).toBe('?f=blocked')
    fireEvent.click(screen.getByTestId('work-view-list'))
    expect(window.location.search).toBe('?f=blocked&view=list')
    expect(savedBoardQuery()).toBe('?f=blocked&view=list')
  })

  it('restores the saved query onto a bare /work-items without adding a history entry, and applies it', () => {
    window.sessionStorage.setItem(BOARD_QUERY_KEY, 'f=blocked&view=list&tab=testing')
    const before = window.history.length
    renderBoard()
    expect(window.location.search).toBe('?f=blocked&tab=testing&view=list')
    expect(window.history.length).toBe(before)
    expect(screen.getByTestId('work-stat-blocked')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('work-view-list')).toHaveAttribute('aria-pressed', 'true')
    expect(rows()).toEqual(['HOT-1'])
  })

  it('keeps an explicit query as is, ignores unknown saved values and takes the address sprint over the stored one', () => {
    window.sessionStorage.setItem(BOARD_QUERY_KEY, 'f=working&evil=1&sprint=bozuk')
    expect(savedBoardQuery()).toBe('?f=working')
    window.history.replaceState(null, '', '/work-items?f=blocked&sprint=2026-11')
    restoreBoardQuery()
    expect(window.location.search).toBe('?f=blocked&sprint=2026-11')
    const onSprint = vi.fn()
    renderBoard({ onSprint })
    expect(onSprint).toHaveBeenCalledWith('2026-11')
    expect(rows()).toEqual(['HOT-1'])
  })

  it('restores the sprint of the saved query through onSprint', () => {
    window.sessionStorage.setItem(BOARD_QUERY_KEY, 'sprint=all')
    const onSprint = vi.fn()
    renderBoard({ onSprint })
    expect(onSprint).toHaveBeenCalledWith('all')
  })

  it('the "madde" chip clears the query and the stored value; so does "Filtreyi kaldır"', () => {
    window.sessionStorage.setItem(BOARD_QUERY_KEY, 'f=blocked&tab=testing')
    renderBoard()
    expect(window.location.search).toBe('?f=blocked&tab=testing')
    fireEvent.click(screen.getByTestId('work-filter-total'))
    expect(window.location.search).toBe('')
    expect(window.sessionStorage.getItem(BOARD_QUERY_KEY)).toBeNull()
    expect(rows()).toEqual(['HOT-1', 'HOT-2', 'HOT-3'])
    // Bir sonraki sorgusuz açılış hiçbir şey geri yazmaz.
    cleanup()
    renderBoard()
    expect(window.location.search).toBe('')
  })

  it('"Filtreyi kaldır" in the empty state clears both too', () => {
    const empty = { ...board(), groups: [{ id: 'testing' as const, label: 'Testing', items: [card('HOT-2')] }] }
    window.sessionStorage.setItem(BOARD_QUERY_KEY, 'f=blocked')
    render(<WorkBoardPage board={empty} sprint="current" onSprint={() => undefined} onOpen={() => undefined} onLink={() => undefined} now={now} />)
    fireEvent.click(screen.getByTestId('work-filter-clear'))
    expect(window.location.search).toBe('')
    expect(window.sessionStorage.getItem(BOARD_QUERY_KEY)).toBeNull()
  })
})
