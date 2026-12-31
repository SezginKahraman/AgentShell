import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { centreOn, END_BOX, firstView, fitFlows, layoutFlows, STEP_BOX } from './flowLayout'
import { type FlowApi, FlowsPage } from './flows'
import type { Flow, FlowPatch, Watcher } from './types'

const models = [{ id: 'claude-haiku-5-5', name: 'Haiku 5.5' }, { id: 'claude-sonnet-5-6', name: 'Sonnet 5.6' }, { id: 'claude-opus-5-6', name: 'Opus 5.6' }]
const slack: Flow = { name: 'slack', title: 'Slack', builtin: true, when: '3 dakikada bir', result: 'Onayına taslak koyar', updated_at: 't0', steps: [
  { id: 'look', title: 'Mesajlara bakar', model: 'claude-haiku-5-5', effort: 'low', fixed: true },
  { id: 'draft', title: 'Taslağı yazar', model: 'claude-opus-5-6', effort: 'high', fixed: true, open: true },
  { id: 'adim-1', title: 'Kontrol', model: 'claude-sonnet-5-6', effort: 'medium', instruction: 'Denetle.' },
] }
const takip: Flow = { name: 'takip', title: 'Takip saati', builtin: true, updated_at: 't0', steps: [{ id: 'check', title: 'Takibe bakar', model: 'claude-sonnet-5-6', effort: 'high', fixed: true }] }
const own: Flow = { name: 'sabah', title: 'Sabah özeti', mode: 'shadow', at: ['09:00'], output: 'notify', updated_at: 't0', steps: [
  { id: 'adim-1', title: 'Bakar', model: 'claude-haiku-5-5', effort: 'low', instruction: 'Listele.' },
  { id: 'adim-2', title: 'Özetler', model: 'claude-sonnet-5-6', effort: 'medium', instruction: 'Özetle.' },
] }

function server(...initial: Flow[]) {
  let list = structuredClone(initial), version = 0
  return {
    flows: vi.fn(async () => ({ flows: structuredClone(list), models, efforts: ['low', 'medium', 'high'], runner: true })),
    saveFlow: vi.fn(async (name: string, patch: FlowPatch) => {
      const { seen: _, ...changes } = patch
      const next = { ...list.find(flow => flow.name === name)!, ...changes, updated_at: `t${++version}` } as Flow
      next.steps = next.steps.map(step => ({ ...step, id: step.id || `yeni-${version}` }))
      list = list.map(flow => flow.name === name ? next : flow)
      return structuredClone(next)
    }),
    deleteFlow: vi.fn(async () => undefined),
    tryFlow: vi.fn(async (name: string): Promise<Flow> => ({ ...list.find(flow => flow.name === name)!, trial: { requested_at: '2026-12-31T10:00:00Z' } })),
    decideFlowProposal: vi.fn(async (name: string): Promise<Flow> => list.find(flow => flow.name === name)!),
  } satisfies FlowApi
}

const open = async (api: FlowApi, watchers?: Watcher[]) => {
  const view = render(<FlowsPage api={api} refreshToken={0} onTell={() => undefined} watchers={watchers} />)
  await screen.findByTestId('flow-canvas')
  return view
}
const lane = (name: string) => within(screen.getByTestId(`flow-${name}`))
const panel = () => within(screen.getByTestId('flow-panel'))

beforeEach(() => Object.defineProperty(window, 'matchMedia', { configurable: true, value: (query: string) => ({ matches: query === '(min-width: 880px)', media: query, addEventListener: () => undefined, removeEventListener: () => undefined }) }))
afterEach(() => { cleanup(); vi.restoreAllMocks(); Reflect.deleteProperty(window, 'matchMedia'); window.localStorage.clear() })

