import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AgentsPage } from './agentsPage'
import type { AgentShellApi } from './api/client'
import { DemoApi } from './api/demo'
import { HttpApi } from './api/client'
import { resolveApi } from './api'
import { ApprovalCard, ConnectorSections } from './marketplaceConnectors'
import { InstanceView } from './marketplaceInstalled'
import { approvalPath, countdownLabel, mergeCalls, parseCallSummary, parseMarketplaceRest, secondsLeft } from './marketplaceKit'
import type { Connector, ConnectorApproval, ConnectorCall, ConnectorTool, PendingApproval } from './types'

afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.useRealTimers(); delete (window as unknown as { __agentshellDemo?: unknown }).__agentshellDemo })

const sleep = (ms: number) => act(async () => { await new Promise(resolve => setTimeout(resolve, ms)) })

const connector = (patch: Partial<Connector> = {}): Connector => ({
  alias: 'issues', instance_id: 'pk_1', capability_id: 'issues', transport: 'stdio', status: 'ready', exposure: 'on_demand', tool_count: 3, created_at: '2026-12-11T10:00:00Z',
  package: 'acme/issue-tracker', instance_short_id: 'ab12cd', write_approval: true, has_writes: true, ...patch,
})
const tools: ConnectorTool[] = [
  { name: 'issues__search_issues', alias: 'issues', tool: 'search_issues', description: 'Sorguya uyan kayıtları arar.', writes: false, exposure: 'on_demand', status: 'ready' },
  { name: 'issues__get_issue', alias: 'issues', tool: 'get_issue', description: 'Tek kaydı verir.', writes: false, exposure: 'on_demand', status: 'ready' },
  { name: 'issues__create_issue', alias: 'issues', tool: 'create_issue', description: 'Yeni issue açar.', writes: true, exposure: 'on_demand', status: 'ready' },
]
const summary = (args: unknown, hidden = 0, truncated = 0) => JSON.stringify({ args, arg_bytes: 40, hidden_fields: hidden, truncated_strings: truncated })
const call = (id: number, patch: Partial<ConnectorCall> = {}): ConnectorCall => ({ id, at: `2026-12-11T10:00:${String(id).padStart(2, '0')}Z`, alias: 'issues', tool: 'issues__search_issues', caller: 'ajan:Claude Code', duration_ms: 20 + id, status: 'ok', is_error: false, args: summary({ q: `kayıt ${id}` }), ...patch })
const approval = (patch: Partial<ConnectorApproval> = {}): ConnectorApproval => ({
  id: 'ca_1', alias: 'issues', tool: 'issues__create_issue', caller: 'ajan:Claude Code', args: summary({ title: 'x' }), args_digest: 'list-digest', status: 'pending',
  created_at: new Date().toISOString(), expires_at: new Date(Date.now() + 120_000).toISOString(), ...patch,
})

// fakeApi sabit verili, çağrıları izlenen bir API'dir; olaylar emit ile tetiklenir.
function fakeApi(over: Partial<Record<keyof AgentShellApi, unknown>> = {}) {
  const handlers = new Set<(event?: string) => void>()
  const api = {
    connectors: vi.fn().mockResolvedValue([connector()]),
    connectorTools: vi.fn().mockResolvedValue({ tools, truncated: false }),
    connectorCalls: vi.fn().mockResolvedValue({ calls: [call(2), call(1)], next_before: 0 }),
    connectorEnable: vi.fn().mockResolvedValue(undefined),
    connectorSettings: vi.fn().mockResolvedValue(undefined),
    connectorApprovals: vi.fn().mockResolvedValue([]),
    connectorApproval: vi.fn().mockResolvedValue({ approval: approval({ args_digest: 'view-digest' }), full_args: { title: 'Açılış hatası', labels: ['bug'] } }),
    connectorApprove: vi.fn().mockResolvedValue({ ...approval(), status: 'approved' }),
    connectorDeny: vi.fn().mockResolvedValue({ ...approval(), status: 'denied' }),
    subscribe: vi.fn((handler: (event?: string) => void) => { handlers.add(handler); return () => handlers.delete(handler) }),
    ...over,
  }
  const emit = (event?: string) => act(async () => { handlers.forEach(handler => handler(event)) })
  return { api: api as unknown as AgentShellApi, mocks: api as unknown as Record<string, ReturnType<typeof vi.fn>>, emit }
}

