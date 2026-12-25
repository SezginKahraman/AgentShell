import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AgentsPage } from './agentsPage'
import { ChatPage } from './chat'
import { DemoApi } from './api/demo'
import { isBusy, ownsProcess, UndoToast, UNDO_MS } from './untrack'
import type { UntrackFn } from './untrack'
import type { AgentSession, ChatEvent } from './types'

afterEach(() => { cleanup(); vi.useRealTimers() })
beforeEach(() => window.localStorage.clear())

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const agent = (id: string, patch: Partial<AgentSession> = {}): AgentSession => ({
  id: `${id}-0000-4000-8000-000000000001`, client: 'claude-code', title: `Başlık ${id}`, worktree: false, state: 'your_turn', state_since: minutesAgo(30), started_at: minutesAgo(300), last_event_at: minutesAgo(30),
  effective_state: 'stale', color: 0, repos: [{ repo_root: '/work/hotel', branch: 'main', worktree: false, last_seen_at: minutesAgo(2) }], repo_root: '/work/hotel', work_item: 'HOT-1', tracked: true, web_run: false, ...patch,
})
const fleet = () => [
  agent('idle', { effective_state: 'stale' }),
  agent('sleep', { effective_state: 'stale', last_event_at: minutesAgo(21 * 60) }),
  agent('done', { effective_state: 'ended', state: 'ended' }),
  agent('work', { effective_state: 'working', web_run: true }),
  agent('vsc', { effective_state: 'working', web_run: false }),
]

describe('helpers', () => {
  it('treats working and approval as busy, and only web runs own a process', () => {
    expect(isBusy({ effective_state: 'working' })).toBe(true)
    expect(isBusy({ effective_state: 'needs_approval' })).toBe(true)
    for (const state of ['stale', 'dormant', 'ended', 'your_turn'] as const) expect(isBusy({ effective_state: state })).toBe(false)
    expect(ownsProcess({ effective_state: 'working', web_run: true })).toBe(true)
    expect(ownsProcess({ effective_state: 'working', web_run: false })).toBe(false)
    expect(ownsProcess({ effective_state: 'stale', web_run: true })).toBe(false)
  })
})

