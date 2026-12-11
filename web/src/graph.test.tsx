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

  it('lines several labelled edges entering one node up side by side instead of on top of each other', () => {
    const layout = layoutGraph(hub, fan, opts)
    const [first, second] = layout.edges.filter(edge => edge.to === 'late')
    expect(first.labelY).toBe(second.labelY)
    expect(first.labelX).toBe(layout.nodes.late.x - 8)
    expect(second.labelX).toBeLessThan(first.labelX - 30)
  })
})
