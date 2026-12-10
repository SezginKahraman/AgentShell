import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { card, cn } from './ui'

// Kabuk başlığındaki sağ eylem alanının kimliği: sayfalar PageActions ile buraya basar.
export const PAGE_ACTIONS_ID = 'page-actions'

// Sayfa başlığı: h1 30/38 700, altında 14/20 ikincil satır. Sağdaki alan (actions) eylem düğmeleri içindir.
export function PageHeader({ title, subtitle, leading, actions }: { title: string; subtitle?: ReactNode; leading?: ReactNode; actions?: ReactNode }) {
  return <header className="flex flex-wrap items-end justify-between gap-4 px-6 pt-8 pb-5 max-[620px]:px-3.5 max-[620px]:pt-4 max-[620px]:pb-3">
    <div className="flex min-w-0 flex-[1_1_360px] items-center gap-2.5">
      {leading}
      <div className="flex min-w-0 flex-col gap-1">
        <h1 className="m-0 text-[30px] leading-[38px] font-bold tracking-[-0.01em] max-[620px]:text-[22px] max-[620px]:leading-7">{title}</h1>
        {subtitle && <p className="m-0 text-[14px] leading-5 text-muted max-[620px]:hidden">{subtitle}</p>}
      </div>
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
export function StatCard({ icon, value, label, tone = 'neutral', trailing, onClick, className, testId }: { icon: ReactNode; value: ReactNode; label: ReactNode; tone?: StatTone; trailing?: ReactNode; onClick?: () => void; className?: string; testId?: string }) {
  const alert = tone === 'red'
  const body = <>
    <span className={cn('flex size-11 shrink-0 items-center justify-center rounded-[10px] [&_svg]:size-[22px]', statIconTone[tone])}>{icon}</span>
    <span className="flex min-w-0 flex-1 flex-col"><span className={cn('text-[28px] leading-[34px] font-bold', alert && 'text-red-text')}>{value}</span><span className={cn('truncate text-[13px] leading-[18px] text-muted', alert && 'text-secondary')}>{label}</span></span>
    {trailing && <span className={cn('shrink-0 text-[13px] font-bold', alert && 'text-red-text')}>{trailing}</span>}
  </>
  const shell = cn(card, 'flex min-w-0 flex-[1_1_220px] items-center gap-4 px-5 py-4 text-left text-inherit', alert && 'border-red-border bg-red-soft', onClick && 'cursor-pointer hover:border-line-strong', className)
  return onClick ? <button type="button" className={shell} data-testid={testId} onClick={onClick}>{body}</button> : <div className={shell} data-testid={testId}>{body}</div>
}

// Başlıklı kart bölümü. Başlık 15/22 700; çocuklar kartın kenarına kadar uzanır (tablo, liste).
export function Panel({ title, action, children, className = '' }: { title: string; action?: ReactNode; children: ReactNode; className?: string }) {
  return <section className={cn(card, 'panel mb-4 overflow-hidden', className)}><header className="flex min-h-12 items-center justify-between gap-3 px-4"><h2 className="m-0 text-[15px] leading-[22px] font-bold">{title}</h2>{action}</header>{children}</section>
}