describe('Agents page quick untrack', () => {
  const renderPage = (onUntrack: ReturnType<typeof vi.fn<UntrackFn>> = vi.fn<UntrackFn>(async () => undefined), list: AgentSession[] = fleet()) => {
    render(<AgentsPage agents={list} onOpen={() => undefined} onUntrack={onUntrack} now={now} />)
    return onUntrack
  }
  const card = (id: string) => screen.getAllByTestId('agents-card').find(item => item.querySelector(`[data-testid^="agent-row-${id}"]`)) as HTMLElement
  const idOf = (key: string) => fleet().find(item => item.id.startsWith(key))?.id as string

  it('untracks an idle, sleeping or ended agent immediately without a dialog, and the card leaves while the request runs', async () => {
    const finish: (() => void)[] = []
    const onUntrack = vi.fn<UntrackFn>(() => new Promise<void>(resolve => { finish.push(resolve) }))
    renderPage(onUntrack)
    for (const key of ['idle', 'sleep']) {
      const button = within(card(key)).getByLabelText('Takipten çıkar')
      fireEvent.click(button)
      expect(screen.queryByTestId('untrack-confirm')).toBeNull()
      expect(onUntrack).toHaveBeenLastCalledWith([expect.objectContaining({ id: idOf(key) })], { stop: false })
      expect(card(key)).toHaveAttribute('data-leaving', 'true')
    }
    await act(async () => { finish.forEach(done => done()) })
    await waitFor(() => expect(screen.getAllByTestId('agents-card').some(item => item.hasAttribute('data-leaving'))).toBe(false))
    // Biten (ended) sekmesindeki agent da onaysız bırakılır.
    fireEvent.click(screen.getByTestId('agents-filter-ended'))
    fireEvent.click(within(card('done')).getByLabelText('Takipten çıkar'))
    expect(screen.queryByTestId('untrack-confirm')).toBeNull()
    expect(onUntrack).toHaveBeenLastCalledWith([expect.objectContaining({ id: idOf('done') })], { stop: false })
  })

  it('brings the card back with a notice when the request fails', async () => {
    renderPage(vi.fn<UntrackFn>(async () => { throw new Error('sunucu yok') }))
    fireEvent.click(within(card('idle')).getByLabelText('Takipten çıkar'))
    expect(await screen.findByTestId('agents-notice')).toHaveTextContent('sunucu yok')
    await waitFor(() => expect(card('idle')).not.toHaveAttribute('data-leaving'))
  })

  it('asks first for a working agent; a web run gets "Çalışmayı da durdur" checked by default', async () => {
    const onUntrack = renderPage()
    fireEvent.click(within(card('work')).getByLabelText('Takipten çıkar'))
    expect(onUntrack).not.toHaveBeenCalled()
    const dialog = screen.getByTestId('untrack-confirm')
    expect(dialog).toHaveTextContent('Bu agent şu an çalışıyor. Takipten çıkarılsın mı?')
    expect(within(dialog).getByTestId('untrack-stop')).toBeChecked()
    expect(within(dialog).getByText('Çalışmayı da durdur')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByTestId('untrack-confirm-ok'))
    expect(onUntrack).toHaveBeenCalledWith([expect.objectContaining({ id: idOf('work') })], { stop: true })
    expect(screen.queryByTestId('untrack-confirm')).toBeNull()
  })

  it('only untracks (process keeps running) when the box is unchecked, and cancel does nothing', () => {
    const onUntrack = renderPage()
    fireEvent.click(within(card('work')).getByLabelText('Takipten çıkar'))
    fireEvent.click(screen.getByTestId('untrack-stop'))
    fireEvent.click(screen.getByTestId('untrack-confirm-ok'))
    expect(onUntrack).toHaveBeenLastCalledWith([expect.objectContaining({ id: idOf('work') })], { stop: false })
    fireEvent.click(within(card('work')).getByLabelText('Takipten çıkar'))
    fireEvent.click(screen.getByTestId('untrack-confirm-cancel'))
    expect(onUntrack).toHaveBeenCalledTimes(1)
  })

  it('shows no stop box for a working agent that VS Code owns', () => {
    const onUntrack = renderPage()
    fireEvent.click(within(card('vsc')).getByLabelText('Takipten çıkar'))
    expect(screen.getByTestId('untrack-confirm')).toBeInTheDocument()
    expect(screen.queryByTestId('untrack-stop')).toBeNull()
    fireEvent.click(screen.getByTestId('untrack-confirm-ok'))
    expect(onUntrack).toHaveBeenCalledWith([expect.objectContaining({ id: idOf('vsc') })], { stop: false })
  })

  it('also asks for the hero when it awaits approval and offers the × on it', () => {
    const list = [agent('appr', { effective_state: 'needs_approval', web_run: true }), agent('idle')]
    const onUntrack = renderPage(undefined, list)
    fireEvent.click(within(screen.getByTestId('agents-hero')).getByLabelText('Takipten çıkar'))
    expect(screen.getByTestId('untrack-confirm')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('untrack-confirm-ok'))
    expect(onUntrack).toHaveBeenCalledWith([expect.objectContaining({ id: list[0].id })], { stop: true })
  })

  it('keeps the old ⋯ menu action "Takibi bırak" on the same flow', () => {
    const onUntrack = renderPage()
    const id = idOf('idle')
    fireEvent.click(screen.getByTestId(`agent-menu-${id}`))
    fireEvent.click(screen.getByTestId('agent-menu-untrack'))
    expect(onUntrack).toHaveBeenCalledWith([expect.objectContaining({ id })], { stop: false })
  })

  it('selects cards with checkboxes and untracks the batch once; selecting does not open the chat', () => {
    const onOpen = vi.fn()
    const onUntrack = vi.fn<UntrackFn>(async () => undefined)
    render(<AgentsPage agents={fleet()} onOpen={onOpen} onUntrack={onUntrack} now={now} />)
    expect(screen.queryByTestId('agents-bulk')).toBeNull()
    fireEvent.click(screen.getByTestId('agents-select-toggle'))
    expect(screen.getByTestId('agents-bulk-untrack')).toBeDisabled()
    expect(screen.queryByLabelText('Takipten çıkar')).toBeNull()
    fireEvent.click(screen.getByTestId(`agents-select-${idOf('idle')}`))
    fireEvent.click(within(card('sleep')).getByRole('link'))
    expect(onOpen).not.toHaveBeenCalled()
    expect(card('sleep')).toHaveAttribute('data-selected', 'true')
    expect(screen.getByTestId('agents-bulk-count')).toHaveTextContent('2 seçili')
    expect(screen.getByTestId('agents-bulk-untrack')).toHaveTextContent('Takipten çıkar (2)')
    fireEvent.click(screen.getByTestId('agents-bulk-untrack'))
    expect(onUntrack).toHaveBeenCalledTimes(1)
    expect((onUntrack.mock.calls[0] as unknown as [AgentSession[], { stop: boolean }])[0].map(item => item.id).sort()).toEqual([idOf('idle'), idOf('sleep')].sort())
    expect(screen.queryByTestId('agents-bulk')).toBeNull()
  })

  it('applies the confirm rule to a batch when any selected agent is working', () => {
    const onUntrack = vi.fn<UntrackFn>(async () => undefined)
    render(<AgentsPage agents={fleet()} onOpen={() => undefined} onUntrack={onUntrack} now={now} />)
    fireEvent.click(screen.getByTestId('agents-select-toggle'))
    fireEvent.click(screen.getByTestId(`agents-select-${idOf('idle')}`))
    fireEvent.click(screen.getByTestId(`agents-select-${idOf('work')}`))
    fireEvent.click(screen.getByTestId('agents-bulk-untrack'))
    expect(onUntrack).not.toHaveBeenCalled()
    expect(screen.getByTestId('untrack-confirm')).toHaveTextContent("Seçili agent'lardan 1 tanesi şu an çalışıyor. Takipten çıkarılsın mı?")
    fireEvent.click(screen.getByTestId('untrack-confirm-ok'))
    expect(onUntrack).toHaveBeenCalledTimes(1)
    expect((onUntrack.mock.calls[0] as unknown as [AgentSession[], { stop: boolean }])[1]).toEqual({ stop: true })
  })

  it('leaves selection mode on Vazgeç and when the tab changes', () => {
    renderPage()
    fireEvent.click(screen.getByTestId('agents-select-toggle'))
    fireEvent.click(screen.getByTestId('agents-bulk-cancel'))
    expect(screen.queryByTestId('agents-bulk')).toBeNull()
    fireEvent.click(screen.getByTestId('agents-select-toggle'))
    fireEvent.click(screen.getByTestId('agents-filter-ended'))
    expect(screen.queryByTestId('agents-bulk')).toBeNull()
  })

  it('has no × and no Seç without an untrack handler', () => {
    render(<AgentsPage agents={fleet()} onOpen={() => undefined} now={now} />)
    expect(screen.queryByLabelText('Takipten çıkar')).toBeNull()
    expect(screen.queryByTestId('agents-select-toggle')).toBeNull()
  })
})

