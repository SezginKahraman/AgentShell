import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DemoApi } from './api/demo'
import { DetailDrawer, HistoryTable, RecentRunsList, RunCard } from './App'
import { CONNECTOR_MANAGED_TEXT, ConnectorPageContext, isConnectorRun } from './connectorRun'
import type { Run } from './types'

afterEach(cleanup)

const base: Run = { id: 'run-x', label: 'x', command: 'npx -y srv', cwd: '/tmp', status: 'running', started_at: new Date().toISOString() }
const connectorRun: Run = { ...base, id: 'run-conn', kind: 'connector', command: 'npx -y srv@1.0.0', status: 'running' }
const finished: Run = { ...connectorRun, id: 'run-conn-done', status: 'completed', ended_at: new Date().toISOString() }
const normal: Run = { ...base, id: 'run-normal', kind: 'service', status: 'completed', ended_at: new Date().toISOString() }

describe('connector Runs are managed from the connector page', () => {
  it('recognises only connector Runs', () => {
    expect(isConnectorRun(connectorRun)).toBe(true)
    expect(isConnectorRun(normal)).toBe(false)
    expect(isConnectorRun({})).toBe(false)
  })

  it('Active Runs hide Restart for a connector Run, show the text with a link to the connector page and keep Stop; normal Runs keep Restart', () => {
    const open = vi.fn()
    render(<ConnectorPageContext.Provider value={open}><RunCard run={connectorRun} select={() => {}} act={() => {}} busy={false} /><RunCard run={normal} select={() => {}} act={() => {}} busy={false} /></ConnectorPageContext.Provider>)
    expect(screen.queryByTestId('restart-run-run-conn')).toBeNull()
    expect(screen.getByTestId('stop-run-run-conn')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('run-connector-managed-run-conn'))
    expect(open).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('run-connector-managed-run-conn')).toHaveTextContent(CONNECTOR_MANAGED_TEXT)
    expect(screen.getByTestId('restart-run-run-normal')).toBeInTheDocument()
  })

  it('History and recent lists hide Run again and Save launcher for a connector Run', () => {
    const open = vi.fn()
    render(<ConnectorPageContext.Provider value={open}>
      <HistoryTable runs={[finished, normal]} onSelect={() => {}} onRunAgain={() => {}} onPromote={() => {}} full />
      <RecentRunsList runs={[finished, normal]} onSelect={() => {}} onRunAgain={() => {}} onPromote={() => {}} />
    </ConnectorPageContext.Provider>)
    for (const id of ['history-rerun-run-conn-done', 'history-promote-run-conn-done', 'recent-rerun-run-conn-done']) expect(screen.queryByTestId(id)).toBeNull()
    for (const id of ['history-rerun-run-normal', 'recent-rerun-run-normal']) expect(screen.getByTestId(id)).toBeInTheDocument()
    expect(screen.getAllByTestId('history-promote-run-normal')).toHaveLength(2) // iki listede de
    fireEvent.click(screen.getByTestId('history-connector-managed-run-conn-done'))
    expect(open).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('recent-connector-managed-run-conn-done')).toHaveTextContent(CONNECTOR_MANAGED_TEXT)
  })

  it('the Run page (drawer) hides Restart for a connector Run and shows the link', () => {
    const props = { tab: 'Overview' as const, setTab: () => {}, close: () => {}, checks: [], commands: [], api: new DemoApi(), action: () => {}, runCheck: () => {}, busy: false, globalBusy: '', accepting: true, refresh: async () => {} }
    const { rerender } = render(<DetailDrawer run={connectorRun} {...props} />)
    expect(screen.queryByTestId('drawer-restart')).toBeNull()
    expect(screen.getByTestId('drawer-connector-managed')).toHaveTextContent(CONNECTOR_MANAGED_TEXT)
    expect(screen.getByTestId('drawer-stop')).toBeInTheDocument()
    rerender(<DetailDrawer run={normal} {...props} />)
    expect(screen.getByTestId('drawer-restart')).toBeInTheDocument()
  })
})
