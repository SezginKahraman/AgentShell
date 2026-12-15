import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AgentsPage } from './agentsPage'
import { DemoApi } from './api/demo'
import { buildPath, parseLocation } from './workspace'
import { Discover, PackageDetail } from './marketplaceDiscover'
import { InstallSheet } from './marketplaceInstall'
import { Installed, InstanceView } from './marketplaceInstalled'
import { buildApproveBody, describeError, filterPackages, initialForm, parseMarketplaceRest, shortDigest } from './marketplaceKit'
import { PackageEnvPicker } from './httpPackageEnv'
import { draftFromRequest, isDraftDirty, isRequestDraftDirty, sendOverlay } from './httpDraft'
import { MarketplaceBoundary, MarketplacePage } from './marketplacePage'
import { interpolateTemplate, packageEnvMarkers } from './httpInterpolate'
import { curlFromHTTPRequest } from './httpCurl'
import type { MarketplaceInstance, MarketplaceParameter } from './types'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

// agentApi bir ajanın açtığı bekleyen kurulum isteği (pi_demo_agent) hazır olan demo API'dir.
const agentApi = (name = 'agentshell/postgres') => {
  window.history.replaceState(null, '', `/?agent_install=${name}`)
  const api = new DemoApi()
  window.history.replaceState(null, '', '/')
  return api
}

const secretParam: MarketplaceParameter = { name: 'TOKEN', type: 'secret' }
const generated: MarketplaceParameter = { name: 'PASSWORD', type: 'secret', generate: true }
const plain: MarketplaceParameter = { name: 'REGION', type: 'string', default: 'eu' }

describe('marketplace helpers', () => {
  it('builds the approve body: plain values in params, typed secrets in secrets, an empty generate secret is left to the server', () => {
    const form = initialForm([secretParam, generated, plain], { REGION: 'us' })
    expect(form.values).toEqual({ REGION: 'us' })
    expect(form.generate).toEqual({ TOKEN: false, PASSWORD: true })
    expect(buildApproveBody([secretParam, generated, plain], { ...form, secrets: { TOKEN: 's3cret', PASSWORD: '' } })).toEqual({ params: { REGION: 'us' }, secrets: { TOKEN: 's3cret' } })
    // "üret" kapatılıp elle yazılırsa o değer gizli olarak gider.
    expect(buildApproveBody([generated], { values: {}, secrets: { PASSWORD: 'elle' }, generate: { PASSWORD: false } }).secrets).toEqual({ PASSWORD: 'elle' })
  })

  it('reads server errors with field paths, missing parameters and unmet requirements', () => {
    const error = Object.assign(new Error('geçersiz'), { status: 422, body: { error: 'geçersiz', problems: [{ path: 'parameters[0].name', message: 'boş' }], missing: ['TOKEN'], unmet: ['Docker'] } })
    expect(describeError(error)).toEqual({ message: 'geçersiz', details: ['parameters[0].name: boş', 'Eksik parametre: TOKEN', 'Karşılanmayan gereksinim: Docker'], changed: false })
    expect(describeError(Object.assign(new Error('x'), { status: 409 }))).toMatchObject({ message: 'Paket değişti, yeniden incele.', changed: true })
  })

  it('parses the marketplace paths and shortens digests', () => {
    expect(parseMarketplaceRest('')).toEqual({ view: 'discover' })
    expect(parseMarketplaceRest('installs/pi_1')).toEqual({ view: 'install', id: 'pi_1' })
    expect(parseMarketplaceRest('installed/pk_2')).toEqual({ view: 'instance', id: 'pk_2' })
    expect(parseMarketplaceRest('packages/builtin/agentshell/redis')).toEqual({ view: 'package', source: 'builtin', name: 'agentshell/redis' })
    expect(shortDigest('sha256:0123456789abcdef0123')).toBe('sha256:0123456789ab')
  })

  it('filters by search, type and trust', () => {
    const items = [
      { source: 'builtin', source_label: 'Yerleşik', verified: true, name: 'agentshell/redis', version: '1', title: 'Redis', tags: ['cache'], types: ['app'], valid: true, installable: true },
      { source: 'local', source_label: 'Yerel', verified: false, name: 'acme/araclar', version: '1', title: 'Araçlar', types: ['catalog'], valid: true, installable: true },
    ]
    expect(filterPackages(items, 'cache', '', '').map(item => item.name)).toEqual(['agentshell/redis'])
    expect(filterPackages(items, '', 'catalog', '').map(item => item.name)).toEqual(['acme/araclar'])
    expect(filterPackages(items, '', '', 'unverified').map(item => item.name)).toEqual(['acme/araclar'])
    expect(filterPackages(items, '', '', 'verified').map(item => item.name)).toEqual(['agentshell/redis'])
  })
})

