import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { activeAgentCount, AgentDetail, AgentsPage, agentTitle, ClaudeCodeSettings, effectiveAgentState, shortDuration, stateText, timelineDays } from './agents'
import type { AgentEvent, AgentSession, ClaudeCodeIntegration } from './types'

afterEach(cleanup)

const now = new Date(2026, 11, 9, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()

const agent = (patch: Partial<AgentSession> = {}): AgentSession => ({
  id: '3f9c21ab-0000-4000-8000-000000000001', client: 'claude-code', title: 'HOT-38017 yatak tipi', worktree: false,
  state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(120), last_event_at: minutesAgo(2),
  effective_state: 'working', color: 0, repos: [{ repo_root: '/work/hotel', branch: 'feature/HOT-38017', worktree: false, last_seen_at: minutesAgo(2) }],
  repo_root: '/work/hotel', branch: 'feature/HOT-38017', work_item: 'HOT-38017', ...patch,
})

const event = (id: number, minutes: number, patch: Partial<AgentEvent> = {}): AgentEvent => ({
  id: `e${id}`, session_id: 's1', at: minutesAgo(minutes), ok: true, kind: 'activity', summary: `Read · file${id}.go`, ...patch,
})

describe('state labels', () => {
  it('names every state in Turkish with the elapsed time where it matters', () => {
    expect(stateText(agent({ effective_state: 'working' }), now)).toBe('çalışıyor')
    expect(stateText(agent({ effective_state: 'needs_approval' }), now)).toBe('onay bekliyor')
    expect(stateText(agent({ effective_state: 'your_turn', state_since: minutesAgo(125) }), now)).toBe('sırada sende · 2 sa')
    expect(stateText(agent({ effective_state: 'your_turn', state_since: minutesAgo(12) }), now)).toBe('sırada sende · 12 dk')
    expect(stateText(agent({ effective_state: 'stale', last_event_at: minutesAgo(45) }), now)).toBe('sessiz · 45 dk')
    expect(stateText(agent({ effective_state: 'dormant' }), now)).toBe('uykuda')
    expect(stateText(agent({ effective_state: 'ended' }), now)).toBe('bitti')
  })

  it('formats durations compactly', () => {
    expect(shortDuration(20_000)).toBe('1 dk\'dan az')
    expect(shortDuration(40 * 60_000)).toBe('40 dk')
    expect(shortDuration(100 * 60_000)).toBe('1 sa 40 dk')
    expect(shortDuration(120 * 60_000)).toBe('2 sa')
    expect(shortDuration(125 * 60_000, true)).toBe('2 sa')
    expect(shortDuration(50 * 3600_000)).toBe('2 gün')
  })

  it('derives the effective state from silence like the server does', () => {
    expect(effectiveAgentState({ state: 'working', last_event_at: minutesAgo(10) }, now)).toBe('working')
    expect(effectiveAgentState({ state: 'working', last_event_at: minutesAgo(31) }, now)).toBe('stale')
    expect(effectiveAgentState({ state: 'your_turn', last_event_at: minutesAgo(25 * 60) }, now)).toBe('dormant')
    expect(effectiveAgentState({ state: 'ended', last_event_at: minutesAgo(30 * 24 * 60) }, now)).toBe('ended')
  })

  it('counts conversations that are neither ended nor dormant', () => {
    expect(activeAgentCount([agent(), agent({ effective_state: 'needs_approval' }), agent({ effective_state: 'ended' }), agent({ effective_state: 'dormant' })])).toBe(2)
  })
})

describe('agentTitle', () => {
  it('falls back to the short id and the folder when the title is empty', () => {
    expect(agentTitle(agent({ title: '' }))).toBe('3f9c21ab · hotel')
    expect(agentTitle(agent({ title: '', repos: [], repo_root: undefined, cwd: '/Users/dev/projects' }))).toBe('3f9c21ab · projects')
    expect(agentTitle(agent({ title: '  ' , repos: [], repo_root: undefined, cwd: undefined }))).toBe('3f9c21ab')
    expect(agentTitle(agent())).toBe('HOT-38017 yatak tipi')
  })
})

describe('timelineDays', () => {
  it('collapses consecutive activity events into one row and keeps milestones apart', () => {
    const events = [
      event(1, 5, { kind: 'deploy', summary: "Stage'e deploy etti: stage-deployer #1288 ✓" }),
      event(2, 20), event(3, 50), event(4, 140),
      event(5, 150, { kind: 'mr', summary: 'MR açtı: hotel !7840' }),
      event(6, 200), 
    ]
    const days = timelineDays(events, now)
    expect(days).toHaveLength(1)
    expect(days[0].label).toBe('Bugün')
    expect(days[0].rows.map(row => row.type)).toEqual(['event', 'activity', 'event', 'event'])
    const collapsed = days[0].rows[1]
    if (collapsed.type !== 'activity') throw new Error('activity row expected')
    expect(collapsed.events).toHaveLength(3)
    expect(collapsed.label).toBe('3 okuma ve düzenleme · 2 sa')
    // Tek kalan activity olayı özetiyle ayrı satırdır.
    expect(days[0].rows[3]).toMatchObject({ type: 'event' })
  })

  it('groups by day with Bugün, Dün and a date label', () => {
    const days = timelineDays([event(1, 10), event(2, 24 * 60), event(3, 3 * 24 * 60)], now)
    expect(days.map(day => day.label)).toEqual(['Bugün', 'Dün', '6 Aralık'])
  })
})

describe('AgentsPage', () => {
  const agents = [
    agent({ id: 'aaaaaaaa-1', title: 'Çalışan', color: 0 }),
    agent({ id: 'bbbbbbbb-2', title: 'Onay bekleyen', effective_state: 'needs_approval', state: 'needs_approval', color: 1 }),
    agent({ id: 'cccccccc-3', title: 'Biten', effective_state: 'ended', state: 'ended', color: 2, repos: [] }),
  ]

  it('offers "Yeni sohbet" in the header and opens a row on click', () => {
    const onNewChat = vi.fn()
    const onOpen = vi.fn()
    render(<AgentsPage agents={agents} onOpen={onOpen} onNewChat={onNewChat} now={now} />)
    fireEvent.click(screen.getByTestId('agents-new-chat'))
    expect(onNewChat).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByTestId('agent-row-aaaaaaaa-1'))
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'aaaaaaaa-1' }))
  })

  it('lists a row per conversation and filters it', () => {
    const onOpen = vi.fn()
    render(<AgentsPage agents={agents} onOpen={onOpen} now={now} />)
    expect(screen.getByTestId('agents-filter-active')).toHaveTextContent('Aktif 2')
    expect(screen.queryByTestId('agent-row-cccccccc-3')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('agents-filter-approval'))
    expect(screen.getAllByTestId(/^agent-row-/)).toHaveLength(1)
    expect(screen.getByTestId('agent-row-bbbbbbbb-2')).toHaveTextContent('onay bekliyor')
    fireEvent.click(screen.getByTestId('agents-filter-ended'))
    expect(screen.getByTestId('agent-row-cccccccc-3')).toHaveTextContent('bitti')
    fireEvent.click(screen.getByTestId('agent-row-cccccccc-3'))
    expect(onOpen).toHaveBeenCalledWith(agents[2])
  })

  it('shows client, short id, branch, work item, last activity and active subagents', () => {
    const withSub = agent({ subagents: [{ agent_id: 'a1', agent_type: 'Explore', started_at: minutesAgo(20), tool_count: 4 }, { agent_id: 'a2', agent_type: 'Plan', started_at: minutesAgo(50), stopped_at: minutesAgo(40), tool_count: 9 }] })
    render(<AgentsPage agents={[withSub]} onOpen={() => undefined} now={now} />)
    const row = screen.getByTestId(`agent-row-${withSub.id}`)
    expect(row).toHaveTextContent('Claude Code')
    expect(row).toHaveTextContent('3f9c21ab')
    expect(row).toHaveTextContent('feature/HOT-38017')
    expect(row).toHaveTextContent('HOT-38017')
    expect(row).toHaveTextContent('2 dk önce')
    expect(within(row.parentElement as HTMLElement).getByText(/Explore/)).toBeInTheDocument()
    expect(within(row.parentElement as HTMLElement).getByText(/4 araç çağrısı/)).toBeInTheDocument()
    expect(within(row.parentElement as HTMLElement).queryByText(/Plan/)).not.toBeInTheDocument()
  })

  it('puts the other repos in a tooltip and explains an empty list', () => {
    const many = agent({ repos: [
      { repo_root: '/work/hotel', branch: 'feature/a', worktree: false, last_seen_at: minutesAgo(1) },
      { repo_root: '/work/hotel-admin', branch: 'master', worktree: false, last_seen_at: minutesAgo(9) },
    ] })
    const { rerender } = render(<AgentsPage agents={[many]} onOpen={() => undefined} now={now} />)
    expect(screen.getByTestId(`agent-row-${many.id}`).querySelector('[title*="hotel-admin"]')).not.toBeNull()
    rerender(<AgentsPage agents={[]} onOpen={() => undefined} now={now} />)
    expect(screen.getByTestId('agents-empty')).toBeInTheDocument()
  })

  it('tells the user how to start tracking a conversation when nothing is tracked yet', () => {
    render(<AgentsPage agents={[]} onOpen={() => undefined} now={now} />)
    const hint = screen.getByTestId('agents-empty-hint')
    expect(hint.textContent).toBe('Takip etmek istediğin sohbete /agentshell:track yaz.')
    expect(hint.querySelector('code')?.textContent).toBe('/agentshell:track')
  })

  it('does not show the tracking hint when conversations exist but the filter is empty', () => {
    render(<AgentsPage agents={[agent({ effective_state: 'ended', state: 'ended' })]} onOpen={() => undefined} now={now} />)
    expect(screen.getByTestId('agents-empty')).toBeInTheDocument()
    expect(screen.queryByTestId('agents-empty-hint')).not.toBeInTheDocument()
  })
})

