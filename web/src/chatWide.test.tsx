import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { groupTools, toolApp, toolSummaryText, ChatPage } from './chat'
import type { ChatRow } from './chat'
import { tildePath } from './chatPanel'
import { PANEL_KEY, RAIL_KEY, railAgents, railBadge } from './chatRail'
import type { AgentSession, ChatEvent, ChatMessage, ChatState } from './types'

afterEach(() => { cleanup(); window.localStorage.clear() })
beforeEach(() => { window.localStorage.clear() })

const now = new Date(2026, 11, 10, 12, 0, 0)
const iso = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const agent = (id: string, patch: Partial<AgentSession> = {}): AgentSession => ({
  id, client: 'claude-code', title: `Sohbet ${id}`, worktree: false, state: 'your_turn', state_since: iso(5), started_at: iso(60), last_event_at: iso(5),
  effective_state: 'your_turn', color: 0, cwd: '/Users/dev/projects/hotel', repo_root: '/Users/dev/projects/hotel', branch: 'feature/x', model: 'claude-sonnet-5-5', web_run: true, tracked: true, ...patch,
})
const message = (n: number, role: ChatMessage['role'], patch: Partial<ChatMessage> = {}): ChatMessage => ({ uuid: `m${n}`, at: iso(60 - n), role, text: `metin ${n}`, ...patch })
const tool = (n: number, name: string, summary: string, patch: Partial<ChatMessage> = {}) => message(n, 'tool', { text: undefined, tool: { id: `t${n}`, name, input_summary: summary, input: { x: n } }, result: { tool_use_id: `t${n}`, preview: `sonuç ${n}` }, ...patch })

function fakeApi(messages: ChatMessage[] = []) {
  let emit: (event: ChatEvent) => void = () => undefined
  const api = {
    agentMessages: vi.fn(async () => ({ messages, next_cursor: '' })),
    subscribeChat: vi.fn((_id: string, onEvent: (event: ChatEvent) => void) => { emit = onEvent; return () => undefined }),
    sendChat: vi.fn(async () => undefined), uploadFile: vi.fn(async () => '/d/files/0a1b2c3d/a.png'),
    interruptChat: vi.fn(async () => undefined),
    decideChat: vi.fn(async () => undefined),
  }
  const state = (patch: Partial<ChatState> = {}) => act(() => emit({ type: 'state', session_id: 's', at: iso(0), state: { running: true, turn: false, pending_approvals: [], ...patch } }))
  return { api, state }
}

const fleet = () => [
  agent('a1', { title: 'HOT-100 yatak tipi', work_item: 'HOT-100', effective_state: 'working', state: 'working', last_event_at: iso(1) }),
  agent('a2', { title: 'Provider entegrasyonu', effective_state: 'your_turn', last_event_at: iso(10) }),
  agent('a3', { title: 'Onay bekleyen iş', work_item: 'HOT-200', effective_state: 'needs_approval', state: 'needs_approval', last_event_at: iso(3) }),
  agent('a4', { title: 'Eski sessiz iş', effective_state: 'stale', state: 'working', last_event_at: iso(120) }),
  agent('a5', { title: 'Takipsiz', tracked: false, last_event_at: iso(0) }),
]

describe('rail helpers', () => {
  it('maps every state to its badge: working green pulse, your turn blue, approval orange, quiet grey', () => {
    expect(railBadge('working')).toMatchObject({ label: 'çalışıyor', pulse: true })
    expect(railBadge('working').pill).toContain('green')
    expect(railBadge('your_turn')).toMatchObject({ label: 'sırada sende' })
    expect(railBadge('your_turn').pill).toContain('blue')
    expect(railBadge('needs_approval')).toMatchObject({ label: 'onay bekliyor' })
    expect(railBadge('needs_approval').pill).toContain('orange')
    expect(railBadge('stale')).toMatchObject({ label: 'sessiz' })
    expect(railBadge('stale').pill).toContain('chip')
  })

  it('lists tracked conversations newest activity first and filters by title or item key', () => {
    expect(railAgents(fleet(), '').map(item => item.id)).toEqual(['a1', 'a3', 'a2', 'a4'])
    expect(railAgents(fleet(), 'PROVIDER').map(item => item.id)).toEqual(['a2'])
    expect(railAgents(fleet(), 'hot-200').map(item => item.id)).toEqual(['a3'])
    expect(railAgents(fleet(), 'yok')).toEqual([])
  })

  it('shortens the home folder with ~', () => {
    expect(tildePath('/Users/dev/projects/hotel')).toBe('~/projects/hotel')
    expect(tildePath('/home/ci/work')).toBe('~/work')
    expect(tildePath('/opt/x')).toBe('/opt/x')
  })
})

