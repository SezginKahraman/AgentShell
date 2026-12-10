import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StackGraphPage } from './stackGraphPage'
import type { GraphMemberView } from './stackGraphPage'
import type { SavedCommand, Stack } from './types'

afterEach(cleanup)

const command = (id: string, patch: Partial<SavedCommand> = {}) => ({ id, name: id, command: `run ${id}`, cwd: `/work/${id}`, kind: 'service', expected_ports: [{ port: 8081, name: 'HTTP API', protocol: 'http' }], ...patch }) as SavedCommand
const member = (id: string, depends_on: string[], patch: Partial<GraphMemberView> = {}): GraphMemberView => ({ id, name: id, state: 'stopped', depends_on, active: false, command: command(id), ...patch })
const stacks: Stack[] = [
  { id: 'ui', name: 'UI (tam)', members: [{ command_id: 'gw' }, { command_id: 'core' }, { command_id: 'funnel' }], depends_on_stacks: [{ stack_id: 'infra', wait_timeout_ms: 90000 }], running_count: 1, total_count: 3, environment: 'local' },
  { id: 'infra', name: 'Altyapı (docker)', members: [{ command_id: 'vault' }], running_count: 7, total_count: 9 },
  { id: 'debug', name: 'Debug', members: [{ command_id: 'gw' }, { command_id: 'core' }], running_count: 0, total_count: 2 },
]
const members = [member('gw', [], { state: 'running', active: true }), member('core', ['gw'], { wait_for: 'ready', wait_timeout_ms: 120000 }), member('funnel', ['core'])]

const renderPage = (patch: Partial<Parameters<typeof StackGraphPage>[0]> = {}) => {
  const handlers = { onBack: vi.fn(), onOpenGraph: vi.fn(), onOpenLauncher: vi.fn(), onStackAction: vi.fn(), onMemberAction: vi.fn(), onOrchestration: vi.fn() }
  render(<StackGraphPage stack={stacks[0]} stacks={stacks} members={members} busy={false} accepting nameOf={id => id} {...handlers} {...patch} />)
  return handlers
}

describe('StackGraphPage', () => {
  it('draws the header, the graph with its prerequisite node and the connected stacks', () => {
    renderPage()
    expect(screen.getByTestId('stack-graph-title')).toHaveTextContent('UI (tam)')
    expect(screen.getByTestId('stack-graph-count')).toHaveTextContent('1/3 running')
    expect(screen.getByTestId('stack-graph-node-stack-infra')).toHaveTextContent('Altyapı (docker)')
    expect(screen.getByTestId('stack-graph-label-gw-core')).toHaveTextContent('ready · 120s')
    const connected = screen.getByTestId('stack-graph-connected')
    expect(within(connected).getByTestId('stack-graph-connected-infra')).toHaveTextContent('Prerequisite · must run first')
    expect(within(connected).getByTestId('stack-graph-connected-infra')).toHaveTextContent('7/9')
    expect(within(connected).getByTestId('stack-graph-connected-debug')).toHaveTextContent('Shares gw, core')
  })

  it('shows the selected member with Waits for, Needed by, the wait condition and its existing actions', () => {
    const handlers = renderPage()
    expect(screen.getByTestId('stack-graph-panel-empty')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('stack-graph-node-core'))
    expect(screen.getByTestId('stack-graph-selected')).toHaveTextContent('core')
    expect(screen.getByTestId('stack-graph-waits')).toHaveTextContent('gw')
    expect(screen.getByTestId('stack-graph-needed')).toHaveTextContent('funnel')
    expect(screen.getByTestId('stack-graph-wait')).toHaveTextContent('ready · 120s')
    expect(screen.getByTestId('stack-graph-panel')).toHaveTextContent(':8081')
    expect(screen.getByTestId('stack-graph-panel')).toHaveTextContent('/work/core')
    fireEvent.click(screen.getByTestId('stack-graph-start'))
    expect(handlers.onMemberAction).toHaveBeenCalledWith(expect.objectContaining({ id: 'core' }), 'start')
    fireEvent.click(screen.getByTestId('stack-graph-logs'))
    expect(handlers.onOpenLauncher).toHaveBeenCalledWith('core')
    fireEvent.click(screen.getByTestId('stack-graph-launcher'))
    expect(handlers.onOpenLauncher).toHaveBeenCalledTimes(2)
    // Komşuya tıklamak onu seçer; yeniden tıklamak seçimi kaldırır.
    fireEvent.click(within(screen.getByTestId('stack-graph-waits')).getByRole('button', { name: 'gw' }))
    expect(screen.getByTestId('stack-graph-selected')).toHaveTextContent('gw')
    expect(screen.getByTestId('stack-graph-stop')).toBeInTheDocument()
    expect(screen.queryByTestId('stack-graph-start')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('stack-graph-restart'))
    expect(handlers.onMemberAction).toHaveBeenLastCalledWith(expect.objectContaining({ id: 'gw' }), 'restart')
    fireEvent.click(screen.getByTestId('stack-graph-node-gw'))
    expect(screen.getByTestId('stack-graph-panel-empty')).toBeInTheDocument()
  })

  it('opens another stack from its prerequisite node or the connected list, starts the stack and opens Orchestration instead of editing edges', () => {
    const handlers = renderPage()
    fireEvent.click(screen.getByTestId('stack-graph-node-stack-infra'))
    expect(handlers.onOpenGraph).toHaveBeenCalledWith('infra')
    fireEvent.click(screen.getByTestId('stack-graph-connected-debug'))
    expect(handlers.onOpenGraph).toHaveBeenLastCalledWith('debug')
    fireEvent.click(screen.getByTestId('stack-graph-orchestration'))
    expect(handlers.onOrchestration).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByTestId('stack-graph-start-all'))
    expect(handlers.onStackAction).toHaveBeenCalledWith('start')
    fireEvent.click(screen.getByTestId('stack-graph-back'))
    expect(handlers.onBack).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Save graph')).not.toBeInTheDocument()
  })

  it('warns about a dependency cycle and says so when no other stack is connected', () => {
    renderPage({ stack: { ...stacks[0], depends_on_stacks: [] }, stacks: [stacks[0]], members: [member('a', ['b']), member('b', ['a'])] })
    expect(screen.getByTestId('stack-graph-warning')).toHaveTextContent('Dairesel bağımlılık')
    expect(screen.getByTestId('stack-graph-connected-empty')).toBeInTheDocument()
  })
})
