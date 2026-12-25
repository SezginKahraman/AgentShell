import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { activeElsewhere, applyChatEvent, buildRows, ChatPage, emptyLive, NewChatDialog, resumeCommand } from './chat'
import { ClaudeAppSetting, ClaudeCLISetting } from './agents'
import { buildPath, parseLocation } from './workspace'
import type { AgentSession, ChatApproval, ChatEvent, ChatMessage, ChatState, WorkspaceSettings } from './types'

afterEach(cleanup)

const now = new Date(2026, 11, 9, 12, 0, 0)
const iso = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()

const agent = (patch: Partial<AgentSession> = {}): AgentSession => ({
  id: 'sess-1', client: 'claude-code', title: 'Yeni özellik', worktree: false, state: 'your_turn', state_since: iso(5), started_at: iso(60), last_event_at: iso(5),
  effective_state: 'your_turn', color: 0, cwd: '/work/hotel', repo_root: '/work/hotel', branch: 'feature/x', model: 'claude-sonnet-5-5', web_run: true, tracked: true, ...patch,
})

const message = (n: number, role: ChatMessage['role'], patch: Partial<ChatMessage> = {}): ChatMessage => ({ uuid: `m${n}`, at: iso(60 - n), role, text: `metin ${n}`, ...patch })

const writeApproval: ChatApproval = { request_id: 'req-1', tool_name: 'Write', tool_use_id: 'toolu_w', input_summary: 'Write /work/hotel/a.txt', input: { file_path: '/work/hotel/a.txt' }, at: iso(0) }
const askApproval: ChatApproval = { request_id: 'req-2', tool_name: 'AskUserQuestion', input_summary: 'Soru: Hangi veritabanı?', at: iso(0), questions: [{ question: 'Hangi veritabanı?', header: 'DB', options: [{ label: 'Postgres' }, { label: 'SQLite' }] }] }

// fakeApi akışa elle olay göndermeyi sağlar.
function fakeApi(pages: Record<string, { messages: ChatMessage[]; next_cursor: string }> = { '': { messages: [], next_cursor: '' } }) {
  let emit: (event: ChatEvent) => void = () => undefined
  const api = {
    agentMessages: vi.fn(async (_id: string, before?: string) => pages[before ?? ''] ?? { messages: [], next_cursor: '' }),
    subscribeChat: vi.fn((_id: string, onEvent: (event: ChatEvent) => void) => { emit = onEvent; return () => undefined }),
    sendChat: vi.fn(async () => undefined),
    uploadFile: vi.fn(async (file: File) => `/d/files/0a1b2c3d/${file.name}`),
    interruptChat: vi.fn(async () => undefined),
    decideChat: vi.fn(async () => undefined),
  }
  const push = (event: Partial<ChatEvent> & Pick<ChatEvent, 'type'>) => act(() => emit({ session_id: 'sess-1', at: iso(0), ...event }))
  const state = (patch: Partial<ChatState> = {}) => push({ type: 'state', state: { running: true, turn: false, pending_approvals: [], ...patch } })
  return { api, push, state }
}