describe('agent rail', () => {
  const renderPage = (extra: Partial<Parameters<typeof ChatPage>[0]> = {}, current = 'a1') => {
    const { api, state } = fakeApi()
    const onSwitch = vi.fn()
    const list = fleet()
    render(<ChatPage api={api} agent={list.find(item => item.id === current) as AgentSession} agents={list} onSwitch={onSwitch} onNewChat={() => undefined} onBack={() => undefined} now={now} {...extra} />)
    return { api, state, onSwitch }
  }
  const ids = () => within(screen.getByTestId('rail-list')).getAllByTestId(/^rail-agent-/).map(node => node.getAttribute('data-testid')?.replace('rail-agent-', ''))

  it('shows the colour dot, title, item chip, state badge and relative time per row and highlights the current one', () => {
    renderPage()
    expect(ids()).toEqual(['a1', 'a3', 'a2', 'a4'])
    const row = screen.getByTestId('rail-agent-a1')
    expect(row).toHaveAttribute('aria-current', 'true')
    expect(within(row).getByTestId('rail-color')).toBeInTheDocument()
    expect(row).toHaveTextContent('HOT-100 yatak tipi')
    expect(within(row).getByTestId('rail-item')).toHaveTextContent('HOT-100')
    expect(within(row).getByTestId('rail-badge')).toHaveTextContent('çalışıyor')
    expect(within(row).getByTestId('rail-time')).toHaveTextContent('1 dk önce')
    expect(screen.getByTestId('rail-agent-a2')).not.toHaveAttribute('aria-current')
    expect(within(screen.getByTestId('rail-agent-a2')).getByTestId('rail-badge')).toHaveTextContent('sırada sende')
    expect(within(screen.getByTestId('rail-agent-a3')).getByTestId('rail-badge')).toHaveTextContent('onay bekliyor')
    expect(within(screen.getByTestId('rail-agent-a4')).getByTestId('rail-badge')).toHaveTextContent('sessiz')
    expect(within(screen.getByTestId('rail-agent-a2')).queryByTestId('rail-item')).toBeNull()
  })

  it('filters by title or key and says so when nothing matches', () => {
    renderPage()
    fireEvent.change(screen.getByTestId('rail-search'), { target: { value: 'hot-200' } })
    expect(ids()).toEqual(['a3'])
    fireEvent.change(screen.getByTestId('rail-search'), { target: { value: 'entegrasyon' } })
    expect(ids()).toEqual(['a2'])
    fireEvent.change(screen.getByTestId('rail-search'), { target: { value: 'zzz' } })
    expect(screen.getByTestId('rail-empty')).toHaveTextContent('Eşleşen sohbet yok')
  })

  it('switches in place: clicking another row calls onSwitch, clicking the current one does not', () => {
    const { onSwitch } = renderPage()
    fireEvent.click(screen.getByTestId('rail-agent-a1'))
    expect(onSwitch).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('rail-agent-a2'))
    expect(onSwitch).toHaveBeenCalledWith('a2')
  })

  it('keeps the rail mounted (and its scroll) when the conversation changes', () => {
    const { api } = fakeApi()
    const list = fleet()
    const { rerender } = render(<ChatPage api={api} agent={list[0]} agents={list} onSwitch={() => undefined} onBack={() => undefined} now={now} />)
    const rail = screen.getByTestId('rail-list')
    rail.scrollTop = 40
    rerender(<ChatPage api={api} agent={list[1]} agents={list} onSwitch={() => undefined} onBack={() => undefined} now={now} />)
    expect(screen.getByTestId('rail-list')).toBe(rail)
    expect(screen.getByTestId('chat-page')).toHaveAttribute('data-session', 'a2')
    expect(screen.getByTestId('rail-agent-a2')).toHaveAttribute('aria-current', 'true')
  })

  it('focuses the search with Ctrl/Cmd+Shift+K and moves between conversations with Alt+Up/Down', () => {
    const { onSwitch } = renderPage({}, 'a3')
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true, shiftKey: true })
    expect(screen.getByTestId('rail-search')).toHaveFocus()
    fireEvent.keyDown(window, { key: 'k', metaKey: true, shiftKey: true })
    expect(screen.getByTestId('rail-search')).toHaveFocus()
    // Sıra: a1, a3, a2, a4 (a3 ikinci).
    fireEvent.keyDown(window, { key: 'ArrowDown', altKey: true })
    expect(onSwitch).toHaveBeenLastCalledWith('a2')
    fireEvent.keyDown(window, { key: 'ArrowUp', altKey: true })
    expect(onSwitch).toHaveBeenLastCalledWith('a1')
    onSwitch.mockClear()
    fireEvent.keyDown(window, { key: 'ArrowDown' })
    expect(onSwitch).not.toHaveBeenCalled()
  })

  it('does not run past the ends of the list', () => {
    const { onSwitch } = renderPage({}, 'a1')
    fireEvent.keyDown(window, { key: 'ArrowUp', altKey: true })
    expect(onSwitch).not.toHaveBeenCalled()
  })

  it('collapses to an icon strip, remembers it and opens a new chat from the strip', () => {
    const onNewChat = vi.fn()
    renderPage({ onNewChat })
    expect(screen.getByTestId('chat-rail')).toHaveAttribute('data-collapsed', 'false')
    fireEvent.click(screen.getByTestId('rail-toggle'))
    expect(screen.getByTestId('chat-rail')).toHaveAttribute('data-collapsed', 'true')
    expect(window.localStorage.getItem(RAIL_KEY)).toBe('closed')
    expect(screen.queryByTestId('rail-search')).toBeNull()
    expect(screen.getByTestId('rail-agent-a2')).toHaveAttribute('title', expect.stringContaining('Provider entegrasyonu'))
    fireEvent.click(screen.getByTestId('rail-new-chat'))
    expect(onNewChat).toHaveBeenCalled()
    cleanup()
    renderPage({ onNewChat })
    expect(screen.getByTestId('chat-rail')).toHaveAttribute('data-collapsed', 'true')
    // Ctrl+Shift+K daralmış listeyi açar ve aramaya odaklanır.
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true, shiftKey: true })
    expect(screen.getByTestId('chat-rail')).toHaveAttribute('data-collapsed', 'false')
    expect(screen.getByTestId('rail-search')).toHaveFocus()
  })

  it('has a Yeni sohbet button on the expanded rail', () => {
    const onNewChat = vi.fn()
    renderPage({ onNewChat })
    fireEvent.click(screen.getByTestId('rail-new-chat'))
    expect(onNewChat).toHaveBeenCalled()
  })
})

