import { ExternalLink } from 'lucide-react'
import { useId } from 'react'
import type { ReactNode } from 'react'
import { cn } from './ui'

// GraphCanvas katmanlı bir grafı çizer: düğümler katmanlara dizilir, kenarlar SVG yoludur (etiketli, düz/kesikli/noktalı, renkli). Yığın başlatma sırası
// (topolojik katmanlar) ve madde ağı (sabit sütunlar) aynı bileşeni kullanır. Kapsayıcıdan genişse yatay kaydırılır. Her düğüm odaklanabilir bir öğedir
// (metniyle); kenarlar görsel olarak gizli bir listede de anlatılır.

export type GraphTone = 'neutral' | 'running' | 'pending' | 'failed' | 'prereq' | 'info'
export type GraphLine = 'solid' | 'dashed' | 'dotted'
export type GraphEdgeTone = 'neutral' | 'prereq' | 'danger' | 'info'

export interface GraphNodeModel {
  id: string
  // layer katman numarasıdır (0 ilk); aynı katmandaki düğümler order'a (yoksa verilme sırasına) göre dizilir.
  layer: number
  order?: number
  title: string
  subtitle?: string
  badge?: string
  tone?: GraphTone
  dashed?: boolean
  selected?: boolean
  onSelect?: () => void
  testId?: string
  extra?: ReactNode
  // className düğüm kartının tamamını (zemin, kenar, metin) belirler (palet); icon başlığın önündeki simge; href düğümü bağlantı yapar (yalnız http/https, yeni sekme);
  // secondary düğümün köşesindeki ikinci eylemdir: href verilirse yeni sekmede bağlantı, onSelect verilirse düğme (ör. "madde sayfasını aç").
  className?: string
  icon?: ReactNode
  href?: string
  // trailing href düğümündeki sağ uç simgesini değiştirir (ör. yolu kopyala simgesi); hint düğmenin title'ıdır.
  trailing?: ReactNode
  hint?: string
  secondary?: { href?: string; onSelect?: () => void; label: string; icon?: ReactNode }
}

export interface GraphEdgeModel {
  from: string
  to: string
  label?: string
  line?: GraphLine
  tone?: GraphEdgeTone
  arrow?: boolean
  // description ekran okuyucu listesinde okunan cümledir ("A, B için önkoşul").
  description: string
}

export type GraphDirection = 'down' | 'right'

export interface GraphOptions {
  direction?: GraphDirection
  nodeWidth?: number
  nodeHeight?: number
  gapMain?: number
  gapCross?: number
  padding?: number
}

export interface PlacedNode { id: string; x: number; y: number; layer: number }
export interface PlacedEdge { from: string; to: string; path: string; labelX: number; labelY: number; labelAnchor: 'center' | 'end'; index: number }
export interface GraphLayout {
  width: number
  height: number
  nodes: Record<string, PlacedNode>
  edges: PlacedEdge[]
  // layers her katmanın kapladığı dikdörtgendir (arka plan bandı için).
  layers: { layer: number; x: number; y: number; width: number; height: number }[]
}

