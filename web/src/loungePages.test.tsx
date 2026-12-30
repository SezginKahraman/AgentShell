import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { demoLounge, demoLoungeMembers, demoPage } from './api/demoLounge'
import { Diagram } from './diagram'
import { LoungePage } from './loungePage'
import type { LoungePageProps } from './loungePage'
import { PageCard, PagesDialog, PagesSection } from './loungePages'
import type { LoungeMessage, LoungePage as Page } from './types'

// Çizim gerçek mermaid ile yapılır; yalnız yükleme yolu (script etiketi) jsdom'da çalışmaz.
vi.mock('./mermaidEngine', () => ({ loadMermaid: async () => (await import('mermaid')).default }))

const pagesApi = (patch: Partial<Page> = {}) => ({ loungePages: vi.fn(async () => [demoPage()]), loungePage: vi.fn(async (_id: number, version?: number) => ({ ...demoPage(version), ...patch })), deleteLoungePage: vi.fn(async () => undefined), loungePagePDF: vi.fn(async (_id: number, _html: string) => '/d/files/0a1b2c3d/yatak-tipi.pdf') })
const svgOf = (image: HTMLElement) => decodeURIComponent((image as HTMLImageElement).src.replace(/^data:image\/svg\+xml;charset=utf-8,/, ''))

afterEach(cleanup)
beforeEach(() => { document.documentElement.dataset.theme = 'light' })

