import { useEffect, useId, useState } from 'react'
import type { ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { ArrowLeft, Info } from 'lucide-react'
import { card, cn } from './ui'

// Kabuk başlığındaki sağ eylem alanının kimliği: sayfalar PageActions ile buraya basar.
export const PAGE_ACTIONS_ID = 'page-actions'

// Sayfa başlığı: h1 30/38 700, altında 14/20 ikincil satır. Sağdaki alan (actions) eylem düğmeleri içindir.
// hideTitle sayfanın kendi başlığı olduğunda (Agents, madde sayfası) kabuk başlığının yalnız gezinme düğmesini ve eylemlerini bırakır. back gelinen yere döner ve her sayfada
// aynı yerdedir: başlığın üstündeki boşlukta, sayfayı aşağı itmeden.
export function PageHeader({ title, subtitle, leading, actions, hideTitle, back }: { title: string; subtitle?: ReactNode; leading?: ReactNode; actions?: ReactNode; hideTitle?: boolean; back?: { name: string; go: () => void } }) {
  return <header className={cn('relative flex flex-wrap items-end justify-between gap-4 px-6 pt-8 pb-5 max-[620px]:px-3.5 max-[620px]:pt-4 max-[620px]:pb-3', hideTitle && 'items-center pt-5 pb-0 max-[620px]:pt-3')}>
    {back && <button type="button" data-testid="page-back" title={`Geri dön: ${back.name}`} className={cn('inline-flex max-w-[320px] cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-[14px] leading-6 font-semibold text-secondary hover:text-strong max-[620px]:basis-full [&_svg]:size-4 [&_svg]:shrink-0', !hideTitle && 'min-[621px]:absolute min-[621px]:top-2 min-[621px]:left-6')} onClick={back.go}><ArrowLeft aria-hidden="true" /><span className="truncate">{back.name}</span></button>}
    <div className={cn('flex min-w-0 items-center gap-2.5', hideTitle ? 'flex-none' : 'flex-[1_1_360px]')}>
      {leading}
      {!hideTitle && <div className="flex min-w-0 flex-col gap-1">
        <h1 className="m-0 text-[30px] leading-[38px] font-bold tracking-[-0.01em] max-[620px]:text-[22px] max-[620px]:leading-7">{title}</h1>
        {subtitle && <p className="m-0 text-[14px] leading-5 text-muted max-[620px]:hidden">{subtitle}</p>}
      </div>}
    </div>
    {actions}
  </header>
}

// Sayfa gövdesinden kabuk başlığının sağına eylem yerleştirir: <PageActions><button …/></PageActions>.
// Hedef öğe ilk çizimden sonra bulunur; bulunana kadar hiçbir şey basılmaz.
export function PageActions({ children }: { children: ReactNode }) {
  const [target, setTarget] = useState<HTMLElement | null>(null)
  useEffect(() => setTarget(document.getElementById(PAGE_ACTIONS_ID)), [])
  return target ? createPortal(children, target) : null
}

type StatTone = 'neutral' | 'green' | 'blue' | 'red' | 'amber'

const statIconTone: Record<StatTone, string> = {
  neutral: 'bg-chip text-secondary',
  green: 'bg-green-soft text-green-strong',
  blue: 'bg-blue-soft text-blue-text',
  red: 'bg-surface text-red',
  amber: 'bg-amber-soft text-amber-text',
}

// Özet kartı: 44px ikon kutusu, 28/34 değer, 13/18 etiket. tone=red kartı kırmızı zemine boyar (uyarı durumu).
export function StatCard({ icon, value, label, tone = 'neutral', trailing, onClick, className, testId, pressed, disabled }: { icon: ReactNode; value: ReactNode; label: ReactNode; tone?: StatTone; trailing?: ReactNode; onClick?: () => void; className?: string; testId?: string; pressed?: boolean; disabled?: boolean }) {
  const alert = tone === 'red'
  const body = <>
    <span className={cn('flex size-11 shrink-0 items-center justify-center rounded-[10px] [&_svg]:size-[22px]', statIconTone[tone])}>{icon}</span>
    <span className="flex min-w-0 flex-1 flex-col"><span className={cn('text-[28px] leading-[34px] font-bold', alert && 'text-red-text')}>{value}</span><span className={cn('truncate text-[13px] leading-[18px] text-muted', alert && 'text-secondary')}>{label}</span></span>
    {trailing && <span className={cn('shrink-0 text-[13px] font-bold', alert && 'text-red-text')}>{trailing}</span>}
  </>
  const shell = cn(card, 'flex min-w-0 flex-[1_1_220px] items-center gap-4 px-5 py-4 text-left text-inherit', alert && 'border-red-border bg-red-soft', onClick && !disabled && 'cursor-pointer hover:border-line-strong', pressed && 'border-strong ring-2 ring-strong', disabled && 'cursor-not-allowed opacity-60', className)
  return onClick ? <button type="button" className={shell} data-testid={testId} onClick={onClick} aria-pressed={pressed} disabled={disabled}>{body}</button> : <div className={shell} data-testid={testId}>{body}</div>
}

// Başlıklı kart bölümü. Başlık 15/22 700; çocuklar kartın kenarına kadar uzanır (tablo, liste).
export function Panel({ title, action, children, className = '' }: { title: string; action?: ReactNode; children: ReactNode; className?: string }) {
  return <section className={cn(card, 'panel mb-4 overflow-hidden', className)}><header className="flex min-h-12 items-center justify-between gap-3 px-4"><h2 className="m-0 text-[15px] leading-[22px] font-bold">{title}</h2>{action}</header>{children}</section>
}

// shortLine uzun bir açıklamanın kartta gösterilen tek satırlık özetidir: ilk satır ve ilk cümle, en çok max karakter. Tam metin InfoTip'te kalır.
export function shortLine(text: string | undefined, max = 90): { line: string; truncated: boolean } {
  const clean = (text ?? '').replace(/\s+/g, ' ').trim()
  if (!clean) return { line: '', truncated: false }
  const sentence = clean.match(/^.*?[.!?](?=\s|$)/)?.[0] ?? clean
  const line = sentence.length > max ? `${sentence.slice(0, max - 1).trimEnd()}…` : sentence
  return { line, truncated: line !== clean }
}

// InfoTip uzun açıklamayı kartın dışına alan ⓘ düğmesidir: üstüne gelince ya da odaklanınca açılır; Esc ve odak kaybı (ya da fare ayrılınca) kapatır.
// Düğme aria-describedby ile açıklamaya bağlanır (kapalıyken de DOM'da, gizli). Kart içinde tıklama kartı açmaz.
export function InfoTip({ text, label = 'Açıklama', className, testId, align = 'left' }: { text: ReactNode; label?: string; className?: string; testId?: string; align?: 'left' | 'right' }) {
  const id = useId()
  const [open, setOpen] = useState(false)
  return <span className={cn('relative inline-flex shrink-0 align-middle', className)} onClick={event => event.stopPropagation()} onMouseEnter={() => setOpen(true)} onMouseLeave={() => setOpen(false)}>
    <button type="button" aria-label={label} aria-describedby={id} aria-expanded={open} data-testid={testId ? `${testId}-button` : undefined} className="inline-flex size-6 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-muted hover:bg-control-hover hover:text-strong focus-visible:bg-control-hover focus-visible:text-strong"
      onFocus={() => setOpen(true)} onBlur={() => setOpen(false)} onKeyDown={event => { if (event.key === 'Escape' && open) { event.stopPropagation(); setOpen(false) } }}><Info className="size-4" aria-hidden="true" /></button>
    <span id={id} role="tooltip" hidden={!open} data-testid={testId} className={cn('absolute top-full z-50 mt-1 w-[min(340px,80vw)] rounded-lg border border-line bg-surface px-3 py-2 text-left text-[13px] leading-[19px] font-normal whitespace-normal text-secondary shadow-float', align === 'right' ? 'right-0' : 'left-0')}>{text}</span>
  </span>
}

// CollapsibleList ilk limit kaydı gösterir; fazlası "Tümünü göster (N)" ile açılır, "Daha az göster" ile kapanır. Kaydırma yerine sayfanın sonsuz uzamasını önler.
export function CollapsibleList<T>({ items, limit = 5, render, testId, className, showAllLabel = 'Tümünü göster', showLessLabel = 'Daha az göster' }: { items: T[]; limit?: number; render: (item: T, index: number) => ReactNode; testId?: string; className?: string; showAllLabel?: string; showLessLabel?: string }) {
  const [expanded, setExpanded] = useState(false)
  const hidden = Math.max(0, items.length - limit)
  const shown = expanded || hidden === 0 ? items : items.slice(0, limit)
  return <>
    {shown.map((item, index) => render(item, index))}
    {hidden > 0 && <button type="button" data-testid={testId ? `${testId}-toggle` : undefined} aria-expanded={expanded} className={cn('mt-1 inline-flex h-8 cursor-pointer items-center self-start border-0 bg-transparent px-0 text-[13px] font-semibold text-blue-text hover:underline', className)} onClick={() => setExpanded(value => !value)}>{expanded ? showLessLabel : `${showAllLabel} (${items.length})`}</button>}
  </>
}