// layoutGraph düğümlerin ve kenarların konumunu hesaplar (saf işlev). "down" katmanları yukarıdan aşağı satır, "right" soldan sağa sütun yapar.
export function layoutGraph(nodes: GraphNodeModel[], edges: GraphEdgeModel[], options: GraphOptions = {}): GraphLayout {
  const { direction = 'down', nodeWidth = 168, nodeHeight = 60, gapMain = 64, gapCross = 16, padding = 16 } = options
  const down = direction === 'down'
  const layerIDs = [...new Set(nodes.map(node => node.layer))].sort((a, b) => a - b)
  const byLayer = new Map<number, GraphNodeModel[]>()
  nodes.forEach((node, index) => {
    const list = byLayer.get(node.layer) ?? []
    list.push(Object.assign({}, node, { order: node.order ?? index }))
    byLayer.set(node.layer, list)
  })
  const crossSize = down ? nodeWidth : nodeHeight
  const mainSize = down ? nodeHeight : nodeWidth
  const widest = Math.max(0, ...[...byLayer.values()].map(list => list.length * crossSize + (list.length - 1) * gapCross))
  const placed: Record<string, PlacedNode> = {}
  const layers: GraphLayout['layers'] = []
  layerIDs.forEach((layer, layerIndex) => {
    const list = (byLayer.get(layer) ?? []).sort((a, b) => (a.order ?? 0) - (b.order ?? 0))
    const span = list.length * crossSize + (list.length - 1) * gapCross
    const crossStart = padding + (widest - span) / 2
    const mainStart = padding + layerIndex * (mainSize + gapMain)
    list.forEach((node, index) => {
      const cross = crossStart + index * (crossSize + gapCross)
      placed[node.id] = down ? { id: node.id, x: cross, y: mainStart, layer } : { id: node.id, x: mainStart, y: cross, layer }
    })
    const bandPad = 8
    layers.push(down
      ? { layer, x: padding - bandPad, y: mainStart - bandPad, width: widest + bandPad * 2, height: mainSize + bandPad * 2 }
      : { layer, x: mainStart - bandPad, y: padding - bandPad, width: mainSize + bandPad * 2, height: widest + bandPad * 2 })
  })
  const mainTotal = layerIDs.length * mainSize + Math.max(0, layerIDs.length - 1) * gapMain
  const width = down ? widest + padding * 2 : mainTotal + padding * 2
  const height = down ? mainTotal + padding * 2 : widest + padding * 2

  // Kenar uçları düğüm kenarı boyunca dağıtılır: aynı düğüme giren (ya da çıkan) kenarlar birbirinin üstüne binmez, etiketleri ayrı kalır.
  const exitsOf = (id: string) => edges.filter(edge => edge.from === id && placed[edge.to] && placed[edge.from])
  const entersOf = (id: string) => edges.filter(edge => edge.to === id && placed[edge.to] && placed[edge.from])
  const crossOf = (id: string) => (down ? placed[id].x : placed[id].y)
  const out: PlacedEdge[] = []
  edges.forEach((edge, index) => {
    const source = placed[edge.from]
    const target = placed[edge.to]
    if (!source || !target) return
    const exits = exitsOf(edge.from).sort((a, b) => crossOf(a.to) - crossOf(b.to))
    const enters = entersOf(edge.to).sort((a, b) => crossOf(a.from) - crossOf(b.from))
    const exitSlot = (exits.indexOf(edge) + 1) / (exits.length + 1)
    const enterSlot = (enters.indexOf(edge) + 1) / (enters.length + 1)
    if (down) {
      const sx = source.x + nodeWidth * exitSlot
      const sy = source.y + nodeHeight
      const tx = target.x + nodeWidth * enterSlot
      const ty = target.y
      const mid = sy + gapMain / 2
      out.push({ from: edge.from, to: edge.to, index, path: `M ${sx} ${sy} V ${mid} H ${tx} V ${ty - 2}`, labelX: tx, labelY: ty - gapMain / 4, labelAnchor: 'center' })
    } else {
      const sx = source.x + nodeWidth
      const sy = source.y + nodeHeight * exitSlot
      const tx = target.x
      const ty = target.y + nodeHeight * enterSlot
      const mid = sx + gapMain / 2
      out.push({ from: edge.from, to: edge.to, index, path: `M ${sx} ${sy} H ${mid} V ${ty} H ${tx - 2}`, labelX: tx - 8, labelY: ty, labelAnchor: 'end' })
    }
  })
  return { width, height, nodes: placed, edges: out, layers }
}

const nodeTone: Record<GraphTone, string> = {
  neutral: 'border-l-line-strong',
  running: 'border-l-accent',
  pending: 'border-l-amber',
  failed: 'border-l-red',
  prereq: 'border-l-purple',
  info: 'border-l-blue',
}
const edgeStroke: Record<GraphEdgeTone, string> = { neutral: 'stroke-muted', prereq: 'stroke-purple', danger: 'stroke-red', info: 'stroke-blue' }
const edgeFill: Record<GraphEdgeTone, string> = { neutral: 'fill-muted', prereq: 'fill-purple', danger: 'fill-red', info: 'fill-blue' }
const secondaryClass = 'absolute top-1 right-1 inline-flex size-5 items-center justify-center rounded bg-surface/80 text-muted hover:text-strong focus-visible:outline-2 focus-visible:outline-blue [&_svg]:size-3'
const dash: Record<GraphLine, string | undefined> = { solid: undefined, dashed: '6 6', dotted: '2 5' }

