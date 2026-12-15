import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DemoApi } from './api/demo'
import { Installed, InstanceView } from './marketplaceInstalled'
import { parseMarketplaceRest, updateLabel, updatePath } from './marketplaceKit'
import { UpdateSheet } from './marketplaceUpdate'
import type { MarketplaceInstance, MarketplaceUpdatePlan } from './types'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

// installedEcho demo platformda acme/echo-api'yi kurar (gizli anahtarı panelde girerek) ve hazır olmasını bekler.
async function installedEcho(api: DemoApi): Promise<MarketplaceInstance> {
  const install = await api.marketplaceRequestInstall({ name: 'acme/echo-api', source: 'local' })
  const instance = await api.marketplaceApprove(install.id, { secrets: { API_TOKEN: 'demo-gizli-anahtar' } })
  await waitFor(async () => expect((await api.marketplaceInstance(instance.id)).status).toBe('ready'), { timeout: 4000 })
  return api.marketplaceInstance(instance.id)
}

const basePlan = async (api: DemoApi, id: string): Promise<MarketplaceUpdatePlan> => api.marketplaceUpdatePlan(id)

describe('update helpers', () => {
  it('routes the update sheet and labels the update kinds', () => {
    expect(parseMarketplaceRest(updatePath('pk_1'))).toEqual({ view: 'update', id: 'pk_1' })
    expect(parseMarketplaceRest('installed/pk_1')).toEqual({ view: 'instance', id: 'pk_1' })
    expect(updateLabel('1.2.0', { version: '1.3.0', same_version: false })).toBe('v1.2.0 → v1.3.0')
    expect(updateLabel('1.2.0', { version: '1.2.0', same_version: true })).toBe('Aynı sürüm, içerik değişmiş')
  })
})

describe('Kurulu: güncelleme rozeti', () => {
  it('shows "Güncelleme var" on instances with an update, "Kaynakta artık yok" for a gone source, and nothing otherwise', async () => {
    const api = new DemoApi()
    const base = { name: 'acme/x', version: '1.0.0', source: 'local', digest: 'sha256:a', status: 'ready' as const, created_at: '2026-12-14T10:00:00Z', updated_at: '2026-12-14T10:00:00Z', connection: [] }
    const list: MarketplaceInstance[] = [
      { ...base, id: 'pk_up', short_id: 'aaaaaa', update_available: { version: '1.1.0', digest: 'sha256:b', same_version: false } },
      { ...base, id: 'pk_same', short_id: 'bbbbbb', update_available: { version: '1.0.0', digest: 'sha256:c', same_version: true } },
      { ...base, id: 'pk_gone', short_id: 'cccccc', source_gone: true },
      { ...base, id: 'pk_plain', short_id: 'dddddd' },
    ]
    vi.spyOn(api, 'marketplaceInstances').mockResolvedValue(list)
    render(<Installed api={api} go={() => undefined} />)
    expect(await screen.findByTestId('update-badge-pk_up')).toHaveTextContent('Güncelleme var')
    expect(screen.getByTestId('update-badge-pk_same')).toHaveAttribute('title', 'Aynı sürüm, içerik değişmiş')
    expect(screen.getByTestId('source-gone-pk_gone')).toHaveTextContent('Kaynakta artık yok')
    expect(screen.queryByTestId('update-badge-pk_plain')).toBeNull()
    expect(screen.queryByTestId('source-gone-pk_plain')).toBeNull()
  })
})

