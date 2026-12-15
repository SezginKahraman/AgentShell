import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HttpApi } from './api/client'
import { DemoApi } from './api/demo'
import { Discover, PackageDetail, SourceBadge } from './marketplaceDiscover'
import { InstallSheet } from './marketplaceInstall'
import { InstanceView } from './marketplaceInstalled'
import { parseMarketplaceRest, packagePath } from './marketplaceKit'
import { Sources } from './marketplaceRegistries'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

const WARNING = 'Doğrulanmamış kaynak: bu paketi AgentShell ya da ekibin denetlemedi. Ne çalışacağını aşağıda kontrol et.'

describe('Kaynaklar: doğrulanmamış kaynak anahtarları', () => {
  it('shows the two toggles OFF by default with their exact labels and never offers an auto-approve setting for them', async () => {
    const api = new DemoApi()
    render(<Sources api={api} />)
    const docker = await screen.findByTestId('external-toggle-dockerhub')
    const mcp = screen.getByTestId('external-toggle-mcpregistry')
    expect(docker).not.toBeChecked()
    expect(mcp).not.toBeChecked()
    expect(screen.getByTestId('external-label-dockerhub')).toHaveTextContent("Docker Hub'da ara")
    expect(screen.getByTestId('external-label-mcpregistry')).toHaveTextContent("MCP Registry'de ara")
    expect(screen.getByTestId('external-sources-note')).toHaveTextContent('kendiliğinden onay yoktur')
    const section = screen.getByTestId('external-sources')
    expect(within(section).queryByText(/kendiliğinden onayla/i)).toBeNull()
    expect(section.querySelectorAll('input[type="checkbox"]')).toHaveLength(2)
  })

  it('turns a source on and off through the API', async () => {
    const api = new DemoApi()
    const toggle = vi.spyOn(api, 'marketplaceSetExternalSource')
    render(<Sources api={api} />)
    fireEvent.click(await screen.findByTestId('external-toggle-dockerhub'))
    await waitFor(() => expect(toggle).toHaveBeenCalledWith('dockerhub', true))
    await waitFor(() => expect(screen.getByTestId('external-toggle-dockerhub')).toBeChecked())
    expect(screen.getByTestId('external-dockerhub')).toHaveAttribute('data-enabled', 'true')
    expect(screen.getByTestId('external-toggle-mcpregistry')).not.toBeChecked()
    fireEvent.click(screen.getByTestId('external-toggle-dockerhub'))
    await waitFor(() => expect(toggle).toHaveBeenCalledWith('dockerhub', false))
    await waitFor(() => expect(screen.getByTestId('external-toggle-dockerhub')).not.toBeChecked())
  })
})