describe('connector helpers', () => {
  it('reads the scrubbed summary with its counters and survives a clipped or broken summary', () => {
    expect(parseCallSummary(summary({ title: 'a', api_token: '••• (hassas alan)' }, 1, 2))).toEqual({ text: '{"title":"a","api_token":"••• (hassas alan)"}', hidden: 1, truncatedStrings: 2, clipped: false })
    expect(parseCallSummary(summary({}))).toMatchObject({ text: '', hidden: 0 })
    expect(parseCallSummary(JSON.stringify({ truncated: true, preview: '{"a":"b', arg_bytes: 90000, hidden_fields: 3 }))).toEqual({ text: '{"a":"b', hidden: 3, truncatedStrings: 0, clipped: true })
    expect(parseCallSummary('düz metin').text).toBe('düz metin')
    expect(parseCallSummary(undefined)).toEqual({ text: '', hidden: 0, truncatedStrings: 0, clipped: false })
  })

  it('counts the seconds left, never below zero, and writes them as m:ss', () => {
    const now = Date.parse('2026-12-11T10:00:00Z')
    expect(secondsLeft('2026-12-11T10:01:42Z', now)).toBe(102)
    expect(secondsLeft('2026-12-11T09:59:00Z', now)).toBe(0)
    expect(secondsLeft('bozuk', now)).toBe(0)
    expect(countdownLabel(102)).toBe('1:42')
    expect(countdownLabel(5)).toBe('0:05')
  })

  it('merges a fresh first page into the list without duplicates, newest first', () => {
    expect(mergeCalls([call(2), call(1)], [call(3), call(2, { status: 'error' })]).map(item => [item.id, item.status])).toEqual([[3, 'ok'], [2, 'error'], [1, 'ok']])
  })

  it('routes an instance path with an approval card', () => {
    expect(parseMarketplaceRest(approvalPath('pk_1', 'ca_2'))).toEqual({ view: 'instance', id: 'pk_1', approval: 'ca_2' })
    expect(parseMarketplaceRest('installed/pk_1')).toEqual({ view: 'instance', id: 'pk_1' })
  })
})