describe('tool summary', () => {
  it('names the app per tool', () => {
    expect(toolApp('Bash')).toBe('Bash')
    expect(toolApp('mcp__agentshell__run')).toBe('AgentShell')
    expect(toolApp('mcp__weg-jira__jira_get_issue')).toBe('Jira')
    expect(toolApp('mcp__plugin_playwright_playwright__browser_click')).toBe('Playwright')
    expect(toolApp('mcp__claude_ai_Gmail__search_threads')).toBe('Gmail')
  })

  it('groups consecutive tool rows and counts unique apps in first-use order', () => {
    const t = (id: string, name: string): ChatRow => ({ key: id, type: 'tool', tool: { id, name, input_summary: '' }, at: iso(1) })
    const rows: ChatRow[] = [{ key: 'u', type: 'user', text: 'x', at: iso(2) }, t('1', 'Bash'), t('2', 'mcp__weg-jira__a'), t('3', 'Bash'), { key: 'a', type: 'assistant', text: 'y', at: iso(1) }, t('4', 'Edit')]
    const grouped = groupTools(rows)
    expect(grouped.map(row => row.type)).toEqual(['user', 'tools', 'assistant', 'tools'])
    const first = grouped[1]
    expect(first.type === 'tools' && toolSummaryText(first.tools)).toBe('3 araç kullandı · Bash, Jira')
    expect(first.key).toBe('tools-1')
  })

  it('stays collapsed by default and expands to the tool list with check and cross marks', async () => {
    const { api } = fakeApi([
      message(1, 'user', { text: 'başla' }),
      tool(2, 'Bash', 'go test'), tool(3, 'mcp__weg-jira__jira_get_issue', 'HOT-1'), tool(4, 'mcp__agentshell__run', 'git status', { result: { tool_use_id: 't4', preview: 'hata', is_error: true } }),
      message(5, 'assistant', { text: 'bitti' }),
    ])
    render(<ChatPage api={api} agent={agent('a1')} onBack={() => undefined} now={now} />)
    const toggle = await screen.findByTestId('chat-tools-toggle')
    expect(toggle).toHaveTextContent('3 araç kullandı · Bash, Jira, AgentShell')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByTestId('chat-tools-list')).toBeNull()
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const list = screen.getByTestId('chat-tools-list')
    expect(within(list).getAllByRole('listitem')).toHaveLength(3)
    const marks = within(list).getAllByTestId('chat-tool-mark').map(mark => mark.textContent)
    expect(marks).toEqual(['✓', '✓', '✗'])
    expect(within(screen.getByTestId('chat-tool-t2')).getByText('go test')).toBeInTheDocument()
    fireEvent.click(toggle)
    expect(screen.queryByTestId('chat-tools-list')).toBeNull()
  })

  it('keeps an approval request prominent, outside the collapsed summary', async () => {
    const { api, state } = fakeApi([tool(1, 'Bash', 'ls')])
    render(<ChatPage api={api} agent={agent('a1')} onBack={() => undefined} now={now} />)
    await screen.findByTestId('chat-tools-toggle')
    await state({ turn: true, pending_approvals: [{ request_id: 'r1', tool_name: 'Write', input_summary: 'Write /x', at: iso(0) }] })
    expect(await screen.findByTestId('chat-approval-r1')).toBeVisible()
    expect(screen.getByTestId('chat-tools-toggle')).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByTestId('chat-state')).toHaveTextContent('onay bekliyor')
  })
})