describe('helpers', () => {
  it('builds the VS Code fallback command', () => {
    expect(resumeCommand({ id: 'abc' })).toBe('claude --resume abc')
  })

  it('treats a conversation as active elsewhere unless AgentShell runs it or it is ended or dormant', () => {
    const idle: ChatState = { running: false, turn: false, pending_approvals: [] }
    expect(activeElsewhere({ effective_state: 'working' }, idle)).toBe(true)
    expect(activeElsewhere({ effective_state: 'needs_approval' }, idle)).toBe(true)
    // VS Code'da bekleyen (sırada sende) konuşma da başka yerde açık sayılır.
    expect(activeElsewhere({ effective_state: 'your_turn' }, idle)).toBe(true)
    expect(activeElsewhere({ effective_state: 'stale' }, idle)).toBe(true)
    expect(activeElsewhere({ effective_state: 'working' }, { ...idle, running: true })).toBe(false)
    expect(activeElsewhere({ effective_state: 'your_turn' }, { ...idle, running: true })).toBe(false)
    expect(activeElsewhere({ effective_state: 'ended' }, idle)).toBe(false)
    expect(activeElsewhere({ effective_state: 'dormant' }, idle)).toBe(false)
    expect(activeElsewhere({ effective_state: 'working' }, null, false)).toBe(false)
  })

  it('lets a web_run conversation be written to after AgentShell closed its idle process, unless it works or waits elsewhere', () => {
    const idle: ChatState = { running: false, turn: false, pending_approvals: [] }
    expect(activeElsewhere({ effective_state: 'your_turn', web_run: true }, idle)).toBe(false)
    expect(activeElsewhere({ effective_state: 'ended', web_run: true }, idle)).toBe(false)
    expect(activeElsewhere({ effective_state: 'dormant', web_run: true }, idle)).toBe(false)
    expect(activeElsewhere({ effective_state: 'working', web_run: true }, idle)).toBe(true)
    expect(activeElsewhere({ effective_state: 'needs_approval', web_run: true }, idle)).toBe(true)
    expect(activeElsewhere({ effective_state: 'your_turn', web_run: false }, idle)).toBe(true)
  })

  it('folds sidechain rows and attaches streamed tool results to their call', () => {
    let model = emptyLive()
    for (const event of [
      { type: 'assistant', text: 'Başlıyorum', at: iso(3) }, { type: 'tool_use', tool: { id: 't1', name: 'Bash', input_summary: 'ls' }, at: iso(3) },
      { type: 'assistant', text: 'alt ajan', sidechain: true, at: iso(2) }, { type: 'assistant', text: 'alt ajan 2', sidechain: true, at: iso(2) },
      { type: 'tool_result', result: { tool_use_id: 't1', preview: 'a\nb' }, at: iso(2) },
      { type: 'result', at: iso(1) },
    ] as ChatEvent[]) model = applyChatEvent(model, event)
    const rows = buildRows([message(1, 'user'), message(2, 'divider', { text: 'Konuşma sıkıştırıldı' })], model)
    expect(rows.map(row => row.type)).toEqual(['user', 'divider', 'assistant', 'tool', 'subagent', 'result'])
    const tool = rows[3]
    expect(tool.type === 'tool' && tool.result?.preview).toBe('a\nb')
    const sub = rows[4]
    expect(sub.type === 'subagent' && sub.steps).toHaveLength(2)
  })

  it('tracks pending approvals through approval and approval_done events', () => {
    let model = applyChatEvent(emptyLive(), { type: 'approval', approval: writeApproval, session_id: 's', at: iso(0) })
    expect(model.state.pending_approvals).toHaveLength(1)
    model = applyChatEvent(model, { type: 'approval', approval: writeApproval, session_id: 's', at: iso(0) })
    expect(model.state.pending_approvals).toHaveLength(1)
    model = applyChatEvent(model, { type: 'approval_done', request_id: 'req-1', session_id: 's', at: iso(0) })
    expect(model.state.pending_approvals).toHaveLength(0)
  })
})

describe('routes', () => {
  it('parses and builds the chat page path', () => {
    expect(parseLocation('/agents/abc-1')).toEqual({ page: 'agents', workspaceSlug: null, agentID: 'abc-1' })
    expect(parseLocation('/w/hotel/agents/abc-1')).toEqual({ page: 'agents', workspaceSlug: 'hotel', agentID: 'abc-1' })
    expect(parseLocation('/agents')).toEqual({ page: 'agents', workspaceSlug: null })
    expect(buildPath(null, 'agents', 'abc-1')).toBe('/agents/abc-1')
    expect(buildPath('hotel', 'agents', 'abc-1')).toBe('/w/hotel/agents/abc-1')
    expect(buildPath(null, 'logs', 'abc-1')).toBe('/logs')
  })
})

