import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DemoApi } from './api/demo'
import { AuthoringApprovalSheet, DRY_RUN_NOTICE, PendingAuthoringStrip, TEST_NOTICE } from './marketplaceAuthoring'
import { authoringPath, parseMarketplaceRest } from './marketplaceKit'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

describe('authoring approval routing', () => {
  it('routes authoring/<id> to the approval sheet', () => {
    expect(authoringPath('aa_1')).toBe('authoring/aa_1')
    expect(parseMarketplaceRest(authoringPath('aa_1'))).toEqual({ view: 'authoring', id: 'aa_1' })
    expect(parseMarketplaceRest('authoring/aa%5F2')).toEqual({ view: 'authoring', id: 'aa_2' })
  })
})

describe('dry-run approval sheet', () => {
  it('says a process starts or a URL is contacted, lists what runs and approves once without asking for secrets', async () => {
    const api = new DemoApi()
    const approve = vi.spyOn(api, 'marketplaceAuthoringApprove')
    render(<AuthoringApprovalSheet api={api} approvalID="aa_demo_dry" go={vi.fn()} />)
    expect(await screen.findByTestId('authoring-title')).toHaveTextContent('Deneme çalıştırması')
    expect(screen.getByTestId('authoring-notice')).toHaveTextContent(DRY_RUN_NOTICE)
    expect(screen.getByTestId('authoring-notice')).not.toHaveTextContent(TEST_NOTICE)
    expect(screen.getByTestId('authoring-requester')).toHaveTextContent('Ajan: Claude Code')
    expect(screen.getByTestId('authoring-status')).toHaveTextContent('Onay bekliyor')
    expect(screen.getByTestId('authoring-digest')).toHaveTextContent('acme/notlar-mcp · v0.1.0 · sha256:')
    expect(within(screen.getByTestId('authoring-summary')).getByTestId('authoring-summary-line')).toHaveTextContent('Süreç başlatılır (notlar): npx -y notlar-mcp@1.0.0')
    expect(screen.queryByTestId('authoring-secrets')).toBeNull()
    expect(screen.queryByTestId('authoring-params')).toBeNull()
    fireEvent.click(screen.getByTestId('authoring-approve'))
    await waitFor(() => expect(screen.getByTestId('authoring-approved')).toBeInTheDocument())
    expect(approve).toHaveBeenCalledWith('aa_demo_dry', {})
    expect(screen.getByTestId('authoring-sheet')).toHaveAttribute('data-status', 'approved')
    expect(screen.getByTestId('authoring-approved')).toHaveTextContent('deneme çalıştırması başlar')
    expect(screen.queryByTestId('authoring-approve')).toBeNull()
  })

  it('rejects without running anything', async () => {
    const api = new DemoApi()
    const reject = vi.spyOn(api, 'marketplaceAuthoringReject')
    const approve = vi.spyOn(api, 'marketplaceAuthoringApprove')
    render(<AuthoringApprovalSheet api={api} approvalID="aa_demo_dry" go={vi.fn()} />)
    fireEvent.click(await screen.findByTestId('authoring-reject'))
    await waitFor(() => expect(screen.getByTestId('authoring-rejected')).toHaveTextContent('hiçbir şey çalıştırılmadı'))
    expect(reject).toHaveBeenCalledWith('aa_demo_dry')
    expect(approve).not.toHaveBeenCalled()
  })

  it('shows a readable error when the approval no longer exists', async () => {
    render(<AuthoringApprovalSheet api={new DemoApi()} approvalID="aa_yok" go={vi.fn()} />)
    expect(await screen.findByTestId('marketplace-error')).toHaveTextContent('onay isteği bulunamadı')
  })
})