describe('Keşfet', () => {
  it('lists cards, filters by search, type and trust, and shows the problem count of an invalid package', async () => {
    const api = new DemoApi()
    const base = await api.marketplaceSearch()
    vi.spyOn(api, 'marketplaceSearch').mockResolvedValue({ packages: base.packages.map(item => (item.name === 'acme/takim-araclari' ? { ...item, verified: false } : item)), warnings: ['yerel klasör okunamadı'] })
    render(<Discover api={api} go={() => undefined} />)
    expect(await screen.findByTestId('marketplace-grid')).toBeInTheDocument()
    expect(screen.getByTestId('marketplace-warning')).toHaveTextContent('yerel klasör okunamadı')
    expect(within(screen.getByTestId('package-card-acme/kirik')).getByTestId('package-problems')).toHaveTextContent('2 sorun')
    expect(screen.getByTestId('package-card-agentshell/redis')).toHaveTextContent('Redis')

    fireEvent.click(screen.getByTestId('type-filter-catalog'))
    expect(screen.getAllByTestId(/^package-card-/)).toHaveLength(1)
    fireEvent.click(screen.getByTestId('type-filter-all'))
    fireEvent.click(screen.getByTestId('trust-filter-unverified'))
    expect(screen.getAllByTestId(/^package-card-/).map(node => node.dataset.testid)).toEqual(['package-card-acme/takim-araclari'])
    fireEvent.click(screen.getByTestId('trust-filter-all'))
    fireEvent.change(screen.getByTestId('marketplace-search'), { target: { value: 'redis' } })
    expect(screen.getAllByTestId(/^package-card-/).map(node => node.dataset.testid)).toEqual(['package-card-agentshell/redis'])
    fireEvent.change(screen.getByTestId('marketplace-search'), { target: { value: 'yokböyle' } })
    expect(screen.getByTestId('marketplace-empty')).toBeInTheDocument()
  })

  it('opens the install sheet with a plain request: no parameters, never a secret', async () => {
    const api = new DemoApi()
    const request = vi.spyOn(api, 'marketplaceRequestInstall')
    const go = vi.fn()
    render(<PackageDetail api={api} source="local" name="acme/echo-api" go={go} />)
    expect(await screen.findByTestId('package-title')).toHaveTextContent('Echo API')
    expect(within(screen.getByTestId('param-API_TOKEN')).getByText('gizli')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('package-install'))
    await waitFor(() => expect(go).toHaveBeenCalledWith(expect.stringMatching(/^installs\//)))
    expect(request).toHaveBeenCalledTimes(1)
    expect(request.mock.calls[0][0]).toEqual({ name: 'acme/echo-api', source: 'local', version: '1.0.0' })
  })
})

// Ajan tarafı uçlara (istek açma, okuma) gizli değerin gitmediğini kanıtlamak için bu yöntemler izlenir.
const agentSide = ['marketplaceRequestInstall', 'marketplaceInstalls', 'marketplaceInstall', 'marketplaceDescribe', 'marketplaceSheet', 'marketplaceSearch', 'marketplaceReject'] as const

describe('install sheet', () => {
  it('shows what will run, requirements and trust, and approves with generated secrets left to the server', async () => {
    const api = agentApi()
    const approve = vi.spyOn(api, 'marketplaceApprove')
    const request = vi.spyOn(api, 'marketplaceRequestInstall')
    render(<InstallSheet api={api} installID="pi_demo_agent" go={() => undefined} pollMs={15} />)
    expect(await screen.findByTestId('install-approve')).toBeEnabled()
    expect(screen.getByTestId('install-requester')).toHaveTextContent('Ajan: Claude Code')
    expect(screen.getByTestId('install-image')).toHaveTextContent('postgres:16.6-alpine')
    expect(screen.getByTestId('install-digest')).toHaveTextContent(/sha256:[0-9a-f]{12}$/)
    expect(screen.getByTestId('source-badge')).toHaveTextContent('Yerleşik')
    expect(within(screen.getByTestId('install-requirements')).getByText('Docker')).toBeInTheDocument()
    // Parametreler: gizli olmayan istekteki değerle dolu, gizli "üret" kipinde ve kilitli.
    expect(screen.getByTestId('param-input-DB_NAME')).toHaveValue('orders')
    expect(screen.getByTestId('param-input-DB_PASSWORD')).toBeDisabled()
    expect(screen.getByTestId('param-generate-DB_PASSWORD')).toBeChecked()

    fireEvent.click(screen.getByTestId('install-approve'))
    await waitFor(() => expect(approve).toHaveBeenCalledTimes(1))
    expect(approve.mock.calls[0]).toEqual(['pi_demo_agent', { params: { DB_USER: 'app', DB_NAME: 'orders' }, secrets: {} }])
    expect(request).not.toHaveBeenCalled()
    const result = await screen.findByTestId('install-result')
    expect(result).toHaveAttribute('data-status', 'installing')
    await waitFor(() => expect(screen.getByTestId('install-result')).toHaveAttribute('data-status', 'ready'), { timeout: 4000 })
    expect(screen.getByTestId('install-open-instance')).toBeInTheDocument()
  })

  it('keeps typed secrets out of every agent-side call and clears the form after approving', async () => {
    const api = new DemoApi()
    const install = await api.marketplaceRequestInstall({ name: 'acme/echo-api', source: 'local' })
    const spies = agentSide.map(name => vi.spyOn(api, name))
    const approve = vi.spyOn(api, 'marketplaceApprove')
    render(<InstallSheet api={api} installID={install.id} go={() => undefined} pollMs={15} />)
    const approveButton = await screen.findByTestId('install-approve')
    expect(approveButton).toBeDisabled()
    expect(screen.getByTestId('install-missing')).toHaveTextContent('API_TOKEN')
    const field = screen.getByTestId('param-input-API_TOKEN') as HTMLInputElement
    expect(field.type).toBe('password')
    fireEvent.change(field, { target: { value: 'Cok-Gizli-9' } })
    expect(approveButton).toBeEnabled()
    fireEvent.click(approveButton)
    await waitFor(() => expect(approve).toHaveBeenCalledTimes(1))
    expect(approve.mock.calls[0][1]).toEqual({ params: { REGION: 'eu' }, secrets: { API_TOKEN: 'Cok-Gizli-9' } })
    await waitFor(() => expect((screen.getByTestId('param-input-API_TOKEN') as HTMLInputElement).value).toBe(''))
    for (const spy of spies) expect(JSON.stringify(spy.mock.calls)).not.toContain('Cok-Gizli-9')
    await waitFor(() => expect(screen.getByTestId('install-result')).toHaveAttribute('data-status', 'ready'), { timeout: 4000 })
  })

  it('offers a random value button for a secret without generate and sends it as a secret', async () => {
    const api = new DemoApi()
    const install = await api.marketplaceRequestInstall({ name: 'acme/echo-api', source: 'local' })
    const approve = vi.spyOn(api, 'marketplaceApprove')
    render(<InstallSheet api={api} installID={install.id} go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('param-suggest-API_TOKEN'))
    const value = (screen.getByTestId('param-input-API_TOKEN') as HTMLInputElement).value
    expect(value).toHaveLength(24)
    fireEvent.click(screen.getByTestId('install-approve'))
    await waitFor(() => expect(approve).toHaveBeenCalled())
    expect(approve.mock.calls[0][1].secrets).toEqual({ API_TOKEN: value })
  })

  it('renders a changed package (409) with a re-review button and field details of a 422', async () => {
    const api = new DemoApi()
    const install = await api.marketplaceRequestInstall({ name: 'acme/changed', source: 'local' })
    const load = vi.spyOn(api, 'marketplaceInstall')
    render(<InstallSheet api={api} installID={install.id} go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('install-approve'))
    expect(await screen.findByTestId('install-error')).toHaveTextContent('Paket değişti, yeniden incele.')
    const before = load.mock.calls.length
    fireEvent.click(screen.getByTestId('install-reload'))
    await waitFor(() => expect(load.mock.calls.length).toBeGreaterThan(before))
    cleanup()

    const other = agentApi()
    vi.spyOn(other, 'marketplaceApprove').mockRejectedValue(Object.assign(new Error('kurulum yapılamaz'), { status: 422, body: { error: 'kurulum yapılamaz', problems: [{ path: 'parameters[0].default', message: 'sayı olmalı' }], missing: ['DB_NAME'], unmet: ['Docker çalışmıyor'] } }))
    render(<InstallSheet api={other} installID="pi_demo_agent" go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('install-approve'))
    const details = await screen.findByTestId('install-error-details')
    expect(details).toHaveTextContent('parameters[0].default: sayı olmalı')
    expect(details).toHaveTextContent('Eksik parametre: DB_NAME')
    expect(details).toHaveTextContent('Karşılanmayan gereksinim: Docker çalışmıyor')
  })

  it('rejects a pending request', async () => {
    const api = agentApi()
    const reject = vi.spyOn(api, 'marketplaceReject')
    render(<InstallSheet api={api} installID="pi_demo_agent" go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('install-reject'))
    await waitFor(() => expect(reject).toHaveBeenCalledWith('pi_demo_agent'))
    expect(await screen.findByTestId('install-rejected')).toBeInTheDocument()
  })

  it.each([['ready', 'Hazır'], ['not_ready', 'sağlık denetimi geçmedi'], ['failed', 'imaj çekilemedi']] as const)('polls the instance until it reaches %s', async (end, reason) => {
    const api = agentApi()
    const base: MarketplaceInstance = { id: 'pk_x', short_id: 'abc123', name: 'agentshell/postgres', version: '1.0.0', source: 'builtin', digest: 'sha256:aa', status: 'installing', created_at: '', updated_at: '', connection: [] }
    vi.spyOn(api, 'marketplaceApprove').mockResolvedValue(base)
    const poll = vi.spyOn(api, 'marketplaceInstance').mockResolvedValueOnce(base).mockResolvedValueOnce(base).mockResolvedValue({ ...base, status: end, status_reason: end === 'ready' ? undefined : reason })
    render(<InstallSheet api={api} installID="pi_demo_agent" go={() => undefined} pollMs={10} />)
    fireEvent.click(await screen.findByTestId('install-approve'))
    await waitFor(() => expect(screen.getByTestId('install-result')).toHaveAttribute('data-status', end), { timeout: 3000 })
    if (end !== 'ready') expect(screen.getByTestId('install-result-reason')).toHaveTextContent(reason)
    const calls = poll.mock.calls.length
    await new Promise(resolve => setTimeout(resolve, 60))
    expect(poll.mock.calls.length).toBe(calls)
  })
})

async function readyInstance(api: DemoApi, name = 'agentshell/postgres') {
  const install = name === 'agentshell/postgres' ? await api.marketplaceInstall('pi_demo_agent') : await api.marketplaceRequestInstall({ name })
  const created = await api.marketplaceApprove(install.id, { params: {}, secrets: {} })
  await waitFor(async () => expect((await api.marketplaceInstance(created.id)).status).toBe('ready'), { timeout: 4000 })
  return created.id
}

describe('installed instance', () => {
  it('masks secret outputs, reveals them from the server and copies the revealed value', async () => {
    const api = agentApi()
    const id = await readyInstance(api)
    const reveal = vi.spyOn(api, 'marketplaceReveal')
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const opened = vi.fn()
    render(<InstanceView api={api} id={id} go={() => undefined} onOpenObject={opened} pollMs={15} />)
    const value = await screen.findByTestId('output-value-DATABASE_URL')
    expect(value).toHaveTextContent('•••')
    expect(screen.getByTestId('output-value-PGHOST')).toHaveTextContent('127.0.0.1')
    // Gizli çıktıyı kopyalamak önce açar ve gerçek değeri panoya yazar.
    fireEvent.click(screen.getByTestId('output-copy-DATABASE_URL'))
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1))
    expect(writeText.mock.calls[0][0]).toMatch(/^postgres:\/\/app:[a-z0-9]+@127\.0\.0\.1:\d+\/app$/)
    expect(reveal).toHaveBeenCalledTimes(1)
    // Kopyalama ekranı açmaz: değerler "Göster"e basılana kadar maskeli kalır.
    expect(screen.getByTestId('output-value-DATABASE_URL')).toHaveTextContent('•••')
    expect(screen.getByTestId('connection-reveal')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('connection-reveal'))
    await waitFor(() => expect(screen.getByTestId('output-value-DATABASE_URL')).not.toHaveTextContent('•••'))
    expect(reveal).toHaveBeenCalledTimes(2)
    // Açıkken kopyalama yeniden sunucuya gitmez.
    fireEvent.click(screen.getByTestId('output-copy-DATABASE_URL'))
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(2))
    expect(reveal).toHaveBeenCalledTimes(2)
    fireEvent.click(screen.getByTestId('connection-hide'))
    expect(screen.getByTestId('output-value-DATABASE_URL')).toHaveTextContent('•••')
    // Gizli olmayan çıktının kopyası sunucuya gitmez.
    fireEvent.click(screen.getByTestId('output-copy-PGHOST'))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('127.0.0.1'))
    expect(reveal).toHaveBeenCalledTimes(2)
    // Nesneler bağlantıdır.
    const launcher = await screen.findByTestId('object-launcher')
    fireEvent.click(within(launcher).getByRole('button', { name: /postgres/ }))
    expect(opened).toHaveBeenCalledWith(expect.objectContaining({ kind: 'launcher' }))
  })

  it('asks before uninstalling: "verileri de sil" is off by default and kept volumes are shown afterwards', async () => {
    const api = agentApi()
    const id = await readyInstance(api)
    const uninstall = vi.spyOn(api, 'marketplaceUninstall')
    render(<InstanceView api={api} id={id} go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('uninstall-open'))
    const box = screen.getByTestId('uninstall-volumes') as HTMLInputElement
    expect(box.checked).toBe(false)
    fireEvent.click(screen.getByTestId('uninstall-confirm'))
    await waitFor(() => expect(uninstall).toHaveBeenCalledWith(id, false))
    expect(await screen.findByTestId('kept-volumes')).toHaveTextContent('pgdata')
    cleanup()

    const second = agentApi()
    const secondID = await readyInstance(second)
    const removeAll = vi.spyOn(second, 'marketplaceUninstall')
    render(<InstanceView api={second} id={secondID} go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('uninstall-open'))
    fireEvent.click(screen.getByTestId('uninstall-volumes'))
    fireEvent.click(screen.getByTestId('uninstall-confirm'))
    await waitFor(() => expect(removeAll).toHaveBeenCalledWith(secondID, true))
    expect(await screen.findByTestId('kept-volumes-none')).toBeInTheDocument()
  })

  it('shows the fixed warning when the server removed the package but could not delete its folder', async () => {
    const api = agentApi()
    const id = await readyInstance(api)
    vi.spyOn(api, 'marketplaceUninstall').mockResolvedValue({ kept_volumes: [], warning: 'Paket kaldırıldı ancak klasörü silinemedi; sunucu yeniden başlayınca temizlenecek' })
    render(<InstanceView api={api} id={id} go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('uninstall-open'))
    fireEvent.click(screen.getByTestId('uninstall-confirm'))
    expect(await screen.findByTestId('removed-warning')).toHaveTextContent('klasörü silinemedi; sunucu yeniden başlayınca temizlenecek')
    cleanup()
    // Uyarı yoksa kutu çıkmaz.
    const second = agentApi()
    const secondID = await readyInstance(second)
    render(<InstanceView api={second} id={secondID} go={() => undefined} pollMs={15} />)
    fireEvent.click(await screen.findByTestId('uninstall-open'))
    fireEvent.click(screen.getByTestId('uninstall-confirm'))
    await screen.findByTestId('instance-removed')
    expect(screen.queryByTestId('removed-warning')).toBeNull()
  })

  it('lists installed packages with status and opens one', async () => {
    const api = agentApi()
    const id = await readyInstance(api)
    const go = vi.fn()
    render(<Installed api={api} go={go} />)
    const row = await screen.findByTestId(`installed-row-${id}`)
    expect(within(row).getByTestId('instance-status')).toHaveTextContent('Hazır')
    fireEvent.click(row)
    expect(go).toHaveBeenCalledWith(`installed/${id}`)
  })

  it('saves edited parameters through the dashboard endpoint; secrets only when typed', async () => {
    const api = agentApi()
    const id = await readyInstance(api)
    const save = vi.spyOn(api, 'marketplaceSetParameters')
    render(<InstanceView api={api} id={id} go={() => undefined} pollMs={15} />)
    const input = await screen.findByTestId('param-input-DB_NAME')
    fireEvent.change(input, { target: { value: 'sonra' } })
    fireEvent.click(screen.getByTestId('parameters-save'))
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1))
    expect(save.mock.calls[0][1]).toEqual({ params: { DB_USER: 'app', DB_NAME: 'sonra' }, secrets: {} })
    expect(await screen.findByTestId('parameters-notice')).toBeInTheDocument()
  })
})

