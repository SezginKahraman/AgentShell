import { useEffect, useRef, useState } from 'react'
import { Search } from 'lucide-react'
import { markParts, plain } from './plain'
import type { SearchGroup, SearchHit, SearchKind, SearchResult } from './types'
import { cn, modalScrim, modalShell } from './ui'
import { whenLabel } from './when'

const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
export const modKey = mac ? '⌘' : 'Ctrl+'
export const shiftKey = mac ? '⇧' : 'Shift+'
const altKey = mac ? '⌥' : 'Alt+'

export type ShortcutPage = { label: string; open: () => void }
// Find aranınca bulunan bir kayıttır: madde, sohbet, servis, istek. where satırda ne olduğunu yazar, group altında listelendiği başlıktır.
export type Find = { id: string; label: string; where: string; group: string; starred?: boolean; open: () => void }
// snippet ve at yalnız sunucudan bulunanlardadır: eşleşen yerin metni ve zamanı.
type Row = { id?: string; label: string; keys?: string; where?: string; snippet?: string; at?: string; run?: () => void }

// FAVORITES_SHOWN bir şey yazılmadan listelenen favori sayısıdır; yazınca bütün kayıtlarda aranır ve her başlıktan en çok FOUND_SHOWN satır gelir.
const FAVORITES_SHOWN = 6
const FOUND_SHOWN = 8
// Sunucuda arama bu kadar harften sonra ve yazmaya bu kadar ara verince başlar.
const SEARCH_FROM = 3
const SEARCH_PAUSE_MS = 250
const PLACEHOLDER = 'Her yerde ara: madde, sohbet, Meydan, servis, istek'
const REMOTE_GROUPS: Record<SearchKind, string> = { work_item: 'Maddeler', lounge: 'Meydan', page: 'Sayfalar', chat: 'Sohbetlerde geçenler' }
// localID sunucudan gelen kaydın yerel listedeki kimliğidir; aynı madde iki kez yazılmaz.
const localID = (hit: SearchHit) => `item/${hit.id}`

export const reloadPanel = () => window.location.reload()

export const Keys = ({ children }: { children: string }) => <kbd className="shrink-0 rounded-md border border-line bg-inset px-1.5 font-sans text-[13px] leading-6 font-semibold text-secondary">{children}</kbd>