describe('ChatPage', () => {
  it('renders markdown messages, folded tool calls and dividers from the transcript', async () => {
    const { api } = fakeApi({ '': { messages: [
      message(1, 'user', { text: 'Bunu **kalın** yap' }), message(2, 'assistant', { text: 'Yaptım: `kod`' }),
      message(3, 'tool', { text: undefined, tool: { id: 'toolu_1', name: 'Bash', input_summary: 'go test', input: { command: 'go test' } }, result: { tool_use_id: 'toolu_1', preview: 'ok' } }),
      message(4, 'divider', { text: 'Konuşma sıkıştırıldı' }),
    ], next_cursor: '' } })
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    expect(await screen.findByTestId('chat-user')).toHaveTextContent('Bunu kalın yap')
    expect(within(screen.getByTestId('chat-user')).getByText('kalın').tagName).toBe('STRONG')
    expect(screen.getByTestId('chat-assistant')).toHaveTextContent('Yaptım: kod')
    // Araçlar kapalı özet satırında toplanır; açınca araç satırı görünür.
    expect(screen.getByTestId('chat-tools-toggle')).toHaveTextContent('1 araç kullandı · Bash')
    expect(screen.queryByTestId('chat-tool-toolu_1')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('chat-tools-toggle'))
    const tool = screen.getByTestId('chat-tool-toolu_1')
    expect(tool.tagName).toBe('DETAILS')
    expect(tool).not.toHaveAttribute('open')
    expect(tool).toHaveTextContent('Bash')
    expect(screen.getByTestId('chat-divider')).toHaveTextContent('Konuşma sıkıştırıldı')
    expect(screen.getByTestId('chat-title')).toHaveTextContent('Yeni özellik')
  })

  it('pages older messages on demand', async () => {
    const { api } = fakeApi({
      '': { messages: [message(3, 'user', { text: 'yeni' })], next_cursor: '120' },
      '120': { messages: [message(1, 'user', { text: 'eski' })], next_cursor: '' },
    })
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    await screen.findByText('yeni')
    fireEvent.click(screen.getByTestId('chat-older'))
    await screen.findByText('eski')
    expect(api.agentMessages).toHaveBeenLastCalledWith('sess-1', '120', expect.any(Number))
    expect(screen.queryByTestId('chat-older')).not.toBeInTheDocument()
  })

  it('sends the decision when İzin ver or Reddet is pressed', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent({ effective_state: 'needs_approval' })} onBack={() => undefined} now={now} />)
    await state({ turn: true, pending_approvals: [writeApproval] })
    const card = await screen.findByTestId('chat-approval-req-1')
    expect(card).toHaveTextContent('Write /work/hotel/a.txt')
    expect(screen.getByTestId('chat-state')).toHaveTextContent('onay bekliyor')
    fireEvent.click(within(card).getByTestId('chat-allow'))
    await waitFor(() => expect(api.decideChat).toHaveBeenCalledWith('sess-1', 'req-1', { behavior: 'allow' }))
    await waitFor(() => expect(screen.queryByTestId('chat-approval-req-1')).not.toBeInTheDocument())

    await state({ turn: true, pending_approvals: [{ ...writeApproval, request_id: 'req-3' }] })
    const second = await screen.findByTestId('chat-approval-req-3')
    fireEvent.change(within(second).getByTestId('chat-deny-reason'), { target: { value: 'dosya yazma' } })
    fireEvent.click(within(second).getByTestId('chat-deny'))
    await waitFor(() => expect(api.decideChat).toHaveBeenCalledWith('sess-1', 'req-3', { behavior: 'deny', message: 'dosya yazma' }))
  })

  it('answers AskUserQuestion with the chosen option', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    await state({ turn: true, pending_approvals: [askApproval] })
    const card = await screen.findByTestId('chat-approval-req-2')
    expect(within(card).getByTestId('chat-answer')).toBeDisabled()
    fireEvent.click(within(card).getByTestId('chat-option-SQLite'))
    fireEvent.click(within(card).getByTestId('chat-answer'))
    await waitFor(() => expect(api.decideChat).toHaveBeenCalledWith('sess-1', 'req-2', { behavior: 'allow', answers: { 'Hangi veritabanı?': 'SQLite' } }))
  })

  it('shows Durdur only during a turn and interrupts it', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    await state({ turn: false })
    expect(screen.queryByTestId('chat-stop')).not.toBeInTheDocument()
    await state({ turn: true })
    fireEvent.click(await screen.findByTestId('chat-stop'))
    expect(api.interruptChat).toHaveBeenCalledWith('sess-1')
  })

  it('appends live events and a result row without any cost', async () => {
    const { api, push, state } = fakeApi()
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    await state({ turn: true })
    await push({ type: 'assistant', text: 'Canlı **cevap**' })
    await push({ type: 'result', terminal_reason: 'completed' })
    expect(await screen.findByTestId('chat-assistant')).toHaveTextContent('Canlı cevap')
    expect(screen.getByTestId('chat-result')).toHaveTextContent(/^Tur bitti$/)
    expect(screen.queryByTestId('chat-cost')).not.toBeInTheDocument()
    expect(screen.getByTestId('chat-page')).not.toHaveTextContent('$')
    expect(screen.queryByTestId('chat-stop')).not.toBeInTheDocument()
  })

  it('sends the typed message and shows it right away', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    await state()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'devam et' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(api.sendChat).toHaveBeenCalledWith('sess-1', 'devam et'))
    expect(await screen.findByTestId('chat-user')).toHaveTextContent('devam et')
    expect(screen.getByTestId('chat-input')).toHaveValue('')
  })

  it('disables the composer for a conversation that looks open in Claude Desktop until "Yine de buradan yaz"', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent({ web_run: false, app: 'desktop', effective_state: 'working', state: 'working' })} onBack={() => undefined} now={now} />)
    await state({ running: false })
    expect(await screen.findByTestId('chat-elsewhere')).toHaveTextContent("Bu sohbet Claude Desktop'ta açık görünüyor")
    expect(screen.getByTestId('chat-input')).toBeDisabled()
    expect(screen.getByTestId('chat-send')).toBeDisabled()
    fireEvent.click(screen.getByTestId('chat-write-anyway'))
    expect(screen.queryByTestId('chat-elsewhere')).not.toBeInTheDocument()
    expect(screen.getByTestId('chat-input')).toBeEnabled()
  })

  it('also closes the composer for an idle non-web (VS Code) conversation, but not for an ended one or before the state arrives', async () => {
    const idle = fakeApi()
    render(<ChatPage api={idle.api} agent={agent({ effective_state: 'your_turn', web_run: false })} onBack={() => undefined} now={now} />)
    expect(screen.getByTestId('chat-input')).toBeEnabled()
    await idle.state({ running: false })
    expect(await screen.findByTestId('chat-elsewhere')).toBeInTheDocument()
    expect(screen.getByTestId('chat-input')).toBeDisabled()
    cleanup()
    const ended = fakeApi()
    render(<ChatPage api={ended.api} agent={agent({ effective_state: 'ended', state: 'ended' })} onBack={() => undefined} now={now} />)
    await ended.state({ running: false })
    expect(screen.queryByTestId('chat-elsewhere')).not.toBeInTheDocument()
    expect(screen.getByTestId('chat-input')).toBeEnabled()
  })

  it('keeps the composer open when our own process is running the conversation', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent({ effective_state: 'working', state: 'working' })} onBack={() => undefined} now={now} />)
    await state({ running: true, turn: true })
    expect(screen.queryByTestId('chat-elsewhere')).not.toBeInTheDocument()
    expect(screen.getByTestId('chat-input')).toBeEnabled()
  })

  it('sends a pasted picture without any text and shows it', async () => {
    const { api, state } = fakeApi()
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    state()
    fireEvent.paste(screen.getByTestId('chat-input'), { clipboardData: { files: [new File(['x'], 'ekran.png')], getData: () => '' } })
    await waitFor(() => expect(screen.getByTestId('chat-send')).toBeEnabled())
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(api.sendChat).toHaveBeenCalledWith('sess-1', 'Ekli dosya: /d/files/0a1b2c3d/ekran.png'))
    expect(await screen.findByRole('button', { name: 'ekran.png görselini büyüt' })).toBeTruthy()
    expect(screen.queryByTestId('attachment')).toBeNull()
  })

  it('copies the resume command and shows the folder when the chat has no window to open', async () => {
    const writeText = vi.fn(async () => undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { api } = fakeApi()
    render(<ChatPage api={api} agent={agent()} onBack={() => undefined} now={now} />)
    fireEvent.click(screen.getByTestId('chat-open-vscode'))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('claude --resume sess-1'))
    expect(await screen.findByTestId('chat-resume-note')).toHaveTextContent('/work/hotel')
  })
})

