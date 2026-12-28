import { ExternalLink, Maximize2, ZoomIn, ZoomOut } from 'lucide-react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { cn } from './ui'
import { useWidth } from './useWidth'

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
  // description düğümün tam açıklamasıdır (ör. linkin uzun notu); düğüm kartında kısaltılırsa tooltip'te okunur.
  description?: string
  secondary?: { href?: string; onSelect?: () => void; label: string; icon?: ReactNode }
}

export interface GraphEdgeModel {
  from: string
  to: string
  label?: string
  line?: GraphLine
  tone?: GraphEdgeTone
  arrow?: boolean
  // thin kenarı ince çizer (iç içe linkin bağlantısı); title kenar etiketinin tam metnidir (etiket kısaltılmış olabilir).
  thin?: boolean
  // faint kenarı soluk çizer (bağımlılık zincirindeki bir linkin maddeye bağı; asıl okuma bağımlılık oklarıdır).
  faint?: boolean
  title?: string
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
// startX/startY kenarın çıkış noktasıdır (sağa yönde kaynak düğümün kenar ortası, aynı düğümden çıkan bütün kenarlar için aynı).
export interface PlacedEdge { from: string; to: string; path: string; startX: number; startY: number; labelX: number; labelY: number; labelAnchor: 'center' | 'end'; index: number }
export interface GraphLayout {
  width: number
  height: number
  nodes: Record<string, PlacedNode>
  edges: PlacedEdge[]
  // layers her katmanın kapladığı dikdörtgendir (arka plan bandı için).
  layers: { layer: number; x: number; y: number; width: number; height: number }[]
}

// LABEL_STACK_STEP girişte yığılan etiketlerin dikey adımıdır (etiket yüksekliği 16 px + boşluk).
const LABEL_STACK_STEP = 18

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

