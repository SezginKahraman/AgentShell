import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { GraphCanvas, layoutGraph } from './graph'

afterEach(cleanup)

describe('GraphCanvas', () => {
  const nodes = [
    { id: 'infra', layer: 0, title: 'Altyapı', tone: 'prereq' as const, dashed: true, testId: 'n-infra' },
    { id: 'gw', layer: 1, title: 'gateway', subtitle: 'running', tone: 'running' as const, testId: 'n-gw' },
    { id: 'core', layer: 2, title: 'search-core', subtitle: 'stopped', testId: 'n-core' },
  ]
  const edges = [
    { from: 'infra', to: 'gw', label: '90s', line: 'dashed' as const, tone: 'prereq' as const, description: 'Altyapı, gateway için önkoşul' },
    { from: 'gw', to: 'core', label: 'ready · 120s', description: 'gateway, search-core için beklenir' },
  ]

  it('draws a node card per node with its text, edge labels, layer labels and a hidden description list', () => {
    render(<GraphCanvas testId="g" ariaLabel="Başlatma grafı" nodes={nodes} edges={edges} layerLabels={{ 1: 'Adım 1' }} />)
    expect(screen.getByRole('group', { name: 'Başlatma grafı' })).toBeInTheDocument()
    expect(screen.getByTestId('n-gw')).toHaveTextContent('gateway')
    expect(screen.getByTestId('n-gw')).toHaveTextContent('running')
    expect(screen.getByTestId('g-label-infra-gw')).toHaveTextContent('90s')
    expect(screen.getByTestId('g-label-gw-core')).toHaveTextContent('ready · 120s')
    expect(screen.getByText('Adım 1')).toBeInTheDocument()
    const list = screen.getByTestId('g-edges')
    expect(list.className).toContain('sr-only')
    expect(within(list).getAllByRole('listitem').map(item => item.textContent)).toEqual(['Altyapı, gateway için önkoşul (90s)', 'gateway, search-core için beklenir (ready · 120s)'])
  })

  it('styles dashed edges and the prerequisite tone, and draws solid ones without a dash', () => {
    render(<GraphCanvas testId="g" ariaLabel="grafik" nodes={nodes} edges={edges} />)
    const dashed = screen.getByTestId('g-edge-infra-gw')
    expect(dashed.getAttribute('stroke-dasharray')).toBe('6 6')
    expect(dashed.getAttribute('class')).toContain('stroke-purple')
    expect(dashed.getAttribute('marker-end')).toContain('url(#')
    expect(screen.getByTestId('g-edge-gw-core').getAttribute('stroke-dasharray')).toBeNull()
  })

  it('makes every node focusable: selectable nodes are buttons, others get a tab stop', () => {
    const onSelect = vi.fn()
    render(<GraphCanvas ariaLabel="grafik" nodes={[{ ...nodes[0] }, { ...nodes[1], onSelect }]} edges={[]} />)
    expect(screen.getByTestId('n-infra')).toHaveAttribute('tabindex', '0')
    const button = screen.getByTestId('n-gw')
    expect(button.tagName).toBe('BUTTON')
    fireEvent.click(button)
    expect(onSelect).toHaveBeenCalledTimes(1)
  })

  it('scrolls horizontally when wider than its container and sizes the canvas to the layout', () => {
    const wide = Array.from({ length: 6 }, (_, i) => ({ id: `n${i}`, layer: 0, title: `n${i}` }))
    render(<GraphCanvas testId="g" ariaLabel="geniş" nodes={wide} edges={[]} options={{ nodeWidth: 200, gapCross: 20, padding: 10 }} />)
    expect(screen.getByTestId('g').className).toContain('overflow-x-auto')
    const canvas = screen.getByRole('group', { name: 'geniş' })
    expect(canvas.style.width).toBe(`${10 * 2 + 6 * 200 + 5 * 20}px`)
  })
})

