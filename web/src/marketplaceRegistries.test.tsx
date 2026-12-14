import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DemoApi } from './api/demo'
import { Discover } from './marketplaceDiscover'
import { InstanceView, Installed } from './marketplaceInstalled'
import { Sources } from './marketplaceRegistries'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

const REPO = 'https://git.sirket.example/hotel/enuygun-hotel-registry.git'

async function addThroughForm(url: string, ref = '') {
  fireEvent.change(await screen.findByTestId('registry-url'), { target: { value: url } })
  if (ref) fireEvent.change(screen.getByTestId('registry-ref'), { target: { value: ref } })
  return screen.getByTestId('registry-add')
}

describe('Kaynaklar: ekip kayıt defterleri', () => {
  it('lists the built-in and local sources and starts with an empty registry list and a form', async () => {
    render(<Sources api={new DemoApi()} />)
    expect(await screen.findByTestId('source-builtin')).toBeInTheDocument()
    expect(screen.getByTestId('source-local')).toBeInTheDocument()
    expect(screen.getByTestId('registries-empty')).toBeInTheDocument()
    expect(screen.getByTestId('registry-form')).toHaveTextContent('Git yapılandırmandan yalnız credential.helper aktarılır')
    expect(screen.getByTestId('registry-add')).toBeDisabled()
    // Kimlik doğrulama yalnız sistem: token alanı yok.
    expect(screen.getByTestId('registry-auth')).toBeDisabled()
    expect(screen.queryByText(/token/i, { selector: 'input, label' })).toBeNull()
  })

  it('shows the git command preview from the server without secrets and rejects unsafe addresses live', async () => {
    render(<Sources api={new DemoApi()} />)
    const add = await addThroughForm(REPO, 'release/1.0')
    const command = await screen.findByTestId('registry-command')
    await waitFor(() => expect(command).toHaveTextContent('--branch=release/1.0 -- https://git.sirket.example/hotel/enuygun-hotel-registry.git'))
    expect(command).toHaveTextContent('-c protocol.file.allow=never -c core.hooksPath=/dev/null')
    expect(add).not.toBeDisabled()
    for (const bad of ['file:///tmp/repo', '/tmp/repo', 'ext::sh -c touch /tmp/x', '--upload-pack=x', 'http://git.example.com/x', 'git://git.example.com/x']) {
      fireEvent.change(screen.getByTestId('registry-url'), { target: { value: bad } })
      expect(await screen.findByTestId('registry-preview-error', undefined, { timeout: 2000 })).toBeInTheDocument()
      await waitFor(() => expect(screen.getByTestId('registry-add')).toBeDisabled())
    }
  })

  it('adds a registry, shows its status, count and source, and its packages join Keşfet with the team badge', async () => {
    const api = new DemoApi()
    render(<Sources api={api} />)
    fireEvent.click(await addThroughForm(REPO))
    const card = await screen.findByTestId(/^registry-tr_demo_/)
    expect(card).toHaveAttribute('data-status', 'ok')
    expect(within(card).getByText('Ekip: enuygun-hotel')).toBeInTheDocument()
    expect(within(card).getByTestId(/^registry-count-/)).toHaveTextContent('2 paket')
    expect(within(card).getByTestId(/^registry-url-/)).toHaveTextContent(REPO)
    expect(within(card).getByTestId(/^registry-status-/)).toHaveTextContent('Güncel')
    // Arama kaynağı olarak da listelenir.
    expect(document.querySelector('[data-testid^="source-team:tr_"]')).toHaveTextContent('Ekip: enuygun-hotel')
    // Form temizlendi.
    expect(screen.getByTestId('registry-url')).toHaveValue('')
    cleanup()
    render(<Discover api={api} go={() => undefined} />)
    const packageCard = await screen.findByTestId('package-card-hotel/jira-mcp')
    expect(within(packageCard).getByTestId('source-badge')).toHaveTextContent('Ekip: enuygun-hotel')
    expect(within(packageCard).getByTestId('source-badge')).toHaveTextContent('Doğrulanmış')
  })

  it('keeps a failed registry visible with its error, and Yenile retries', async () => {
    const api = new DemoApi()
    render(<Sources api={api} />)
    fireEvent.click(await addThroughForm('https://git.sirket.example/bozuk/depo.git'))
    const card = await screen.findByTestId(/^registry-tr_demo_/)
    expect(card).toHaveAttribute('data-status', 'error')
    expect(within(card).getByTestId(/^registry-error-/)).toHaveTextContent('git çekilemedi')
    expect(within(card).getByTestId(/^registry-name-/)).toHaveTextContent('Ad ilk başarılı çekmeden sonra belli olur')
    // Arama uyarısı olarak da görünür.
    expect(await screen.findByTestId('source-warning')).toHaveTextContent('çekilemedi')
    fireEvent.click(within(card).getByTestId(/^registry-refresh-/))
    await waitFor(() => expect(within(screen.getByTestId(/^registry-tr_demo_/)).getByTestId(/^registry-error-/)).toBeInTheDocument())
  })

  it('toggles auto-approve from the card, and the same address and ref cannot be added twice', async () => {
    const api = new DemoApi()
    const spy = vi.spyOn(api, 'marketplaceRegistryAutoApprove')
    render(<Sources api={api} />)
    fireEvent.click(await addThroughForm(REPO))
    const card = await screen.findByTestId(/^registry-tr_demo_/)
    const toggle = within(card).getByTestId(/^registry-auto-/)
    expect(toggle).not.toBeChecked()
    fireEvent.click(toggle)
    await waitFor(() => expect(screen.getByTestId(/^registry-auto-/)).toBeChecked())
    expect(spy).toHaveBeenCalledWith(expect.stringMatching(/^tr_demo_/), true)
    fireEvent.click(await addThroughForm(REPO))
    expect(await screen.findByTestId('registry-add-error')).toHaveTextContent('zaten ekli')
  })

  it('removes a registry after confirmation and installed instances then say "kaynak kaldırıldı" without being uninstalled', async () => {
    const api = new DemoApi()
    const added = await api.marketplaceRegistryAdd({ url: REPO })
    const install = await api.marketplaceRequestInstall({ name: 'hotel/aciklama', source: added.source })
    const instance = await api.marketplaceApprove(install.id, {})
    render(<Sources api={api} />)
    const card = await screen.findByTestId(`registry-${added.id}`)
    fireEvent.click(within(card).getByTestId(`registry-remove-${added.id}`))
    const dialog = await screen.findByTestId('registry-remove-dialog')
    expect(dialog).toHaveTextContent('kurulmuş paketler')
    expect(dialog).toHaveTextContent('kaynak kaldırıldı')
    fireEvent.click(within(dialog).getByTestId('registry-remove-confirm'))
    await waitFor(() => expect(screen.queryByTestId(`registry-${added.id}`)).toBeNull())
    expect(screen.getByTestId('registries-empty')).toBeInTheDocument()
    cleanup()
    // Örnek duruyor ve işaretli.
    render(<Installed api={api} go={() => undefined} />)
    expect(await screen.findByTestId(`source-removed-${instance.id}`)).toHaveTextContent('kaynak kaldırıldı')
    cleanup()
    render(<InstanceView api={api} id={instance.id} go={() => undefined} pollMs={50} />)
    expect(await screen.findByTestId('instance-source-removed')).toBeInTheDocument()
  })

  it('auto-approves an eligible request from a registry with the toggle on and leaves secret-needing packages pending', async () => {
    const api = new DemoApi()
    const added = await api.marketplaceRegistryAdd({ url: REPO })
    const pending = await api.marketplaceRequestInstall({ name: 'hotel/aciklama', source: added.source })
    expect(pending.status).toBe('pending')
    await api.marketplaceRegistryAutoApprove(added.id, true)
    const auto = await api.marketplaceRequestInstall({ name: 'hotel/aciklama', source: added.source })
    expect(auto).toMatchObject({ status: 'approved', decided_by: `auto:${added.id}` })
    expect(auto.instance_id).toBeTruthy()
    const secret = await api.marketplaceRequestInstall({ name: 'hotel/jira-mcp', source: added.source })
    expect(secret.status).toBe('pending')
    // Ajan parametre verirse onay panelden beklenir.
    const withParams = await api.marketplaceRequestInstall({ name: 'hotel/aciklama', source: added.source, params: { BOLGE: 'us' } })
    expect(withParams.status).toBe('pending')
  })

  it('states exactly what auto-approve covers and that the source id is the registry id, not its name', async () => {
    const api = new DemoApi()
    render(<Sources api={api} />)
    fireEvent.click(await addThroughForm(REPO))
    const card = await screen.findByTestId(/^registry-tr_demo_/)
    expect(card).toHaveTextContent('Yalnız yerel süreç başlatmayan ve imaj çekmeyen (katalog, uzak MCP) paketler, ajan parametre vermediyse ve gizli değer gerekmiyorsa onay beklemeden kurulur.')
    const added = (await api.marketplaceSources()).registries[0]
    expect(added.source).toBe(`team:${added.id}`)
    expect(added.source).not.toContain(added.name)
  })
})
