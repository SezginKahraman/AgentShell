import type { GraphEdgeModel, GraphNodeModel, GraphTone } from './graph'

// Yığın başlatma sırası grafı: üyelerin depends_on bağlarından topolojik katmanlar ve önkoşul yığınlarından düğümler üretir.

export interface StackGraphMember {
  id: string
  name: string
  state: string
  external?: boolean
  docker?: boolean
  depends_on?: string[]
  wait_for?: 'spawn' | 'ready' | 'exit'
  wait_timeout_ms?: number
}
export interface StackGraphPrerequisite { id: string; name: string; wait_timeout_ms?: number; running?: number; total?: number }
export interface StackGraphModel { nodes: GraphNodeModel[]; edges: GraphEdgeModel[]; layerLabels: Record<number, string>; warnings: string[] }

const toneOf = (state: string): GraphTone => {
  const value = state.replaceAll(' ', '_')
  if (['running', 'ready', 'listening', 'external_verified'].includes(value)) return 'running'
  if (['failed', 'killed', 'unhealthy'].includes(value)) return 'failed'
  if (['starting', 'stopping', 'waiting', 'checking', 'partial', 'degraded', 'restarting'].includes(value)) return 'pending'
  return 'neutral'
}

const seconds = (ms: number | undefined, fallback: number) => `${Math.round((ms ?? fallback) / 1000)}s`

// layerMembers üyeleri bağımlılık derinliğine göre katmanlar (Kahn). Döngüdeki ve döngüye bağlı üyeler son katmandan sonraki ayrı bir katmana düşer ve cycle olarak döner:
// algoritma her durumda biter, kenarlar yine çizilir.
export function layerMembers(members: Pick<StackGraphMember, 'id' | 'depends_on'>[]): { layers: Map<string, number>; cycle: string[] } {
  const known = new Set(members.map(member => member.id))
  const deps = new Map(members.map(member => [member.id, (member.depends_on ?? []).filter(id => known.has(id) && id !== member.id)]))
  const layers = new Map<string, number>()
  const remaining = new Set(known)
  let layer = 0
  while (remaining.size) {
    const ready = [...remaining].filter(id => (deps.get(id) ?? []).every(dep => layers.has(dep)))
    if (!ready.length) break
    ready.forEach(id => layers.set(id, layer))
    ready.forEach(id => remaining.delete(id))
    layer++
  }
  const cycle = [...remaining]
  cycle.forEach(id => layers.set(id, layer))
  return { layers, cycle }
}

// buildStackGraph önkoşul yığınları ilk katmana, üyeleri sonrasına koyar. Kenar etiketi hedef üyenin bekleme koşuludur (ready 120s, exit 30s); önkoşul kenarları kesikli mordur.
export function buildStackGraph(members: StackGraphMember[], prerequisites: StackGraphPrerequisite[] = []): StackGraphModel {
  const { layers, cycle } = layerMembers(members)
  const offset = prerequisites.length ? 1 : 0
  const nodes: GraphNodeModel[] = []
  const edges: GraphEdgeModel[] = []
  const layerLabels: Record<number, string> = {}
  prerequisites.forEach(item => nodes.push({
    id: `stack:${item.id}`, layer: 0, title: item.name, badge: 'stack', tone: 'prereq', dashed: true,
    subtitle: item.total !== undefined ? `Önkoşul · ${item.running ?? 0}/${item.total} çalışıyor` : 'Önkoşul yığın',
    testId: `stack-graph-node-stack-${item.id}`,
  }))
  if (offset) layerLabels[0] = 'Önkoşul yığınlar'
  const sizes = new Map<number, number>()
  members.forEach(member => {
    const layer = (layers.get(member.id) ?? 0) + offset
    sizes.set(layer, (sizes.get(layer) ?? 0) + 1)
    nodes.push({
      id: member.id, layer, title: member.name, tone: toneOf(member.state), badge: member.external ? 'external' : member.docker ? 'docker' : undefined,
      subtitle: member.state.replaceAll('_', ' '), testId: `stack-graph-node-${member.id}`,
    })
  })
  sizes.forEach((count, layer) => { layerLabels[layer] = `Adım ${layer - offset + 1}${count > 1 ? ' · paralel' : ''}` })
  const known = new Set(members.map(member => member.id))
  const memberName = new Map(members.map(member => [member.id, member.name]))
  members.forEach(member => {
    const own = (member.depends_on ?? []).filter(id => known.has(id) && id !== member.id)
    const wait = `${member.wait_for ?? 'spawn'} · ${seconds(member.wait_timeout_ms, 30000)}`
    own.forEach(dep => edges.push({ from: dep, to: member.id, label: wait, tone: 'neutral', description: `${memberName.get(dep)} ${member.name} için ${member.wait_for ?? 'spawn'} koşuluyla beklenir (en çok ${seconds(member.wait_timeout_ms, 30000)})` }))
    if (!own.length) prerequisites.forEach(item => edges.push({ from: `stack:${item.id}`, to: member.id, label: seconds(item.wait_timeout_ms, 90000), line: 'dashed', tone: 'prereq', description: `${item.name} yığını ${member.name} için önkoşuldur (en çok ${seconds(item.wait_timeout_ms, 90000)})` }))
  })
  const warnings = cycle.length ? [`Dairesel bağımlılık: ${cycle.map(id => memberName.get(id) ?? id).join(', ')}. Bu üyelerin sırası belirlenemedi.`] : []
  return { nodes, edges, layerLabels, warnings }
}