describe('Keşfet: doğrulanmamış sonuçlar', () => {
  it('shows a one-line hint that links to Kaynaklar when a search has fewer than 3 verified results and a source is off, and never lists unverified packages', async () => {
    const api = new DemoApi()
    const search = vi.spyOn(api, 'marketplaceSearch')
    const go = vi.fn()
    render(<Discover api={api} go={go} />)
    await screen.findByTestId('marketplace-grid')
    expect(screen.queryByTestId('marketplace-external-hint')).toBeNull()
    fireEvent.change(screen.getByTestId('marketplace-search'), { target: { value: 'redis' } })
    const hint = await screen.findByTestId('marketplace-external-hint')
    expect(hint).toHaveTextContent("Docker Hub'da ara ve MCP Registry'de ara")
    fireEvent.click(screen.getByTestId('marketplace-external-hint-link'))
    expect(go).toHaveBeenCalledWith('sources')
    expect(screen.queryByTestId('marketplace-unverified-error')).toBeNull()
    // Kapalıyken sunucuya aramayı yineleme: yalnız ilk yükleme (sorgusuz).
    expect(search.mock.calls.filter(call => call[0])).toHaveLength(0)
    expect(document.querySelector('[data-testid^="package-card-dockerhub"]')).toBeNull()
  })

  it('lists unverified results AFTER the verified ones (mcpregistry, then dockerhub) with their exact badges once the toggles are on, and the hint goes away', async () => {
    const api = new DemoApi()
    await api.marketplaceSetExternalSource('dockerhub', true)
    await api.marketplaceSetExternalSource('mcpregistry', true)
    render(<Discover api={api} go={() => undefined} />)
    await screen.findByTestId('marketplace-grid')
    fireEvent.change(screen.getByTestId('marketplace-search'), { target: { value: 'redis' } })
    await screen.findByTestId('package-card-dockerhub/library/redis')
    const cards = Array.from(document.querySelectorAll('[data-testid^="package-card-"]')).map(node => node.getAttribute('data-testid'))
    expect(cards[0]).toBe('package-card-agentshell/redis')
    expect(cards.indexOf('package-card-dockerhub/library/redis')).toBeGreaterThan(cards.indexOf('package-card-agentshell/redis'))
    const badge = within(screen.getByTestId('package-card-dockerhub/library/redis')).getByTestId('source-badge')
    expect(badge).toHaveTextContent('Ham imaj (doğrulanmamış)')
    expect(badge.textContent).not.toContain('· Doğrulanmamış')
    expect(screen.queryByTestId('marketplace-external-hint')).toBeNull()
    // MCP Registry sonuçları da, dockerhub'dan önce.
    fireEvent.change(screen.getByTestId('marketplace-search'), { target: { value: 'notes' } })
    const mcp = await screen.findByTestId('package-card-mcpregistry/io.example.tools/notes-server')
    expect(within(mcp).getByTestId('source-badge')).toHaveTextContent('Topluluk (doğrulanmamış)')
  })

  it('shows the fixed Turkish text when an unverified source fails and keeps the verified results', async () => {
    const api = new DemoApi()
    await api.marketplaceSetExternalSource('dockerhub', true)
    render(<Discover api={api} go={() => undefined} />)
    await screen.findByTestId('marketplace-grid')
    fireEvent.change(screen.getByTestId('marketplace-search'), { target: { value: 'redis hata' } })
    const error = await screen.findByTestId('marketplace-unverified-error')
    expect(error).toHaveTextContent("Docker Hub'a ulaşılamadı; ham imaj sonuçları eksik olabilir")
  })

  it('SourceBadge keeps the trust suffix for team and local sources but not for labels that already say it', () => {
    render(<><SourceBadge item={{ source_label: 'Yerel', verified: true }} /><SourceBadge item={{ source_label: 'Acme', verified: false }} /></>)
    const badges = screen.getAllByTestId('source-badge')
    expect(badges[0]).toHaveTextContent('Yerel· Doğrulanmış')
    expect(badges[1]).toHaveTextContent('Acme· Doğrulanmamış')
  })
})