  // Aşağı yönde kenar uçları düğüm kenarı boyunca dağıtılır: aynı düğüme giren (ya da çıkan) kenarlar birbirinin üstüne binmez, etiketleri ayrı kalır.
  // Sağa yönde ise aynı düğümden çıkan kenarlar kenarın ortasındaki tek noktadan başlar ve tek bir gövde (trunk) olarak dağıtım sütununa kadar gider, oradan dallanır;
  // aynı düğüme girenler de hedefin kenar ortasında birleşir. Paralel çizgi demeti oluşmaz; etiketler ve oklar dalın hedef ucundadır, gövdenin üstüne düşmez.
  const exitsOf = (id: string) => edges.filter(edge => edge.from === id && placed[edge.to] && placed[edge.from])
  const entersOf = (id: string) => edges.filter(edge => edge.to === id && placed[edge.to] && placed[edge.from])
  const crossOf = (id: string) => (down ? placed[id].x : placed[id].y)
  const out: PlacedEdge[] = []
  edges.forEach((edge, index) => {
    const source = placed[edge.from]
    const target = placed[edge.to]
    if (!source || !target) {
      // Ucu olmayan kenar çizilmez; geliştirme modunda sessizce kaybolmasın diye uyarılır.
      if (import.meta.env.DEV) console.warn(`GraphCanvas: kenar atlandı, düğüm yok (${edge.from} -> ${edge.to})`)
      return
    }
    if (down) {
      const exits = exitsOf(edge.from).sort((a, b) => crossOf(a.to) - crossOf(b.to))
      const enters = entersOf(edge.to).sort((a, b) => crossOf(a.from) - crossOf(b.from))
      const sx = source.x + nodeWidth * ((exits.indexOf(edge) + 1) / (exits.length + 1))
      const sy = source.y + nodeHeight
      const tx = target.x + nodeWidth * ((enters.indexOf(edge) + 1) / (enters.length + 1))
      const ty = target.y
      const mid = sy + gapMain / 2
      out.push({ from: edge.from, to: edge.to, index, startX: sx, startY: sy, path: `M ${sx} ${sy} V ${mid} H ${tx} V ${ty - 2}`, labelX: tx, labelY: ty - gapMain / 4, labelAnchor: 'center' })
    } else {
      const sx = source.x + nodeWidth
      const sy = source.y + nodeHeight / 2
      const tx = target.x
      const ty = target.y + nodeHeight / 2
      const mid = sx + gapMain / 2
      // Aynı düğüme giren etiketli kenarların etiketleri girişte dikey yığılır (hepsi hedefin hemen solunda, giriş noktası çevresinde ortalı): kısa dal yetmediği
      // için yan yana dizilmez, dikey gövdeyi kesmez ve birbirinin üstüne binmez.
      const labelled = entersOf(edge.to).filter(other => other.label)
      const slot = labelled.indexOf(edge)
      const stackY = slot < 0 ? 0 : (slot - (labelled.length - 1) / 2) * LABEL_STACK_STEP
      out.push({ from: edge.from, to: edge.to, index, startX: sx, startY: sy, path: `M ${sx} ${sy} H ${mid} V ${ty} H ${tx - 2}`, labelX: tx - 8, labelY: ty + stackY, labelAnchor: 'end' })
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
const zoomButton = 'inline-flex size-7 cursor-pointer items-center justify-center rounded-md border-0 bg-transparent p-0 text-secondary hover:bg-hover hover:text-strong focus-visible:outline-2 focus-visible:outline-blue [&_svg]:size-4'
// edgeRank bir gövdeyi paylaşan kenarlarda hangi tonun üstte kalacağını belirler: sonra çizilen görünür; engelleyen en üstte, nötr en altta.
const edgeRank: Record<GraphEdgeTone, number> = { neutral: 0, info: 1, prereq: 2, danger: 3 }
const dash: Record<GraphLine, string | undefined> = { solid: undefined, dashed: '6 6', dotted: '2 5' }

// GraphCanvas düğüm ve kenar modellerini çizer. layerLabels katman bandının köşesine yazılan etiketlerdir ("Step 1 · parallel").
const TOOLBAR_HEIGHT = 44
export const ZOOM_MIN = 0.25
export const ZOOM_MAX = 2.5
const clampZoom = (value: number) => Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, value))

// GraphView yakınlaştırma ve kaydırmadır: sahne translate(x, y) scale(z) ile çizilir.
export interface GraphView { x: number; y: number; z: number }

// fitView sahneyi görüntü alanına sığdırır: büyükse küçültür, küçükse %100'de ortalar.
export function fitView(scene: { width: number; height: number }, area: { width: number; height: number }): GraphView {
  const z = clampZoom(Math.min(1, area.width / scene.width, area.height / scene.height))
  return { z, x: (area.width - scene.width * z) / 2, y: (area.height - scene.height * z) / 2 }
}

// zoomAt görünümü (cx, cy) noktası yerinde kalacak biçimde factor kadar yakınlaştırır.
export function zoomAt(view: GraphView, factor: number, cx: number, cy: number): GraphView {
  const z = clampZoom(view.z * factor)
  const ratio = z / view.z
  return { z, x: cx - (cx - view.x) * ratio, y: cy - (cy - view.y) * ratio }
}

export function GraphCanvas({ nodes, edges, options, layerLabels, ariaLabel, testId, className, zoomable = false, maxViewportHeight = 560 }: { nodes: GraphNodeModel[]; edges: GraphEdgeModel[]; options?: GraphOptions; layerLabels?: Record<number, string>; ariaLabel: string; testId?: string; className?: string; zoomable?: boolean; maxViewportHeight?: number }) {
  const opts = { nodeWidth: 168, nodeHeight: 60, ...options }
  const layout = layoutGraph(nodes, edges, opts)
  const uid = useId().replace(/[^a-zA-Z0-9]/g, '')
  const tones = [...new Set(edges.map(edge => edge.tone ?? 'neutral'))]
  const nodeNames = new Map(nodes.map(node => [node.id, node.title]))

  // Yakınlaştırma (yalnız zoomable): düğmeler, Ctrl/Cmd + tekerlek ve iki parmakla sıkıştırma yakınlaştırır; sürükleyince kayar; "Sığdır" her şeyi görüntü alanına sığdırır.
  // Büyük ağ sığdırılmış başlar. Düğümler odaklanabilir kalır; odak görünüm dışına düşerse görünüm kaydırılır.
  const [viewportRef, areaWidth] = useWidth(0)
  const [view, setView] = useState<GraphView>({ x: 0, y: 0, z: 1 })
  const viewRef = useRef(view)
  viewRef.current = view
  // Araç çubuğu görüntü alanının üstündedir: sığdırılan sahne onun altına yerleşir.
  // Enine sığsın diye küçülen sahnenin altında boş alan kalmaz: yükseklik de aynı oranda kısalır.
  const shrink = areaWidth > 0 ? fitView(layout, { width: areaWidth, height: Infinity }).z : 1
  const viewportHeight = Math.round(Math.max(240, Math.min(layout.height * shrink + TOOLBAR_HEIGHT, maxViewportHeight)))
  const areaSize = () => { const el = viewportRef.current; return el && el.clientWidth > 0 ? { width: el.clientWidth, height: el.clientHeight } : null }
  const fit = useCallback(() => { const area = areaSize(); if (!area) return; const fitted = fitView({ width: layout.width, height: layout.height }, { width: area.width, height: area.height - TOOLBAR_HEIGHT }); setView({ ...fitted, y: fitted.y + TOOLBAR_HEIGHT }) }, [layout.width, layout.height])
  useEffect(() => { if (zoomable) fit() }, [zoomable, fit, viewportHeight])
  const zoomBy = useCallback((factor: number) => { const area = areaSize(); if (area) setView(current => zoomAt(current, factor, area.width / 2, area.height / 2)) }, [])
  useEffect(() => {
    const el = viewportRef.current
    if (!zoomable || !el) return
    const onWheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) return // düz tekerlek sayfayı kaydırır
      event.preventDefault()
      const rect = el.getBoundingClientRect()
      setView(current => zoomAt(current, Math.exp(-event.deltaY * 0.01), event.clientX - rect.left, event.clientY - rect.top))
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [zoomable])
  const pointers = useRef(new Map<number, { x: number; y: number }>())
  const drag = useRef({ moved: false, lastDistance: 0 })
  const suppressClick = useRef(false)
  const onPointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if ((event.target as HTMLElement).closest('[data-graph-toolbar]')) return
    pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY })
    drag.current = { moved: false, lastDistance: 0 }
  }
  const onPointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const known = pointers.current.get(event.pointerId)
    if (!known) return
    const rect = event.currentTarget.getBoundingClientRect()
    const next = { x: event.clientX, y: event.clientY }
    if (pointers.current.size === 2) {
      const others = [...pointers.current.entries()].filter(([id]) => id !== event.pointerId).map(([, point]) => point)
      const before = Math.hypot(known.x - others[0].x, known.y - others[0].y)
      const after = Math.hypot(next.x - others[0].x, next.y - others[0].y)
      pointers.current.set(event.pointerId, next)
      if (before > 0 && after > 0) setView(current => zoomAt(current, after / before, (next.x + others[0].x) / 2 - rect.left, (next.y + others[0].y) / 2 - rect.top))
      drag.current.moved = true
      return
    }
    const dx = next.x - known.x
    const dy = next.y - known.y
    if (!drag.current.moved && Math.hypot(dx, dy) < 4) return
    if (!drag.current.moved) { drag.current.moved = true; try { event.currentTarget.setPointerCapture(event.pointerId) } catch { /* yakalama desteklenmiyor */ } }
    pointers.current.set(event.pointerId, next)
    setView(current => ({ ...current, x: current.x + dx, y: current.y + dy }))
  }
  const onPointerEnd = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!pointers.current.delete(event.pointerId)) return
    if (drag.current.moved) suppressClick.current = true // sürüklemenin sonundaki tık düğümü açmasın
    if (pointers.current.size === 0) window.setTimeout(() => { suppressClick.current = false }, 0)
  }
  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key === '+' || event.key === '=') { event.preventDefault(); zoomBy(1.25) } else if (event.key === '-') { event.preventDefault(); zoomBy(0.8) } else if (event.key === '0') { event.preventDefault(); fit() }
  }
  const onFocusCapture = (event: React.FocusEvent<HTMLDivElement>) => {
    const el = viewportRef.current
    if (!el) return
    el.scrollLeft = 0
    el.scrollTop = 0
    const id = (event.target as HTMLElement).closest('[data-node-id]')?.getAttribute('data-node-id')
    const spot = id ? layout.nodes[id] : undefined
    const area = areaSize()
    if (!spot || !area) return
    const current = viewRef.current
    const margin = 16
    const left = spot.x * current.z + current.x
    const top = spot.y * current.z + current.y
    const right = left + opts.nodeWidth * current.z
    const bottom = top + opts.nodeHeight * current.z
    const dx = left < margin ? margin - left : right > area.width - margin ? area.width - margin - right : 0
    const dy = top < margin ? margin - top : bottom > area.height - margin ? area.height - margin - bottom : 0
    if (dx || dy) setView({ ...current, x: current.x + dx, y: current.y + dy })
  }
  const toolbar = zoomable ? <div className="absolute top-2 right-2 z-10 flex items-center gap-1 rounded-lg border border-line bg-surface/95 p-1 shadow-card" data-graph-toolbar data-testid={testId ? `${testId}-toolbar` : undefined}>
    <button type="button" className={zoomButton} aria-label="Uzaklaştır" title="Uzaklaştır" data-testid={testId ? `${testId}-zoom-out` : undefined} onClick={() => zoomBy(0.8)}><ZoomOut /></button>
    <span className="min-w-10 text-center text-[11px] font-semibold text-secondary tabular-nums" data-testid={testId ? `${testId}-zoom-level` : undefined} aria-live="polite">{Math.round(view.z * 100)}%</span>
    <button type="button" className={zoomButton} aria-label="Yakınlaştır" title="Yakınlaştır" data-testid={testId ? `${testId}-zoom-in` : undefined} onClick={() => zoomBy(1.25)}><ZoomIn /></button>
    <button type="button" className={cn(zoomButton, 'w-auto gap-1 px-2 text-[12px] font-semibold')} aria-label="Sığdır" title="Her şeyi görüntü alanına sığdır" data-testid={testId ? `${testId}-fit` : undefined} onClick={fit}><Maximize2 />Sığdır</button>
  </div> : null

  return <div ref={viewportRef} className={cn('rounded-xl border border-line bg-raised', zoomable ? 'relative cursor-grab touch-none overflow-hidden select-none active:cursor-grabbing' : 'overflow-x-auto', className)} data-testid={testId}
    style={zoomable ? { height: viewportHeight } : undefined}
    {...(zoomable ? { onPointerDown, onPointerMove, onPointerUp: onPointerEnd, onPointerCancel: onPointerEnd, onKeyDown, onFocusCapture, onClickCapture: (event: React.MouseEvent) => { if (suppressClick.current) { event.preventDefault(); event.stopPropagation(); suppressClick.current = false } } } : {})}>
    {toolbar}
    <div role="group" aria-label={ariaLabel} className={zoomable ? 'absolute top-0 left-0 origin-top-left' : 'relative mx-auto'} style={zoomable ? { width: layout.width, height: layout.height, transform: `translate(${view.x}px, ${view.y}px) scale(${view.z})` } : { width: layout.width, height: layout.height }}>
      {layerLabels && layout.layers.map(band => <div key={band.layer} className="absolute rounded-xl bg-inset/70" style={{ left: band.x, top: band.y, width: band.width, height: band.height }}>
        {layerLabels[band.layer] && <span className="absolute -top-0.5 left-2 -translate-y-full text-[11px] leading-4 font-semibold text-muted" aria-hidden="true">{layerLabels[band.layer]}</span>}
      </div>)}
      <svg aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-visible" width={layout.width} height={layout.height}>
        <defs>{tones.map(tone => <marker key={tone} id={`${uid}-${tone}`} orient="auto" markerWidth="6" markerHeight="6" refX="3" refY="3" overflow="visible"><path d="M0 0 L6 3 L0 6 Z" className={edgeFill[tone]} stroke="none" /></marker>)}</defs>
        {[...layout.edges].sort((a, b) => edgeRank[edges[a.index].tone ?? 'neutral'] - edgeRank[edges[b.index].tone ?? 'neutral']).map(placed => {
          const edge = edges[placed.index]
          const tone = edge.tone ?? 'neutral'
          return <path key={`${edge.from}>${edge.to}`} d={placed.path} fill="none" strokeWidth={edge.thin ? 1.25 : 2} strokeLinecap="round" strokeLinejoin="round" strokeDasharray={dash[edge.line ?? 'solid']} className={cn(edgeStroke[tone], edge.faint && 'opacity-30')} data-faint={edge.faint ? 'true' : undefined} markerEnd={edge.arrow === false ? undefined : `url(#${uid}-${tone})`} data-testid={testId ? `${testId}-edge-${edge.from}-${edge.to}` : undefined} />
        })}
      </svg>
      {layout.edges.map(placed => {
        const edge = edges[placed.index]
        return edge.label ? <span key={`label-${edge.from}>${edge.to}`} className={cn('absolute -translate-y-1/2 rounded-full border border-line bg-surface px-1.5 text-[10px] leading-4 font-semibold whitespace-nowrap text-secondary', placed.labelAnchor === 'end' ? '-translate-x-full' : '-translate-x-1/2')} style={{ left: placed.labelX, top: placed.labelY }} title={edge.title ?? edge.label} aria-hidden="true" data-testid={testId ? `${testId}-label-${edge.from}-${edge.to}` : undefined}>{edge.label}</span> : null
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
        const tip = [node.description, node.hint].filter(Boolean).join(' · ') || undefined
        const primary = node.href
          ? <a href={node.href} target="_blank" rel="noopener noreferrer" title={tip} className={cn(inner, 'cursor-pointer', focus)} data-testid={node.testId}>{body}</a>
          : node.onSelect
            ? <button type="button" title={tip} className={cn(inner, 'cursor-pointer', focus)} data-testid={node.testId} aria-pressed={node.selected} onClick={node.onSelect}>{body}</button>
            : <div tabIndex={0} title={tip} className={cn(inner, focus)} data-testid={node.testId}>{body}</div>
        return <div key={node.id} data-node-id={node.id} className={cn(shell, (node.href || node.onSelect) && 'hover:brightness-[.97]')} style={style}>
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