describe('AgentDetail', () => {
  it('shows milestones newest first with the activity run collapsed and expandable, plus screenshot links', () => {
    const events = [
      event(1, 5, { kind: 'deploy', summary: "Stage'e deploy etti: stage-deployer #1288 ✓" }),
      event(2, 30, { kind: 'browser_test', summary: 'Tarayıcıda test: browser_take_screenshot', refs: { screenshot: '/tmp/shot.png' } }),
      event(3, 60), event(4, 70), event(5, 80),
    ]
    render(<AgentDetail agent={agent()} events={events} now={now} />)
    expect(screen.getByText(/Stage'e deploy etti/)).toBeInTheDocument()
    const link = screen.getByRole('link', { name: /ekran görüntüsü/ })
    expect(link).toHaveAttribute('href', '/api/agents/s1/events/e2/screenshot')
    const collapsed = screen.getByTestId('agent-activity-run')
    expect(collapsed).toHaveTextContent('3 okuma ve düzenleme · 20 dk')
    expect(screen.queryByText('Read · file3.go')).not.toBeInTheDocument()
    fireEvent.click(within(collapsed).getByRole('button', { name: /göster/ }))
    expect(screen.getByText('Read · file3.go')).toBeInTheDocument()
  })

  it('marks failed events and subagent work', () => {
    render(<AgentDetail agent={agent({ subagents: [{ agent_id: 'a1', agent_type: 'Explore', started_at: minutesAgo(10), tool_count: 1 }] })} events={[event(1, 5, { kind: 'test_run', ok: false, summary: 'Unit testler ✗ · go test 3 paket', agent_id: 'a1' })]} now={now} />)
    expect(screen.getByTestId('agent-event-e1').className).toContain('red')
    expect(screen.getByTestId('agent-event-e1')).toHaveTextContent('alt ajan Explore')
  })

  it('shows an empty state without events', () => {
    render(<AgentDetail agent={agent()} events={[]} now={now} />)
    expect(screen.getByTestId('agent-timeline-empty')).toBeInTheDocument()
  })
})

describe('ClaudeCodeSettings', () => {
  type Partial2 = { plugin?: Partial<ClaudeCodeIntegration['plugin']>; repair?: Partial<ClaudeCodeIntegration['repair']>; stats?: Partial<ClaudeCodeIntegration['stats']> }
  const integration = (patch: Partial2 = {}): ClaudeCodeIntegration => ({
    plugin: { cli_found: true, cli_version: '2.1.227 (Claude Code)', installed: false, enabled: 'missing', outdated: false, old_hooks: false, ...patch.plugin },
    repair: { enabled: false, recent: [], ...patch.repair },
    stats: { received: 12, dropped: 1, ignored: 5, tracked: 2, last_event_at: new Date().toISOString(), ...patch.stats },
    settings_path: '/home/me/.claude/settings.json', hook_url: 'http://127.0.0.1:4242/api/agent-events/claude-code',
  })
  const apiWith = (patch: Partial2 = {}) => ({
    claudeCodeIntegration: vi.fn().mockResolvedValue(integration(patch)),
    installClaudeCodePlugin: vi.fn().mockImplementation((confirm: boolean) => Promise.resolve(confirm ? { ok: true, actions: [] } : { confirm_required: true, actions: ['Eklenti klasörü yazılır: /home/me/.agentshell/claude-plugin', 'claude plugin marketplace add /home/me/.agentshell/claude-plugin', 'claude plugin install agentshell@agentshell-local --scope user'] })),
    enableClaudeCodePlugin: vi.fn().mockImplementation((confirm: boolean) => Promise.resolve(confirm ? { ok: true, actions: [] } : { confirm_required: true, actions: ['claude plugin enable agentshell@agentshell-local --scope user'] })),
    uninstallClaudeCodePlugin: vi.fn().mockImplementation((confirm: boolean) => Promise.resolve(confirm ? { ok: true, actions: [] } : { confirm_required: true, actions: ['claude plugin uninstall agentshell@agentshell-local --scope user', 'claude plugin marketplace remove agentshell-local'] })),
    setClaudeCodeRepair: vi.fn().mockImplementation((enabled: boolean) => Promise.resolve({ enabled, recent: [] })),
    removeOldClaudeCodeHooks: vi.fn().mockImplementation((dryRun: boolean) => Promise.resolve(dryRun ? { before: '{\n  "hooks": {"Stop": []}\n}\n', after: '{}\n', after_sha256: 'hash-from-preview' } : { backup: '/home/me/.claude/settings.json.bak' })),
  })

  it('shows the plugin status lines', async () => {
    render(<ClaudeCodeSettings api={apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled: 'true' } }) as never} />)
    expect(await screen.findByTestId('claude-code-status')).toHaveTextContent('Kurulu ve etkin')
    const panel = screen.getByTestId('claude-code-settings')
    expect(panel).toHaveTextContent('2.1.227 (Claude Code)')
    expect(panel).toHaveTextContent('0.2.0')
    expect(panel).toHaveTextContent('Takipteki sohbetler')
    expect(panel).toHaveTextContent('12')
    expect(panel).toHaveTextContent('5 yok sayıldı')
  })

  it('labels the other plugin states', async () => {
    const states: [Partial2, string][] = [
      [{}, 'Kurulu değil'],
      [{ plugin: { installed: true, installed_version: '0.0.3', enabled: 'true', outdated: true } }, 'Güncelleme var'],
      [{ plugin: { installed: true, installed_version: '0.2.0', enabled: 'false' } }, 'Kapalı'],
      [{ plugin: { installed: true, installed_version: '0.2.0', enabled: 'missing' } }, 'Etkin değil'],
    ]
    for (const [patch, label] of states) {
      const { unmount } = render(<ClaudeCodeSettings api={apiWith(patch) as never} />)
      expect(await screen.findByTestId('claude-code-status')).toHaveTextContent(label)
      unmount()
    }
  })

  it('says there are no events yet instead of inventing a time when none was received', async () => {
    render(<ClaudeCodeSettings api={apiWith({ stats: { received: 0, last_event_at: undefined } }) as never} />)
    await screen.findByTestId('claude-code-status')
    expect(screen.getByTestId('claude-code-settings')).toHaveTextContent('henüz olay yok')
    expect(screen.getByTestId('claude-code-settings')).not.toHaveTextContent('önce')
  })

  it('offers nothing but a note when the claude command is missing', async () => {
    render(<ClaudeCodeSettings api={apiWith({ plugin: { cli_found: false, cli_version: undefined } }) as never} />)
    expect(await screen.findByTestId('claude-code-no-cli')).toHaveTextContent('claude komutu bulunamadı')
    expect(screen.queryByTestId('claude-code-install')).not.toBeInTheDocument()
    expect(screen.queryByTestId('claude-code-uninstall')).not.toBeInTheDocument()
    expect(screen.queryByTestId('claude-code-repair')).not.toBeInTheDocument()
  })

  it('lists the commands first and runs them only after the confirmation', async () => {
    const api = apiWith()
    render(<ClaudeCodeSettings api={api as never} />)
    fireEvent.click(await screen.findByTestId('claude-code-install'))
    const dialog = await screen.findByTestId('claude-code-actions')
    expect(dialog).toHaveTextContent('claude plugin marketplace add /home/me/.agentshell/claude-plugin')
    expect(dialog).toHaveTextContent('claude plugin install agentshell@agentshell-local --scope user')
    expect(dialog).toHaveTextContent('Eklenti klasörü yazılır')
    expect(api.installClaudeCodePlugin).toHaveBeenCalledTimes(1)
    expect(api.installClaudeCodePlugin).toHaveBeenLastCalledWith(false)

    fireEvent.click(screen.getByTestId('claude-code-actions-cancel'))
    expect(screen.queryByTestId('claude-code-actions')).not.toBeInTheDocument()
    expect(api.installClaudeCodePlugin).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByTestId('claude-code-install'))
    await screen.findByTestId('claude-code-actions')
    fireEvent.click(screen.getByTestId('claude-code-actions-confirm'))
    await vi.waitFor(() => expect(api.installClaudeCodePlugin).toHaveBeenLastCalledWith(true, false))
    expect(await screen.findByTestId('claude-code-result')).toHaveTextContent('Tamamlandı')
  })

  it('offers Etkinleştir only when the plugin is installed but not enabled, and lists the command first', async () => {
    const hidden: Partial2[] = [{}, { plugin: { installed: true, installed_version: '0.2.0', enabled: 'true' } }, { plugin: { cli_found: false } }]
    for (const patch of hidden) {
      const { unmount } = render(<ClaudeCodeSettings api={apiWith(patch) as never} />)
      await screen.findByTestId('claude-code-status')
      expect(screen.queryByTestId('claude-code-enable')).not.toBeInTheDocument()
      unmount()
    }
    for (const enabled of ['missing', 'false'] as const) {
      const api = apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled } })
      const { unmount } = render(<ClaudeCodeSettings api={api as never} />)
      fireEvent.click(await screen.findByTestId('claude-code-enable'))
      expect(await screen.findByTestId('claude-code-actions')).toHaveTextContent('claude plugin enable agentshell@agentshell-local --scope user')
      expect(screen.getByTestId('claude-code-actions-confirm')).toHaveTextContent('Etkinleştir')
      expect(api.enableClaudeCodePlugin).toHaveBeenCalledTimes(1)
      expect(api.enableClaudeCodePlugin).toHaveBeenLastCalledWith(false)
      fireEvent.click(screen.getByTestId('claude-code-actions-confirm'))
      await vi.waitFor(() => expect(api.enableClaudeCodePlugin).toHaveBeenLastCalledWith(true))
      unmount()
    }
  })

  it('offers the repair checkbox in the install dialog and sends its state with the confirmation', async () => {
    const api = apiWith({ repair: { enabled: false, recent: [] } })
    render(<ClaudeCodeSettings api={api as never} />)
    fireEvent.click(await screen.findByTestId('claude-code-install'))
    const box = await screen.findByTestId('claude-code-actions-repair')
    expect(box).not.toBeChecked()
    fireEvent.click(box)
    expect(box).toBeChecked()
    fireEvent.click(screen.getByTestId('claude-code-actions-confirm'))
    await vi.waitFor(() => expect(api.installClaudeCodePlugin).toHaveBeenLastCalledWith(true, true))
  })

  it('starts the install dialog checkbox from the current repair setting and omits it for uninstall and enable', async () => {
    const api = apiWith({ plugin: { installed: true, installed_version: '0.0.3', enabled: 'true', outdated: true }, repair: { enabled: true, recent: [] } })
    const { unmount } = render(<ClaudeCodeSettings api={api as never} />)
    fireEvent.click(await screen.findByTestId('claude-code-install'))
    expect(await screen.findByTestId('claude-code-actions-repair')).toBeChecked()
    unmount()
    const off = apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled: 'true' } })
    render(<ClaudeCodeSettings api={off as never} />)
    fireEvent.click(await screen.findByTestId('claude-code-uninstall'))
    await screen.findByTestId('claude-code-actions')
    expect(screen.queryByTestId('claude-code-actions-repair')).not.toBeInTheDocument()
  })

  it('reports an unreadable settings file and offers no enable button for it', async () => {
    render(<ClaudeCodeSettings api={apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled: 'unreadable' } }) as never} />)
    expect(await screen.findByTestId('claude-code-status')).toHaveTextContent('Ayar dosyası okunamıyor')
    expect(screen.queryByTestId('claude-code-enable')).not.toBeInTheDocument()
  })

  it('uninstalls through the same confirmation', async () => {
    const api = apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled: 'true' } })
    render(<ClaudeCodeSettings api={api as never} />)
    expect(await screen.findByTestId('claude-code-install')).toBeDisabled()
    fireEvent.click(screen.getByTestId('claude-code-uninstall'))
    expect(await screen.findByTestId('claude-code-actions')).toHaveTextContent('claude plugin uninstall')
    fireEvent.click(screen.getByTestId('claude-code-actions-confirm'))
    await vi.waitFor(() => expect(api.uninstallClaudeCodePlugin).toHaveBeenLastCalledWith(true))
  })

  it('toggles the repair setting and lists the recent repairs', async () => {
    const api = apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled: 'true' }, repair: { enabled: false, recent: [] } })
    render(<ClaudeCodeSettings api={api as never} />)
    const toggle = await screen.findByTestId('claude-code-repair')
    expect(toggle).not.toBeChecked()
    expect(screen.getByTestId('claude-code-repair-recent')).toHaveTextContent('Henüz onarım yapılmadı')
    api.setClaudeCodeRepair.mockResolvedValueOnce({ enabled: true, recent: [{ at: new Date().toISOString(), ok: true, message: 'Eklenti yeniden etkinleştirildi' }, { at: new Date().toISOString(), ok: false, message: 'Eklenti etkinleştirilemedi: exit 1' }] })
    fireEvent.click(toggle)
    await vi.waitFor(() => expect(api.setClaudeCodeRepair).toHaveBeenCalledWith(true))
    await vi.waitFor(() => expect(screen.getByTestId('claude-code-repair')).toBeChecked())
    const recent = screen.getByTestId('claude-code-repair-recent')
    expect(recent).toHaveTextContent('Eklenti yeniden etkinleştirildi')
    expect(recent).toHaveTextContent('Eklenti etkinleştirilemedi')
  })

  it('shows the old hooks removal only when old entries exist and confirms with the preview hash', async () => {
    const clean = apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled: 'true' } })
    const { unmount } = render(<ClaudeCodeSettings api={clean as never} />)
    await screen.findByTestId('claude-code-status')
    expect(screen.queryByTestId('claude-code-remove-old')).not.toBeInTheDocument()
    unmount()

    const api = apiWith({ plugin: { installed: true, installed_version: '0.2.0', enabled: 'true', old_hooks: true } })
    render(<ClaudeCodeSettings api={api as never} />)
    fireEvent.click(await screen.findByTestId('claude-code-remove-old'))
    expect(await screen.findByTestId('claude-code-diff')).toHaveTextContent('"Stop"')
    expect(api.removeOldClaudeCodeHooks).toHaveBeenLastCalledWith(true)
    fireEvent.click(screen.getByTestId('claude-code-diff-cancel'))
    expect(screen.queryByTestId('claude-code-diff')).not.toBeInTheDocument()
    expect(api.removeOldClaudeCodeHooks).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByTestId('claude-code-remove-old'))
    await screen.findByTestId('claude-code-diff')
    fireEvent.click(screen.getByTestId('claude-code-diff-confirm'))
    await vi.waitFor(() => expect(api.removeOldClaudeCodeHooks).toHaveBeenLastCalledWith(false, 'hash-from-preview'))
    expect(await screen.findByTestId('claude-code-backup')).toHaveTextContent('settings.json.bak')
  })
})
