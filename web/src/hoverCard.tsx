import { useEffect, useImperativeHandle, useRef, useState } from 'react'
import type { FocusEvent, PointerEvent, ReactNode, Ref } from 'react'
import { createPortal } from 'react-dom'

// OPEN_MS imlecin yalnız geçip gitmediğinden emin olmak içindir. CLOSE_MS yandaki öğeye geçerken kartın yanıp sönmesini önler.
const OPEN_MS = 120, CLOSE_MS = 80
const WIDTH = 420, GAP = 8, ROOM = 340

type Show = (x: number, target: HTMLElement) => ReactNode
interface Hover { show: Show; target: HTMLElement; x: number }

interface Layer { move: (show: Show, target: HTMLElement, x: number, wait?: number) => void; leave: (wait: number) => void }

// useHoverCard üstünde durulan öğeyi anlatan karttır: on(show) öğeye yayılır, card bir kez çizilir. show imlecin yatay yerini alır, uzun bir öğe her yerinde
// başka şey söyleyebilir. Klavyeyle gelince de açılır; dokunmada açılmaz, dokunuş öğenin kendi işini yapar.
export function useHoverCard() {
  const layer = useRef<Layer>(null)
  const on = (show: Show) => ({
    onPointerMove: ({ currentTarget, clientX, pointerType }: PointerEvent<HTMLElement>) => { if (pointerType !== 'touch') layer.current?.move(show, currentTarget, clientX) },
    onPointerLeave: () => layer.current?.leave(CLOSE_MS),
    onFocus: ({ currentTarget }: FocusEvent<HTMLElement>) => {
      if (!currentTarget.matches(':focus-visible')) return
      const box = currentTarget.getBoundingClientRect()
      layer.current?.move(show, currentTarget, box.left + box.width / 2, 0)
    },
    onBlur: () => layer.current?.leave(0),
  })
  return { on, card: <HoverLayer ref={layer} /> }
}

// HoverLayer açık kartı kendi tutar: imleç oynadıkça yalnız kart yeniden çizilir, altındaki sayfa değil.
function HoverLayer({ ref }: { ref: Ref<Layer> }) {
  const [hover, setHover] = useState<Hover | null>(null)
  const timer = useRef(0), pending = useRef<HTMLElement | null>(null), at = useRef(0)
  const target = hover?.target
  const plan = (next: HTMLElement | null, change: () => void, wait: number) => {
    window.clearTimeout(timer.current)
    pending.current = next
    timer.current = window.setTimeout(() => { pending.current = null; change() }, wait)
  }
  useImperativeHandle(ref, () => ({
    move: (show, next, x, wait = target ? 0 : OPEN_MS) => {
      at.current = x
      if (target === next) { window.clearTimeout(timer.current); pending.current = null; setHover({ show, target, x }) }
      else if (pending.current !== next) plan(next, () => setHover({ show, target: next, x: at.current }), wait)
    },
    leave: wait => plan(null, () => setHover(null), wait),
  }))
  useEffect(() => () => window.clearTimeout(timer.current), [])
  // Öğe altından çekilirse (gün değişti, liste yenilendi) ayrılma olayı gelmez.
  useEffect(() => { if (hover && !hover.target.isConnected) setHover(null) })
  useEffect(() => {
    if (!target) return
    const close = () => setHover(null)
    const scrolled = (event: Event) => { if ((event.target as Node).contains(target)) close() }
    window.addEventListener('scroll', scrolled, true)
    window.addEventListener('blur', close)
    return () => { window.removeEventListener('scroll', scrolled, true); window.removeEventListener('blur', close) }
  }, [target])
  return hover && <HoverCard target={hover.target} x={hover.x}>{hover.show(hover.x, hover.target)}</HoverCard>
}

// HoverCard öğenin altında, yer yoksa üstünde durur. İmleci tutmaz: altındaki düğme tıklanabilir kalır.
function HoverCard({ target, x, children }: { target: HTMLElement; x: number; children: ReactNode }) {
  const box = target.getBoundingClientRect(), width = Math.min(WIDTH, window.innerWidth - 2 * GAP), below = window.innerHeight - box.bottom
  const side = below >= ROOM || below >= box.top ? { top: box.bottom + GAP, maxHeight: below - 2 * GAP } : { bottom: window.innerHeight - box.top + GAP, maxHeight: box.top - 2 * GAP }
  return createPortal(<div role="tooltip" data-testid="hover-card" className="pointer-events-none fixed z-[70] overflow-hidden rounded-xl border border-line bg-surface px-4 py-3.5 text-left shadow-float"
    style={{ width, left: Math.max(GAP, Math.min(window.innerWidth - width - GAP, x - width / 2)), ...side }}>{children}</div>, document.body)
}