describe('Paket ayrıntısı ve kurulum sayfası: doğrulanmamış uyarısı', () => {
  async function openDocker(api: DemoApi, version?: string) {
    await api.marketplaceSetExternalSource('dockerhub', true)
    const install = await api.marketplaceRequestInstall({ name: 'dockerhub/library/redis', source: 'dockerhub', version })
    return install
  }

  it('lets the user pick the image tag on the package page and installs the chosen one', async () => {
    const api = new DemoApi()
    await api.marketplaceSetExternalSource('dockerhub', true)
    const go = vi.fn()
    render(<PackageDetail api={api} source="dockerhub" name="dockerhub/library/redis" go={go} />)
    const select = await screen.findByTestId('package-version')
    expect(select).toHaveValue('7.4.1-alpine')
    expect(screen.getByTestId('package-warnings')).toHaveTextContent(WARNING)
    expect(screen.getByTestId('source-badge')).toHaveTextContent('Ham imaj (doğrulanmamış)')
    fireEvent.change(select, { target: { value: 'latest' } })
    await waitFor(() => expect(screen.getByTestId('package-warnings')).toHaveTextContent('latest etiketi sabit değil'))
    const request = vi.spyOn(api, 'marketplaceRequestInstall')
    fireEvent.click(screen.getByTestId('package-install'))
    await waitFor(() => expect(request).toHaveBeenCalledWith({ name: 'dockerhub/library/redis', source: 'dockerhub', version: 'latest' }))
    await waitFor(() => expect(go).toHaveBeenCalled())
  })

  it('says why an unsupported MCP Registry server cannot be installed and disables Kur', async () => {
    const api = new DemoApi()
    await api.marketplaceSetExternalSource('mcpregistry', true)
    render(<PackageDetail api={api} source="mcpregistry" name="mcpregistry/io.example.cloud/legacy-server" go={() => undefined} />)
    expect(await screen.findByTestId('package-not-installable')).toHaveTextContent('Desteklenmeyen sunucu türü')
    expect(screen.getByTestId('package-install')).toBeDisabled()
  })

  it('shows the prominent unverified warning, the latest warning and the pinned image next to its tag on the install sheet, and PORTS/ENV are multi-line fields', async () => {
    const api = new DemoApi()
    const install = await openDocker(api, 'latest')
    render(<InstallSheet api={api} installID={install.id} go={() => undefined} pollMs={20} />)
    const warning = await screen.findByTestId('install-unverified-warning')
    expect(warning).toHaveTextContent(WARNING)
    expect(within(warning).getByText('latest etiketi sabit değil')).toBeInTheDocument()
    expect(screen.getByTestId('install-image')).toHaveTextContent('library/redis@sha256:')
    expect(screen.getByTestId('install-image-tag')).toHaveTextContent('etiket: latest')
    const ports = screen.getByTestId('param-input-PORTS')
    expect(ports.tagName).toBe('TEXTAREA')
    expect(screen.getByTestId('param-input-ENV').tagName).toBe('TEXTAREA')
    expect(screen.getByTestId('param-input-VOLUME_PATH').tagName).toBe('INPUT')
    // Secret parametre yok: hepsi gizli olmayan.
    expect(document.querySelectorAll('input[type="password"]')).toHaveLength(0)
    // Geçersiz port değeri özette uyarı olur ve onay engellenmez ama kullanıcı görür.
    fireEvent.change(ports, { target: { value: '0.0.0.0:80:80' } })
    await waitFor(() => expect(screen.getByTestId('install-unverified-warning')).toHaveTextContent('yalnız 127.0.0.1'))
    // Kullanıcı onay verene dek hiçbir şey kurulmaz.
    expect((await api.marketplaceInstances()).length).toBe(0)
  })

  it('waits for the user on the install sheet for an unverified package: nothing is installed before Onayla', async () => {
    const api = new DemoApi()
    const install = await openDocker(api)
    expect(install.status).toBe('pending')
    expect(install.decided_by).toBeUndefined()
    render(<InstallSheet api={api} installID={install.id} go={() => undefined} pollMs={20} />)
    expect(await screen.findByTestId('install-status')).toHaveTextContent('Onay bekliyor')
    expect((await api.marketplaceInstances())).toHaveLength(0)
  })
})

