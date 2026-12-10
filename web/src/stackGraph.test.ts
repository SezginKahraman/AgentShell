import { describe, expect, it } from 'vitest'
import { layoutGraph } from './graph'
import { buildStackGraph, layerMembers } from './stackGraph'

const m = (id: string, depends_on: string[] = [], extra: object = {}) => ({ id, name: id.toUpperCase(), state: 'stopped', depends_on, ...extra })

describe('layerMembers', () => {
  it('layers by dependency depth: roots first, parallel roots share a layer', () => {
    const { layers, cycle } = layerMembers([m('funnel', ['core']), m('core', ['gw', 'sd', 'ix']), m('gw'), m('sd'), m('ix')])
    expect([layers.get('gw'), layers.get('sd'), layers.get('ix'), layers.get('core'), layers.get('funnel')]).toEqual([0, 0, 0, 1, 2])
    expect(cycle).toEqual([])
  })

  it('terminates on a cycle, puts the cyclic members after the rest and reports them', () => {
    const { layers, cycle } = layerMembers([m('a', ['b']), m('b', ['a']), m('c'), m('d', ['a'])])
    expect(layers.get('c')).toBe(0)
    expect(cycle.sort()).toEqual(['a', 'b', 'd'])
    expect(layers.get('a')).toBe(1)
  })

  it('ignores a self dependency and dependencies on unknown members', () => {
    const { layers, cycle } = layerMembers([m('a', ['a', 'ghost']), m('b', ['a'])])
    expect(layers.get('a')).toBe(0)
    expect(layers.get('b')).toBe(1)
    expect(cycle).toEqual([])
  })
})

describe('buildStackGraph', () => {
  it('labels member edges with the wait condition and timeout and the prerequisite edges with the timeout', () => {
    const model = buildStackGraph(
      [m('gw'), m('core', ['gw'], { wait_for: 'ready', wait_timeout_ms: 120000 }), m('job', ['core'], { wait_for: 'exit', wait_timeout_ms: 45000 })],
      [{ id: 'infra', name: 'Altyapı', wait_timeout_ms: 90000, running: 7, total: 9 }],
    )
    const byPair = Object.fromEntries(model.edges.map(edge => [`${edge.from}>${edge.to}`, edge]))
    expect(byPair['gw>core'].label).toBe('ready · 120s')
    expect(byPair['core>job'].label).toBe('exit · 45s')
    // Önkoşul yalnız kök üyeye bağlanır, kesikli mor.
    expect(byPair['stack:infra>gw']).toMatchObject({ label: '90s', line: 'dashed', tone: 'prereq' })
    expect(byPair['stack:infra>core']).toBeUndefined()
    const layers = Object.fromEntries(model.nodes.map(node => [node.id, node.layer]))
    expect(layers).toEqual({ 'stack:infra': 0, gw: 1, core: 2, job: 3 })
    expect(model.nodes.find(node => node.id === 'stack:infra')).toMatchObject({ dashed: true, tone: 'prereq', subtitle: 'Önkoşul · 7/9 çalışıyor' })
    expect(model.layerLabels).toMatchObject({ 0: 'Önkoşul yığınlar', 1: 'Adım 1', 2: 'Adım 2' })
    expect(model.warnings).toEqual([])
  })

  it('colors nodes by live state and marks parallel steps', () => {
    const model = buildStackGraph([m('a', [], { state: 'running' }), m('b', [], { state: 'starting' }), m('c', [], { state: 'failed' }), m('d', [], { state: 'stopped' })])
    expect(model.nodes.map(node => node.tone)).toEqual(['running', 'pending', 'failed', 'neutral'])
    expect(model.layerLabels[0]).toBe('Adım 1 · paralel')
  })

  it('warns about a cycle with the member names and still draws every edge', () => {
    const model = buildStackGraph([m('a', ['b']), m('b', ['a'])])
    expect(model.warnings).toHaveLength(1)
    expect(model.warnings[0]).toContain('Dairesel bağımlılık')
    expect(model.warnings[0]).toContain('A, B')
    expect(model.edges).toHaveLength(2)
  })
})

describe('layoutGraph', () => {
  const nodes = [{ id: 'a', layer: 0, title: 'a' }, { id: 'b', layer: 0, title: 'b' }, { id: 'c', layer: 1, title: 'c' }]
  const edges = [{ from: 'a', to: 'c', description: 'a→c' }, { from: 'b', to: 'c', description: 'b→c' }]

  it('stacks layers top to bottom and centers a narrower layer under the widest one', () => {
    const layout = layoutGraph(nodes, edges, { nodeWidth: 100, nodeHeight: 40, gapMain: 50, gapCross: 10, padding: 10 })
    expect(layout.nodes.a.y).toBe(10)
    expect(layout.nodes.c.y).toBe(10 + 40 + 50)
    expect(layout.width).toBe(10 + 210 + 10)
    expect(layout.nodes.c.x).toBe(10 + (210 - 100) / 2)
  })

  it('spreads edges that enter one node over its edge so their labels do not overlap', () => {
    const layout = layoutGraph(nodes, edges, { nodeWidth: 100, nodeHeight: 40, gapMain: 50, gapCross: 10, padding: 10 })
    const xs = layout.edges.map(edge => edge.labelX)
    expect(new Set(xs).size).toBe(2)
  })

  it('lays layers out as columns in the right direction and skips edges to unknown nodes', () => {
    const layout = layoutGraph(nodes, [...edges, { from: 'a', to: 'ghost', description: 'x' }], { direction: 'right', nodeWidth: 100, nodeHeight: 40, gapMain: 50, gapCross: 10, padding: 10 })
    expect(layout.nodes.c.x).toBe(10 + 100 + 50)
    expect(layout.nodes.a.x).toBe(10)
    expect(layout.edges).toHaveLength(2)
    expect(layout.height).toBe(10 + 90 + 10)
  })
})