describe('composer lock', () => {
  it('locks the textarea with the placeholder and warning until "Yine de buradan yaz"', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent('a1', { web_run: false, app: 'vscode', effective_state: 'working', state: 'working' })} onBack={() => undefined} now={now} />)
    await state({ running: false })
    const input = screen.getByTestId('chat-input')
    expect(input).toBeDisabled()
    expect(input).toHaveAttribute('placeholder', 'Başka yerde açık olduğu için kapalı')
    expect(screen.getByTestId('chat-elsewhere')).toHaveTextContent("Bu sohbet VS Code'da açık görünüyor. İki yerden yazmak çakışma yaratabilir.")
    expect(screen.getByTestId('chat-send')).toBeDisabled()
    fireEvent.click(screen.getByTestId('chat-write-anyway'))
    expect(screen.queryByTestId('chat-elsewhere')).toBeNull()
    expect(input).toBeEnabled()
    expect(input).not.toHaveAttribute('placeholder', 'Başka yerde açık olduğu için kapalı')
  })

  it('locks again when switching to another conversation that is open elsewhere', async () => {
    const { api, state } = fakeApi()
    const other = agent('b', { web_run: false, effective_state: 'working', state: 'working' })
    const { rerender } = render(<ChatPage api={api} agent={other} onBack={() => undefined} now={now} />)
    await state({ running: false })
    fireEvent.click(screen.getByTestId('chat-write-anyway'))
    expect(screen.getByTestId('chat-input')).toBeEnabled()
    rerender(<ChatPage api={api} agent={{ ...other, id: 'c' }} onBack={() => undefined} now={now} />)
    await state({ running: false })
    expect(screen.getByTestId('chat-input')).toBeDisabled()
  })

  it('clears the draft and any send error when the conversation changes', async () => {
    const { api, state } = fakeApi()
    const first = agent('a1')
    const { rerender } = render(<ChatPage api={api} agent={first} onBack={() => undefined} now={now} />)
    await state()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'yarım kalan' } })
    rerender(<ChatPage api={api} agent={agent('a2')} onBack={() => undefined} now={now} />)
    expect(screen.getByTestId('chat-input')).toHaveValue('')
  })
})