describe('HTTP editor package_env', () => {
  it('treats output names as known variables and keeps {{NAME}} in previews and curl', () => {
    const vars = { BASE: 'http://x', ...packageEnvMarkers(['DATABASE_URL', 'REDIS_URL']) }
    expect(interpolateTemplate('{{BASE}}/?u={{DATABASE_URL}}', vars)).toBe('http://x/?u={{DATABASE_URL}}')
    expect(() => interpolateTemplate('{{BASE}}/{{BILINMEYEN}}', vars)).toThrow('unresolved placeholders: BILINMEYEN')
    expect(() => interpolateTemplate('{{ kırık', vars)).toThrow('invalid placeholder syntax')
    const curl = curlFromHTTPRequest({ method: 'POST', url: '{{BASE}}/x', headers: { Authorization: 'Bearer {{REDIS_URL}}' }, body: '{"d":"{{DATABASE_URL}}"}' }, vars)
    expect(curl).toContain('{{REDIS_URL}}')
    expect(curl).toContain('{{DATABASE_URL}}')
  })

  it('keeps package_env in the draft and sees a change as unsaved', () => {
    const request = { id: 'r', collection_id: 'c', name: 'x', url: 'http://a', package_env: ['pk_1'] }
    const saved = draftFromRequest(request)
    expect(saved.packageEnv).toEqual(['pk_1'])
    expect(isDraftDirty(saved, { ...saved, packageEnv: ['pk_1'] })).toBe(false)
    expect(isDraftDirty(saved, { ...saved, packageEnv: [] })).toBe(true)
    expect(isRequestDraftDirty(request, { ...saved, packageEnv: ['pk_1', 'pk_2'] })).toBe(true)
    expect(draftFromRequest({ id: 'r', collection_id: 'c', name: 'x', url: 'u' }).packageEnv).toEqual([])
  })

  it('lets the user pick ready instances and drop a missing one', () => {
    const instance = (id: string, status: MarketplaceInstance['status']): MarketplaceInstance => ({ id, short_id: id.slice(-4), name: 'agentshell/redis', version: '1', source: 'builtin', digest: '', status, created_at: '', updated_at: '', connection: [{ name: 'REDIS_URL', value: 'x' }] })
    const onChange = vi.fn()
    render(<PackageEnvPicker instances={[instance('pk_ready', 'ready'), instance('pk_busy', 'installing')]} selected={['pk_gone']} onChange={onChange} />)
    expect(screen.queryByTestId('http-package-env-pk_busy')).toBeNull()
    expect(screen.getByTestId('http-package-env-pk_ready')).toHaveTextContent('{{REDIS_URL}}')
    fireEvent.click(within(screen.getByTestId('http-package-env-pk_ready')).getByRole('checkbox'))
    expect(onChange).toHaveBeenCalledWith(['pk_gone', 'pk_ready'])
    fireEvent.click(within(screen.getByTestId('http-package-env-missing-pk_gone')).getByRole('checkbox'))
    expect(onChange).toHaveBeenLastCalledWith([])
  })
})

