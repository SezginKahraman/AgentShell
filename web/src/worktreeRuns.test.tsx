import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AgentShellApi } from './api/client'
import { DemoApi } from './api/demo'
import { CommandCard, DetailDrawer, HistoryTable, RecentRunsList, RunCard } from './App'
import type { Run, SavedCommand, WorktreeInfo } from './types'
import { mainRuns, usesLauncherForm, WorktreeRunRows, WorktreeStartDialog } from './worktreeRuns'

afterEach(cleanup)

const searchCore: SavedCommand = {
  id: 'cmd-search', name: 'search-core', command: 'go run .', cwd: '/p/search', kind: 'service', status: 'stopped',
  worktree: { ports: [{ port: 8081, env: 'HTTP_PORT' }], upstreams: [{ command_id: 'cmd-gw', port: 2222, env: 'GATEWAY_ADDRESS', format: 'localhost:{port}' }] },
}
const gateway: SavedCommand = { id: 'cmd-gw', name: 'gateway', command: 'go run ./gw', cwd: '/p/gw', kind: 'service', status: 'running' }
const commands = [searchCore, gateway]

const treeRun: Run = {
  id: 'run-tree', label: 'search-core · feature/trivago', command: 'go run .', cwd: '/wt/trivago', status: 'running', command_definition_id: 'cmd-search',
  worktree: { path: '/wt/trivago', branch: 'feature/trivago', ports: [{ base: 8081, port: 8181 }], upstreams: [{ command_id: 'cmd-gw', shared: true, port: 2222 }] },
}
const gatewayRun: Run = {
  id: 'run-gw', label: 'gateway · feature/gw', command: 'go run ./gw', cwd: '/wt/gw', status: 'running', command_definition_id: 'cmd-gw',
  worktree: { path: '/wt/gw', branch: 'feature/gw', ports: [{ base: 2222, port: 2322 }] },
}
const mainRun: Run = { id: 'run-main', label: 'search-core', command: 'go run .', cwd: '/p/search', status: 'running', command_definition_id: 'cmd-search' }
const chosen: Run = { ...treeRun, worktree: { ...treeRun.worktree!, upstreams: [{ command_id: 'cmd-gw', shared: false, run_id: 'run-old', port: 2322 }] } }

const rows = (runs: Run[], props: Partial<Parameters<typeof WorktreeRunRows>[0]> = {}) =>
  <WorktreeRunRows command={searchCore} runs={runs} commands={commands} onStop={() => {}} onRestart={() => {}} busy="" {...props} />

const card = (command: SavedCommand, worktrees: Parameters<typeof CommandCard>[0]['worktrees'], action = vi.fn(), open = vi.fn()) =>
  <CommandCard command={command} action={action} favorite={() => {}} open={open} busy={false} accepting worktrees={worktrees} />

const actions = (runs: Run[] = []) => ({ runs, commands, busy: '', stop: vi.fn(), restart: vi.fn(), start: vi.fn() })