describe('session panel', () => {
  const open = (patch: Partial<AgentSession> = {}, extra: Partial<Parameters<typeof ChatPage>[0]> = {}) => {
    const { api } = fakeApi()
    render(<ChatPage api={api} agent={agent('sess-12345678', { work_item: 'HOT-40093', ...patch })} onOpenItem={() => undefined} onDetails={() => undefined} onBack={() => undefined} now={now} {...extra} />)
  }

  it('is open by default and "Ayrıntılar" toggles it, remembering the choice', () => {
    open()
    expect(screen.getByTestId('chat-panel')).toBeInTheDocument()
    expect(screen.getByTestId('chat-details')).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByTestId('chat-details'))
    expect(screen.queryByTestId('chat-panel')).toBeNull()
    expect(window.localStorage.getItem(PANEL_KEY)).toBe('closed')
    cleanup()
    open()
    expect(screen.queryByTestId('chat-panel')).toBeNull()
    fireEvent.click(screen.getByTestId('chat-details'))
    expect(screen.getByTestId('chat-panel')).toBeInTheDocument()
    expect(window.localStorage.getItem(PANEL_KEY)).toBe('open')
  })

  it('shows item, repo with branch chip, shortened folder, model and session, and no cost', () => {
    open({}, { itemStatus: 'Testing' })
    const panel = screen.getByTestId('chat-panel')
    expect(within(panel).getByTestId('chat-item-link')).toHaveTextContent('HOT-40093')
    expect(within(panel).getByTestId('chat-item-link')).toHaveAttribute('href', '/work-items/HOT-40093')
    expect(within(panel).getByTestId('panel-item-external')).toHaveAttribute('target', '_blank')
    expect(within(panel).getByTestId('panel-item-status')).toHaveTextContent('Testing')
    expect(within(panel).getByTestId('panel-repo')).toHaveTextContent('hotel')
    expect(within(panel).getByTestId('panel-branch')).toHaveTextContent('feature/x')
    expect(within(panel).getByTestId('chat-cwd')).toHaveTextContent('~/projects/hotel')
    expect(within(panel).getByTestId('panel-model')).toHaveTextContent('claude-sonnet-5-5')
    expect(within(panel).getByTestId('panel-session')).toHaveTextContent('sess-123')
    expect(panel).not.toHaveTextContent('$')
  })

  it('opens the item inside the app on a plain click and keeps the link for modified clicks', () => {
    const onOpenItem = vi.fn()
    open({}, { onOpenItem })
    fireEvent.click(screen.getByTestId('chat-item-link'))
    expect(onOpenItem).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByTestId('chat-item-link'), { ctrlKey: true })
    expect(onOpenItem).toHaveBeenCalledTimes(1)
  })

  it('copies the session id, the folder and the resume command', async () => {
    const writeText = vi.fn(async () => undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    open()
    fireEvent.click(screen.getByTestId('panel-session-copy'))
    fireEvent.click(screen.getByTestId('panel-cwd-copy'))
    fireEvent.click(screen.getByTestId('panel-resume'))
    await screen.findByText('Kopyalandı')
    expect(writeText).toHaveBeenCalledWith('sess-12345678')
    expect(writeText).toHaveBeenCalledWith('/Users/dev/projects/hotel')
    expect(writeText).toHaveBeenCalledWith('claude --resume sess-12345678')
    expect(screen.getByTestId('panel-resume-command')).toHaveTextContent('claude --resume sess-12345678')
  })

  it('lists running subagents in the same row style and offers the full details drawer', () => {
    const onDetails = vi.fn()
    open({ subagents: [{ agent_id: 's1', agent_type: 'Explore', started_at: iso(3), tool_count: 2 }, { agent_id: 's2', started_at: iso(9), stopped_at: iso(8), tool_count: 1 }] }, { onDetails })
    expect(screen.getByTestId('panel-subagents')).toHaveTextContent('1 çalışıyor')
    fireEvent.click(screen.getByTestId('chat-open-drawer'))
    expect(onDetails).toHaveBeenCalled()
  })

  it('has no item rows for a conversation without a work item', () => {
    open({ work_item: undefined })
    expect(screen.queryByTestId('panel-item')).toBeNull()
  })
})

describe('responsive', () => {
  const media = (widths: { max1200: boolean; max900: boolean }) => {
    Object.defineProperty(window, 'matchMedia', {
      configurable: true,
      value: (query: string) => ({ matches: query.includes('1199') ? widths.max1200 : query.includes('899') ? widths.max900 : false, addEventListener: () => undefined, removeEventListener: () => undefined, media: query }),
    })
  }
  afterEach(() => { Reflect.deleteProperty(window, 'matchMedia') })

  it('below 1200px the panel is a closed overlay that "Ayrıntılar" opens and the scrim closes, without touching the saved wide-screen choice', () => {
    media({ max1200: true, max900: false })
    const { api } = fakeApi()
    render(<ChatPage api={api} agent={agent('a1')} onBack={() => undefined} now={now} />)
    expect(screen.queryByTestId('chat-panel')).toBeNull()
    fireEvent.click(screen.getByTestId('chat-details'))
    expect(screen.getByTestId('chat-panel').className).toContain('absolute')
    fireEvent.click(screen.getByTestId('chat-panel-scrim'))
    expect(screen.queryByTestId('chat-panel')).toBeNull()
    fireEvent.click(screen.getByTestId('chat-details'))
    fireEvent.click(screen.getByTestId('chat-panel-close'))
    expect(screen.queryByTestId('chat-panel')).toBeNull()
    expect(window.localStorage.getItem(PANEL_KEY)).toBeNull()
  })

  it('below 900px the rail is an icon strip even when expanded in the saved choice', () => {
    media({ max1200: true, max900: true })
    const { api } = fakeApi()
    render(<ChatPage api={api} agent={agent('a1')} agents={fleet()} onBack={() => undefined} now={now} />)
    expect(screen.getByTestId('chat-rail')).toHaveAttribute('data-collapsed', 'true')
    expect(screen.getByTestId('rail-toggle')).toBeDisabled()
    expect(screen.queryByTestId('rail-search')).toBeNull()
  })
})

