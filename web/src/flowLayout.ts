import type { GraphView } from './usePanZoom'

// Akış tuvalinin yerleşimi (saf): her akış soldan sağa bir şerittir (Ne zaman, adımlar, Sonuç); şeritler iki küme hâlinde alt alta dizilir.

export const STEP_BOX = { width: 232, height: 148 }
export const END_BOX = { width: 176, height: 92 }
const GAP = 56
const PLUS_REACH = 28
const PAD = 32
export const LANE_HEAD = 44
const LANE_GAP = 36
export const HEADING_HEIGHT = 72
const CLUSTER_GAP = 16
// Şerit başlığı (ad, kip, etiketler, durum) tek satırdır; kısa şeritte de bu kadar yer ayrılır.
const HEAD_WIDTH = 720
const PLACEHOLDER = { width: 560, height: 128 }
// Sığdırınca yazı okunaklı kalsın diye bunun altına inilmez.
export const MIN_FIT = 0.7

export interface LaneSpec { name: string; when: boolean; result: boolean; /** Her adım için: arkasına yeni adım eklenebilir mi. */ canAdd: boolean[] }
export interface Box { x: number; y: number; width: number; height: number }
export interface LaneNode extends Box { kind: 'when' | 'step' | 'result'; index: number }
// Şeridin içindekiler (nodes, links, plus) şeridin sol üstüne göredir.
export interface Lane extends Box { name: string; nodes: LaneNode[]; links: { from: number; to: number; arrow: boolean }[]; plus: { x: number; after: number }[]; middle: number }
// headings kümelerin başlığıdır; boş kümede empty taslak şeridin yeridir.
export interface FlowLayout { width: number; height: number; headings: { x: number; y: number; empty?: Box }[]; lanes: Lane[] }

function layoutLane(spec: LaneSpec, x: number, y: number): Lane {
  const middle = LANE_HEAD + STEP_BOX.height / 2
  const nodes: LaneNode[] = [], links: Lane['links'] = [], plus: Lane['plus'] = []
  let right = 0
  const add = (kind: LaneNode['kind'], index: number) => {
    const size = kind === 'step' ? STEP_BOX : END_BOX
    const left = nodes.length ? right + GAP : 0
    if (nodes.length) links.push({ from: right, to: left, arrow: true })
    nodes.push({ kind, index, x: left, y: middle - size.height / 2, width: size.width, height: size.height })
    right = left + size.width
  }
  if (spec.when) add('when', 0)
  spec.canAdd.forEach((canAdd, index) => {
    add('step', index)
    if (canAdd) plus.push({ x: right + GAP / 2, after: index })
  })
  if (spec.result) add('result', 0)
  let width = right
  // Son adımdan sonra düğüm yoksa + kısa bir çizginin ucunda durur.
  if (!spec.result && spec.canAdd[spec.canAdd.length - 1]) {
    links.push({ from: right, to: right + PLUS_REACH, arrow: false })
    width = right + PLUS_REACH + 14
  }
  return { name: spec.name, x, y, width: Math.max(width, HEAD_WIDTH), height: LANE_HEAD + STEP_BOX.height, nodes, links, plus, middle }
}

// layoutFlows kümeleri (nöbetçiler, kullanıcının akışları) yerleştirir. Boş küme taslak bir şerit alır.
export function layoutFlows(clusters: LaneSpec[][]): FlowLayout {
  const layout: FlowLayout = { width: 0, height: 0, headings: [], lanes: [] }
  let y = PAD, right = 0
  clusters.forEach((cluster, at) => {
    if (at) y += CLUSTER_GAP
    const heading: FlowLayout['headings'][number] = { x: PAD, y }
    layout.headings.push(heading)
    y += HEADING_HEIGHT
    for (const spec of cluster) {
      const lane = layoutLane(spec, PAD, y)
      layout.lanes.push(lane)
      right = Math.max(right, lane.x + lane.width)
      y += lane.height + LANE_GAP
    }
    if (!cluster.length) {
      heading.empty = { x: PAD, y, ...PLACEHOLDER }
      right = Math.max(right, PAD + PLACEHOLDER.width)
      y += PLACEHOLDER.height + LANE_GAP
    }
  })
  return { ...layout, width: right + PAD, height: y - LANE_GAP + PAD }
}

// firstView açılıştaki görünümdür: yazı okunaklı kalır, sığmayan şerit ya da küme kaydırılarak görülür. Hepsini bir arada görmek için fitFlows vardır.
export function firstView(scene: { width: number }, area: { width: number }): GraphView {
  return { z: Math.min(1, Math.max(0.9, area.width / scene.width)), x: 0, y: 0 }
}

// fitFlows "Sığdır"dır: hepsi en az MIN_FIT ölçeğinde sığıyorsa ortalanır, sığmıyorsa sol üstten başlar.
export function fitFlows(scene: { width: number; height: number }, area: { width: number; height: number }): GraphView {
  const z = Math.min(1, Math.max(MIN_FIT, Math.min(area.width / scene.width, area.height / scene.height)))
  const x = area.width - scene.width * z, y = area.height - scene.height * z
  return x >= -0.5 && y >= -0.5 ? { z, x: x / 2, y: y / 2 } : { z, x: 0, y: 0 }
}

// centreOn şeridi görüntü alanının ortasına alır; alandan genişse başını gösterir.
export function centreOn(lane: Box, z: number, area: { width: number; height: number }): GraphView {
  const wide = lane.width * z > area.width - 32
  return { z, x: wide ? 16 - lane.x * z : area.width / 2 - (lane.x + lane.width / 2) * z, y: area.height / 2 - (lane.y + lane.height / 2) * z }
}