describe('launcher card', () => {
  it('offers a worktree start only when the launcher has a worktree block', () => {
    const worktrees = actions()
    const open = vi.fn()
    const { rerender } = render(card(searchCore, worktrees, vi.fn(), open))
    fireEvent.click(screen.getByRole('button', { name: 'Worktree\'den başlat' }))
    expect(worktrees.start).toHaveBeenCalledWith(searchCore)
    expect(open).not.toHaveBeenCalled()
    rerender(card(gateway, worktrees))
    expect(screen.queryByRole('button', { name: 'Worktree\'den başlat' })).toBeNull()
  })

  it('shows an active worktree run whose buttons act on that run, not on the launcher', () => {
    const worktrees = actions([mainRun, treeRun, { ...treeRun, id: 'run-ended', status: 'stopped' }])
    const action = vi.fn()
    const open = vi.fn()
    render(card(searchCore, worktrees, action, open))
    const row = screen.getByTestId('worktree-run-run-tree')
    expect(row).toHaveTextContent('feature/trivago')
    expect(row).toHaveTextContent(':8181')
    fireEvent.click(within(row).getByRole('button', { name: 'Durdur: feature/trivago' }))
    fireEvent.click(within(row).getByRole('button', { name: 'Yeniden başlat: feature/trivago' }))
    expect(worktrees.stop).toHaveBeenCalledWith(treeRun)
    expect(worktrees.restart).toHaveBeenCalledWith(treeRun)
    expect(action).not.toHaveBeenCalled()
    expect(open).not.toHaveBeenCalled()
    expect(screen.queryByTestId('worktree-run-run-main')).toBeNull()
    expect(screen.queryByTestId('worktree-run-run-ended')).toBeNull()
  })

  it('disables the row buttons of the busy run, and restart while the runtime is stopping', () => {
    const { rerender } = render(rows([treeRun], { busy: 'run-tree' }))
    expect(screen.getByRole('button', { name: 'Durdur: feature/trivago' })).toBeDisabled()
    rerender(rows([treeRun], { accepting: false }))
    expect(screen.getByRole('button', { name: 'Durdur: feature/trivago' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Yeniden başlat: feature/trivago' })).toBeDisabled()
  })
})

describe('upstream rows', () => {
  it('name the shared service, the serving worktree branch, or that it is down', () => {
    const { rerender } = render(rows([treeRun]))
    expect(screen.getByText('gateway: ortak (:2222)')).toBeInTheDocument()
    // Upstream yeniden başlatılınca Run kimliği değişir; aynı portu sunan etkin çalışma yeter.
    rerender(rows([chosen, gatewayRun]))
    expect(screen.getByText('gateway: feature/gw (:2322)')).toBeInTheDocument()
    rerender(rows([chosen, { ...gatewayRun, status: 'stopped' }]))
    expect(screen.getByText('gateway: kapalı')).toBeInTheDocument()
  })
})

const worktreeList: WorktreeInfo[] = [
  { path: '/p/search', branch: 'master', main: true },
  { path: '/wt/trivago', branch: 'feature/trivago', main: false, run: treeRun },
  { path: '/wt/compass', branch: 'feature/compass', main: false },
]
const started: Run = { ...treeRun, id: 'run-new', worktree: { path: '/wt/compass', branch: 'feature/compass', ports: [{ base: 8081, port: 8281 }], upstreams: [{ command_id: 'cmd-gw', shared: false, run_id: 'run-gw', port: 2322 }] } }

function dialog(options: { command?: SavedCommand; runs?: Run[]; start?: AgentShellApi['startCommandFromWorktree'] } = {}) {
  const api = { listWorktrees: vi.fn().mockResolvedValue(worktreeList), startCommandFromWorktree: options.start ?? vi.fn().mockResolvedValue(started) }
  const close = vi.fn()
  const onStarted = vi.fn()
  const failed = vi.fn()
  const element = (runs: Run[]) => <WorktreeStartDialog command={options.command ?? searchCore} commands={commands} runs={runs} api={api} close={close} started={onStarted} failed={failed} />
  const view = render(element(options.runs ?? [treeRun, gatewayRun]))
  return { api, close, onStarted, failed, update: (runs: Run[]) => view.rerender(element(runs)), unmount: view.unmount }
}
const submit = () => screen.getByRole('button', { name: 'Başlat' })
const choose = async (branch: string) => fireEvent.click(await screen.findByRole('radio', { name: new RegExp(branch) }))

describe('start dialog', () => {
  it('lists worktrees by branch, disables a running one, offers upstream runs and warns about shared state', async () => {
    dialog()
    expect(await screen.findByRole('radio', { name: /master/ })).toBeEnabled()
    expect(screen.getByRole('radio', { name: /feature\/trivago/ })).toBeDisabled()
    expect(screen.getByRole('radio', { name: /feature\/compass/ })).toBeEnabled()
    const upstream = screen.getByRole('combobox', { name: 'gateway' })
    expect(within(upstream).getAllByRole('option').map(option => option.textContent)).toEqual(['Ortak servis (:2222)', 'feature/gw (:2322)'])
    expect(screen.getByRole('dialog')).toHaveTextContent('Veritabanı, Redis indeksi ve kuyruklar ana servisle ortaktır.')
    expect(submit()).toBeDisabled()
  })

  it('offers no upstream choice when no worktree run can serve it', async () => {
    dialog({ runs: [treeRun] })
    await screen.findByRole('radio', { name: /master/ })
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  it('starts with the chosen upstream, shows the new address and reports the run', async () => {
    const { api, onStarted, close } = dialog()
    await choose('feature/compass')
    fireEvent.change(screen.getByRole('combobox', { name: 'gateway' }), { target: { value: 'run-gw' } })
    await act(async () => { fireEvent.click(submit()) })
    expect(api.startCommandFromWorktree).toHaveBeenCalledWith('cmd-search', { worktree: '/wt/compass', upstreams: { 'cmd-gw': 'run-gw' } })
    expect(onStarted).toHaveBeenCalledWith(started)
    expect(screen.getByRole('status')).toHaveTextContent('localhost:8281')
    expect(screen.getByRole('status')).toHaveTextContent('feature/compass')
    expect(screen.queryByRole('button', { name: 'Başlat' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Kapat' }))
    expect(close).toHaveBeenCalled()
  })

  it('shows progress while the request runs and cannot be submitted twice', async () => {
    let finish: (run: Run) => void = () => {}
    const start = vi.fn(() => new Promise<Run>(resolve => { finish = resolve }))
    dialog({ start })
    await choose('feature/compass')
    const form = screen.getByRole('dialog')
    act(() => { fireEvent.submit(form); fireEvent.submit(form) })
    expect(start).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('button', { name: 'Başlatılıyor…' })).toBeDisabled()
    expect(screen.getByRole('status')).toHaveTextContent('ön denetim bir dakika sürebilir')
    await act(async () => { finish(started) })
    expect(screen.getByRole('status')).toHaveTextContent('localhost:8281')
  })

  it('shows the server refusal and lets the user try again', async () => {
    const start = vi.fn().mockRejectedValueOnce(new Error('worktree başlatılamadı: 6161 portu dinlenmiyor; önce ana servisi başlat')).mockResolvedValue(started)
    const { onStarted } = dialog({ start })
    await choose('master')
    await act(async () => { fireEvent.click(submit()) })
    expect(screen.getByRole('alert')).toHaveTextContent('önce ana servisi başlat')
    expect(onStarted).not.toHaveBeenCalled()
    await act(async () => { fireEvent.click(submit()) })
    expect(start).toHaveBeenCalledTimes(2)
  })

  const parameterized: SavedCommand = {
    ...searchCore, parameters: [
      { key: 'token', label: 'Token', type: 'secret', required: true, binding: 'env', env_var: 'TOKEN' },
      { key: 'level', label: 'Level', type: 'text', default: 'info', binding: 'env', env_var: 'LOG_LEVEL' },
      { key: 'trace', label: 'Trace', type: 'boolean', binding: 'env', env_var: 'TRACE' },
      { key: 'note', label: 'Note', type: 'text', binding: 'env', env_var: 'NOTE' },
    ],
  }

  it('sends only the parameters the user touched', async () => {
    const { api } = dialog({ command: parameterized })
    await choose('feature/compass')
    await act(async () => { fireEvent.click(submit()) })
    expect(screen.getByRole('alert')).toHaveTextContent('Token gerekli')
    expect(api.startCommandFromWorktree).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText(/Token/), { target: { value: 'gizli' } })
    // Yazılıp silinen alan gönderilmez: boş dize worktree env'ini ezerdi.
    fireEvent.change(screen.getByLabelText(/Note/), { target: { value: 'x' } })
    fireEvent.change(screen.getByLabelText(/Note/), { target: { value: '' } })
    expect(screen.getByLabelText(/Level/)).toHaveValue('info')
    await act(async () => { fireEvent.click(submit()) })
    expect(api.startCommandFromWorktree).toHaveBeenCalledWith('cmd-search', { worktree: '/wt/compass', parameters: { token: 'gizli' } })
  })

  it('shows why the list could not be read', async () => {
    const api = { listWorktrees: vi.fn().mockRejectedValue(new Error('worktree başlatılamadı: git deposu değil')), startCommandFromWorktree: vi.fn() }
    render(<WorktreeStartDialog command={searchCore} commands={commands} runs={[]} api={api} close={() => {}} started={() => {}} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('git deposu değil')
    expect(submit()).toBeDisabled()
  })
})

describe('start dialog choices that change underneath', () => {
  const upstream = () => screen.getByRole('combobox', { name: 'gateway' })
  const pick = async () => {
    const view = dialog()
    await choose('feature/compass')
    fireEvent.change(upstream(), { target: { value: 'run-gw' } })
    return view
  }

  it('does not fall back to the shared service when the chosen upstream stops', async () => {
    const { api, update } = await pick()
    update([treeRun, { ...gatewayRun, status: 'stopped' }])
    expect(screen.getByRole('alert')).toHaveTextContent('Seçilen gateway çalışması durdu; yeniden seçin.')
    expect(submit()).toBeDisabled()
    await act(async () => { fireEvent.submit(screen.getByRole('dialog')) })
    expect(api.startCommandFromWorktree).not.toHaveBeenCalled()
    fireEvent.change(upstream(), { target: { value: '' } })
    expect(screen.queryByRole('alert')).toBeNull()
    await act(async () => { fireEvent.click(submit()) })
    expect(api.startCommandFromWorktree).toHaveBeenCalledWith('cmd-search', { worktree: '/wt/compass' })
  })

  it('keeps the choice when the upstream worktree is restarted under a new run id', async () => {
    const { api, update } = await pick()
    update([treeRun, { ...gatewayRun, status: 'stopped' }, { ...gatewayRun, id: 'run-gw-2' }])
    expect(upstream()).toHaveValue('run-gw-2')
    await act(async () => { fireEvent.click(submit()) })
    expect(api.startCommandFromWorktree).toHaveBeenCalledWith('cmd-search', { worktree: '/wt/compass', upstreams: { 'cmd-gw': 'run-gw-2' } })
  })

  it('sends a required boolean that has no default, like the parameter dialog', async () => {
    const command: SavedCommand = {
      ...searchCore, parameters: [
        { key: 'strict', label: 'Strict', type: 'boolean', required: true, binding: 'env', env_var: 'STRICT' },
        { key: 'cached', label: 'Cached', type: 'boolean', required: true, default: 'true', binding: 'env', env_var: 'CACHED' },
        { key: 'trace', label: 'Trace', type: 'boolean', binding: 'env', env_var: 'TRACE' },
      ],
    }
    const { api } = dialog({ command })
    await choose('feature/compass')
    expect(screen.getByLabelText(/Strict/)).not.toBeChecked()
    await act(async () => { fireEvent.click(submit()) })
    expect(api.startCommandFromWorktree).toHaveBeenCalledWith('cmd-search', { worktree: '/wt/compass', parameters: { strict: 'false' } })
  })

  it('hands a refusal that arrives after closing to the app', async () => {
    let refuse: (cause: Error) => void = () => {}
    const start = vi.fn(() => new Promise<Run>((_, reject) => { refuse = reject }))
    const { failed, unmount } = dialog({ start })
    await choose('feature/compass')
    act(() => { fireEvent.click(submit()) })
    unmount()
    await act(async () => { refuse(new Error('worktree başlatılamadı: precheck başarısız')) })
    expect(failed).toHaveBeenCalledWith('search-core: worktree başlatılamadı: precheck başarısız')
  })

  it('keeps a refusal in the dialog while it is open', async () => {
    const start = vi.fn().mockRejectedValue(new Error('worktree başlatılamadı'))
    const { failed } = dialog({ start })
    await choose('feature/compass')
    await act(async () => { fireEvent.click(submit()) })
    expect(screen.getByRole('alert')).toHaveTextContent('worktree başlatılamadı')
    expect(failed).not.toHaveBeenCalled()
  })
})

describe('a worktree run that AgentShell stopped', () => {
  const props = { tab: 'Overview' as const, setTab: () => {}, close: () => {}, checks: [], commands: [], api: new DemoApi(), action: () => {}, runCheck: () => {}, busy: false, globalBusy: '', accepting: true, refresh: async () => {} }

  it('says why in the run detail', () => {
    const stopped: Run = { ...treeRun, status: 'stopped', stop_reason: 'worktree süreci sabit 6161 portunu aldı' }
    const { rerender } = render(<DetailDrawer run={stopped} {...props} />)
    expect(screen.getByTestId('run-detail-drawer')).toHaveTextContent('worktree süreci sabit 6161 portunu aldı')
    // Kullanıcının kendi durdurması sebep olarak gösterilmez.
    rerender(<DetailDrawer run={{ ...stopped, stop_reason: 'requested' }} {...props} />)
    expect(screen.queryByText('Durma sebebi')).toBeNull()
  })
})

describe('worktree runs elsewhere in the dashboard', () => {
  it('are recognisable by branch in the run lists', () => {
    const done: Run = { ...treeRun, id: 'run-done', status: 'completed', ended_at: new Date().toISOString() }
    render(<><RunCard run={treeRun} select={() => {}} act={() => {}} busy={false} /><HistoryTable runs={[done]} onSelect={() => {}} full /><RecentRunsList runs={[done]} onSelect={() => {}} /></>)
    expect(screen.getByTestId('run-card-run-tree')).toHaveTextContent('search-core')
    expect(screen.getAllByTitle('worktree: /wt/trivago').map(badge => badge.textContent)).toEqual(['feature/trivago', 'feature/trivago', 'feature/trivago'])
  })

  it('are never picked as the main run, and restart by run id even for a parameterized launcher', () => {
    const withParameters: SavedCommand = { ...searchCore, parameters: [{ key: 'token', label: 'Token', type: 'text', binding: 'env', env_var: 'TOKEN' }] }
    expect(mainRuns([treeRun, mainRun])).toEqual([mainRun])
    expect(usesLauncherForm(mainRun, withParameters)).toBe(true)
    expect(usesLauncherForm(treeRun, withParameters)).toBe(false)
    expect(usesLauncherForm(mainRun, searchCore)).toBe(false)
    expect(usesLauncherForm(mainRun, undefined)).toBe(false)
  })
})