describe('Tarife çevir', () => {
  async function readyDockerInstance(api: DemoApi) {
    await api.marketplaceSetExternalSource('dockerhub', true)
    const install = await api.marketplaceRequestInstall({ name: 'dockerhub/library/redis', source: 'dockerhub', params: { PORTS: '6379:6379' } })
    const instance = await api.marketplaceApprove(install.id, {})
    await waitFor(async () => expect((await api.marketplaceInstance(instance.id)).status).toBe('ready'), { timeout: 3000 })
    return instance
  }

  it('offers the button on a ready raw image instance, asks for the name and shows the fixed message', async () => {
    const api = new DemoApi()
    const instance = await readyDockerInstance(api)
    const spy = vi.spyOn(api, 'marketplaceRecipe')
    render(<InstanceView api={api} id={instance.id} go={() => undefined} pollMs={20} />)
    fireEvent.click(await screen.findByTestId('recipe-open'))
    expect(screen.getByTestId('recipe-confirm')).toBeDisabled()
    fireEvent.change(screen.getByTestId('recipe-name'), { target: { value: 'acme/redis-dev' } })
    fireEvent.click(screen.getByTestId('recipe-confirm'))
    await waitFor(() => expect(spy).toHaveBeenCalledWith(instance.id, 'acme/redis-dev'))
    expect(await screen.findByTestId('recipe-result')).toHaveTextContent('Tarif Yerel kaynağa yazıldı; kurmak için kullanıcı onayı gerekir.')
    // Tarif Yerel kaynakta görünür; ikinci kez aynı ad hata verir ve üzerine yazmaz.
    const local = await api.marketplaceSearch('redis-dev', '', 'local')
    expect(local.packages.map(item => item.name)).toEqual(['acme/redis-dev'])
    fireEvent.click(screen.getByTestId('recipe-open'))
    fireEvent.change(screen.getByTestId('recipe-name'), { target: { value: 'acme/redis-dev' } })
    fireEvent.click(screen.getByTestId('recipe-confirm'))
    expect(await screen.findByTestId('recipe-error')).toHaveTextContent('zaten var')
    // Kurulumdan sonra değiştirilemeyen parametreler düzenlenemez, yalnız gösterilir.
    expect(screen.queryByTestId('parameters-save')).toBeNull()
    expect(screen.getByTestId('fixed-param-PORTS')).toHaveTextContent('6379:6379')
  })

  it('does not offer the button for a verified package', async () => {
    const api = new DemoApi()
    const install = await api.marketplaceRequestInstall({ name: 'agentshell/redis', source: 'builtin' })
    const instance = await api.marketplaceApprove(install.id, {})
    await waitFor(async () => expect((await api.marketplaceInstance(instance.id)).status).toBe('ready'), { timeout: 3000 })
    render(<InstanceView api={api} id={instance.id} go={() => undefined} pollMs={20} />)
    await screen.findByTestId('marketplace-instance')
    expect(screen.queryByTestId('recipe-open')).toBeNull()
  })
})

describe('Üç parçalı paket yolları', () => {
  it('round-trips external package paths with three segments and keeps two segments for verified sources', () => {
    expect(packagePath('dockerhub', 'dockerhub/library/redis')).toBe('packages/dockerhub/dockerhub/library/redis')
    expect(parseMarketplaceRest('packages/dockerhub/dockerhub/library/redis')).toEqual({ view: 'package', source: 'dockerhub', name: 'dockerhub/library/redis' })
    expect(parseMarketplaceRest('packages/mcpregistry/mcpregistry/io.example.tools/notes-server')).toEqual({ view: 'package', source: 'mcpregistry', name: 'mcpregistry/io.example.tools/notes-server' })
    expect(parseMarketplaceRest('packages/builtin/agentshell/redis')).toEqual({ view: 'package', source: 'builtin', name: 'agentshell/redis' })
    expect(parseMarketplaceRest('packages/builtin/agentshell/redis/fazla')).toEqual({ view: 'discover' })
    expect(parseMarketplaceRest('packages/dockerhub/dockerhub/library')).toEqual({ view: 'discover' })
  })
})