describe('layoutGraph edge routing (right)', () => {
  const opts = { direction: 'right' as const, nodeWidth: 232, nodeHeight: 84, gapMain: 190, gapCross: 14, padding: 20 }
  const hub = [{ id: 'item', layer: 0, title: 'madde' }, ...Array.from({ length: 6 }, (_, i) => ({ id: `r${i}`, layer: 1, title: `r${i}` })), { id: 'late', layer: 2, title: 'late' }]
  const fan = [...Array.from({ length: 6 }, (_, i) => ({ from: 'item', to: `r${i}`, label: 'ilişkili', description: 'x' })), { from: 'r0', to: 'late', label: 'sonra', description: 'x' }, { from: 'r1', to: 'late', label: 'sonra', description: 'x' }]

  it('starts every edge leaving one node at the middle of its right side, so they share one trunk', () => {
    const layout = layoutGraph(hub, fan, opts)
    const item = layout.nodes.item
    const leaving = layout.edges.filter(edge => edge.from === 'item')
    expect(leaving).toHaveLength(6)
    for (const edge of leaving) {
      expect(edge.startX).toBe(item.x + 232)
      expect(edge.startY).toBe(item.y + 42)
      expect(edge.path.startsWith(`M ${item.x + 232} ${item.y + 42} H ${item.x + 232 + 95} V `)).toBe(true)
    }
    expect(new Set(leaving.map(edge => edge.path.split(' V ')[0])).size).toBe(1)
  })

  it('ends every branch at the middle of the target side with the label next to the arrow, away from the trunk', () => {
    const layout = layoutGraph(hub, fan, opts)
    for (const edge of layout.edges.filter(candidate => candidate.from === 'item')) {
      const target = layout.nodes[edge.to]
      expect(edge.path.endsWith(`V ${target.y + 42} H ${target.x - 2}`)).toBe(true)
      expect(edge.labelY).toBe(target.y + 42)
      expect(edge.labelX).toBe(target.x - 8)
      // Etiket gövde sütununun sağında kalır (genişliği en çok ~70px).
      expect(edge.labelX - 70).toBeGreaterThan(layout.nodes.item.x + 232 + 95)
    }
  })

  it('stacks several labelled edges entering one node vertically at the entry: no label crosses the trunk and none overlaps another', () => {
    const layout = layoutGraph(hub, fan, opts)
    const entering = layout.edges.filter(edge => edge.to === 'late')
    expect(entering).toHaveLength(2)
    const [first, second] = entering
    expect(first.labelX).toBe(layout.nodes.late.x - 8)
    expect(second.labelX).toBe(first.labelX)
    expect(Math.abs(second.labelY - first.labelY)).toBeGreaterThanOrEqual(18)
    // Ortak giriş noktası kenar ortasıdır; yığın onun çevresinde ortalanır.
    expect((first.labelY + second.labelY) / 2).toBe(layout.nodes.late.y + 42)
    // En geniş etiket (~70 px) dikey gövde sütununun sağında kalır.
    for (const edge of layout.edges) expect(edge.labelX - 70).toBeGreaterThan(layout.nodes[edge.from].x + 232 + 95)
  })

  it('warns in dev mode when an edge points at a missing node and drops it', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    const layout = layoutGraph([{ id: 'a', layer: 0, title: 'a' }], [{ from: 'a', to: 'ghost', description: 'x' }], opts)
    expect(layout.edges).toHaveLength(0)
    expect(warn).toHaveBeenCalledWith(expect.stringContaining('ghost'))
    warn.mockRestore()
  })

  it('draws the strongest tone last on a shared trunk: blocker, then prereq, info, neutral', () => {
    const nodes = [{ id: 'item', layer: 0, title: 'madde' }, { id: 'a', layer: 1, title: 'a' }, { id: 'b', layer: 1, title: 'b' }, { id: 'c', layer: 1, title: 'c' }, { id: 'd', layer: 1, title: 'd' }]
    const edges = [
      { from: 'item', to: 'a', tone: 'danger' as const, description: 'x' }, { from: 'item', to: 'b', tone: 'neutral' as const, description: 'x' },
      { from: 'item', to: 'c', tone: 'info' as const, description: 'x' }, { from: 'item', to: 'd', tone: 'prereq' as const, description: 'x' },
    ]
    render(<GraphCanvas nodes={nodes} edges={edges} ariaLabel="ağ" testId="g" options={opts} />)
    const order = [...document.querySelectorAll('[data-testid^="g-edge-item-"]')].map(path => path.getAttribute('data-testid'))
    expect(order).toEqual(['g-edge-item-b', 'g-edge-item-c', 'g-edge-item-d', 'g-edge-item-a'])
  })
})