describe('connector sections on the instance page', () => {
  it('renders the header, the tool list with the writes badge and the settings from the fixtures', async () => {
    const { api } = fakeApi()
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    expect(await screen.findByTestId('connector-issues')).toBeInTheDocument()
    expect(screen.getByTestId('connector-package')).toHaveTextContent('acme/issue-tracker')
    expect(screen.getByTestId('connector-alias')).toHaveTextContent('issues')
    expect(screen.getByTestId('connector-transport')).toHaveTextContent('stdio')
    expect(screen.getByTestId('connector-status')).toHaveTextContent('Hazır')
    expect(screen.queryByTestId('connector-enable')).toBeNull()
    expect(await screen.findByTestId('tool-issues__create_issue')).toHaveAttribute('data-writes', 'true')
    expect(screen.getByTestId('tool-writes-issues__create_issue')).toHaveTextContent('Yazar')
    expect(screen.getByTestId('tool-issues__get_issue')).toHaveAttribute('data-writes', 'false')
    expect(screen.queryByTestId('tool-writes-issues__get_issue')).toBeNull()
    expect(screen.getByTestId('connector-exposure')).toHaveTextContent('İsteğe bağlı')
    expect(screen.getByTestId('connector-write-approval')).toBeChecked()
  })

  it('renders nothing for an instance without a connector', async () => {
    const { api } = fakeApi({ connectors: vi.fn().mockResolvedValue([connector({ instance_id: 'baska' })]) })
    const { container } = render(<ConnectorSections api={api} instanceID="pk_1" />)
    await waitFor(() => expect(api.connectors).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('shows the recorded note for dropped or truncated tools while ready, and the reason plus the enable button while disabled', async () => {
    const ready = fakeApi({ connectors: vi.fn().mockResolvedValue([connector({ reason: '2 araç izin listesi dışında bırakıldı' })]) })
    const first = render(<ConnectorSections api={ready.api} instanceID="pk_1" />)
    expect(await screen.findByTestId('connector-note')).toHaveTextContent('2 araç izin listesi dışında bırakıldı')
    expect(screen.queryByTestId('connector-reason')).toBeNull()
    first.unmount()

    const disabled = fakeApi({ connectors: vi.fn().mockResolvedValueOnce([connector({ status: 'disabled', reason: 'art arda çöktü: süreç kapandı' })]).mockResolvedValue([connector()]) })
    render(<ConnectorSections api={disabled.api} instanceID="pk_1" />)
    expect(await screen.findByTestId('connector-reason')).toHaveTextContent('art arda çöktü')
    expect(screen.queryByTestId('connector-note')).toBeNull()
    fireEvent.click(screen.getByTestId('connector-enable'))
    await waitFor(() => expect(disabled.api.connectorEnable).toHaveBeenCalledWith('issues'))
    await waitFor(() => expect(screen.queryByTestId('connector-enable')).toBeNull())
  })

  it('searches the tools with the typed text', async () => {
    const { api, mocks } = fakeApi()
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    await screen.findByTestId('tool-issues__get_issue')
    mocks.connectorTools.mockResolvedValue({ tools: [tools[2]], truncated: false })
    fireEvent.change(screen.getByTestId('connector-tools-search'), { target: { value: 'create' } })
    await waitFor(() => expect(api.connectorTools).toHaveBeenLastCalledWith('issues', 'create'))
    await waitFor(() => expect(screen.queryByTestId('tool-issues__get_issue')).toBeNull())
    expect(screen.getByTestId('tool-issues__create_issue')).toBeInTheDocument()
  })

  it('writes the write-approval switch only when the connector has writes and sends the new value', async () => {
    const { api } = fakeApi()
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    fireEvent.click(await screen.findByTestId('connector-write-approval'))
    await waitFor(() => expect(api.connectorSettings).toHaveBeenCalledWith('issues', { write_approval: false }))
    cleanup()
    const readOnly = fakeApi({ connectors: vi.fn().mockResolvedValue([connector({ has_writes: false })]) })
    render(<ConnectorSections api={readOnly.api} instanceID="pk_1" />)
    expect(await screen.findByTestId('connector-no-writes')).toBeInTheDocument()
    expect(screen.queryByTestId('connector-write-approval')).toBeNull()
  })

  it('lists calls newest first with the scrubbed summary and counters, and never renders result content', async () => {
    const rows = [call(3, { args: summary({ title: 'a', api_token: '••• (hassas alan)' }, 1, 2), status: 'denied', is_error: true }), call(2, { ...({ result: 'GİZLİ-SONUÇ-METNİ', content: [{ text: 'GİZLİ-SONUÇ-METNİ' }] } as object) }), call(1)]
    const { api } = fakeApi({ connectorCalls: vi.fn().mockResolvedValue({ calls: rows, next_before: 0 }) })
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    const table = await screen.findByTestId('connector-calls-table')
    const ids = within(table).getAllByTestId(/^call-row-/).map(row => row.getAttribute('data-testid'))
    expect(ids).toEqual(['call-row-3', 'call-row-2', 'call-row-1'])
    expect(screen.getByTestId('call-row-3')).toHaveTextContent('Reddedildi')
    expect(screen.getByTestId('call-row-3')).toHaveTextContent('Ajan: Claude Code')
    expect(screen.getByTestId('call-summary-3')).toHaveTextContent('••• (hassas alan)')
    expect(screen.getByTestId('call-hidden-3')).toHaveTextContent('1 alan gizli')
    expect(screen.getByTestId('call-truncated-3')).toHaveTextContent('2 metin kısaltıldı')
    expect(screen.queryByTestId('call-hidden-1')).toBeNull()
    expect(document.body.textContent).not.toContain('GİZLİ-SONUÇ-METNİ')
    // Çağrı kaydı yalnız alias, imleç ve sayfa boyutuyla istenir.
    expect(api.connectorCalls).toHaveBeenCalledWith('issues', undefined, 20)
  })

  it('pages older calls with the cursor and adds a live call to the top on the connector_call event', async () => {
    const first = Array.from({ length: 20 }, (_, i) => call(30 - i))
    const older = [call(10), call(9)]
    const spy = vi.fn(async (_alias: string, before?: number) => (before ? { calls: older, next_before: 0 } : { calls: first, next_before: 11 }))
    const { api, emit } = fakeApi({ connectorCalls: spy })
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    await screen.findByTestId('call-row-30')
    fireEvent.click(screen.getByTestId('connector-calls-more'))
    await screen.findByTestId('call-row-9')
    expect(spy).toHaveBeenLastCalledWith('issues', 11, 20)
    expect(screen.queryByTestId('connector-calls-more')).toBeNull()
    // Canlı çağrı: ilk sayfa yeniden okunur, yeni satır üste eklenir ve eski sayfalar kaybolmaz.
    spy.mockImplementation(async () => ({ calls: [call(31, { tool: 'issues__create_issue' }), ...first.slice(0, 19)], next_before: 12 }))
    await emit('connector_call')
    await screen.findByTestId('call-row-31')
    const ids = screen.getAllByTestId(/^call-row-/).map(row => Number(row.getAttribute('data-testid')?.replace('call-row-', '')))
    expect(ids[0]).toBe(31)
    expect(ids).toContain(9)
    expect(ids).toEqual([...ids].sort((a, b) => b - a))
  })

  it('does not ask the server for result content: the calls request carries only the page and the cursor', async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ calls: [], next_before: 0 }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    vi.stubGlobal('fetch', fetchMock)
    try {
      await new HttpApi().connectorCalls('issues', 41, 20)
      await new HttpApi().connectorCalls('issues')
    } finally { vi.unstubAllGlobals() }
    const urls = fetchMock.mock.calls.map(item => String((item as unknown[])[0]))
    expect(urls).toEqual(['/api/connectors/issues/calls?limit=20&before=41', '/api/connectors/issues/calls?limit=20'])
  })

  it('builds the full instance page from the demo platform: install an mcp package, see tools, call a write tool, approve it and see the call row', async () => {
    const api = new DemoApi()
    api.installDemoHook()
    const install = await api.marketplaceRequestInstall({ name: 'acme/issue-tracker', source: 'local' })
    const instance = await api.marketplaceApprove(install.id, {})
    render(<InstanceView api={api} id={instance.id} go={() => undefined} pollMs={50} />)
    await screen.findByTestId('connector-issues', undefined, { timeout: 4000 })
    expect(await screen.findByTestId('tool-issues__create_issue')).toHaveAttribute('data-writes', 'true')
    const hook = (window as unknown as { __agentshellDemo: { callConnector: (tool: string, args?: Record<string, unknown>) => Promise<unknown> } }).__agentshellDemo
    let finished = false
    void hook.callConnector('issues__create_issue', { title: 'Yeni kayıt', api_token: 'gizli-deger-123' }).then(() => { finished = true })
    const card = await screen.findByTestId(/^approval-ca_demo_/)
    const id = card.getAttribute('data-testid')!.replace('approval-', '')
    await waitFor(() => expect(screen.getByTestId(`approval-args-${id}`)).toHaveTextContent('Yeni kayıt'))
    fireEvent.click(screen.getByTestId(`approval-approve-${id}`))
    await waitFor(() => expect(finished).toBe(true))
    await waitFor(() => expect(screen.queryByTestId(`approval-${id}`)).toBeNull())
    const row = await screen.findByTestId(/^call-row-/)
    expect(row).toHaveTextContent('issues__create_issue')
    expect(row).toHaveTextContent('Tamam')
    expect(within(row).getByTestId(/^call-hidden-/)).toHaveTextContent('1 alan gizli')
    expect(document.body.textContent).not.toContain('gizli-deger-123')
  }, 15000)
})

describe('approval card', () => {
  it('shows the connector, tool, caller and the full arguments, and sends back exactly the digest of the full view', async () => {
    const { api } = fakeApi()
    const onDecided = vi.fn()
    render(<ApprovalCard api={api} approval={approval()} onDecided={onDecided} />)
    expect(screen.getByTestId('approval-tool-ca_1')).toHaveTextContent('issues__create_issue')
    expect(screen.getByTestId('approval-ca_1')).toHaveTextContent('Ajan: Claude Code')
    // Tam argümanlar yüklenene dek Onayla kapalı.
    expect(screen.getByTestId('approval-approve-ca_1')).toBeDisabled()
    const args = await screen.findByTestId('approval-args-ca_1')
    expect(args).toHaveTextContent('"title": "Açılış hatası"')
    expect(args.textContent).toBe(JSON.stringify({ title: 'Açılış hatası', labels: ['bug'] }, null, 2))
    fireEvent.click(screen.getByTestId('approval-approve-ca_1'))
    // Listedeki özet 'list-digest' idi; kart tam görünümdeki 'view-digest'i AYNEN gönderir.
    await waitFor(() => expect(api.connectorApprove).toHaveBeenCalledWith('ca_1', 'view-digest'))
    expect(api.connectorApprove).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(onDecided).toHaveBeenCalledWith(expect.objectContaining({ id: 'ca_1' }), 'approved'))
  })

  it('denies without a digest', async () => {
    const { api } = fakeApi()
    const onDecided = vi.fn()
    render(<ApprovalCard api={api} approval={approval()} onDecided={onDecided} />)
    await screen.findByTestId('approval-args-ca_1')
    fireEvent.click(screen.getByTestId('approval-deny-ca_1'))
    await waitFor(() => expect(api.connectorDeny).toHaveBeenCalledWith('ca_1'))
    expect(api.connectorApprove).not.toHaveBeenCalled()
    await waitFor(() => expect(onDecided).toHaveBeenCalledWith(expect.objectContaining({ id: 'ca_1' }), 'denied'))
  })

  it('shows a 409 digest mismatch clearly and reloads the arguments', async () => {
    const { api } = fakeApi({ connectorApprove: vi.fn().mockRejectedValue(Object.assign(new Error('özet uyuşmuyor'), { status: 409 })) })
    render(<ApprovalCard api={api} approval={approval()} />)
    await screen.findByTestId('approval-args-ca_1')
    fireEvent.click(screen.getByTestId('approval-approve-ca_1'))
    expect(await screen.findByTestId('approval-error-ca_1')).toHaveTextContent('Argümanlar değişti')
    await waitFor(() => expect(api.connectorApproval).toHaveBeenCalledTimes(2))
  })

  it('tells the user when the approval is no longer pending (404) and lets the list refresh', async () => {
    const onGone = vi.fn()
    const { api } = fakeApi({ connectorApprove: vi.fn().mockRejectedValue(Object.assign(new Error('onay bulunamadı'), { status: 404 })) })
    render(<ApprovalCard api={api} approval={approval()} onGone={onGone} />)
    await screen.findByTestId('approval-args-ca_1')
    fireEvent.click(screen.getByTestId('approval-approve-ca_1'))
    expect(await screen.findByTestId('approval-error-ca_1')).toHaveTextContent('artık beklemiyor')
    expect(onGone).toHaveBeenCalled()
  })

  it('counts down from expires_at and disables the buttons with a clear note when the time is up', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
    vi.setSystemTime(new Date('2026-12-11T10:00:00Z'))
    const { api } = fakeApi()
    const onGone = vi.fn()
    render(<ApprovalCard api={api} approval={approval({ created_at: '2026-12-11T10:00:00Z', expires_at: '2026-12-11T10:01:30Z' })} onGone={onGone} />)
    await act(async () => { await Promise.resolve() })
    expect(screen.getByTestId('approval-countdown-ca_1')).toHaveTextContent('Kalan süre 1:30')
    await act(async () => { vi.advanceTimersByTime(31_000) })
    expect(screen.getByTestId('approval-countdown-ca_1')).toHaveTextContent('Kalan süre 0:59')
    expect(screen.getByTestId('approval-approve-ca_1')).not.toBeDisabled()
    await act(async () => { vi.advanceTimersByTime(60_000) })
    expect(screen.getByTestId('approval-countdown-ca_1')).toHaveTextContent('Süre doldu')
    expect(screen.getByTestId('approval-expired-ca_1')).toHaveTextContent('zaman aşımıyla reddedildi')
    expect(screen.getByTestId('approval-approve-ca_1')).toBeDisabled()
    expect(screen.getByTestId('approval-deny-ca_1')).toBeDisabled()
    expect(onGone).toHaveBeenCalled()
  })

  it('keeps an approval that lapsed on the server as an expired card until it is dismissed', async () => {
    const lapsed = approval({ id: 'ca_old', created_at: new Date(Date.now() - 130_000).toISOString(), expires_at: new Date(Date.now() - 1000).toISOString() })
    const { api, mocks, emit } = fakeApi({ connectorApprovals: vi.fn().mockResolvedValueOnce([lapsed]).mockResolvedValue([]) })
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    // Sunucu listesinde süresi dolmuş görünen onay "Süre doldu" kartıdır; sunucu düşürünce de kart kapatılana kadar kalır.
    expect(await screen.findByTestId('approval-ca_old')).toHaveAttribute('data-state', 'expired')
    await emit('connector_approval')
    await waitFor(() => expect(mocks.connectorApprovals.mock.calls.length).toBeGreaterThanOrEqual(2))
    expect(screen.getByTestId('approval-expired-ca_old')).toHaveTextContent('zaman aşımıyla reddedildi')
    expect(screen.getByTestId('approval-ca_old')).toHaveAttribute('data-state', 'expired')
    fireEvent.click(screen.getByTestId('approval-dismiss-ca_old'))
    await waitFor(() => expect(screen.queryByTestId('approval-ca_old')).toBeNull())
  })
})