describe('UndoToast', () => {
  it('shows the text, undoes on click and dismisses itself after 6 seconds', () => {
    vi.useFakeTimers()
    const onUndo = vi.fn(); const onDismiss = vi.fn()
    render(<UndoToast undo={{ ids: ['a'], text: 'Başlık takipten çıkarıldı' }} onUndo={onUndo} onDismiss={onDismiss} />)
    expect(screen.getByTestId('untrack-toast-text')).toHaveTextContent('Başlık takipten çıkarıldı')
    fireEvent.click(screen.getByTestId('untrack-undo'))
    expect(onUndo).toHaveBeenCalled()
    expect(UNDO_MS).toBe(6000)
    act(() => { vi.advanceTimersByTime(5900) })
    expect(onDismiss).not.toHaveBeenCalled()
    act(() => { vi.advanceTimersByTime(200) })
    expect(onDismiss).toHaveBeenCalledTimes(1)
  })
})

describe('demo untrack and undo', () => {
  it('removes the agent from the list, restores it in place with its work item link on undo', async () => {
    const demo = new DemoApi()
    const before = (await demo.listAgents(true)).map(item => item.id)
    const target = before[0]
    const linked = (await demo.listAgents(true))[0].work_item
    await demo.untrackAgent(target)
    expect((await demo.listAgents(true)).map(item => item.id)).not.toContain(target)
    await demo.trackAgent(target)
    const after = await demo.listAgents(true)
    expect(after.map(item => item.id)).toEqual(before)
    expect(after[0].work_item).toBe(linked)
  })
})