describe('routes and the "senden bekleyen" count', () => {
  it('round-trips marketplace paths with and without a workspace', () => {
    expect(parseLocation('/marketplace/installs/pi_1')).toEqual({ page: 'marketplace', workspaceSlug: null, marketplaceRest: 'installs/pi_1' })
    expect(parseLocation('/w/hotel/marketplace')).toEqual({ page: 'marketplace', workspaceSlug: 'hotel', marketplaceRest: '' })
    expect(parseLocation('/marketplace/packages/builtin/agentshell/redis').marketplaceRest).toBe('packages/builtin/agentshell/redis')
    expect(buildPath(null, 'marketplace', undefined, undefined, undefined, 'installed/pk_1')).toBe('/marketplace/installed/pk_1')
    expect(buildPath('hotel', 'marketplace')).toBe('/w/hotel/marketplace')
  })

  it('counts pending installs on the Agents page and links each to its install sheet', async () => {
    const api = agentApi()
    const pending = await api.marketplaceInstalls('pending')
    const open = vi.fn()
    render(<AgentsPage agents={[]} onOpen={() => undefined} pendingInstalls={pending} onOpenInstall={open} />)
    expect(screen.getByTestId('agents-subline')).toHaveTextContent("1'i seni bekliyor")
    const card = screen.getByTestId('pending-install-pi_demo_agent')
    expect(card).toHaveAttribute('href', '/marketplace/installs/pi_demo_agent')
    expect(card).toHaveTextContent('Ajan: Claude Code')
    fireEvent.click(card)
    expect(open).toHaveBeenCalledWith(expect.objectContaining({ id: 'pi_demo_agent' }))
  })
})