describe('pending approvals on the Agents page', () => {
  const pending = (id: string, patch: Partial<PendingApproval> = {}): PendingApproval => ({ ...approval({ id }), instance_id: 'pk_1', ...patch })

  it('counts approvals in the waiting line and links each to its card on the instance page', () => {
    const open = vi.fn()
    render(<AgentsPage agents={[]} onOpen={() => undefined} pendingApprovals={[pending('ca_1'), pending('ca_2')]} onOpenApproval={open} approvalHref={item => `/marketplace/${approvalPath(item.instance_id ?? '', item.id)}`} />)
    expect(screen.getByTestId('agents-subline')).toHaveTextContent("2'yi seni bekliyor")
    const strip = screen.getByTestId('agents-pending-approvals')
    expect(strip).toHaveTextContent('Onay bekleyen bağlayıcı çağrıları · 2')
    const link = within(strip).getByTestId('pending-approval-ca_1')
    expect(link).toHaveAttribute('href', '/marketplace/installed/pk_1/approvals/ca_1')
    expect(link).toHaveTextContent('issues__create_issue')
    expect(link).toHaveTextContent('Ajan: Claude Code')
    fireEvent.click(link)
    expect(open).toHaveBeenCalledWith(expect.objectContaining({ id: 'ca_1' }))
  })

  it('adds approvals to the pending install count and hides the strip when there are none', () => {
    const { rerender } = render(<AgentsPage agents={[]} onOpen={() => undefined} pendingApprovals={[pending('ca_1')]} />)
    expect(screen.getByTestId('agents-subline')).toHaveTextContent("1'i seni bekliyor")
    rerender(<AgentsPage agents={[]} onOpen={() => undefined} pendingApprovals={[]} />)
    expect(screen.getByTestId('agents-subline')).toHaveTextContent('hiçbiri seni beklemiyor')
    expect(screen.queryByTestId('agents-pending-approvals')).toBeNull()
  })
})