describe('flow layout', () => {
  const spec = (name: string, when: boolean, result: boolean, canAdd: boolean[]) => ({ name, when, result, canAdd })

  it('draws a lane from left to right and stacks the lanes of two clusters', () => {
    const layout = layoutFlows([[spec('a', true, true, [false, true, false])], [spec('b', false, false, [true, true])]])
    const [a, b] = layout.lanes
    expect(a.nodes.map(node => node.kind)).toEqual(['when', 'step', 'step', 'step', 'result'])
    expect(a.nodes.map(node => node.width)).toEqual([END_BOX.width, STEP_BOX.width, STEP_BOX.width, STEP_BOX.width, END_BOX.width])
    for (let at = 1; at < a.nodes.length; at++) expect(a.nodes[at].x).toBeGreaterThan(a.nodes[at - 1].x + a.nodes[at - 1].width)
    for (const node of a.nodes) expect(node.y + node.height / 2).toBe(a.middle)
    expect(a.links).toHaveLength(4)
    expect(a.plus).toEqual([{ after: 1, x: (a.nodes[2].x + a.nodes[2].width + a.nodes[3].x) / 2 }])
    // Uçsuz şeritte son adımın + düğmesi kısa bir çizginin ucundadır.
    expect(b.nodes.map(node => node.kind)).toEqual(['step', 'step'])
    expect(b.plus.map(plus => plus.after)).toEqual([0, 1])
    expect(b.links[b.links.length - 1]).toMatchObject({ arrow: false })
    expect(b.y).toBeGreaterThan(a.y + a.height)
    expect(layout.headings.map(heading => heading.empty)).toEqual([undefined, undefined])
    expect(layout.headings[1].y).toBeGreaterThan(a.y + a.height)
    expect(layout.width).toBeGreaterThan(a.x + a.nodes[4].x + END_BOX.width)
    expect(layout.height).toBeGreaterThan(b.y + b.height)
  })

  it('keeps a draft lane for the empty cluster', () => {
    const layout = layoutFlows([[spec('a', false, false, [false])], []])
    const empty = layout.headings[1].empty!
    expect(empty.y).toBeGreaterThan(layout.headings[1].y)
    expect(layout.height).toBeGreaterThanOrEqual(empty.y + empty.height)
  })

  it('opens at a readable size from the top left', () => {
    expect(firstView({ width: 4000 }, { width: 1000 })).toEqual({ z: 0.9, x: 0, y: 0 })
    expect(firstView({ width: 800 }, { width: 1000 }).z).toBe(1)
  })

  it('fits at seventy percent at least, starts at the top left when it cannot, and centres a lane', () => {
    expect(fitFlows({ width: 500, height: 300 }, { width: 1000, height: 500 })).toEqual({ z: 1, x: 250, y: 100 })
    expect(fitFlows({ width: 1250, height: 500 }, { width: 1000, height: 500 })).toEqual({ z: 0.8, x: 0, y: 50 })
    expect(fitFlows({ width: 4000, height: 3000 }, { width: 1000, height: 500 })).toEqual({ z: 0.7, x: 0, y: 0 })
    expect(centreOn({ x: 32, y: 500, width: 600, height: 200 }, 1, { width: 1000, height: 600 })).toEqual({ z: 1, x: 168, y: -300 })
    expect(centreOn({ x: 32, y: 0, width: 3000, height: 200 }, 1, { width: 1000, height: 600 }).x).toBe(-16)
  })
})

