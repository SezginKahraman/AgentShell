import { Lightbulb } from 'lucide-react'
import { Linked } from './stackGate'
import type { KnownError } from './types'
import { cn } from './ui'

const shortDoc = (path: string) => path.replace(/^\/Users\/[^/]+/, '~')

// LessonNotes düşen çalıştırmanın çıktısında bulunan bilinen hataları kayıtlı çözümüyle gösterir.
export function LessonNotes({ lessons, className }: { lessons?: KnownError[]; className?: string }) {
  if (!lessons?.length) return null
  return <section className={cn('mb-4 rounded-lg border border-amber-border bg-amber-soft px-4 py-3.5 text-[14px] leading-[21px]', className)} data-testid="lesson-notes" aria-label="Bilinen hata">
    <p className="m-0 mb-2 flex items-center gap-2 font-bold text-amber-text [&_svg]:size-4"><Lightbulb />Bu hata daha önce yaşandı</p>
    <ul className="m-0 flex list-none flex-col gap-3.5 p-0">{lessons.map(lesson => <li key={lesson.title} data-testid="lesson-note">
      <strong className="block text-strong">{lesson.title}</strong>
      <p className="m-0 mt-1 whitespace-pre-wrap text-strong [overflow-wrap:anywhere]"><Linked text={lesson.fix} /></p>
      <code className="mt-2 block font-mono text-[12px] leading-[18px] text-secondary [overflow-wrap:anywhere]">{lesson.line}</code>
      {lesson.doc && <span className="mt-1.5 block text-[12px] leading-[18px] text-secondary [overflow-wrap:anywhere]">Ders: <span className="font-mono select-all">{shortDoc(lesson.doc)}</span></span>}
    </li>)}</ul>
  </section>
}

// KnownErrorChip listede düşen satırın çözümünün kayıtlı olduğunu söyler; ayrıntı satıra tıklayınca açılır.
export function KnownErrorChip({ title }: { title?: string }) {
  if (!title) return null
  return <span className="inline-flex max-w-44 shrink-0 items-center gap-1 rounded bg-amber-soft px-1.5 text-[11px] leading-[18px] font-bold text-amber-text [&_svg]:size-3 [&_svg]:shrink-0" title={`Bilinen hata: ${title}`} data-testid="known-error-chip"><Lightbulb /><span className="truncate">Çözümü var</span></span>
}
