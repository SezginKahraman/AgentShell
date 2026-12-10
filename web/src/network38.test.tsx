import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { fitView, GraphCanvas, layoutGraph, zoomAt, ZOOM_MAX, ZOOM_MIN } from './graph'
import { buildItemNetwork, cleanLabel } from './workNetwork'
import type { WorkRef } from './types'

afterEach(cleanup)

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const ref = (id: string, patch: Partial<WorkRef> = {}): WorkRef => ({ ref_id: id, key: 'HOT-40093', url: `https://jira.example.com/browse/${id}`, label: id, kind: 'jira', relation: 'related', added_at: minutesAgo(100), ...patch })
const item = { key: 'HOT-40093', title: 'Alt bölge vitrin sıralaması', status: 'In Development', parent_key: undefined as string | undefined }
const build = (refs: WorkRef[]) => buildItemNetwork({ item, refs, conversations: [], children: [], siblings: [], now })
const layerOf = (model: ReturnType<typeof build>, id: string) => model.nodes.find(node => node.id === `ref:${id}`)?.layer

describe('nested links', () => {
  it('draws a child one column right of its parent and connects it to the parent, not the centre', () => {
    const model = build([ref('HOT-41748', { note: 'Ana bilet: eşleme' }), ref('HOT-36500', { parent: 'HOT-41748', note: 'Aynı kod yolu:' }), ref('HOT-1', { parent: 'HOT-36500' }), ref('HOT-9')])
    expect([layerOf(model, 'HOT-41748'), layerOf(model, 'HOT-36500'), layerOf(model, 'HOT-1'), layerOf(model, 'HOT-9')]).toEqual([2, 3, 4, 2])
    const edge = (from: string, to: string) => model.edges.find(candidate => candidate.from === from && candidate.to === to)
    expect(edge('item', 'ref:HOT-36500')).toBeUndefined()
    expect(edge('ref:HOT-41748', 'ref:HOT-36500')).toMatchObject({ thin: true, label: 'Aynı kod yolu' })
    expect(edge('ref:HOT-36500', 'ref:HOT-1')).toMatchObject({ thin: true })
    expect(edge('item', 'ref:HOT-41748')?.thin).toBeUndefined()
    expect(edge('ref:HOT-41748', 'ref:HOT-36500')?.description).toContain('altında')
    // Çocuk düğümü "alt bilet" çipi taşır; kökte çip yok.
    render(<>{model.nodes.find(node => node.id === 'ref:HOT-36500')?.extra}</>)
    expect(screen.getByTestId('network-child-chip')).toHaveTextContent('alt bilet')
    expect(model.nodes.find(node => node.id === 'ref:HOT-41748')?.extra).toBeUndefined()
    // Yerleşim: çocuk ebeveyninin sağındadır.
    const layout = layoutGraph(model.nodes, model.edges, { direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 190 })
    expect(layout.nodes['ref:HOT-36500'].x).toBeGreaterThan(layout.nodes['ref:HOT-41748'].x)
    expect(layout.nodes['ref:HOT-1'].x).toBeGreaterThan(layout.nodes['ref:HOT-36500'].x)
    expect(layout.nodes['ref:HOT-41748'].x).toBeGreaterThan(layout.nodes.item.x)
  })

  it('keeps the child chip as the relation word when the child is not a plain related link', () => {
    const model = build([ref('P'), ref('B', { parent: 'P', relation: 'blocked_by', owner: 'DevOps' })])
    render(<>{model.nodes.find(node => node.id === 'ref:B')?.extra}</>)
    expect(screen.getByTestId('network-child-chip')).toHaveTextContent('bloklayan')
    expect(model.edges.find(edge => edge.to === 'ref:B')).toMatchObject({ from: 'ref:P', tone: 'danger', thin: true })
  })

  it('puts source children left of their parent and links the child to it', () => {
    const model = build([ref('S', { relation: 'source', kind: 'doc', url: '/a/s.md' }), ref('T', { relation: 'source', kind: 'doc', url: '/a/t.md', parent: 'S' })])
    expect([layerOf(model, 'S'), layerOf(model, 'T')]).toEqual([0, -1])
    expect(model.edges.find(edge => edge.from === 'ref:T')).toMatchObject({ to: 'ref:S', arrow: false, thin: true })
    const layout = layoutGraph(model.nodes, model.edges, { direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 190 })
    expect(layout.nodes['ref:T'].x).toBeLessThan(layout.nodes['ref:S'].x)
    expect(layout.nodes['ref:S'].x).toBeLessThan(layout.nodes.item.x)
  })

  it('falls back to the centre for an unknown parent, a cycle or a chain deeper than three, so no link disappears', () => {
    const unknown = build([ref('A', { parent: 'NOPE' })])
    expect(layerOf(unknown, 'A')).toBe(2)
    expect(unknown.edges.find(edge => edge.to === 'ref:A')?.from).toBe('item')
    const cycle = build([ref('A', { parent: 'B' }), ref('B', { parent: 'A' })])
    expect(cycle.nodes.filter(node => node.id.startsWith('ref:'))).toHaveLength(2)
    // Döngü bir yerden kesilir: biri merkeze bağlanır, diğeri onun altına iner.
    expect(cycle.edges.filter(edge => edge.from === 'item')).toHaveLength(1)
    expect(cycle.edges).toHaveLength(2)
    const deep = build([ref('A'), ref('B', { parent: 'A' }), ref('C', { parent: 'B' }), ref('D', { parent: 'C' })])
    expect([layerOf(deep, 'A'), layerOf(deep, 'B'), layerOf(deep, 'C'), layerOf(deep, 'D')]).toEqual([2, 3, 4, 2])
    expect(build([ref('Self', { parent: 'Self' })]).nodes.find(node => node.id === 'ref:Self')?.layer).toBe(2)
  })
})