describe('Örnek sayfası', () => {
  it('offers Güncelle for an update, shows the last failed update and the history, and routes to the update sheet', async () => {
    const api = new DemoApi()
    const base: MarketplaceInstance = { id: 'pk_1', short_id: 'abcdef', name: 'acme/echo-api', version: '1.0.0', source: 'local', digest: 'sha256:a', status: 'ready', created_at: '2026-12-14T10:00:00Z', updated_at: '2026-12-14T10:00:00Z', connection: [],
      update_available: { version: '1.1.0', digest: 'sha256:b', same_version: false }, update_error: 'güncelleme başarısız, önceki sürüme (1.0.0) dönüldü: imaj çekilemedi',
      history: [{ at: '2026-12-13T09:00:00Z', text: '0.9.0 → 1.0.0 güncellendi' }] }
    vi.spyOn(api, 'marketplaceInstance').mockResolvedValue(base)
    const go = vi.fn()
    render(<InstanceView api={api} id="pk_1" go={go} pollMs={20} />)
    const button = await screen.findByTestId('update-open')
    expect(button).toHaveTextContent('Güncelle')
    expect(button).toHaveTextContent('v1.0.0 → v1.1.0')
    expect(screen.getByTestId('instance-update-error')).toHaveTextContent('hâlâ v1.0.0 sürümündesin')
    expect(screen.getByTestId('instance-update-error')).toHaveTextContent('imaj çekilemedi')
    expect(screen.getByTestId('history-line')).toHaveTextContent('0.9.0 → 1.0.0 güncellendi')
    fireEvent.click(button)
    expect(go).toHaveBeenCalledWith('installed/pk_1/update')
  })

  it('shows no Güncelle button without an update and an info note when the source is gone', async () => {
    const api = new DemoApi()
    const base: MarketplaceInstance = { id: 'pk_2', short_id: 'fedcba', name: 'acme/x', version: '1.0.0', source: 'local', digest: 'sha256:a', status: 'ready', created_at: '2026-12-14T10:00:00Z', updated_at: '2026-12-14T10:00:00Z', connection: [], source_gone: true }
    vi.spyOn(api, 'marketplaceInstance').mockResolvedValue(base)
    render(<InstanceView api={api} id="pk_2" go={() => undefined} pollMs={20} />)
    expect(await screen.findByTestId('instance-source-gone')).toHaveTextContent('Kaynakta artık yok')
    expect(screen.queryByTestId('update-open')).toBeNull()
  })
})