describe('flow canvas', () => {
  it('draws the ends only when there is something to say and offers + only where a step may go', async () => {
    await open(server(slack, takip, own))
    expect(lane('slack').getByTitle('3 dakikada bir')).toHaveTextContent('Ne zaman')
    expect(lane('slack').getByTitle('Onayına taslak koyar')).toHaveTextContent('Sonuç')
    expect(lane('takip').queryByText('Ne zaman')).toBeNull()
    expect(lane('takip').queryByText('Sonuç')).toBeNull()
    expect(lane('sabah').getByTitle('Her gün 09:00')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: /adımından sonra adım ekle$/ }).map(button => button.getAttribute('aria-label'))).toEqual(['Kontrol adımından sonra adım ekle', 'Bakar adımından sonra adım ekle', 'Özetler adımından sonra adım ekle'])
  })

  it('saves a model picked on the node without opening the panel', async () => {
    const api = server(slack)
    await open(api)
    fireEvent.change(screen.getByRole('combobox', { name: 'Taslağı yazar: model' }), { target: { value: 'claude-sonnet-5-6' } })
    expect(await screen.findByText('Kaydedildi')).toBeInTheDocument()
    expect(api.saveFlow).toHaveBeenCalledWith('slack', { seen: 't0', steps: [slack.steps[0], { ...slack.steps[1], model: 'claude-sonnet-5-6' }, slack.steps[2]] })
    expect(screen.queryByTestId('flow-panel')).toBeNull()
  })

  it('opens the panel of a node, closes it with Esc and keeps what was typed', async () => {
    const api = server(own)
    await open(api)
    fireEvent.click(screen.getByRole('button', { name: '2. adım: Özetler' }))
    expect(screen.getByRole('button', { name: '2. adım: Özetler' })).toHaveAttribute('aria-pressed', 'true')
    expect(panel().getByText('Özetle.')).toBeInTheDocument()
    fireEvent.click(panel().getByRole('button', { name: 'Özetler: yönerge' }))
    fireEvent.change(panel().getByLabelText('Özetler: yönerge metni'), { target: { value: 'Yarım kalan metin' } })
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByTestId('flow-panel')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: '2. adım: Özetler' }))
    expect(panel().getByLabelText('Özetler: yönerge metni')).toHaveValue('Yarım kalan metin')
    fireEvent.change(panel().getByLabelText('Özetler: başlığı'), { target: { value: 'Kısaltır' } })
    fireEvent.click(panel().getByRole('button', { name: 'Kaydet' }))
    await waitFor(() => expect(api.saveFlow).toHaveBeenCalled())
    expect(api.saveFlow.mock.calls[0][1].steps![1]).toEqual({ ...own.steps[1], title: 'Kısaltır', instruction: 'Yarım kalan metin' })
  })

  it('adds a step from the + on the line', async () => {
    const api = server(slack)
    await open(api)
    fireEvent.click(screen.getByRole('button', { name: 'Kontrol adımından sonra adım ekle' }))
    expect(panel().getByLabelText('Yeni adımın başlığı')).toHaveValue('Kontrol')
    fireEvent.click(panel().getByRole('button', { name: 'Ekle' }))
    await waitFor(() => expect(api.saveFlow.mock.calls[0]?.[1].steps!.map(step => step.id)).toEqual(['look', 'draft', 'adim-1', '']))
    await waitFor(() => expect(lane('slack').getAllByTestId('flow-step')).toHaveLength(4))
  })

  it('shows the settings of a flow and a waiting proposal from the lane header', async () => {
    const api = server({ ...slack, private: true, proposal: { at: 'p1', title: 'Slack', steps: slack.steps.slice(0, 2) } }, own)
    const at = new Date().toISOString()
    await open(api, [{ name: 'slack', title: 'Slack', live: true, every_seconds: 180, notes: [], looked_at: at, checked_at: at, working: ['taslak', 'özet'] }])
    expect(lane('slack').getByTestId('flow-state')).toHaveTextContent('2 iş sürüyor')
    expect(lane('slack').getByText('Özel yazışma okur')).toBeInTheDocument()
    fireEvent.click(lane('slack').getByRole('button', { name: 'Ajan değişiklik önerdi' }))
    expect(panel().getByTestId('flow-proposal')).toHaveTextContent('Silinen adım: Kontrol')
    fireEvent.click(panel().getByRole('button', { name: 'Paneli kapat' }))
    fireEvent.click(lane('sabah').getByRole('button', { name: 'Sabah özeti' }))
    expect(panel().getByRole('button', { name: 'Sil' })).toBeInTheDocument()
    fireEvent.click(panel().getByRole('button', { name: 'Dene' }))
    expect(await panel().findByTestId('flow-trial')).toHaveTextContent('Deneniyor')
    expect(lane('sabah').getByText('Sonuç · deneniyor')).toBeInTheDocument()
  })

  it('leaves a draft lane for the user without flows, with both ways to start', async () => {
    const tell = vi.fn()
    render(<FlowsPage api={server(slack)} refreshToken={0} onTell={tell} />)
    const empty = within(await screen.findByTestId('flow-empty'))
    fireEvent.click(empty.getByRole('button', { name: 'Ajana anlat' }))
    expect(tell).toHaveBeenCalled()
    fireEvent.click(empty.getByRole('button', { name: 'Yeni akış' }))
    expect(panel().getByTestId('flow-new')).toBeInTheDocument()
    fireEvent.change(panel().getByLabelText('Akışın adı'), { target: { value: 'Gece' } })
    await act(async () => { fireEvent.keyDown(document, { key: 'Escape' }) })
    expect(screen.queryByTestId('flow-panel')).toBeNull()
    fireEvent.click(within(screen.getByTestId('flow-empty')).getByRole('button', { name: 'Yeni akış' }))
    expect(panel().getByLabelText('Akışın adı')).toHaveValue('Gece')
  })
})