describe('NewChatDialog', () => {
  const folders = { recent: [{ name: 'hotel', path: '/work/hotel' }], projects: [{ name: 'agentshell', path: '/home/u/projects/agentshell' }] }
  const dialogApi = () => ({ uploadFile: vi.fn(async () => '/d/files/0a1b2c3d/a.png'), chatFolders: vi.fn(async () => folders), startChat: vi.fn(async () => ({ id: 'new-1', session: agent({ id: 'new-1' }) })) })

  it('starts a chat with folder, model, mode and the first message, then reports the id', async () => {
    const api = dialogApi()
    const onStarted = vi.fn()
    const onClose = vi.fn()
    render(<NewChatDialog api={api} onClose={onClose} onStarted={onStarted} />)
    await waitFor(() => expect(screen.getByTestId('new-chat-folder')).toHaveValue('/work/hotel'))
    expect(within(screen.getByTestId('new-chat-folder')).getAllByRole('option').map(option => option.textContent)).toContain('agentshell')
    fireEvent.change(screen.getByTestId('new-chat-folder'), { target: { value: '/home/u/projects/agentshell' } })
    fireEvent.change(screen.getByTestId('new-chat-model'), { target: { value: 'haiku' } })
    fireEvent.change(screen.getByTestId('new-chat-mode'), { target: { value: 'plan' } })
    fireEvent.change(screen.getByTestId('new-chat-prompt'), { target: { value: 'Merhaba' } })
    fireEvent.click(screen.getByTestId('new-chat-submit'))
    await waitFor(() => expect(onStarted).toHaveBeenCalledWith('new-1'))
    expect(api.startChat).toHaveBeenCalledWith({ cwd: '/home/u/projects/agentshell', prompt: 'Merhaba', model: 'haiku', permission_mode: 'plan' })
    expect(onClose).toHaveBeenCalled()
  })

  it('prefills the work item key and sends it as work_item', async () => {
    const api = dialogApi()
    render(<NewChatDialog api={api} workItemKey="HOT-38017" onClose={() => undefined} onStarted={() => undefined} />)
    await waitFor(() => expect(screen.getByTestId('new-chat-folder')).toHaveValue('/work/hotel'))
    expect(screen.getByTestId('new-chat-prompt')).toHaveValue('HOT-38017 ')
    fireEvent.change(screen.getByTestId('new-chat-prompt'), { target: { value: 'HOT-38017 testleri çalıştır' } })
    fireEvent.click(screen.getByTestId('new-chat-submit'))
    await waitFor(() => expect(api.startChat).toHaveBeenCalledWith({ cwd: '/work/hotel', prompt: 'HOT-38017 testleri çalıştır', work_item: 'HOT-38017' }))
  })

  it('accepts a free path and refuses relative ones or an empty message', async () => {
    const api = dialogApi()
    render(<NewChatDialog api={api} onClose={() => undefined} onStarted={() => undefined} />)
    await waitFor(() => expect(screen.getByTestId('new-chat-folder')).toHaveValue('/work/hotel'))
    fireEvent.change(screen.getByTestId('new-chat-folder'), { target: { value: '__custom' } })
    fireEvent.change(screen.getByTestId('new-chat-path'), { target: { value: 'relative/dir' } })
    fireEvent.change(screen.getByTestId('new-chat-prompt'), { target: { value: 'x' } })
    fireEvent.click(screen.getByTestId('new-chat-submit'))
    expect(await screen.findByTestId('new-chat-error')).toHaveTextContent('mutlak')
    fireEvent.change(screen.getByTestId('new-chat-path'), { target: { value: '/tmp/free' } })
    fireEvent.change(screen.getByTestId('new-chat-prompt'), { target: { value: ' ' } })
    fireEvent.click(screen.getByTestId('new-chat-submit'))
    expect(await screen.findByTestId('new-chat-error')).toHaveTextContent('boş')
    expect(api.startChat).not.toHaveBeenCalled()
    fireEvent.change(screen.getByTestId('new-chat-prompt'), { target: { value: 'tamam' } })
    fireEvent.click(screen.getByTestId('new-chat-submit'))
    await waitFor(() => expect(api.startChat).toHaveBeenCalledWith({ cwd: '/tmp/free', prompt: 'tamam' }))
  })

  it('shows the server error and keeps the dialog open', async () => {
    const api = dialogApi()
    api.startChat.mockRejectedValueOnce(new Error('claude bulunamadı'))
    render(<NewChatDialog api={api} onClose={() => undefined} onStarted={() => undefined} />)
    await waitFor(() => expect(screen.getByTestId('new-chat-folder')).toHaveValue('/work/hotel'))
    fireEvent.change(screen.getByTestId('new-chat-prompt'), { target: { value: 'x' } })
    fireEvent.click(screen.getByTestId('new-chat-submit'))
    expect(await screen.findByTestId('new-chat-error')).toHaveTextContent('claude bulunamadı')
    expect(screen.getByTestId('new-chat-submit')).toBeEnabled()
  })
})

