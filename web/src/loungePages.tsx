import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Download, FileText, LoaderCircle, Trash2, Workflow, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { Diagram, DiagramThumb } from './diagram'
import { Markdown } from './markdown'
import { downloadPagePDF } from './pagePdf'
import type { LoungePage, LoungePageRef } from './types'
import { StarButton } from './favorites'
import { button, buttonDanger, buttonSmall, card, chip, cn, field, fieldSmall, iconButtonGhost, modalScrim, modalShell } from './ui'

export type PagesApi = Pick<AgentShellApi, 'loungePage' | 'loungePages' | 'deleteLoungePage' | 'loungePagePDF'>
// PageView pencerede ne göründüğüdür: tek sayfa, bütün sayfaların listesi ya da hiçbiri.
export type PageView = number | 'all' | null

const when = (at: string) => new Date(at).toLocaleString('tr-TR', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
const pageFacts = (page: { diagrams: number; version: number }) => [page.diagrams > 0 && `${page.diagrams} şema`, page.version > 1 && `sürüm ${page.version}`].filter(Boolean).join(' · ')

// PageCard mesajın altındaki karttır. Sonradan güncellenen sayfanın eski mesajında yalnız tek satır kalır.
export function PageCard({ page, onOpen }: { page: LoungePageRef; onOpen: () => void }) {
  if (page.version < page.latest) return <button type="button" className="mt-0.5 flex max-w-full cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-left text-[15px] text-muted hover:underline" data-testid="page-card" onClick={onOpen}><FileText className="size-4 shrink-0" aria-hidden="true" /><span className="truncate">{page.title}</span><span className="shrink-0">· sonra güncellendi</span></button>
  const facts = pageFacts(page)
  return <button type="button" className={cn(card, 'mt-1.5 mb-1 flex w-[min(460px,100%)] cursor-pointer items-stretch overflow-hidden p-0 text-left whitespace-normal hover:border-line-strong')} data-testid="page-card" onClick={onOpen}>
    <span className="flex h-[84px] w-[132px] shrink-0 items-center justify-center border-0 border-r border-solid border-line-soft bg-surface p-2 max-[520px]:w-[84px]">{page.preview ? <DiagramThumb source={page.preview} /> : page.diagrams > 0 ? <Workflow className="size-7 text-muted" aria-hidden="true" /> : <FileText className="size-7 text-muted" aria-hidden="true" />}</span>
    <span className="flex min-w-0 flex-1 flex-col justify-center gap-0.5 px-3.5 py-2">
      <strong className="line-clamp-2 text-[16px] leading-[22px] text-strong">{page.title}</strong>
      <span className="text-[14px] leading-5 text-muted">{facts && `${facts} · `}<span className="font-semibold text-blue-text">Aç</span></span>
    </span>
  </button>
}

// PagesDialog bir sayfayı ya da bütün sayfaların listesini ortada açar. latest sayfanın bilinen son sürümüdür: artınca açık sayfa yenilenir.
export function PagesDialog({ view, latest, api, onView, onOpenItem, onProblem }: { view: PageView; latest?: number; api: PagesApi; onView: (view: PageView) => void; onOpenItem?: (key: string) => void; onProblem?: (page: LoungePage, reason: string) => void }) {
  const dialog = useRef<HTMLDivElement>(null)
  const open = view !== null
  const close = useRef(onView)
  close.current = onView
  useEffect(() => {
    if (!open) return
    dialog.current?.focus()
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') close.current(null) }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [open])
  if (!open) return null
  return createPortal(<>
    <button type="button" className={modalScrim} aria-label="Pencereyi kapat" onClick={() => onView(null)} />
    <div ref={dialog} tabIndex={-1} className={cn(modalShell, 'max-h-[92vh] w-[min(1080px,calc(100vw-28px))] outline-none max-[600px]:p-4')} role="dialog" aria-modal="true" aria-labelledby="lounge-page-title" data-testid="lounge-page">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={() => onView(null)}><X /></button>
      {view === 'all' ? <PageList api={api} onOpen={onView} /> : <PageBody key={view} id={view} latest={latest} api={api} onClose={() => onView(null)} onOpenItem={onOpenItem} onProblem={onProblem} />}
    </div>
  </>, document.body)
}

function PageList({ api, onOpen }: { api: PagesApi; onOpen: (id: number) => void }) {
  const [pages, setPages] = useState<LoungePage[] | null>(null)
  const [error, setError] = useState('')
  useEffect(() => { api.loungePages().then(setPages, (cause: unknown) => setError(cause instanceof Error ? cause.message : 'Sayfalar okunamadı')) }, [api])
  return <>
    <h2 className="m-0 mb-3 pr-10 text-[20px] leading-7 font-bold" id="lounge-page-title">Sayfalar</h2>
    {error && <p role="alert" className="text-[15px] text-red-text">{error}</p>}
    {!pages && !error && <p className="text-[15px] text-muted">Yükleniyor…</p>}
    {pages && <PageRows pages={pages} onOpen={onOpen} />}
  </>
}

function PageRows({ pages, onOpen, small = false }: { pages: LoungePage[]; onOpen: (id: number) => void; small?: boolean }) {
  return <ul className="m-0 list-none p-0">{pages.map(page => <li key={page.id} className="border-0 border-b border-solid border-line-soft last:border-b-0">
    <button type="button" className={cn('flex w-full cursor-pointer flex-col gap-0.5 border-0 bg-transparent px-1 text-left hover:bg-hover', small ? 'py-2' : 'py-2.5')} data-testid="page-row" onClick={() => onOpen(page.id)}>
      <strong className={cn('text-strong [overflow-wrap:anywhere]', small ? 'text-[14px] leading-5' : 'text-[16px] leading-6')}>{page.title}</strong>
      <span className={cn('text-muted', small ? 'text-[13px] leading-[18px]' : 'text-[14px] leading-5')}>{[!small && page.work_item, page.author || 'Anonim', when(page.at), pageFacts(page)].filter(Boolean).join(' · ')}</span>
    </button>
  </li>)}</ul>
}

function PageBody({ id, latest, api, onClose, onOpenItem, onProblem }: { id: number; latest?: number; api: PagesApi; onClose: () => void; onOpenItem?: (key: string) => void; onProblem?: (page: LoungePage, reason: string) => void }) {
  const [page, setPage] = useState<LoungePage | null>(null)
  // version sıfırsa son sürüm gösterilir.
  const [version, setVersion] = useState(0)
  const [source, setSource] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [printing, setPrinting] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    let current = true
    api.loungePage(id, version).then(next => { if (current) { setPage(next); setError('') } }, () => { if (current) setError('Sayfa okunamadı, silinmiş olabilir.') })
    return () => { current = false }
  }, [api, id, version, latest])
  const remove = async () => {
    try { await api.deleteLoungePage(id); onClose() } catch (cause) { setError(cause instanceof Error ? cause.message : 'Sayfa silinemedi') }
  }
  const download = async (shown: LoungePage) => {
    setPrinting(true); setError('')
    try { await downloadPagePDF(shown, api) } catch (cause) { setError(cause instanceof Error ? cause.message : 'PDF hazırlanamadı') } finally { setPrinting(false) }
  }
  const old = !!page && page.version < page.latest
  return <>
    <div className="flex items-start gap-1.5 pr-10"><h2 className="m-0 text-[22px] leading-8 font-bold [overflow-wrap:anywhere]" id="lounge-page-title">{page?.title ?? 'Sayfa'}</h2>{page && <StarButton kind="page" id={String(id)} title={page.title} />}</div>
    {error && <p role="alert" className="text-[15px] text-red-text">{error}</p>}
    {!page && !error && <p className="text-[15px] text-muted">Yükleniyor…</p>}
    {page && <>
      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-2 border-0 border-b border-solid border-line-soft pb-3 text-[15px] text-secondary">
        <span>{page.author || 'Anonim'} · {when(page.at)}</span>
        {page.work_item && (onOpenItem ? <button type="button" className={cn(chip, 'cursor-pointer px-2 py-0 text-[13px] hover:border-line-strong')} onClick={() => onOpenItem(page.work_item!)}>{page.work_item}</button> : <span className={cn(chip, 'px-2 py-0 text-[13px]')}>{page.work_item}</span>)}
        {(page.versions?.length ?? 0) > 1 && <select aria-label="Sürüm" className={cn(field, fieldSmall, 'w-auto text-[14px]')} value={page.version} onChange={event => setVersion(Number(event.target.value) === page.latest ? 0 : Number(event.target.value))}>{page.versions!.map(item => <option key={item.version} value={item.version}>Sürüm {item.version} · {when(item.at)}</option>)}</select>}
        <span className="ml-auto flex items-center gap-2">
          {removing
            ? <><span className="text-red-text">Bütün sürümleri silinsin mi?</span><button type="button" className={cn(button, buttonSmall, buttonDanger)} onClick={() => void remove()}>Sil</button><button type="button" className={cn(button, buttonSmall)} onClick={() => setRemoving(false)}>Vazgeç</button></>
            : <><button type="button" className={cn(button, buttonSmall)} disabled={printing} onClick={() => void download(page)}>{printing ? <LoaderCircle className="animate-spin" /> : <Download />}{printing ? 'Hazırlanıyor…' : 'PDF indir'}</button><button type="button" className={cn(button, buttonSmall)} aria-pressed={source} onClick={() => setSource(value => !value)}>{source ? 'Sayfayı göster' : 'Kaynağı göster'}</button><button type="button" className={iconButtonGhost} aria-label="Sayfayı sil" title="Sayfayı sil" onClick={() => setRemoving(true)}><Trash2 /></button></>}
        </span>
      </div>
      {old && <p className="mt-3 mb-0 rounded-lg bg-amber-soft px-3 py-2 text-[15px] text-amber-text">Eski bir sürüme bakıyorsun. <button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-amber-text underline" onClick={() => setVersion(0)}>Son sürümü göster</button></p>}
      {source
        ? <pre className="mt-3 mb-0 overflow-auto rounded-lg border border-line bg-inset p-4 font-mono text-[14px] leading-[22px] whitespace-pre-wrap">{page.content}</pre>
        : <Markdown page text={page.content ?? ''} className="mt-3 text-[16px] leading-[26px]" diagram={(code, key) => <Diagram key={key} source={code} onProblem={onProblem && !old ? reason => onProblem(page, reason) : undefined} />} />}
    </>}
  </>
}

// PagesSection madde sayfasındaki "Sayfalar" kutusudur; sayfası olmayan maddede görünmez.
export function PagesSection({ pages, api, onChanged }: { pages: LoungePage[]; api: PagesApi; onChanged: () => void }) {
  const [view, setView] = useState<PageView>(null)
  if (!pages.length && view === null) return null
  return <section className={cn(card, 'px-5 py-4')} data-testid="item-pages" aria-label="Sayfalar">
    <div className="mb-1 flex items-center gap-2"><FileText className="size-[18px] text-muted" aria-hidden="true" /><h3 className="m-0 text-[16px] leading-6 font-bold">Sayfalar</h3></div>
    <PageRows small pages={pages} onOpen={setView} />
    <PagesDialog view={view} api={api} onView={next => { setView(next); if (next === null) onChanged() }} />
  </section>
}