describe('hostile package data', () => {
  const evil = { source: 'local', source_label: 'Yerel', verified: true, name: 'acme/kotu', version: '1.0.0', title: 'Kötü', icon: '__proto__', types: ['app'], valid: true, installable: true }

  it('renders a package with icon "__proto__" as the plain package icon instead of crashing', async () => {
    const api = agentApi()
    vi.spyOn(api, 'marketplaceSearch').mockResolvedValue({ packages: [evil], warnings: [] })
    render(<Discover api={api} go={() => undefined} />)
    const card = await screen.findByTestId('package-card-acme/kotu')
    expect(within(card).getByTestId('package-icon')).toBeInTheDocument()
  })

  it('shows a Turkish error card (not a blank page) when a marketplace view throws, and recovers on retry', async () => {
    const quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const api = agentApi()
    vi.spyOn(api, 'marketplaceSearch').mockResolvedValue({ packages: [{ ...evil, icon: undefined, title: { bad: 'nesne' } as unknown as string }], warnings: [] })
    render(<MarketplacePage api={api} rest="" go={() => undefined} />)
    expect(await screen.findByTestId('marketplace-crash')).toHaveTextContent('Pazar yeri sayfası gösterilemedi')
    vi.spyOn(api, 'marketplaceSearch').mockResolvedValue({ packages: [], warnings: [] })
    fireEvent.click(screen.getByTestId('marketplace-crash-retry'))
    expect(await screen.findByTestId('marketplace-empty')).toBeInTheDocument()
    quiet.mockRestore()
  })

  it('resets the boundary when the sub-path changes', () => {
    const quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const Boom = ({ explode }: { explode: boolean }) => { if (explode) throw new Error('x'); return <span data-testid="fine">iyi</span> }
    const { rerender } = render(<MarketplaceBoundary resetKey="a"><Boom explode /></MarketplaceBoundary>)
    expect(screen.getByTestId('marketplace-crash')).toBeInTheDocument()
    rerender(<MarketplaceBoundary resetKey="b"><Boom explode={false} /></MarketplaceBoundary>)
    expect(screen.getByTestId('fine')).toBeInTheDocument()
    quiet.mockRestore()
  })

  it('does not throw on a malformed % sequence in the address', () => {
    expect(parseMarketplaceRest('installs/%E0%A4%A')).toEqual({ view: 'install', id: '%E0%A4%A' })
    expect(parseMarketplaceRest('packages/local/%zz/x')).toMatchObject({ view: 'package' })
  })
})