describe('test-install approval sheet', () => {
  it('says the test install is removed afterwards, shows images, ports and parameters, and needs the secret before approving', async () => {
    const api = new DemoApi()
    const approve = vi.spyOn(api, 'marketplaceAuthoringApprove')
    render(<AuthoringApprovalSheet api={api} approvalID="aa_demo_test" go={vi.fn()} />)
    expect(await screen.findByTestId('authoring-title')).toHaveTextContent('Deneme kurulumu')
    expect(screen.getByTestId('authoring-notice')).toHaveTextContent(TEST_NOTICE)
    expect(TEST_NOTICE).toBe('Deneme kurulumu: bitince kaldırılır')
    const lines = screen.getAllByTestId('authoring-summary-line').map(node => node.textContent)
    expect(lines).toEqual(['Konteyner: cache (imaj: redis:7.4.1-alpine)', 'Yayınlanan portlar rastgele boş 127.0.0.1 portlarına eşlenir'])
    expect(screen.getByTestId('authoring-param-CACHE_PORT')).toHaveTextContent('6379')
    // Gizli parametre zorunlu: boşken onay kapalı ve eksik adı söyler.
    const secret = screen.getByTestId('authoring-secret-API_KEY') as HTMLInputElement
    expect(secret.type).toBe('password')
    expect(screen.getByTestId('authoring-approve')).toBeDisabled()
    expect(screen.getByTestId('authoring-missing')).toHaveTextContent('API_KEY')
    fireEvent.change(secret, { target: { value: 'onay-ekraninda-girilen-anahtar' } })
    expect(screen.getByTestId('authoring-approve')).toBeEnabled()
    fireEvent.click(screen.getByTestId('authoring-approve'))
    await waitFor(() => expect(screen.getByTestId('authoring-approved')).toHaveTextContent('deneme kurulumu çalışır'))
    expect(approve).toHaveBeenCalledWith('aa_demo_test', { API_KEY: 'onay-ekraninda-girilen-anahtar' })
    // Onaydan sonra gizli değer sayfada hiçbir yerde kalmaz.
    expect(screen.queryByTestId('authoring-secret-API_KEY')).toBeNull()
    expect(document.body.innerHTML).not.toContain('onay-ekraninda-girilen-anahtar')
  })

  it('shows the server error and keeps the sheet pending when the approval fails', async () => {
    const api = new DemoApi()
    vi.spyOn(api, 'marketplaceAuthoringApprove').mockRejectedValue(new Error('zorunlu parametre eksik: API_KEY'))
    render(<AuthoringApprovalSheet api={api} approvalID="aa_demo_test" go={vi.fn()} />)
    fireEvent.change(await screen.findByTestId('authoring-secret-API_KEY'), { target: { value: 'x1234567' } })
    fireEvent.click(screen.getByTestId('authoring-approve'))
    expect(await screen.findByTestId('authoring-error')).toHaveTextContent('zorunlu parametre eksik')
    expect(screen.getByTestId('authoring-sheet')).toHaveAttribute('data-status', 'pending')
  })
})

describe('pending authoring strip', () => {
  it('lists pending authoring approvals on Kurulu with an inspect link and a reject button per row', async () => {
    const api = new DemoApi()
    const go = vi.fn()
    const reject = vi.spyOn(api, 'marketplaceAuthoringReject')
    render(<PendingAuthoringStrip api={api} go={go} />)
    const strip = await screen.findByTestId('authoring-pending-strip')
    expect(strip).toHaveTextContent('Bekleyen yazım onayları')
    expect(within(strip).getAllByRole('listitem')).toHaveLength(2)
    expect(screen.getByTestId('authoring-pending-aa_demo_dry')).toHaveTextContent('Deneme çalıştırması')
    expect(screen.getByTestId('authoring-pending-aa_demo_test')).toHaveTextContent('acme/onbellek')
    fireEvent.click(screen.getByTestId('authoring-strip-open-aa_demo_test'))
    expect(go).toHaveBeenCalledWith('authoring/aa_demo_test')
    fireEvent.click(screen.getByTestId('authoring-strip-reject-aa_demo_dry'))
    await waitFor(() => expect(screen.queryByTestId('authoring-pending-aa_demo_dry')).toBeNull())
    expect(reject).toHaveBeenCalledWith('aa_demo_dry')
    expect(screen.getByTestId('authoring-pending-aa_demo_test')).toBeInTheDocument()
  })

  it('renders nothing when no approval is pending and keeps the row with an error when rejecting fails', async () => {
    const api = new DemoApi()
    vi.spyOn(api, 'marketplaceAuthoringApprovals').mockResolvedValue([])
    const { container } = render(<PendingAuthoringStrip api={api} go={vi.fn()} />)
    await waitFor(() => expect(api.marketplaceAuthoringApprovals).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
    cleanup()
    const failing = new DemoApi()
    vi.spyOn(failing, 'marketplaceAuthoringReject').mockRejectedValue(new Error('sunucu hatası'))
    render(<PendingAuthoringStrip api={failing} go={vi.fn()} />)
    fireEvent.click(await screen.findByTestId('authoring-strip-reject-aa_demo_dry'))
    expect(await screen.findByTestId('authoring-strip-error')).toHaveTextContent('sunucu hatası')
    expect(screen.getByTestId('authoring-pending-aa_demo_dry')).toBeInTheDocument()
  })

  it('shows an expired request as expired on its sheet', async () => {
    const api = new DemoApi()
    vi.spyOn(api, 'marketplaceAuthoringApproval').mockResolvedValue({ id: 'aa_old', kind: 'dry_run', name: 'acme/eski', version: '0.1.0', digest: 'sha256:' + 'c3'.repeat(32), requested_by: 'ajan', status: 'expired', created_at: '2026-12-15T08:00:00Z' })
    render(<AuthoringApprovalSheet api={api} approvalID="aa_old" go={vi.fn()} />)
    expect(await screen.findByTestId('authoring-expired')).toHaveTextContent('süresi doldu')
    expect(screen.getByTestId('authoring-status')).toHaveTextContent('Süresi doldu')
    expect(screen.queryByTestId('authoring-approve')).toBeNull()
  })
})