// ShortcutsDialog ⌘K ile açılan kısayol listesidir: yazınca süzer, Enter ya da tık seçileni yapar. Yalnız bir sayfada geçerli olanlar nerede çalıştığıyla görünür, seçilemez.
export function ShortcutsDialog({ open, onOpen, pages, finds = [], onNewAgent, onTheme, reload = reloadPanel, search, onHit }: { search?: (query: string, signal: AbortSignal) => Promise<SearchResult>; onHit?: (kind: SearchKind, hit: SearchHit) => void; onNewAgent?: () => void; open: boolean; onOpen: (open: boolean) => void; pages: ShortcutPage[]; finds?: Find[]; onTheme: () => void; reload?: () => void }) {
  const [query, setQuery] = useState('')
  // at seçili satırdır; bir şey yazılmadan ya da ok tuşuna basılmadan seçim yoktur ki boş Enter bir şey yapmasın.
  const [at, setAt] = useState(-1)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const searching = !!query.trim()
  // answer sunucunun son yanıtıdır; yazılan değiştiyse gösterilmez. groups yoksa arama yapılamamıştır.
  const [answer, setAnswer] = useState<{ text: string; groups?: SearchGroup[] }>()
  const wanted = open && search && query.trim().length >= SEARCH_FROM ? query.trim() : ''
  const current = wanted && answer?.text === wanted ? answer : undefined
  const ask = useRef(search)
  ask.current = search
  useEffect(() => {
    if (!wanted) { setAnswer(undefined); return }
    const stale = new AbortController()
    const timer = window.setTimeout(() => {
      ask.current!(wanted, stale.signal).then(
        result => { if (!stale.signal.aborted) setAnswer({ text: wanted, groups: result.groups }) },
        () => { if (!stale.signal.aborted) setAnswer({ text: wanted }) })
    }, SEARCH_PAUSE_MS)
    return () => { window.clearTimeout(timer); stale.abort() }
  }, [wanted])
  const words = plain(query).split(/\s+/).filter(Boolean)
  const matches = (row: { label: string; where?: string }) => { const text = plain(`${row.label} ${row.where ?? ''}`); return words.every(word => text.includes(word)) }
  const toRow = ({ id, label, where, open: run }: Find): Row => ({ id, label, where, run })
  const starred = { label: 'Favoriler', rows: finds.filter(find => find.starred).slice(0, FAVORITES_SHOWN).map(toRow) }
  // Bulunan kayıtlar başlık başlık, yıldızlılar önce.
  const found = !searching ? [] : [...new Set(finds.map(find => find.group))].map(label => {
    const hits = finds.filter(find => find.group === label && matches(find)).sort((a, b) => Number(!!b.starred) - Number(!!a.starred))
    return { label: hits.length > FOUND_SHOWN ? `${label} (${hits.length} sonuç, ilk ${FOUND_SHOWN})` : label, rows: hits.slice(0, FOUND_SHOWN).map(toRow) }
  })
  const groups: { label: string; rows: Row[] }[] = [
    { label: 'Her yerde', rows: [
      { label: 'Pencereyi yeniden yükle', keys: `${modKey}${shiftKey}R`, run: reload },
      ...(onNewAgent ? [{ label: 'Yeni ajan aç', run: onNewAgent }] : []),
      { label: 'Açık / koyu tema', run: onTheme },
    ] },
    { label: 'Bulunduğun yerde', rows: [
      { label: 'Onayla ve gönder', where: 'Slack cevabı açıkken', keys: `${modKey}↵` },
      { label: 'Önceki / sonraki sohbet', where: 'sohbet sayfasında', keys: `${altKey}↑ ↓` },
      { label: 'Sohbetlerde ara', where: 'sohbet sayfasında', keys: `${modKey}${shiftKey}K` },
      { label: 'İsteği gönder', where: 'HTTP sayfasında', keys: `${modKey}↵` },
      { label: 'İsteği kaydet', where: 'HTTP sayfasında', keys: `${modKey}S` },
      { label: 'Pencereyi kapat', where: 'bir pencere açıkken', keys: 'Esc' },
    ] },
    { label: 'Sayfaya git', rows: pages.map(page => ({ label: page.label, run: page.open })) },
  ]
  // Yazınca sayfalar önce gelir: "ports" sayfayı açar, içinde ports geçen bir kaydı değil.
  const local = (searching ? [...groups.map(group => ({ ...group, rows: group.rows.filter(matches) })), ...found] : [starred, ...groups]).filter(group => group.rows.length)
  // Sunucudan bulunanlar en sona eklenir: geç gelen sonuç seçili satırın yerini değiştirmez.
  const listed = new Set(local.flatMap(group => group.rows.map(row => row.id)))
  const now = Date.now()
  const remote = (current?.groups ?? []).map(group => {
    const name = REMOTE_GROUPS[group.kind]
    return {
      label: `${local.some(other => other.label.startsWith(name)) ? `${name}, içinde geçenler` : name}${group.total > group.hits.length ? ` (${group.total} sonuç)` : ''}`,
      rows: group.hits.filter(hit => group.kind !== 'work_item' || !listed.has(localID(hit))).map((hit): Row => ({
        id: `search/${group.kind}/${hit.id}`, label: group.kind === 'work_item' && !hit.title.includes(hit.id) ? `${hit.id} · ${hit.title}` : hit.title,
        snippet: hit.text.replace(/\*\*|`/g, ''), at: hit.at, run: () => onHit?.(group.kind, hit),
      })),
    }
  })
  const shown = [...local, ...remote].filter(group => group.rows.length)
  const runnable = shown.flatMap(group => group.rows).filter(row => row.run)
  const run = (row?: Row) => { if (row?.run) { onOpen(false); row.run() } }

  const latest = useRef({ open, onOpen, reload, run, runnable, at })
  latest.current = { open, onOpen, reload, run, runnable, at }
  useEffect(() => {
    // Yakalama aşamasında dinlenir: liste açıkken tuşlar alttaki pencereye geçmez (Esc onu kapatmaz, ⌘↵ kart onaylamaz).
    const onKey = (event: KeyboardEvent) => {
      if (document.querySelector('#root[inert]')) return // üstte izin penceresi var, tuşlar onundur
      const now = latest.current, key = event.key.toLowerCase()
      const mod = (event.metaKey || event.ctrlKey) && !event.altKey
      if (mod && event.shiftKey && key === 'r') { event.preventDefault(); if (!event.repeat) now.reload(); return }
      if (mod && !event.shiftKey && key === 'k') { event.preventDefault(); event.stopPropagation(); if (!event.repeat) now.onOpen(!now.open); return }
      if (!now.open) return
      event.stopPropagation()
      if (event.isComposing) return
      const count = now.runnable.length
      if (event.key === 'Escape') { event.preventDefault(); now.onOpen(false) }
      else if (event.key === 'Enter' && !mod && document.activeElement === input.current) { event.preventDefault(); now.run(now.runnable[now.at]) }
      else if (event.key === 'ArrowDown' && count) { event.preventDefault(); setAt((now.at + 1) % count) }
      else if (event.key === 'ArrowUp' && count) { event.preventDefault(); setAt(now.at <= 0 ? count - 1 : now.at - 1) }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [])
  useEffect(() => {
    if (!open) return
    const before = document.activeElement as HTMLElement | null
    setQuery(''); setAt(-1)
    input.current?.focus()
    return () => { if (before?.isConnected) before.focus() }
  }, [open])
  useEffect(() => { if (open) list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' }) }, [open, at])

  if (!open) return null
  return <>
    <button type="button" tabIndex={-1} className={cn(modalScrim, 'z-[69]')} aria-label="Kısayolları kapat" onClick={() => onOpen(false)} />
    <div className={cn(modalShell, 'top-[12vh] z-[70] flex max-h-[76vh] w-[min(600px,calc(100vw-28px))] translate-y-0 flex-col overflow-hidden p-0')} role="dialog" aria-modal="true" aria-label="Kısayollar" data-testid="shortcuts">
      <label className="flex h-14 shrink-0 items-center gap-3 border-0 border-b border-solid border-line px-4 text-muted"><Search className="size-5 shrink-0" aria-hidden="true" />
        <input ref={input} value={query} placeholder={PLACEHOLDER} aria-label={PLACEHOLDER} aria-controls="shortcut-list" className="h-full min-w-0 flex-1 border-0 bg-transparent text-[16px] text-strong outline-none placeholder:text-faint" onChange={event => { setQuery(event.target.value); setAt(event.target.value.trim() ? 0 : -1) }} />
        <Keys>Esc</Keys></label>
      <div ref={list} id="shortcut-list" role="listbox" aria-label="Kısayollar" className="min-h-0 overflow-y-auto p-2">
        {shown.map(group => <div key={group.label} role="group" aria-label={group.label}>
          <div className="px-3 pt-3 pb-1 text-[13px] leading-5 font-semibold text-muted">{group.label}</div>
          {group.rows.map(row => {
            const index = runnable.indexOf(row), selected = index >= 0 && index === at
            return <div key={row.id ?? `${row.label} ${row.where ?? ''}`} role="option" aria-selected={selected} aria-disabled={row.run ? undefined : true} className={cn('flex min-h-10 items-center gap-3 rounded-lg px-3 text-[15px] leading-6', row.snippet !== undefined && 'py-1.5', row.run ? 'cursor-pointer text-strong' : 'text-secondary', selected && 'bg-nav')} onMouseMove={() => { if (index >= 0 && index !== at) setAt(index) }} onClick={() => run(row)}>
              {row.snippet === undefined
                ? <><span className="min-w-0 flex-1 truncate">{row.label}{row.where && <span className="ml-2 text-[14px] text-muted">{row.where}</span>}</span>{row.keys && <Keys>{row.keys}</Keys>}</>
                : <span className="min-w-0 flex-1">
                  <span className="flex items-baseline gap-3"><span className="min-w-0 flex-1 truncate">{row.label}</span>{row.at && <span className="shrink-0 text-[14px] text-muted">{whenLabel(row.at, now)}</span>}</span>
                  <span className="line-clamp-2 text-[14px] leading-5 text-secondary [overflow-wrap:anywhere]">{markParts(row.snippet, current?.text ?? '').map((part, key) => part.hit ? <mark key={key} className="rounded-sm bg-amber-soft font-semibold text-strong">{part.text}</mark> : part.text)}</span>
                </span>}
            </div>
          })}
        </div>)}
        {!shown.length && <p className="m-0 px-3 py-6 text-center text-[15px] text-muted">{wanted && !current ? 'Aranıyor…' : 'Eşleşen yok.'}</p>}
        {current && !current.groups && <p role="status" className="m-0 px-3 py-2 text-[14px] text-muted">Metinlerde arama şu an yapılamadı.</p>}
      </div>
    </div>
  </>
}