describe('HTTP Send overlay', () => {
  it('carries the current, possibly unsaved, package_env', () => {
    const saved = draftFromRequest({ id: 'r', collection_id: 'c', name: 'x', url: '{{REDIS_URL}}/p', package_env: ['pk_1'] })
    expect(sendOverlay(saved).package_env).toEqual(['pk_1'])
    const edited = { ...saved, packageEnv: ['pk_1', 'pk_2'], url: '{{REDIS_URL}}/q' }
    expect(sendOverlay(edited)).toMatchObject({ url: '{{REDIS_URL}}/q', package_env: ['pk_1', 'pk_2'], method: 'GET', timeout_ms: 10000 })
    expect(sendOverlay({ ...saved, packageEnv: [] }).package_env).toEqual([])
  })

  it('reaches the API: an unsaved selection resolves in the demo send', async () => {
    const api = agentApi()
    const id = await readyInstance(api, 'agentshell/redis')
    const snapshot = await api.getSnapshot()
    const request = (snapshot.http_collections ?? []).flatMap(collection => collection.requests ?? [])[0]
    expect(request).toBeTruthy()
    const draft = { ...draftFromRequest(request), url: '{{REDIS_URL}}/ping' }
    // Seçim yokken yer tutucu çözülemez; kaydedilmemiş seçim Send gövdesiyle gidince çözülür.
    await expect(api.sendHTTPRequest(request.id, sendOverlay(draft))).rejects.toThrow(/unresolved placeholders: REDIS_URL/)
    await expect(api.sendHTTPRequest(request.id, sendOverlay({ ...draft, packageEnv: [id] }))).resolves.toBeTruthy()
  })
})