describe('edge labels', () => {
  it('trims dangling punctuation, caps at about 28 characters with an ellipsis and keeps the full text in the title', () => {
    expect(cleanLabel('Aynı kod yolu:')).toBe('Aynı kod yolu')
    expect(cleanLabel('  Ana bilet: eşleme ;  ')).toBe('Ana bilet: eşleme')
    expect(cleanLabel('Aynı kod yolu - ')).toBe('Aynı kod yolu')
    const long = 'Bu iş bitmeden hiçbir şey başlayamaz çünkü her şey ona bağlı'
    const cut = cleanLabel(long)
    expect(cut.length).toBeLessThanOrEqual(28)
    expect(cut.endsWith('…')).toBe(true)
    expect(cut).not.toMatch(/[:;,.\-–—]…$/)
    const model = build([ref('X', { note: `${long}.` })])
    const edge = model.edges.find(candidate => candidate.to === 'ref:X')
    expect(edge?.label?.length).toBeLessThanOrEqual(28)
    expect(edge?.title).toBe(`${long}.`)
  })

  it('renders the full text as the label title and a thin connector', () => {
    const model = build([ref('P', { note: 'Ana bilet: eşleme' }), ref('C', { parent: 'P', note: 'Aynı kod yolu: ortak sınıf' })])
    render(<GraphCanvas nodes={model.nodes} edges={model.edges} ariaLabel="ağ" testId="g" options={{ direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 190 }} />)
    expect(screen.getByTestId('g-label-ref:P-ref:C')).toHaveAttribute('title', 'Aynı kod yolu: ortak sınıf')
    expect(screen.getByTestId('g-edge-ref:P-ref:C')).toHaveAttribute('stroke-width', '1.25')
    expect(screen.getByTestId('g-edge-item-ref:P')).toHaveAttribute('stroke-width', '2')
  })
})