describe('Güncelleme sayfası', () => {
  it('shows escalations FIRST, then the structural diff, the collapsible text diff, the file list and the parameters', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    const sheet = await screen.findByTestId('update-sheet')
    const order = ['update-escalations', 'update-changes', 'update-text-diff', 'update-files', 'update-parameters'].map(id => screen.getByTestId(id))
    for (let i = 1; i < order.length; i++) expect(order[i - 1].compareDocumentPosition(order[i]) & Node.DOCUMENT_POSITION_FOLLOWING, `${i}`).toBeTruthy()
    // Yetki artışı bloğu hemen başlıktan sonra, kurulum özeti blokları ise en sonda.
    const blocks = Array.from(sheet.querySelectorAll('section[data-testid]')).map(node => node.getAttribute('data-testid'))
    expect(blocks.slice(0, 2)).toEqual(['update-escalations', 'update-changes'])
    expect(blocks.indexOf('install-runs')).toBeGreaterThan(blocks.indexOf('update-parameters'))
    const escalations = screen.getAllByTestId('update-escalation')
    expect(escalations.map(row => row.textContent)).toEqual(expect.arrayContaining([expect.stringContaining('yeni ya da değişen imaj'), expect.stringContaining('yeni zorunlu parametre')]))
    expect(escalations.every(row => row.getAttribute('data-escalation') === 'true')).toBe(true)
    expect(screen.getByTestId('update-versions')).toHaveTextContent('v1.0.0')
    expect(screen.getByTestId('update-versions')).toHaveTextContent('v1.1.0')
    // Metin farkı katlanır.
    expect(screen.queryByTestId('update-diff-text')).toBeNull()
    fireEvent.click(screen.getByTestId('update-diff-toggle'))
    expect(screen.getByTestId('update-diff-text')).toHaveTextContent('+version: 1.1.0')
    fireEvent.click(screen.getByTestId('update-diff-toggle'))
    expect(screen.queryByTestId('update-diff-text')).toBeNull()
    expect(screen.getByTestId('update-files-added')).toHaveTextContent('nginx.conf')
    expect(screen.getByTestId('update-files-changed')).toHaveTextContent('compose.yaml')
    // Parametreler: korunan gizli değer gösterilmez, yalnız "değer korunuyor".
    expect(screen.getByTestId('update-param-API_TOKEN')).toHaveTextContent('değer korunuyor')
    expect(screen.getByTestId('update-param-REGION')).toHaveAttribute('data-state', 'removed')
    expect(document.body.textContent).not.toContain('demo-gizli-anahtar')
  })

  it('shows "Yetki artışı yok" when nothing escalates and still lists the other changes', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    const plan = await basePlan(api, instance.id)
    vi.spyOn(api, 'marketplaceUpdatePlan').mockResolvedValue({ ...plan, permissions: { escalations: [], changes: [{ kind: 'removed', area: 'parameter', label: 'REGION', old: 'choice', escalation: false }] }, inputs: [], parameters: [] })
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    expect(await screen.findByTestId('update-no-escalation')).toHaveTextContent('Yetki artışı yok')
    expect(screen.queryByTestId('update-escalation')).toBeNull()
    expect(screen.getAllByTestId('update-change')).toHaveLength(1)
    expect(screen.getByTestId('update-apply')).not.toBeDisabled()
  })

  it('needs the escalation acknowledgement only when there are escalations, and shows the capped compose file diff under the file list', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    const plan = await basePlan(api, instance.id)
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    const ack = await screen.findByTestId('update-ack')
    expect(ack).toHaveAccessibleName('Yetki artışlarını okudum')
    expect(ack).not.toBeChecked()
    fireEvent.change(screen.getByTestId('param-input-BOLGE'), { target: { value: 'eu' } })
    expect(screen.getByTestId('update-apply')).toBeDisabled()
    fireEvent.click(ack)
    await waitFor(() => expect(screen.getByTestId('update-apply')).not.toBeDisabled())
    fireEvent.click(ack)
    await waitFor(() => expect(screen.getByTestId('update-apply')).toBeDisabled())
    // Compose farkı dosya listesinin altında, katlanır.
    const files = screen.getByTestId('update-files')
    expect(within(files).getByTestId('update-file-diff')).toHaveAttribute('data-path', 'compose.yaml')
    expect(screen.queryByTestId('update-file-diff-text')).toBeNull()
    fireEvent.click(within(files).getByTestId('update-file-diff-toggle'))
    expect(screen.getByTestId('update-file-diff-text')).toHaveTextContent('+ image: nginx:1.27.2')
    expect(screen.queryByTestId('update-file-diff-truncated')).toBeNull()
    cleanup()
    // Kesilmiş fark uyarı gösterir.
    vi.spyOn(api, 'marketplaceUpdatePlan').mockResolvedValue({ ...plan, file_diffs: [{ path: 'compose.yaml', text: '+x', truncated: true, changed: true }] })
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    fireEvent.click(await screen.findByTestId('update-file-diff-toggle'))
    expect(screen.getByTestId('update-file-diff-truncated')).toHaveTextContent('64 KiB')
  })

  it('keeps Güncellemeyi uygula disabled until the new required parameter is filled and sends exactly the target digest it received', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    const plan = await basePlan(api, instance.id)
    const spy = vi.spyOn(api, 'marketplaceUpdateApply')
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    const apply = await screen.findByTestId('update-apply')
    expect(apply).toBeDisabled()
    expect(screen.getByTestId('update-missing')).toHaveTextContent('BOLGE')
    fireEvent.change(screen.getByTestId('param-input-BOLGE'), { target: { value: 'eu' } })
    // Parametre dolu ama yetki artışları okunmadı: düğme hâlâ kapalı.
    expect(screen.getByTestId('update-apply')).toBeDisabled()
    expect(screen.getByTestId('update-ack-missing')).toHaveTextContent('yetki artışlarını okuduğunu işaretle')
    fireEvent.click(screen.getByTestId('update-ack'))
    await waitFor(() => expect(screen.getByTestId('update-apply')).not.toBeDisabled())
    fireEvent.click(screen.getByTestId('update-apply'))
    await waitFor(() => expect(spy).toHaveBeenCalled())
    expect(spy).toHaveBeenCalledWith(instance.id, { target_digest: plan.target.digest, params: { BOLGE: 'eu' }, secrets: {} })
    // Uygulama biter: başarı, yeni sürüm, kurulu sayfasına bağlantı.
    expect(await screen.findByTestId('update-success', undefined, { timeout: 4000 })).toHaveTextContent('Güncellendi: v1.1.0')
    expect(screen.getByTestId('update-sheet')).toHaveAttribute('data-state', 'updated')
    const after = await api.marketplaceInstance(instance.id)
    expect(after.version).toBe('1.1.0')
    expect(after.history?.[0].text).toBe('1.0.0 → 1.1.0 güncellendi')
    expect(after.update_available).toBeUndefined()
  })

  it('shows the 409 message clearly and Farkı yeniden oku reads the diff again with the new digest', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    fireEvent.change(await screen.findByTestId('param-input-BOLGE'), { target: { value: 'eu' } })
    const first = (await basePlan(api, instance.id)).target.digest
    // Kaynak, kullanıcı farka bakarken değişir.
    api.installDemoHook()
    ;(window as unknown as { __agentshellDemo: { moveUpdateSource: () => void } }).__agentshellDemo.moveUpdateSource()
    const planSpy = vi.spyOn(api, 'marketplaceUpdatePlan')
    fireEvent.click(screen.getByTestId('update-ack'))
    fireEvent.click(screen.getByTestId('update-apply'))
    const error = await screen.findByTestId('update-error')
    expect(error).toHaveTextContent('gördüğün fark güncel değil, farkı yeniden incele')
    expect(screen.getByTestId('update-sheet')).toHaveAttribute('data-state', 'review')
    expect((await basePlan(api, instance.id)).target.digest).not.toBe(first)
    fireEvent.click(screen.getByTestId('update-reload'))
    await waitFor(() => expect(planSpy.mock.calls.length).toBeGreaterThanOrEqual(2))
    await waitFor(() => expect(screen.queryByTestId('update-error')).toBeNull())
    // Yeniden okunan özetle uygulanabilir.
    fireEvent.change(await screen.findByTestId('param-input-BOLGE'), { target: { value: 'eu' } })
    fireEvent.click(screen.getByTestId('update-ack'))
    fireEvent.click(screen.getByTestId('update-apply'))
    expect(await screen.findByTestId('update-success', undefined, { timeout: 4000 })).toBeInTheDocument()
    delete (window as unknown as { __agentshellDemo?: unknown }).__agentshellDemo
  })

  it('a failed update shows the error and says the instance is still on the old version', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    fireEvent.change(await screen.findByTestId('param-input-BOLGE'), { target: { value: 'hata' } })
    fireEvent.click(screen.getByTestId('update-ack'))
    fireEvent.click(screen.getByTestId('update-apply'))
    const failure = await screen.findByTestId('update-failure', undefined, { timeout: 4000 })
    expect(failure).toHaveTextContent('hâlâ v1.0.0 sürümündesin')
    expect(screen.getByTestId('update-failure-reason')).toHaveTextContent('imaj çekilemedi')
    expect(screen.getByTestId('update-sheet')).toHaveAttribute('data-state', 'failed')
    expect((await api.marketplaceInstance(instance.id)).version).toBe('1.0.0')
  })

  it('says so when there is no update (404) and never offers the apply button', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    vi.spyOn(api, 'marketplaceUpdatePlan').mockRejectedValue(Object.assign(new Error('bu paket için güncelleme yok'), { status: 404 }))
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    expect(await screen.findByTestId('update-none')).toHaveTextContent('Bu paket için güncelleme yok')
    expect(screen.queryByTestId('update-apply')).toBeNull()
  })

  it('a missing-parameter 422 from the server is shown with the parameter names', async () => {
    const api = new DemoApi()
    const instance = await installedEcho(api)
    vi.spyOn(api, 'marketplaceUpdateApply').mockRejectedValue(Object.assign(new Error('zorunlu parametre eksik: BOLGE'), { status: 422, body: { error: 'zorunlu parametre eksik: BOLGE', missing: ['BOLGE'] } }))
    render(<UpdateSheet api={api} instanceID={instance.id} go={() => undefined} pollMs={20} />)
    fireEvent.change(await screen.findByTestId('param-input-BOLGE'), { target: { value: 'eu' } })
    fireEvent.click(screen.getByTestId('update-ack'))
    fireEvent.click(screen.getByTestId('update-apply'))
    const error = await screen.findByTestId('update-error')
    expect(within(error).getByText(/Eksik parametre: BOLGE/)).toBeInTheDocument()
    expect(screen.queryByTestId('update-reload')).toBeNull()
  })
})
