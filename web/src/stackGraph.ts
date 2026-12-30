import type { GraphEdgeModel, GraphNodeModel, GraphTone } from './graph'
import { stateText, waitName } from './labels'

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

const seconds = (ms: number | undefined, fallback: number) => `${Math.round((ms ?? fallback) / 1000)} sn`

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
    id: `stack:${item.id}`, layer: 0, title: item.name, badge: 'yığın', tone: 'prereq', dashed: true,
    subtitle: item.total !== undefined ? `Önkoşul · ${item.running ?? 0}/${item.total} çalışıyor` : 'Önkoşul yığın',
    testId: `stack-graph-node-stack-${item.id}`,
  }))
  if (offset) layerLabels[0] = 'Önkoşul yığınlar'
  const sizes = new Map<number, number>()
  members.forEach(member => {
    const layer = (layers.get(member.id) ?? 0) + offset
    sizes.set(layer, (sizes.get(layer) ?? 0) + 1)
    nodes.push({
      id: member.id, layer, title: member.name, tone: toneOf(member.state), badge: member.external ? 'harici' : member.docker ? 'docker' : undefined,
      subtitle: stateText(member.state), testId: `stack-graph-node-${member.id}`,
    })
  })
  sizes.forEach((count, layer) => { layerLabels[layer] = `Adım ${layer - offset + 1}${count > 1 ? ' · paralel' : ''}` })
  const known = new Set(members.map(member => member.id))
  const memberName = new Map(members.map(member => [member.id, member.name]))
  members.forEach(member => {
    const own = (member.depends_on ?? []).filter(id => known.has(id) && id !== member.id)
    const wait = `${waitName(member.wait_for ?? 'spawn')} · ${seconds(member.wait_timeout_ms, 30000)}`
    own.forEach(dep => edges.push({ from: dep, to: member.id, label: wait, tone: 'neutral', description: `${member.name}, ${memberName.get(dep)} için "${waitName(member.wait_for ?? 'spawn')}" koşulunu bekler (en çok ${seconds(member.wait_timeout_ms, 30000)})` }))
    if (!own.length) prerequisites.forEach(item => edges.push({ from: `stack:${item.id}`, to: member.id, label: seconds(item.wait_timeout_ms, 90000), line: 'dashed', tone: 'prereq', description: `${item.name} yığını ${member.name} için önkoşuldur (en çok ${seconds(item.wait_timeout_ms, 90000)})` }))
  })
  const warnings = cycle.length ? [`Dairesel bağımlılık: ${cycle.map(id => memberName.get(id) ?? id).join(', ')}. Bu üyelerin sırası belirlenemedi.`] : []
  return { nodes, edges, layerLabels, warnings }
}

// neighbours bir üyenin komşularını döner: Waits for (bağımlılıkları, yani önce başlaması gerekenler) ve Needed by (onu bekleyenler). Bilinmeyen kimlikler atlanır.
export function neighbours(members: Pick<StackGraphMember, 'id' | 'name' | 'depends_on'>[], id: string): { waitsFor: { id: string; name: string }[]; neededBy: { id: string; name: string }[] } {
  const known = new Map(members.map(member => [member.id, member]))
  const self = known.get(id)
  const waitsFor = (self?.depends_on ?? []).filter(dep => known.has(dep) && dep !== id).map(dep => ({ id: dep, name: known.get(dep)?.name ?? dep }))
  const neededBy = members.filter(member => member.id !== id && (member.depends_on ?? []).includes(id)).map(member => ({ id: member.id, name: member.name }))
  return { waitsFor, neededBy }
}

export interface ConnectedStack {
  id: string
  name: string
  // prerequisite: bu yığının önkoşulu (önce çalışmalı); dependent: bu yığını önkoşul sayan yığın; shares: ortak üyeleri olan yığın.
  relation: 'prerequisite' | 'dependent' | 'shares'
  shared: string[]
  up: number
  total: number
}

interface ConnectableStack { id: string; name: string; members?: { command_id: string; name?: string }[]; commands?: { command_id: string; name?: string }[]; depends_on_stacks?: { stack_id: string }[]; running_count?: number; total_count?: number }

// connectedStacks bir yığınla bağlantılı yığınları mevcut veriden çıkarır: önkoşulları, onu önkoşul sayanlar ve ortak üye (launcher) paylaşanlar. Bir yığın birden çok
// ilişkiye uyuyorsa önkoşul, sonra bağımlı, sonra paylaşım olarak tek satırda görünür; paylaşılan üye adları satırda listelenir.
export function connectedStacks(stack: ConnectableStack, all: ConnectableStack[], nameOf: (commandID: string) => string): ConnectedStack[] {
  const membersOf = (item: ConnectableStack) => item.members ?? item.commands ?? []
  const mine = new Set(membersOf(stack).map(member => member.command_id))
  const out: ConnectedStack[] = []
  const add = (item: ConnectableStack, relation: ConnectedStack['relation']) => {
    const shared = membersOf(item).filter(member => mine.has(member.command_id)).map(member => member.name ?? nameOf(member.command_id))
    out.push({ id: item.id, name: item.name, relation, shared, up: item.running_count ?? 0, total: item.total_count ?? membersOf(item).length })
  }
  const prerequisites = new Set((stack.depends_on_stacks ?? []).map(edge => edge.stack_id))
  for (const item of all) if (item.id !== stack.id && prerequisites.has(item.id)) add(item, 'prerequisite')
  for (const item of all) if (item.id !== stack.id && !prerequisites.has(item.id) && (item.depends_on_stacks ?? []).some(edge => edge.stack_id === stack.id)) add(item, 'dependent')
  for (const item of all) {
    if (item.id === stack.id || out.some(entry => entry.id === item.id)) continue
    if (membersOf(item).some(member => mine.has(member.command_id))) add(item, 'shares')
  }
  return out
}