describe('zoom', () => {
  it('fits big scenes down and keeps small ones at 100%, centred; zoom keeps the cursor point fixed and clamps', () => {
    expect(fitView({ width: 2000, height: 1000 }, { width: 1000, height: 500 })).toEqual({ z: 0.5, x: 0, y: 0 })
    expect(fitView({ width: 400, height: 200 }, { width: 1000, height: 500 })).toEqual({ z: 1, x: 300, y: 150 })
    expect(fitView({ width: 100000, height: 100000 }, { width: 1000, height: 500 }).z).toBe(ZOOM_MIN)
    const view = { x: 10, y: 20, z: 1 }
    const zoomed = zoomAt(view, 2, 110, 120)
    expect(zoomed.z).toBe(2)
    // (110,120) noktasının sahnedeki yeri (100,100) idi; yakınlaştırdıktan sonra aynı ekran noktasında kalır.
    expect((110 - zoomed.x) / zoomed.z).toBeCloseTo(100)
    expect((120 - zoomed.y) / zoomed.z).toBeCloseTo(100)
    expect(zoomAt({ x: 0, y: 0, z: 2 }, 5, 0, 0).z).toBe(ZOOM_MAX)
    expect(zoomAt({ x: 0, y: 0, z: 0.3 }, 0.1, 0, 0).z).toBe(ZOOM_MIN)
  })

  const renderZoomable = () => {
    const model = build([ref('A'), ref('B', { parent: 'A' })])
    return render(<GraphCanvas zoomable nodes={model.nodes} edges={model.edges} ariaLabel="ağ" testId="g" options={{ direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 190 }} />)
  }

  it('shows the toolbar, zooms with the buttons and Ctrl/Cmd + wheel, ignores the plain wheel, and fits', () => {
    // jsdom yerleşim yapmaz: görüntü alanının boyutunu taklit et ki "Sığdır" ölçebilsin.
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get() { return (this as HTMLElement).dataset.testid === 'g' ? 600 : 0 } })
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, get() { return (this as HTMLElement).dataset.testid === 'g' ? 300 : 0 } })
    try {
      renderZoomable()
      const level = () => screen.getByTestId('g-zoom-level').textContent
      const initial = level()
      expect(initial).toMatch(/^\d+%$/)
      fireEvent.click(screen.getByTestId('g-zoom-in'))
      expect(parseInt(level() ?? '0')).toBeGreaterThan(parseInt(initial ?? '0'))
      fireEvent.click(screen.getByTestId('g-zoom-out'))
      fireEvent.click(screen.getByTestId('g-zoom-out'))
      expect(parseInt(level() ?? '0')).toBeLessThan(parseInt(initial ?? '0'))
      const viewport = screen.getByTestId('g')
      const before = level()
      const plain = new WheelEvent('wheel', { deltaY: -100, bubbles: true, cancelable: true })
      viewport.dispatchEvent(plain)
      expect(plain.defaultPrevented).toBe(false)
      expect(level()).toBe(before)
      const ctrl = new WheelEvent('wheel', { deltaY: -100, ctrlKey: true, bubbles: true, cancelable: true })
      viewport.dispatchEvent(ctrl)
      expect(ctrl.defaultPrevented).toBe(true)
      fireEvent.keyDown(viewport, { key: '0' })
      expect(level()).toBe(initial)
      fireEvent.click(screen.getByTestId('g-zoom-in'))
      fireEvent.click(screen.getByTestId('g-fit'))
      expect(level()).toBe(initial)
      fireEvent.keyDown(viewport, { key: '+' })
      expect(parseInt(level() ?? '0')).toBeGreaterThan(parseInt(initial ?? '0'))
      // Düğümler ve gizli kenar listesi yerinde kalır.
      expect(screen.getByTestId('g-edges')).toBeInTheDocument()
      expect(screen.getByTestId('network-node-ref:A')).toBeInTheDocument()
    } finally {
      delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientWidth
      delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientHeight
    }
  })

  it('has no toolbar when it is not zoomable', () => {
    const model = build([ref('A')])
    render(<GraphCanvas nodes={model.nodes} edges={model.edges} ariaLabel="ağ" testId="g" />)
    expect(screen.queryByTestId('g-toolbar')).not.toBeInTheDocument()
  })
})
