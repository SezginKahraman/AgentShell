import { useRef } from 'react'
import type { ComponentProps } from 'react'
import { cn, field } from './ui'

const text = 'h-12 w-full py-[11px] text-[16px] leading-6'

// MentionBox yazarken @etiketleri işaretleyen kutudur. İşaretler kutunun arkasında, aynı ölçülerle çizilen saydam metnin zeminidir.
export function MentionBox({ value, split, kindOf, inputRef, ...props }: Omit<ComponentProps<'textarea'>, 'value' | 'className'> & { value: string; split: RegExp; kindOf: (part: string) => string | undefined; inputRef: ComponentProps<'textarea'>['ref'] }) {
  const back = useRef<HTMLDivElement>(null)
  return <div className="relative min-w-0 flex-1">
    <div ref={back} aria-hidden="true" className={cn(field, text, 'pointer-events-none absolute inset-0 overflow-hidden break-words whitespace-pre-wrap text-transparent')}>{value.split(split).map((part, index) => {
      const mark = index % 2 ? kindOf(part) : undefined // tek sıradakiler yakalanan etiketlerdir, aradakiler düz metin
      return mark ? <mark key={index} className={cn('rounded text-transparent', mark)}>{part}</mark> : part
    })}</div>
    <textarea {...props} ref={inputRef} value={value} className={cn(field, text, 'relative block resize-none break-words bg-transparent')} onScroll={event => { if (back.current) back.current.scrollTop = event.currentTarget.scrollTop }} />
  </div>
}