// GraphCanvas düğüm ve kenar modellerini çizer. layerLabels katman bandının köşesine yazılan etiketlerdir ("Step 1 · parallel").
export function GraphCanvas({ nodes, edges, options, layerLabels, ariaLabel, testId, className }: { nodes: GraphNodeModel[]; edges: GraphEdgeModel[]; options?: GraphOptions; layerLabels?: Record<number, string>; ariaLabel: string; testId?: string; className?: string }) {
  const opts = { nodeWidth: 168, nodeHeight: 60, ...options }
  const layout = layoutGraph(nodes, edges, opts)
  const uid = useId().replace(/[^a-zA-Z0-9]/g, '')
  const tones = [...new Set(edges.map(edge => edge.tone ?? 'neutral'))]
  const nodeNames = new Map(nodes.map(node => [node.id, node.title]))
  return <div className={cn('overflow-x-auto rounded-xl border border-line bg-raised', className)} data-testid={testId}>
    <div role="group" aria-label={ariaLabel} className="relative mx-auto" style={{ width: layout.width, height: layout.height }}>
      {layerLabels && layout.layers.map(band => <div key={band.layer} className="absolute rounded-xl bg-inset/70" style={{ left: band.x, top: band.y, width: band.width, height: band.height }}>
        {layerLabels[band.layer] && <span className="absolute -top-0.5 left-2 -translate-y-full text-[11px] leading-4 font-semibold text-muted" aria-hidden="true">{layerLabels[band.layer]}</span>}
      </div>)}
      <svg aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-visible" width={layout.width} height={layout.height}>
        <defs>{tones.map(tone => <marker key={tone} id={`${uid}-${tone}`} orient="auto" markerWidth="6" markerHeight="6" refX="3" refY="3" overflow="visible"><path d="M0 0 L6 3 L0 6 Z" className={edgeFill[tone]} stroke="none" /></marker>)}</defs>
        {layout.edges.map(placed => {
          const edge = edges[placed.index]
          const tone = edge.tone ?? 'neutral'
          return <path key={`${edge.from}>${edge.to}`} d={placed.path} fill="none" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" strokeDasharray={dash[edge.line ?? 'solid']} className={edgeStroke[tone]} markerEnd={edge.arrow === false ? undefined : `url(#${uid}-${tone})`} data-testid={testId ? `${testId}-edge-${edge.from}-${edge.to}` : undefined} />
        })}
      </svg>
      {layout.edges.map(placed => {
        const edge = edges[placed.index]
        return edge.label ? <span key={`label-${edge.from}>${edge.to}`} className={cn('absolute -translate-y-1/2 rounded-full border border-line bg-surface px-1.5 text-[10px] leading-4 font-semibold whitespace-nowrap text-secondary', placed.labelAnchor === 'end' ? '-translate-x-full' : '-translate-x-1/2')} style={{ left: placed.labelX, top: placed.labelY }} aria-hidden="true" data-testid={testId ? `${testId}-label-${edge.from}-${edge.to}` : undefined}>{edge.label}</span> : null
      })}
      {nodes.map(node => {
        const spot = layout.nodes[node.id]
        const custom = !!node.className
        const body = <>
          <span className="flex min-w-0 items-center gap-1.5">{node.icon && <span className="shrink-0 [&_svg]:size-4" aria-hidden="true">{node.icon}</span>}<strong className={cn('min-w-0 truncate text-[13px] leading-[18px] font-bold', custom ? 'text-inherit' : 'text-strong')}>{node.title}</strong>{node.badge && <em className="shrink-0 rounded bg-chip px-1 text-[10px] leading-4 font-bold tracking-[.04em] text-secondary uppercase not-italic">{node.badge}</em>}{node.trailing ? <span className="ml-auto shrink-0 opacity-60 [&_svg]:size-3" aria-hidden="true">{node.trailing}</span> : node.href && <ExternalLink className="ml-auto size-3 shrink-0 opacity-60" aria-hidden="true" />}</span>
          {node.subtitle && <span className={cn('truncate text-[12px] leading-4', custom ? 'opacity-80' : 'text-muted')}>{node.subtitle}</span>}
          {node.extra}
        </>
        const shell = cn('absolute flex min-w-0 rounded-lg border', custom ? node.className : cn('border-l-4 bg-surface', nodeTone[node.tone ?? 'neutral'], node.dashed ? 'border-dashed border-purple' : 'border-line'), node.selected && 'ring-2 ring-accent')
        const style = { left: spot.x, top: spot.y, width: opts.nodeWidth, height: opts.nodeHeight }
        const inner = 'flex h-full w-full min-w-0 flex-1 flex-col justify-center gap-0.5 rounded-[inherit] border-0 bg-transparent px-3 py-1.5 text-left text-inherit no-underline'
        const focus = 'focus-visible:outline-2 focus-visible:outline-blue'
        const primary = node.href
          ? <a href={node.href} target="_blank" rel="noopener noreferrer" title={node.hint} className={cn(inner, 'cursor-pointer', focus)} data-testid={node.testId}>{body}</a>
          : node.onSelect
            ? <button type="button" title={node.hint} className={cn(inner, 'cursor-pointer', focus)} data-testid={node.testId} aria-pressed={node.selected} onClick={node.onSelect}>{body}</button>
            : <div tabIndex={0} className={cn(inner, focus)} data-testid={node.testId}>{body}</div>
        return <div key={node.id} className={cn(shell, (node.href || node.onSelect) && 'hover:brightness-[.97]')} style={style}>
          {primary}
          {node.secondary && (node.secondary.href
            ? <a href={node.secondary.href} target="_blank" rel="noopener noreferrer" className={secondaryClass} aria-label={node.secondary.label} title={node.secondary.label} data-testid={node.testId ? `${node.testId}-secondary` : undefined}>{node.secondary.icon ?? <ExternalLink />}</a>
            : <button type="button" className={cn(secondaryClass, 'cursor-pointer border-0')} aria-label={node.secondary.label} title={node.secondary.label} data-testid={node.testId ? `${node.testId}-secondary` : undefined} onClick={node.secondary.onSelect}>{node.secondary.icon ?? <ExternalLink />}</button>)}
        </div>
      })}
    </div>
    <ul className="sr-only" aria-label={`${ariaLabel}: bağlantılar`} data-testid={testId ? `${testId}-edges` : undefined}>{edges.map(edge => <li key={`${edge.from}>${edge.to}`}>{edge.description}{edge.label ? ` (${edge.label})` : ''}{!nodeNames.has(edge.from) || !nodeNames.has(edge.to) ? ' (bilinmeyen düğüm)' : ''}</li>)}</ul>
  </div>
}