describe('ClaudeAppSetting', () => {
  it('saves where closed chats open', async () => {
    const updateSettings = vi.fn(async (input: Partial<WorkspaceSettings>) => ({ http_history_limit: 5, ...input }))
    render(<ClaudeAppSetting api={{ getSettings: async () => ({ http_history_limit: 5 }), updateSettings }} />)
    expect(await screen.findByRole('radio', { name: 'Kendiliğinden' })).toHaveAttribute('aria-checked', 'true')
    fireEvent.click(screen.getByRole('radio', { name: 'Claude Desktop' }))
    await waitFor(() => expect(screen.getByRole('radio', { name: 'Claude Desktop' })).toHaveAttribute('aria-checked', 'true'))
    expect(updateSettings).toHaveBeenCalledWith({ claude_app: 'desktop' })
  })
})

describe('ClaudeCLISetting', () => {
  it('shows the resolved path, source and version and saves claude_cli_path', async () => {
    const updateSettings = vi.fn(async (input: { claude_cli_path?: string }) => ({ http_history_limit: 5, claude_cli_path: input.claude_cli_path }))
    const getSettings = vi.fn(async () => ({ http_history_limit: 5, claude_cli_path: '' }))
    const onChanged = vi.fn()
    render(<ClaudeCLISetting cli={{ path: '/ext/claude', source: 'vscode', version: '2.1.340 (Claude Code)' }} api={{ getSettings, updateSettings }} onChanged={onChanged} />)
    expect(screen.getByTestId('claude-cli-path')).toHaveTextContent('/ext/claude')
    expect(screen.getByTestId('claude-cli-path')).toHaveTextContent('VS Code eklentisinden')
    expect(screen.getByTestId('claude-cli-version')).toHaveTextContent('2.1.340')
    fireEvent.change(screen.getByTestId('claude-cli-input'), { target: { value: '/opt/claude' } })
    fireEvent.click(screen.getByTestId('claude-cli-save'))
    await waitFor(() => expect(updateSettings).toHaveBeenCalledWith({ claude_cli_path: '/opt/claude' }))
    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    fireEvent.click(await screen.findByTestId('claude-cli-clear'))
    await waitFor(() => expect(updateSettings).toHaveBeenLastCalledWith({ claude_cli_path: '' }))
  })

  it('shows the server error for a bad path and the unresolved binary error', async () => {
    const updateSettings = vi.fn(async () => { throw new Error('claude_cli_path must be an absolute path to an executable file') })
    render(<ClaudeCLISetting cli={{ path: '', source: 'path', error: 'claude bulunamadı' }} api={{ getSettings: async () => ({ http_history_limit: 5 }), updateSettings }} onChanged={() => undefined} />)
    expect(screen.getByTestId('claude-cli-error')).toHaveTextContent('claude bulunamadı')
    fireEvent.change(screen.getByTestId('claude-cli-input'), { target: { value: 'nope' } })
    fireEvent.click(screen.getByTestId('claude-cli-save'))
    expect(await screen.findByTestId('claude-cli-save-error')).toHaveTextContent('absolute path')
  })
})
