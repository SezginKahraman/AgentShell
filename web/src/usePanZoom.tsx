import { Maximize2, ZoomIn, ZoomOut } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { MouseEvent, PointerEvent, RefObject } from 'react'
import { cn } from './ui'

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

// usePanZoom bir görüntü alanındaki sahneyi kaydırır ve yakınlaştırır: sürükleme, iki parmakla sıkıştırma, Ctrl/Cmd + tekerlek. wheelPans düz tekerleği (iki parmak
// kaydırmayı) da sahneye verir. ignore içinden başlayan sürükleme sahneyi kaydırmaz.
export function usePanZoom(viewportRef: RefObject<HTMLDivElement | null>, { enabled, wheelPans = false, ignore = '[data-graph-toolbar]' }: { enabled: boolean; wheelPans?: boolean; ignore?: string }) {
  const [view, setView] = useState<GraphView>({ x: 0, y: 0, z: 1 })
  const pointers = useRef(new Map<number, { x: number; y: number }>())
  const drag = useRef({ moved: false, lastDistance: 0 })
  const suppressClick = useRef(false)
  const areaSize = useCallback(() => { const el = viewportRef.current; return el && el.clientWidth > 0 ? { width: el.clientWidth, height: el.clientHeight } : null }, [viewportRef])
  const zoomBy = useCallback((factor: number) => { const area = areaSize(); if (area) setView(current => zoomAt(current, factor, area.width / 2, area.height / 2)) }, [areaSize])
  useEffect(() => {
    const el = viewportRef.current
    if (!enabled || !el) return
    const zoomPoint = (factor: number, clientX: number, clientY: number) => {
      const rect = el.getBoundingClientRect()
      setView(current => zoomAt(current, factor, clientX - rect.left, clientY - rect.top))
    }
    const onWheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) {
        if (!wheelPans) return // düz tekerlek sayfayı kaydırır
        event.preventDefault()
        const unit = event.deltaMode === 1 ? 16 : 1
        const [dx, dy] = event.shiftKey && !event.deltaX ? [event.deltaY, 0] : [event.deltaX, event.deltaY]
        setView(current => ({ ...current, x: current.x - dx * unit, y: current.y - dy * unit }))
        return
      }
      event.preventDefault()
      // Fare tekerleğinin tek tıkı büyük bir adımdır; tuvalde sınırlanır.
      const delta = wheelPans ? Math.max(-25, Math.min(25, event.deltaY)) : event.deltaY
      zoomPoint(Math.exp(-delta * 0.01), event.clientX, event.clientY)
    }
    // Safari ve Mac uygulaması dokunmatik yüzeydeki sıkıştırmayı tekerlek olarak değil "gesture" olayıyla verir.
    let scale = 1
    const onGesture = (event: Event) => {
      const gesture = event as Event & { scale: number; clientX: number; clientY: number }
      event.preventDefault()
      if (event.type === 'gesturechange' && !pointers.current.size) zoomPoint(gesture.scale / scale, gesture.clientX, gesture.clientY)
      scale = gesture.scale
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    const gestures = wheelPans ? ['gesturestart', 'gesturechange'] : []
    gestures.forEach(name => el.addEventListener(name, onGesture))
    return () => { el.removeEventListener('wheel', onWheel); gestures.forEach(name => el.removeEventListener(name, onGesture)) }
  }, [enabled, wheelPans, viewportRef])
  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if ((event.target as HTMLElement).closest(ignore)) return
    pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY })
    drag.current = { moved: false, lastDistance: 0 }
  }
  const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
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
  const onPointerEnd = (event: PointerEvent<HTMLDivElement>) => {
    if (!pointers.current.delete(event.pointerId)) return
    if (drag.current.moved) suppressClick.current = true // sürüklemenin sonundaki tık düğümü açmasın
    if (pointers.current.size === 0) window.setTimeout(() => { suppressClick.current = false }, 0)
  }
  const onClickCapture = (event: MouseEvent) => { if (suppressClick.current) { event.preventDefault(); event.stopPropagation(); suppressClick.current = false } }
  return { view, setView, areaSize, zoomBy, handlers: { onPointerDown, onPointerMove, onPointerUp: onPointerEnd, onPointerCancel: onPointerEnd, onClickCapture } }
}

const zoomButton = 'inline-flex size-7 cursor-pointer items-center justify-center rounded-md border-0 bg-transparent p-0 text-secondary hover:bg-hover hover:text-strong focus-visible:outline-2 focus-visible:outline-blue [&_svg]:size-4'

// ZoomToolbar sahnenin sağ üstündeki − yüzde + Sığdır çubuğudur.
export function ZoomToolbar({ zoom, zoomBy, fit, testId, textClassName }: { zoom: number; zoomBy: (factor: number) => void; fit: () => void; testId?: string; textClassName?: string }) {
  return <div className="absolute top-2 right-2 z-10 flex items-center gap-1 rounded-lg border border-line bg-surface/95 p-1 shadow-card" data-graph-toolbar data-testid={testId ? `${testId}-toolbar` : undefined}>
    <button type="button" className={zoomButton} aria-label="Uzaklaştır" title="Uzaklaştır" data-testid={testId ? `${testId}-zoom-out` : undefined} onClick={() => zoomBy(0.8)}><ZoomOut /></button>
    <span className={cn('min-w-10 text-center text-[11px] font-semibold text-secondary tabular-nums', textClassName)} data-testid={testId ? `${testId}-zoom-level` : undefined} aria-live="polite">{Math.round(zoom * 100)}%</span>
    <button type="button" className={zoomButton} aria-label="Yakınlaştır" title="Yakınlaştır" data-testid={testId ? `${testId}-zoom-in` : undefined} onClick={() => zoomBy(1.25)}><ZoomIn /></button>
    <button type="button" className={cn(zoomButton, 'w-auto gap-1 px-2 text-[12px] font-semibold', textClassName)} aria-label="Sığdır" title="Her şeyi görüntü alanına sığdır" data-testid={testId ? `${testId}-fit` : undefined} onClick={fit}><Maximize2 />Sığdır</button>
  </div>
}