describe('Agents strip link', () => {
  it('respects the workspace prefix and still routes in-app on a plain click', async () => {
    const api = agentApi()
    const pending = await api.marketplaceInstalls('pending')
    const open = vi.fn()
    render(<AgentsPage agents={[]} onOpen={() => undefined} pendingInstalls={pending} onOpenInstall={open} installHref={install => `/w/hotel/marketplace/installs/${install.id}`} />)
    const link = screen.getByTestId('pending-install-pi_demo_agent')
    expect(link).toHaveAttribute('href', '/w/hotel/marketplace/installs/pi_demo_agent')
    fireEvent.click(link)
    expect(open).toHaveBeenCalled()
  })
})

describe('install sheet for an MCP package', () => {
  const stdio = { capability: 'jira', transport: 'stdio', command: 'npx', args: ['-y', 'mcp-remote', 'https://jira.example.test/mcp'], env_names: ['JIRA_TOKEN'], allow: ['jira_*'], writes: ['jira_add_comment'], expose: 'on_demand' }
  const http = { capability: 'web', transport: 'http', url: 'https://api.example.test/mcp', header_names: ['Authorization', 'X-Project'], expose: 'direct' }

  it.each([['stdio', stdio], ['http', http]])('shows what the %s connector will run and never says nothing runs', async (_label, connector) => {
    const api = agentApi()
    const base = await api.marketplaceSheet('builtin', 'agentshell/postgres')
    vi.spyOn(api, 'marketplaceSheet').mockResolvedValue({ ...base, services: [], commands: [], connectors: [connector] })
    render(<InstallSheet api={api} installID="pi_demo_agent" go={() => undefined} pollMs={15} />)
    const box = await screen.findByTestId('install-connector')
    expect(screen.queryByText('Servis ya da komut çalıştırmaz.')).toBeNull()
    expect(within(box).getByTestId('install-connector-transport')).toHaveTextContent(connector.transport)
    if (connector.transport === 'stdio') {
      expect(within(box).getByTestId('install-connector-command')).toHaveTextContent('npx -y mcp-remote https://jira.example.test/mcp')
      expect(box).toHaveTextContent('JIRA_TOKEN')
      expect(box).toHaveTextContent('jira_add_comment')
    } else {
      expect(within(box).getByTestId('install-connector-url')).toHaveTextContent('https://api.example.test/mcp')
      expect(box).toHaveTextContent('Authorization, X-Project')
    }
  })

  it('refreshes the summary when a non-secret value changes, sending only non-secret values', async () => {
    const api = agentApi()
    const spy = vi.spyOn(api, 'marketplaceSheet')
    render(<InstallSheet api={api} installID="pi_demo_agent" go={() => undefined} pollMs={15} />)
    fireEvent.change(await screen.findByTestId('param-input-DB_NAME'), { target: { value: 'yeni_ad' } })
    await waitFor(() => expect(spy.mock.calls.some(call => call[3]?.DB_NAME === 'yeni_ad')).toBe(true), { timeout: 3000 })
    expect(JSON.stringify(spy.mock.calls)).not.toContain('DB_PASSWORD')
  })
})