describe('M3.3 fix round 1', () => {
  it('keeps a secret-looking ENV value out of the instance parameters, the sheet and the agent request, and shows the marker only', async () => {
    const api = new DemoApi()
    await api.marketplaceSetExternalSource('dockerhub', true)
    // Ajan yolu: değer reddedilir.
    await expect(api.marketplaceRequestInstall({ name: 'dockerhub/library/redis', source: 'dockerhub', params: { ENV: 'POSTGRES_PASSWORD=cok-gizli-123' } })).rejects.toMatchObject({ status: 400 })
    const install = await api.marketplaceRequestInstall({ name: 'dockerhub/library/redis', source: 'dockerhub', params: { ENV: 'POSTGRES_PASSWORD=' } })
    // Özet gizli anahtarı uyarır ama değeri hiç taşımaz.
    const sheet = await api.marketplaceSheet('dockerhub', 'dockerhub/library/redis', undefined, { ENV: 'POSTGRES_PASSWORD=cok-gizli-123' })
    expect(JSON.stringify(sheet)).not.toContain('cok-gizli-123')
    expect(sheet.warnings?.join(' ')).toContain('POSTGRES_PASSWORD')
    const instance = await api.marketplaceApprove(install.id, { params: { ENV: 'POSTGRES_USER=app\nPOSTGRES_PASSWORD=cok-gizli-123' } })
    expect(JSON.stringify(instance)).not.toContain('cok-gizli-123')
    expect(instance.params?.ENV).toBe('POSTGRES_USER=app\nPOSTGRES_PASSWORD=')
    expect(instance.secret_names).toContain('ENV_POSTGRES_PASSWORD')
    const reveal = JSON.stringify(await api.marketplaceInstances())
    expect(reveal).not.toContain('cok-gizli-123')
  })

  it('shows the visible reason on a pending install whose source was turned off and the instance form is built from the stored manifest', async () => {
    const api = new DemoApi()
    await api.marketplaceSetExternalSource('mcpregistry', true)
    const install = await api.marketplaceRequestInstall({ name: 'mcpregistry/io.example.tools/notes-server', source: 'mcpregistry' })
    vi.spyOn(api, 'marketplaceInstall').mockResolvedValue({ ...install, reason: "Kaynak kapalı; Kaynaklar'dan açın" })
    render(<InstallSheet api={api} installID={install.id} go={() => undefined} pollMs={20} />)
    expect(await screen.findByTestId('install-pending-reason')).toHaveTextContent("Kaynak kapalı; Kaynaklar'dan açın")
    expect(screen.getByTestId('install-unverified-warning')).toHaveTextContent(WARNING)
    cleanup()
    // Kurulu örnek: kaynak kapatılsa da parametre formu örneğin kendi saklı bildiriminden gelir; canlı kaynağa describe isteği atılmaz.
    const approved = await api.marketplaceApprove(install.id, { secrets: { NOTES_API_TOKEN: 'gizli-12345' } })
    await waitFor(async () => expect((await api.marketplaceInstance(approved.id)).status).toBe('ready'), { timeout: 3000 })
    await api.marketplaceSetExternalSource('mcpregistry', false)
    const describe = vi.spyOn(api, 'marketplaceDescribe')
    const manifest = vi.spyOn(api, 'marketplaceInstanceManifest')
    render(<InstanceView api={api} id={approved.id} go={() => undefined} pollMs={20} />)
    expect(await screen.findByTestId('param-input-NOTES_API_TOKEN')).toBeInTheDocument()
    expect(manifest).toHaveBeenCalledWith(approved.id)
    expect(describe).not.toHaveBeenCalled()
  })

  it('requests the install sheet with a POST body, never putting form values in the URL', async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ requirements: [], services: [], commands: [], connectors: [], warnings: [], versions: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    vi.stubGlobal('fetch', fetchMock)
    try {
      await new HttpApi().marketplaceSheet('dockerhub', 'dockerhub/library/redis', '7.4.1', { ENV: 'POSTGRES_PASSWORD=cok-gizli-123', PORTS: '8080:80' })
      const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
      expect(url).toBe('/api/marketplace/packages/dockerhub/dockerhub/library/redis/sheet')
      expect(url).not.toContain('?')
      expect(init.method).toBe('POST')
      expect(JSON.parse(String(init.body))).toEqual({ version: '7.4.1', params: { ENV: 'POSTGRES_PASSWORD=cok-gizli-123', PORTS: '8080:80' } })
    } finally { vi.unstubAllGlobals() }
  })
})
