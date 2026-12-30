import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ChevronDown, ChevronUp, ExternalLink, Eye, LoaderCircle, X } from 'lucide-react'
import { clock, shortDuration } from './agents'
import type { Watcher, WatcherNote } from './types'
import { cn, iconButtonGhost, modalScrim, modalShell } from './ui'

// Yazılması beklenen zamanın bu kadar aşılması nöbetçinin durduğunu düşündürür; bakışın kendisi bir iki dakika sürebilir.
const LATE_MS = 5 * 60_000

const stopped = (item: Watcher, now: number) => now - Date.parse(item.checked_at) > item.every_seconds * 1000 + LATE_MS

// problemOf nöbetçinin neden bakamadığıdır; bakıyorsa boştur.
function problemOf(item: Watcher, now: number) {
  if (stopped(item, now)) return `${shortDuration(now - Date.parse(item.checked_at), true)} haber yok, durmuş olabilir`
  return item.error ? 'son turda bakamadı' : ''
}

const lookedAgo = (item: Watcher, now: number) => { const ms = now - Date.parse(item.looked_at); return ms < 60_000 ? 'az önce baktı' : `${shortDuration(ms, true)} önce baktı` }

const stateOf = (item: Watcher, now: number) => problemOf(item, now) || item.resting || (item.working?.length ? `${item.working.length} iş sürüyor` : lookedAgo(item, now))

// watcherName kartın taslağını yazan nöbetçinin adıdır; kimlik bir sohbetinse boştur.
export const watcherName = (items: Watcher[] = [], sessionID = '') => { const found = items.find(item => `watcher:${item.name}` === sessionID); return found && `${found.title} nöbetçisi` }

// Watchers arkada bakan nöbetçilerin Meydan'daki tek satırıdır; basınca son bakışları ve buldukları açılır. Nöbetçi yoksa görünmez.
export function Watchers({ items, now }: { items: Watcher[]; now: number }) {
  const [open, setOpen] = useState(false)
  if (!items.length) return null
  const broken = items.filter(item => problemOf(item, now)), busy = items.filter(item => item.working?.length)
  const summary = broken.length ? `${broken.map(item => item.title).join(', ')} bakamıyor` : busy.length ? `${busy.map(item => item.title).join(', ')} bir şey inceliyor` : `${items.map(item => item.title).join(', ')} bakıyor`
  return <>
    <button type="button" className="flex w-full shrink-0 cursor-pointer items-center gap-2 border-0 border-t border-solid border-line-soft bg-transparent px-4 py-2.5 text-left text-[15px] leading-6 hover:bg-hover" aria-haspopup="dialog" data-testid="watcher-strip" onClick={() => setOpen(true)}>
      <Eye className={cn('size-[18px] shrink-0', broken.length ? 'text-amber-text' : 'text-muted')} aria-hidden="true" />
      <strong className="shrink-0 text-strong">Nöbetçiler</strong>
      <span className={cn('min-w-0 flex-1 truncate', broken.length ? 'text-amber-text' : 'text-muted')}>{summary}</span>
      <ChevronUp className="size-4 shrink-0 text-muted" aria-hidden="true" />
    </button>
    {open && <WatchersDialog items={items} now={now} onClose={() => setOpen(false)} />}
  </>
}

function WatchersDialog({ items, now, onClose }: { items: Watcher[]; now: number; onClose: () => void }) {
  const dialog = useRef<HTMLDivElement>(null)
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => {
    dialog.current?.focus()
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') close.current() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
  return createPortal(<>
    <button type="button" className={modalScrim} aria-label="Pencereyi kapat" onClick={onClose} />
    <div ref={dialog} tabIndex={-1} className={cn(modalShell, 'max-h-[88vh] w-[min(820px,calc(100vw-28px))] outline-none max-[600px]:p-4')} role="dialog" aria-modal="true" aria-labelledby="watchers-title" data-testid="watchers">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={onClose}><X /></button>
      <h2 className="m-0 pr-10 text-[22px] leading-8 font-bold" id="watchers-title">Nöbetçiler</h2>
      {items.map(item => {
        const problem = problemOf(item, now)
        return <section key={item.name} className="mt-5 border-0 border-t border-solid border-line-soft pt-4" aria-label={item.title}>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h3 className="m-0 text-[18px] leading-7 font-bold">{item.title}</h3>
            <span className={cn('rounded-full px-2.5 text-[14px] leading-6 font-semibold', item.live ? 'bg-green-soft text-green-strong' : 'bg-hover text-secondary')} title={item.live ? undefined : 'Bakar ve not alır, kimseye bir şey göndermez'}>{item.live ? 'canlı' : 'gölgede'}</span>
            <span className={cn('text-[15px] leading-6', problem ? 'text-amber-text' : 'text-muted')}>{stateOf(item, now)}</span>
          </div>
          {item.error && <p className="mt-1 mb-0 text-[15px] leading-6 text-amber-text [overflow-wrap:anywhere]">{item.error}</p>}
          {item.working?.map(job => <p key={job} className="mt-1 mb-0 flex items-start gap-2 text-[15px] leading-6 text-strong"><LoaderCircle className="mt-1 size-4 shrink-0 animate-spin text-muted motion-reduce:animate-none" aria-hidden="true" /><span className="min-w-0 [overflow-wrap:anywhere]">{job}</span></p>)}
          {item.notes.length ? <ul className="mt-2 mb-0 list-none p-0">{item.notes.map(note => <NoteRow key={note.at + note.text} note={note} now={now} />)}</ul> : <p className="mt-2 mb-0 text-[15px] leading-6 text-muted">Henüz bir şey bulmadı.</p>}
        </section>
      })}
    </div>
  </>, document.body)
}

const toneClass = { bad: 'bg-red', good: 'bg-green', unsure: 'bg-amber' }
const toneName = { bad: 'gerçek sorun', good: 'temiz', unsure: 'belirsiz' }

function NoteRow({ note, now }: { note: WatcherNote; now: number }) {
  const at = new Date(note.at), today = at.toDateString() === new Date(now).toDateString()
  const head = <>
    <time dateTime={note.at} className="w-12 shrink-0 text-muted tabular-nums">{today ? clock(note.at) : at.toLocaleDateString('tr-TR', { day: '2-digit', month: '2-digit' })}</time>
    <i className={cn('mt-2 size-2 shrink-0 rounded-full', note.tone ? toneClass[note.tone] : 'bg-line-strong')} role={note.tone && 'img'} aria-label={note.tone && toneName[note.tone]} />
    <span className="min-w-0 flex-1 text-strong [overflow-wrap:anywhere]">{note.text}</span>
  </>
  const row = 'flex items-start gap-2.5 py-1.5 text-[15px] leading-6'
  const link = note.url && <a href={note.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-semibold text-blue-text [&_svg]:size-3.5"><ExternalLink aria-hidden="true" />Aç</a>
  return <li className="border-0 border-b border-solid border-line-soft last:border-b-0">
    {note.detail || link
      ? <details className="group"><summary className={cn(row, 'cursor-pointer list-none hover:bg-hover [&::-webkit-details-marker]:hidden')}>{head}<ChevronDown className="mt-1 size-4 shrink-0 text-muted group-open:rotate-180" aria-hidden="true" /></summary><div className="pb-3 pl-[78px] text-[15px] leading-6 whitespace-pre-line text-secondary [overflow-wrap:anywhere]">{note.detail}{link && <div className="mt-1">{link}</div>}</div></details>
      : <div className={row}>{head}</div>}
  </li>
}