describe('chat rail quick untrack', () => {
  const fake = () => ({
    agentMessages: vi.fn(async () => ({ messages: [], next_cursor: '' })),
    subscribeChat: vi.fn((_id: string, _on: (event: ChatEvent) => void) => () => undefined),
    sendChat: vi.fn(async () => undefined), uploadFile: vi.fn(async () => '/d/files/0a1b2c3d/a.png'), interruptChat: vi.fn(async () => undefined), decideChat: vi.fn(async () => undefined),
  })
  const list = () => [
    agent('r1', { effective_state: 'stale', last_event_at: minutesAgo(1) }),
    agent('r2', { effective_state: 'dormant', last_event_at: minutesAgo(5) }),
    agent('r3', { effective_state: 'working', web_run: true, last_event_at: minutesAgo(9) }),
  ]
  const renderRail = (current: number, onUntrack: ReturnType<typeof vi.fn<UntrackFn>> = vi.fn<UntrackFn>(async () => undefined), onSwitch = vi.fn(), agents = list()) => {
    render(<ChatPage api={fake()} agent={agents[current]} agents={agents} onSwitch={onSwitch} onUntrack={onUntrack} onBack={() => undefined} now={now} />)
    return { onUntrack, onSwitch, agents }
  }

  it('shows × on a row and untracks an idle agent at once', () => {
    const { onUntrack, onSwitch, agents } = renderRail(0)
    fireEvent.click(screen.getByTestId(`rail-untrack-${agents[1].id}`))
    expect(onUntrack).toHaveBeenCalledWith([expect.objectContaining({ id: agents[1].id })], { stop: false })
    expect(onSwitch).not.toHaveBeenCalled()
  })

  it('asks before untracking a working conversation and offers the stop box for a web run', () => {
    const { onUntrack, agents } = renderRail(0)
    fireEvent.click(screen.getByTestId(`rail-untrack-${agents[2].id}`))
    expect(onUntrack).not.toHaveBeenCalled()
    expect(screen.getByTestId('untrack-stop')).toBeChecked()
    fireEvent.click(screen.getByTestId('untrack-confirm-ok'))
    expect(onUntrack).toHaveBeenCalledWith([expect.objectContaining({ id: agents[2].id })], { stop: true })
  })

  it('Delete and Backspace on a focused row do the same as ×', () => {
    const { onUntrack, agents } = renderRail(0)
    fireEvent.keyDown(screen.getByTestId(`rail-agent-${agents[1].id}`), { key: 'Delete' })
    expect(onUntrack).toHaveBeenCalledTimes(1)
    fireEvent.keyDown(screen.getByTestId(`rail-agent-${agents[1].id}`), { key: 'Backspace' })
    expect(onUntrack).toHaveBeenCalledTimes(2)
    fireEvent.keyDown(screen.getByTestId(`rail-agent-${agents[2].id}`), { key: 'Delete' })
    expect(screen.getByTestId('untrack-confirm')).toBeInTheDocument()
    expect(onUntrack).toHaveBeenCalledTimes(2)
    // Başka tuşlar bir şey yapmaz.
    fireEvent.click(screen.getByTestId('untrack-confirm-cancel'))
    fireEvent.keyDown(screen.getByTestId(`rail-agent-${agents[1].id}`), { key: 'Enter' })
    expect(onUntrack).toHaveBeenCalledTimes(2)
  })

  it('moves to the next conversation before untracking the one being viewed', () => {
    const order: string[] = []
    const onSwitch = vi.fn((id: string) => { order.push(`switch:${id}`) })
    const onUntrack = vi.fn<UntrackFn>(async () => { order.push('untrack') })
    const { agents } = renderRail(0, onUntrack, onSwitch)
    fireEvent.click(screen.getByTestId(`rail-untrack-${agents[0].id}`))
    expect(order).toEqual([`switch:${agents[1].id}`, 'untrack'])
  })

  it('falls back to the previous conversation when the last one is viewed, and stays when it is the only one', () => {
    const { onSwitch, agents } = renderRail(2)
    fireEvent.keyDown(screen.getByTestId(`rail-agent-${agents[2].id}`), { key: 'Delete' })
    fireEvent.click(screen.getByTestId('untrack-confirm-ok'))
    expect(onSwitch).toHaveBeenCalledWith(agents[1].id)
    cleanup()
    const lone = [agent('only')]
    const solo = renderRail(0, undefined, undefined, lone)
    fireEvent.click(screen.getByTestId(`rail-untrack-${lone[0].id}`))
    expect(solo.onSwitch).not.toHaveBeenCalled()
    expect(solo.onUntrack).toHaveBeenCalled()
  })

  it('has no × without an untrack handler', () => {
    render(<ChatPage api={fake()} agent={list()[0]} agents={list()} onBack={() => undefined} now={now} />)
    expect(screen.queryByLabelText('Takipten çıkar')).toBeNull()
  })
})
