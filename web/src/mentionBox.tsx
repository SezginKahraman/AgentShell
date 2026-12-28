import { useRef, useState } from 'react'
import type { ComponentProps, PointerEvent } from 'react'
import { takesFiles } from './attachments'
import { cn, field } from './ui'

const BOX_MIN = 48
const BOX_KEY = 'agentshell.lounge.box'
const clampBox = (height: number) => Math.round(Math.min(Math.max(height, BOX_MIN), window.innerHeight * 0.6))

// useBoxHeight kullanıcının seçtiği kutu boyudur; tarayıcıda saklanır.
export function useBoxHeight() {
  const [height, setHeight] = useState(() => { try { return clampBox(Number(localStorage.getItem(BOX_KEY)) || BOX_MIN) } catch { return BOX_MIN } })
  const change = (next: number) => { const value = clampBox(next); setHeight(value); try { localStorage.setItem(BOX_KEY, String(value)) } catch { /* özel kip */ } }
  return [height, change] as const
}

// BoxResizer yazı kutusunun üst kenarıdır: sürükleyince ya da yukarı/aşağı okla kutu büyür küçülür, çift tıkla ilk boyuna döner.
export function BoxResizer({ height, onChange }: { height: number; onChange: (height: number) => void }) {
  const start = useRef<{ y: number; height: number } | null>(null)
  const stop = (event: PointerEvent<HTMLDivElement>) => { start.current = null; if (event.currentTarget.hasPointerCapture?.(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId) }
  return <div role="separator" aria-orientation="horizontal" aria-label="Yazı kutusunun boyu" aria-valuenow={height} aria-valuemin={BOX_MIN} tabIndex={0} title="Sürükleyerek büyüt, çift tıkla sıfırla" className="group/resize absolute inset-x-0 -top-1.5 flex h-4 cursor-ns-resize touch-none items-center justify-center outline-none"
    onPointerDown={event => { event.preventDefault(); event.currentTarget.setPointerCapture?.(event.pointerId); start.current = { y: event.clientY, height: event.currentTarget.parentElement?.querySelector('textarea')?.offsetHeight || height } }}
    onPointerMove={event => { if (start.current) onChange(start.current.height + start.current.y - event.clientY) }}
    onPointerUp={stop} onPointerCancel={stop} onDoubleClick={() => onChange(BOX_MIN)}
    onKeyDown={event => { const step = event.key === 'ArrowUp' ? 24 : event.key === 'ArrowDown' ? -24 : 0; if (step) { event.preventDefault(); onChange(height + step) } }}>
    <span className="h-1 w-10 rounded-full bg-line-strong transition-colors group-hover/resize:bg-blue group-focus-visible/resize:bg-blue" />
  </div>
}

const text = 'h-auto w-full py-[11px] text-[16px] leading-6'

// MentionBox yazarken @etiketleri işaretleyen kutudur. İşaretler kutunun arkasında, aynı ölçülerle çizilen saydam metnin zeminidir; kutunun boyunu da bu
// metin verir: yazdıkça ekranın %40'ına kadar büyür, height kullanıcının seçtiği en küçük boydur.
export function MentionBox({ value, split, kindOf, inputRef, height = BOX_MIN, ...props }: Omit<ComponentProps<'textarea'>, 'value' | 'className'> & { value: string; height?: number; split: RegExp; kindOf: (part: string) => string | undefined; inputRef: ComponentProps<'textarea'>['ref'] }) {
  const size = { minHeight: height, maxHeight: `max(40vh, ${height}px)` }
  const back = useRef<HTMLDivElement>(null)
  return <div className="relative min-w-0 flex-1">
    <div ref={back} aria-hidden="true" style={size} className={cn(field, text, 'pointer-events-none overflow-hidden break-words whitespace-pre-wrap text-transparent')}>{value.split(split).map((part, index) => {
      const mark = index % 2 ? kindOf(part) : undefined // tek sıradakiler yakalanan etiketlerdir, aradakiler düz metin
      return mark ? <mark key={index} className={cn('rounded text-transparent', mark)}>{part}</mark> : part
    })}{'\u200b'}</div>
    <textarea {...props} {...takesFiles} ref={inputRef} value={value} className={cn(field, text, 'absolute inset-0 block h-full resize-none break-words bg-transparent')} onScroll={event => { if (back.current) back.current.scrollTop = event.currentTarget.scrollTop }} />
  </div>
}