describe('izin modu, klasör açma ve tema (Task 45)', () => {
  const withApi = (extra: Record<string, unknown> = {}) => {
    const { api, state } = fakeApi()
    const full = {
      ...api,
      setChatMode: vi.fn(async (_id: string, mode: string) => mode),
      chatCapabilities: vi.fn(async () => ({ open_folder: true, code: true })),
      openAgentFolder: vi.fn(async () => undefined),
      ...extra,
    }
    return { api: full as unknown as Parameters<typeof ChatPage>[0]['api'], raw: full, state }
  }

  it('offers the five supported modes, each with a one-line hint, never bypass, and shows the current one', async () => {
    const { api, state } = withApi()
    render(<ChatPage api={api} agent={agent('a1', { permission_mode: 'plan' })} onBack={() => undefined} now={now} />)
    const button = screen.getByTestId('chat-mode')
    expect(button).toHaveTextContent('Plan')
    expect(button).toHaveAttribute('data-mode', 'plan')
    expect(screen.queryByTestId('chat-mode-list')).toBeNull()
    fireEvent.click(button)
    const options = within(screen.getByTestId('chat-mode-list')).getAllByRole('option')
    expect(options.map(option => option.getAttribute('data-testid'))).toEqual(['chat-mode-option-default', 'chat-mode-option-acceptEdits', 'chat-mode-option-plan', 'chat-mode-option-auto', 'chat-mode-option-dontAsk'])
    expect(options.map(option => option.textContent)).toEqual([
      'VarsayılanHer işlem için sorar', 'Düzenlemeleri kabul etDosya düzenlemelerini sormadan kabul eder', 'PlanYalnız plan çıkarır, değişiklik yapmaz',
      'OtomatikGüvenli görülen adımları kendisi onaylar', 'Yalnız izinlilerSormaz; izin listendeki araçları çalıştırır, gerisini reddeder',
    ])
    expect(options[2]).toHaveAttribute('aria-selected', 'true')
    expect(screen.queryByTestId('chat-mode-option-bypassPermissions')).toBeNull()
    expect(screen.getByTestId('panel-mode')).toHaveTextContent('Plan')
    // Akıştan gelen durum saklı kipin önüne geçer; yeni kipler adlarıyla görünür.
    await state({ mode: 'auto' })
    expect(screen.getByTestId('chat-mode')).toHaveTextContent('Otomatik')
    expect(screen.getByTestId('panel-mode')).toHaveTextContent('Otomatik')
    await state({ mode: 'dontAsk' })
    expect(screen.getByTestId('panel-mode')).toHaveTextContent('Yalnız izinliler')
  })

  it('closes the list on Escape and outside click without changing anything', () => {
    const { api, raw } = withApi()
    render(<ChatPage api={api} agent={agent('a1')} onBack={() => undefined} now={now} />)
    fireEvent.click(screen.getByTestId('chat-mode'))
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByTestId('chat-mode-list')).toBeNull()
    fireEvent.click(screen.getByTestId('chat-mode'))
    fireEvent.mouseDown(document.body)
    expect(screen.queryByTestId('chat-mode-list')).toBeNull()
    fireEvent.click(screen.getByTestId('chat-mode'))
    fireEvent.click(screen.getByTestId('chat-mode-option-default'))
    expect(raw.setChatMode).not.toHaveBeenCalled()
  })

  it('sends the chosen mode (including auto and dontAsk), shows the answer and keeps the old mode when the server refuses', async () => {
    const { api, raw } = withApi()
    render(<ChatPage api={api} agent={agent('a1')} onBack={() => undefined} now={now} />)
    for (const [mode, label] of [['acceptEdits', 'Düzenlemeleri kabul et'], ['auto', 'Otomatik'], ['dontAsk', 'Yalnız izinliler']] as const) {
      fireEvent.click(screen.getByTestId('chat-mode'))
      fireEvent.click(screen.getByTestId(`chat-mode-option-${mode}`))
      await waitFor(() => expect(raw.setChatMode).toHaveBeenLastCalledWith('a1', mode))
      await waitFor(() => expect(screen.getByTestId('chat-mode')).toHaveTextContent(label))
      expect(screen.getByTestId('panel-mode')).toHaveTextContent(label)
    }
    raw.setChatMode.mockRejectedValueOnce(new Error('Cannot set permission mode: auto_mode_unavailable'))
    fireEvent.click(screen.getByTestId('chat-mode'))
    fireEvent.click(screen.getByTestId('chat-mode-option-plan'))
    expect(await screen.findByTestId('chat-mode-error')).toHaveTextContent('auto_mode_unavailable')
    expect(screen.getByTestId('chat-mode')).toHaveTextContent('Yalnız izinliler')
  })

  it('hides the mode control when the API cannot change it', () => {
    const { api } = fakeApi()
    render(<ChatPage api={api} agent={agent('a1')} onBack={() => undefined} now={now} />)
    expect(screen.queryByTestId('chat-mode')).toBeNull()
  })

  it('opens the recorded folder and repo (no path is sent) and hides VS Code when `code` is missing', async () => {
    const { api, raw } = withApi()
    render(<ChatPage api={api} agent={agent('sess-1')} onBack={() => undefined} now={now} />)
    fireEvent.click(await screen.findByTestId('panel-cwd-open'))
    await waitFor(() => expect(raw.openAgentFolder).toHaveBeenCalledWith('sess-1', 'cwd', undefined))
    fireEvent.click(screen.getByTestId('panel-repo-open'))
    await waitFor(() => expect(raw.openAgentFolder).toHaveBeenCalledWith('sess-1', 'repo', undefined))
    fireEvent.click(screen.getByTestId('panel-cwd-code'))
    await waitFor(() => expect(raw.openAgentFolder).toHaveBeenCalledWith('sess-1', 'cwd', 'code'))
    expect(screen.getByTestId('panel-cwd-copy')).toBeInTheDocument()
    cleanup()
    const noCode = withApi({ chatCapabilities: vi.fn(async () => ({ open_folder: true, code: false })) })
    render(<ChatPage api={noCode.api} agent={agent('sess-1')} onBack={() => undefined} now={now} />)
    await screen.findByTestId('panel-cwd-open')
    expect(screen.queryByTestId('panel-cwd-code')).toBeNull()
  })

  it('shows an error note when opening fails and has no open buttons without the API', async () => {
    const { api } = withApi({ openAgentFolder: vi.fn(async () => { throw new Error('klasör artık yok') }) })
    render(<ChatPage api={api} agent={agent('sess-1')} onBack={() => undefined} now={now} />)
    fireEvent.click(await screen.findByTestId('panel-cwd-open'))
    expect(await screen.findByTestId('panel-open-note')).toHaveTextContent('klasör artık yok')
    cleanup()
    const plain = fakeApi()
    render(<ChatPage api={plain.api} agent={agent('sess-1')} onBack={() => undefined} now={now} />)
    expect(screen.queryByTestId('panel-cwd-open')).toBeNull()
    expect(screen.getByTestId('panel-cwd-copy')).toBeInTheDocument()
  })

  it('puts the theme toggle before "VS Code\'da aç" and calls the shell toggle', () => {
    const { api } = fakeApi()
    const toggle = vi.fn()
    render(<ChatPage api={api} agent={agent('a1')} theme="light" onToggleTheme={toggle} onBack={() => undefined} now={now} />)
    const button = screen.getByTestId('chat-theme-toggle')
    expect(button).toHaveAttribute('aria-label', 'Switch to dark theme')
    expect(button.compareDocumentPosition(screen.getByTestId('chat-open-vscode')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    fireEvent.click(button)
    expect(toggle).toHaveBeenCalled()
    cleanup()
    render(<ChatPage api={api} agent={agent('a1')} theme="dark" onToggleTheme={toggle} onBack={() => undefined} now={now} />)
    expect(screen.getByTestId('chat-theme-toggle')).toHaveAttribute('aria-label', 'Switch to light theme')
    cleanup()
    render(<ChatPage api={api} agent={agent('a1')} onBack={() => undefined} now={now} />)
    expect(screen.queryByTestId('chat-theme-toggle')).toBeNull()
  })
})

describe('switching conversations resets the whole view (Task 47)', () => {
  const idA = 'aaaaaaaa-0000-4000-8000-000000000001'
  const idB = 'bbbbbbbb-0000-4000-8000-000000000002'
  const pagesOf = (map: Record<string, Record<string, { messages: ChatMessage[]; next_cursor: string }>>) => {
    const unsubscribed: string[] = []
    const api = {
      agentMessages: vi.fn(async (id: string, before?: string) => {
        const page = map[id]?.[before ?? '']
        if (!page) throw new Error('geçersiz imleç')
        return page
      }),
      subscribeChat: vi.fn((id: string, _onEvent: (event: ChatEvent) => void) => () => { unsubscribed.push(id) }),
      sendChat: vi.fn(async () => undefined), uploadFile: vi.fn(async () => '/d/files/0a1b2c3d/a.png'), interruptChat: vi.fn(async () => undefined), decideChat: vi.fn(async () => undefined),
    }
    return { api, unsubscribed }
  }
  const history = {
    [idA]: { '': { messages: [message(3, 'user', { text: 'A son soru' }), message(4, 'assistant', { text: 'A son cevap' })], next_cursor: '120' }, '120': { messages: [message(1, 'user', { text: 'A eski soru' })], next_cursor: '' } },
    [idB]: { '': { messages: [message(11, 'user', { text: 'B tek soru' })], next_cursor: '' } },
  }

  it('shows only the new conversation after A to B and never sends A\'s cursor for B', async () => {
    const { api, unsubscribed } = pagesOf(history)
    const first = agent(idA, { title: 'A' })
    const second = agent(idB, { title: 'B' })
    const { rerender } = render(<ChatPage api={api} agent={first} agents={[first, second]} onBack={() => undefined} now={now} />)
    await screen.findByText('A son cevap')
    expect(screen.getByTestId('chat-older')).toBeInTheDocument()
    rerender(<ChatPage api={api} agent={second} agents={[first, second]} onBack={() => undefined} now={now} />)
    expect(await screen.findByText('B tek soru')).toBeInTheDocument()
    expect(screen.queryByText('A son cevap')).toBeNull()
    expect(screen.queryByText('A son soru')).toBeNull()
    expect(screen.queryByTestId('chat-older')).toBeNull()
    expect(screen.queryByTestId('chat-history-error')).toBeNull()
    expect(api.agentMessages.mock.calls.filter(call => call[0] === idB).every(call => call[1] === undefined)).toBe(true)
    // Akış aboneliği de yenilendi: A kapandı, B açıldı.
    expect(unsubscribed).toContain(idA)
    expect(api.subscribeChat.mock.calls.map(call => call[0])).toEqual([idA, idB])
    // Bir kaydırma olayı artık yeni konuşma için eski imleç gönderemez.
    fireEvent.scroll(screen.getByTestId('chat-messages'))
    await act(async () => { await Promise.resolve() })
    expect(api.agentMessages.mock.calls.filter(call => call[0] === idB && call[1] !== undefined)).toEqual([])
  })

  it('ignores a late answer for the previous conversation', async () => {
    let release: (value: { messages: ChatMessage[]; next_cursor: string }) => void = () => undefined
    const { api } = pagesOf(history)
    api.agentMessages.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    const first = agent(idA, { title: 'A' })
    const second = agent(idB, { title: 'B' })
    const { rerender } = render(<ChatPage api={api} agent={first} agents={[first, second]} onBack={() => undefined} now={now} />)
    rerender(<ChatPage api={api} agent={second} agents={[first, second]} onBack={() => undefined} now={now} />)
    await screen.findByText('B tek soru')
    await act(async () => { release({ messages: [message(9, 'assistant', { text: 'A gecikmiş cevap' })], next_cursor: '999' }) })
    expect(screen.queryByText('A gecikmiş cevap')).toBeNull()
    expect(screen.queryByTestId('chat-older')).toBeNull()
  })

  it('drops a stale cursor and reloads from the tail instead of showing the error banner', async () => {
    const { api } = pagesOf({ [idA]: { '': { messages: [message(3, 'user', { text: 'A son soru' })], next_cursor: 'bozuk' } } })
    // İlk okumada bayat imleç gelir; sondan yeniden okununca (sunucu artık geçerli bir durum verir) imleç yoktur.
    api.agentMessages.mockImplementationOnce(async () => ({ messages: [message(3, 'user', { text: 'A son soru' })], next_cursor: 'bozuk' }))
    api.agentMessages.mockImplementationOnce(async () => { throw new Error('geçersiz imleç') })
    api.agentMessages.mockImplementation(async () => ({ messages: [message(3, 'user', { text: 'A son soru' })], next_cursor: '' }))
    render(<ChatPage api={api} agent={agent(idA)} onBack={() => undefined} now={now} />)
    fireEvent.click(await screen.findByTestId('chat-older'))
    await waitFor(() => expect(screen.queryByTestId('chat-older')).toBeNull())
    expect(screen.queryByTestId('chat-history-error')).toBeNull()
    expect(screen.getByText('A son soru')).toBeInTheDocument()
    // Sondan yeniden okundu (imleçsiz ikinci çağrı).
    expect(api.agentMessages.mock.calls.filter(call => call[1] === undefined).length).toBeGreaterThanOrEqual(2)
  })

  it('goes back and forth between chats (browser back/forward) with the right messages every time', async () => {
    const { api } = pagesOf(history)
    const first = agent(idA, { title: 'A' })
    const second = agent(idB, { title: 'B' })
    const { rerender } = render(<ChatPage api={api} agent={first} agents={[first, second]} onBack={() => undefined} now={now} />)
    await screen.findByText('A son cevap')
    for (const [target, shown, hidden] of [[second, 'B tek soru', 'A son cevap'], [first, 'A son cevap', 'B tek soru'], [second, 'B tek soru', 'A son soru']] as const) {
      rerender(<ChatPage api={api} agent={target} agents={[first, second]} onBack={() => undefined} now={now} />)
      expect(await screen.findByText(shown)).toBeInTheDocument()
      expect(screen.queryByText(hidden)).toBeNull()
      expect(screen.queryByTestId('chat-history-error')).toBeNull()
    }
  })
})