describe('M2.5 carry-overs', () => {
  const hookOf = () => (window as unknown as { __agentshellDemo?: unknown }).__agentshellDemo

  it('installs the window.__agentshellDemo hook only when the demo API is selected', async () => {
    expect(hookOf()).toBeUndefined()
    new DemoApi()
    expect(hookOf()).toBeUndefined() // demo API'yi kurmak tek başına kanca koymaz
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ status: 'ok' }), { status: 200, headers: { 'Content-Type': 'application/json' } })))
    try {
      const live = await resolveApi()
      expect(live.api.mode).not.toBe('demo')
      expect(hookOf()).toBeUndefined() // gerçek sunucuya bağlı panelde kanca yok
      vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('bağlanılamadı') }))
      const fallback = await resolveApi()
      expect(fallback.api.mode).toBe('demo')
      expect(hookOf()).toBeDefined()
    } finally { vi.unstubAllGlobals() }
  })

  it('collects a burst of connector_call events into one refresh about 300 ms later', async () => {
    const { api, emit } = fakeApi()
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    await screen.findByTestId('call-row-2')
    const mocks = api as unknown as Record<string, ReturnType<typeof vi.fn>>
    const before = mocks.connectorCalls.mock.calls.length
    for (let i = 0; i < 6; i++) await emit('connector_call')
    expect(mocks.connectorCalls.mock.calls.length).toBe(before) // 300 ms dolmadan okuma yok
    await sleep(500)
    expect(mocks.connectorCalls.mock.calls.length).toBe(before + 1)
  })

  it('collects approval events the same way', async () => {
    const { api, emit, mocks } = fakeApi()
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    await waitFor(() => expect(mocks.connectorApprovals).toHaveBeenCalled())
    const before = mocks.connectorApprovals.mock.calls.length
    for (let i = 0; i < 5; i++) await emit('connector_approval')
    expect(mocks.connectorApprovals.mock.calls.length).toBe(before)
    await sleep(500)
    expect(mocks.connectorApprovals.mock.calls.length).toBe(before + 1)
  })

  it('keeps an approval cancelled on the server (the caller left) as "Artık beklemiyor (çağıran ayrıldı)" until it is closed', async () => {
    const live = approval({ id: 'ca_left' })
    const { api, emit } = fakeApi({ connectorApprovals: vi.fn().mockResolvedValueOnce([live]).mockResolvedValue([]) })
    render(<ConnectorSections api={api} instanceID="pk_1" />)
    expect(await screen.findByTestId('approval-ca_left')).toHaveAttribute('data-state', 'pending')
    await emit('connector_approval')
    await waitFor(() => expect(screen.getByTestId('approval-ca_left')).toHaveAttribute('data-state', 'cancelled'), { timeout: 2000 })
    expect(screen.getByTestId('approval-cancelled-ca_left')).toHaveTextContent('Artık beklemiyor (çağıran ayrıldı)')
    expect(screen.queryByTestId('approval-approve-ca_left')).toBeNull()
    fireEvent.click(screen.getByTestId('approval-dismiss-ca_left'))
    await waitFor(() => expect(screen.queryByTestId('approval-ca_left')).toBeNull())
  })

  it('shows "Argümanlar değişti, yeniden incele" after a 409 and keeps Onayla disabled for 2 seconds', async () => {
    const { api } = fakeApi({ connectorApprove: vi.fn().mockRejectedValue(Object.assign(new Error('özet uyuşmuyor'), { status: 409 })) })
    render(<ApprovalCard api={api} approval={approval()} />)
    await screen.findByTestId('approval-args-ca_1')
    const approve = screen.getByTestId('approval-approve-ca_1')
    expect(approve).not.toBeDisabled()
    fireEvent.click(approve)
    expect(await screen.findByTestId('approval-error-ca_1')).toHaveTextContent('Argümanlar değişti, yeniden incele')
    const lockedAt = Date.now()
    expect(screen.getByTestId('approval-approve-ca_1')).toBeDisabled()
    await sleep(1500)
    expect(screen.getByTestId('approval-approve-ca_1')).toBeDisabled()
    await waitFor(() => expect(screen.getByTestId('approval-approve-ca_1')).not.toBeDisabled(), { timeout: 2000 })
    expect(Date.now() - lockedAt).toBeGreaterThanOrEqual(1800)
  })
})