describe('Diagram', () => {
  it('draws the source as an image with its natural size', async () => {
    render(<Diagram source={'flowchart LR\n  A["Fiyat taraması"] --> B["İndeks"]'} />)
    const svg = svgOf(await screen.findByAltText('Şema'))
    expect(svg).toContain('Fiyat taraması')
    expect(svg).not.toMatch(/^<svg[^>]*width="100%"/)
    fireEvent.click(screen.getByRole('button', { name: 'Büyüt' }))
    expect(screen.getByRole('button', { name: 'Sığdır' })).toBeInTheDocument()
  })
  it('never lets a diagram run or load something', async () => {
    render(<Diagram source={'%%{init: {"securityLevel": "loose", "themeCSS": ".node{background:url(http://evil.test)}"}}%%\nflowchart LR\n  A["<img src=http://evil.test onerror=alert(1)>"] --> B\n  click B "javascript:alert(1)"'} />)
    const svg = svgOf(await screen.findByAltText('Şema'))
    const drawn = new DOMParser().parseFromString(svg, 'image/svg+xml')
    expect(drawn.querySelectorAll('script,image,img,foreignObject')).toHaveLength(0)
    expect(svg).not.toMatch(/href="javascript:|url\(http/)
  })
  it('shows the reason and the source when it cannot be drawn', async () => {
    const report = vi.fn()
    render(<Diagram source={'flowchart LR\n  A[Ödeme (kart)] --> B'} onProblem={report} />)
    const box = await screen.findByTestId('diagram-error')
    expect(box).toHaveTextContent('Bu şema çizilemedi')
    expect(box).toHaveTextContent('A[Ödeme (kart)] --> B')
    fireEvent.click(within(box).getByRole('button', { name: 'Yazarına bildir' }))
    expect(report).toHaveBeenCalledWith(expect.stringContaining('line 2'))
  })
})

describe('PageCard', () => {
  const page = { id: 1, title: 'Akış', version: 2, latest: 2, diagrams: 2 }
  it('says what is inside, and shrinks to a line once a later post updated the page', () => {
    const open = vi.fn()
    const { rerender } = render(<PageCard page={page} onOpen={open} />)
    expect(screen.getByTestId('page-card')).toHaveTextContent('Akış2 şema · sürüm 2 · Aç')
    rerender(<PageCard page={{ ...page, latest: 3 }} onOpen={open} />)
    expect(screen.getByTestId('page-card')).toHaveTextContent('Akış· sonra güncellendi')
    fireEvent.click(screen.getByTestId('page-card'))
    expect(open).toHaveBeenCalled()
  })
})

describe('PagesDialog', () => {
  it('shows text, table and diagram, an older version and the source', async () => {
    const api = pagesApi()
    render(<PagesDialog view={1} api={api} onView={vi.fn()} />)
    const dialog = await screen.findByRole('dialog', { name: 'Yatak tipi seçimi nasıl akıyor' })
    expect(within(dialog).getAllByRole('row')).toHaveLength(4)
    expect(await within(dialog).findByAltText('Şema')).toBeInTheDocument()
    fireEvent.change(within(dialog).getByLabelText('Sürüm'), { target: { value: '1' } })
    expect(await within(dialog).findByText(/Eski bir sürüme bakıyorsun/)).toBeInTheDocument()
    expect(within(dialog).queryByRole('row')).toBeNull()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Son sürümü göster' }))
    await waitFor(() => expect(within(dialog).getAllByRole('row')).toHaveLength(4))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Kaynağı göster' }))
    expect(dialog).toHaveTextContent('```mermaid')
  })
  it('downloads the shown version as a PDF with light drawings', async () => {
    document.documentElement.dataset.theme = 'dark'
    const api = pagesApi(), links: string[] = []
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { links.push(`${this.getAttribute('href')} ${this.download}`) })
    render(<PagesDialog view={1} api={api} onView={vi.fn()} />)
    fireEvent.click(await screen.findByRole('button', { name: 'PDF indir' }))
    await waitFor(() => expect(links).toEqual(['/api/files/0a1b2c3d/yatak-tipi.pdf yatak-tipi.pdf']))
    const [id, html] = api.loungePagePDF.mock.calls[0]
    const paper = new DOMParser().parseFromString(html, 'text/html')
    expect(id).toBe(1)
    expect(paper.documentElement.dataset.theme).toBe('light')
    expect(paper.querySelector('h1')!.textContent).toBe('Yatak tipi seçimi nasıl akıyor')
    expect(paper.querySelectorAll('tr')).toHaveLength(4)
    expect(paper.querySelector('figure img')!.getAttribute('src')).toMatch(/^data:image\/svg/)
    expect(paper.querySelector('button, script')).toBeNull()
    api.loungePagePDF.mockRejectedValueOnce(new Error('Chrome yok'))
    fireEvent.click(await screen.findByRole('button', { name: 'PDF indir' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Chrome yok')
  })
  it('reads the page again when a new version arrives', async () => {
    const api = pagesApi()
    const { rerender } = render(<PagesDialog view={1} latest={2} api={api} onView={vi.fn()} />)
    await screen.findByAltText('Şema')
    rerender(<PagesDialog view={1} latest={3} api={api} onView={vi.fn()} />)
    await waitFor(() => expect(api.loungePage).toHaveBeenCalledTimes(2))
  })
  it('asks before deleting', async () => {
    const api = pagesApi(), view = vi.fn()
    render(<PagesDialog view={1} api={api} onView={view} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Sayfayı sil' }))
    expect(api.deleteLoungePage).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Sil' }))
    await waitFor(() => expect(view).toHaveBeenCalledWith(null))
    expect(api.deleteLoungePage).toHaveBeenCalledWith(1)
  })
  it('lists all pages and says when one is gone', async () => {
    const api = pagesApi(), view = vi.fn()
    const { rerender } = render(<PagesDialog view="all" api={api} onView={view} />)
    fireEvent.click(await screen.findByTestId('page-row'))
    expect(view).toHaveBeenCalledWith(1)
    api.loungePage.mockRejectedValueOnce(new Error('not found'))
    rerender(<PagesDialog view={9} api={api} onView={view} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('silinmiş olabilir')
  })
})

it('the item page box appears only with pages and opens them', async () => {
  const api = pagesApi()
  const { rerender } = render(<PagesSection pages={[]} api={api} onChanged={vi.fn()} />)
  expect(screen.queryByTestId('item-pages')).toBeNull()
  rerender(<PagesSection pages={[demoPage()]} api={api} onChanged={vi.fn()} />)
  fireEvent.click(screen.getByTestId('page-row'))
  expect(await screen.findByRole('dialog', { name: 'Yatak tipi seçimi nasıl akıyor' })).toBeInTheDocument()
})

it('a broken diagram prepares an answer to the author in Meydan', async () => {
  const postLounge = vi.fn(async () => undefined)
  const api = { workDay: vi.fn(async (date: string) => ({ date, lanes: [], alarms: [], week: [] })), ...pagesApi({ content: '```mermaid\nflowchart LR\n  A[Ödeme (kart)] --> B\n```' }), lounge: vi.fn(), postLounge, renameLounge: vi.fn(), loungeDone: vi.fn(async () => []), markLoungeDone: vi.fn(), deleteLoungeMessage: vi.fn(), decideLoungeReply: vi.fn(), setLoungeNotifications: vi.fn(), addFollowUp: vi.fn(), actFollowUp: vi.fn(), pauseFollowUps: vi.fn() } as unknown as LoungePageProps['api']
  const messages: LoungeMessage[] = demoLounge()
  render(<LoungePage api={api} snapshot={{ messages, members: demoLoungeMembers(), page_count: 1 }} onOpenItem={vi.fn()} onOpenChat={vi.fn()} calendar={() => null} calendarHref="/work-items" onSeen={vi.fn()} />)
  expect(screen.getByRole('button', { name: 'Sayfalar (1)' })).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('page-card'))
  fireEvent.click(await screen.findByRole('button', { name: 'Yazarına bildir' }, { timeout: 4000 })) // çizim motoru ilk kez yüklenir
  expect(screen.queryByRole('dialog', { name: /Yatak tipi/ })).toBeNull()
  expect((screen.getByLabelText('Meydana yaz') as HTMLTextAreaElement).value).toContain('şema çizilemedi')
  fireEvent.click(screen.getByRole('button', { name: 'Gönder' }))
  await waitFor(() => expect(postLounge).toHaveBeenCalledWith(expect.stringContaining('şema çizilemedi'), [], messages[0].id))
})
