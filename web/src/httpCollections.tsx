import { useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { GitCompare, Maximize2, Minimize2, X, ChevronDown, ChevronsDownUp, ChevronsUpDown, Copy, CopyPlus, Download, Folder, FolderInput, FolderPlus, Globe2, Pencil, Upload, GripVertical, Loader2, MoreHorizontal, PanelLeftClose, PanelLeftOpen, Play, Plus, Save, SquareTerminal, TestTube2, Trash2, TriangleAlert } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { EnvPicker, envTone, setLibraryValue } from './environments'
import { modKey } from './shortcuts'
import { StarButton } from './favorites'
import { button, buttonPrimary, buttonSmall, cn, field, fieldSmall, iconButton, iconButtonGhost, modalCopy, modalControl, modalFoot, modalIcon, modalIconSafe, modalLabel, modalScrim, modalShell, modalTitle } from './ui'

const btn = button
const btnSmall = cn(button, buttonSmall)
const btnPrimary = cn(button, buttonPrimary)
const btnSmallPrimary = cn(btnSmall, buttonPrimary)
const iconBtn28 = iconButtonGhost
const spin = 'animate-[spin_0.8s_linear_infinite] motion-reduce:animate-none'
const field32 = cn(field, fieldSmall, 'w-full font-mono')
const editorLabel = 'grid gap-1.5 text-[12px] font-semibold text-muted'
// Başlık çubuğu tek satıra sığsın diye alan adı yalnız geniş çubukta görünür; dar çubukta ad ekran okuyucuya ve tooltip'e kalır.
const collectionField = 'flex h-9 min-w-0 items-center gap-1.5 rounded-lg border border-line bg-surface pl-2.5 text-[13px] text-muted'
const collectionSelect = 'h-full w-[112px] max-w-full min-w-0 border-0 bg-transparent text-[13px] font-semibold text-strong outline-none'
const collectionFieldLabel = 'hidden @min-[1100px]/http:inline'
// Yöntem seçicisinin zemini yöntem rengine göre hafifçe boyanır.
const methodSoft: Record<string, string> = {
  GET: 'bg-green-soft',
  POST: 'bg-amber-soft',
  PUT: 'bg-blue-soft',
  PATCH: 'bg-purple-soft',
  DELETE: 'bg-red-soft',
}
const tabButtonClass = 'inline-flex h-[42px] cursor-pointer items-center gap-1.5 border-0 border-b-2 border-solid bg-transparent px-2.5 text-[13px] leading-none'
const tabBadge = 'rounded-full bg-chip px-1.5 text-[11px] leading-[18px] font-semibold text-secondary'
export const methodTone: Record<string, string> = {
  GET: 'text-green-strong',
  POST: 'text-amber-text',
  PUT: 'text-blue-text',
  PATCH: 'text-purple-text',
  DELETE: 'text-red-text',
}
const responsePre = 'm-0 overflow-visible font-mono text-[12.5px] leading-[1.55] wrap-anywhere whitespace-pre-wrap [word-break:break-word]'
const pill = 'rounded-full border px-2 py-1 font-mono text-[11px] leading-none'
const paneNeutralPill = 'border-terminal-muted/50 text-terminal-muted'
const statusToneClass = {
  ok: 'border-green-border bg-green-soft text-green-strong',
  warn: 'border-amber-border bg-amber-soft text-amber-text',
  error: 'border-red-border bg-red-soft text-red-text',
  sending: 'border-blue-border bg-blue-soft text-blue-text',
} as const

function railPane(collapsed: boolean) {
  return cn(
    'flex min-h-0 min-w-0 flex-col border-r border-line-soft bg-subtle',
    'max-[880px]:max-h-[180px] max-[880px]:border-b max-[880px]:!border-r-0',
    collapsed ? '!overflow-hidden max-[880px]:!max-h-12' : 'overflow-auto',
  )
}
import { beautifyHTTPBody, formatHTTPBody } from './httpBeautify'
import { curlCanCollapse, curlFromHTTPRequest, curlPreviewLine } from './httpCurl'
import { collectionDeletePrompt, confirmedHTTPCollectionDelete, requestDeleteWarning } from './httpDeleteConfirm'
import { addBodyTemplate, applyCurlToDraft, curlFromDraft, draftFromRequest, isDraftDirty, MAX_BODY_TEMPLATES, newBodyTemplateID, removeBodyTemplate, renameBodyTemplate, sendOverlay, switchBodyTemplate, type HTTPRequestDraft } from './httpDraft'
import { HTTPCompareView } from './httpCompare'
import { HistoryViewing, HTTPHistoryControl, historyResult, paneButton, paneIconButton } from './httpHistory'
import { SaveAsTestDialog } from './saveAsTest'
import { HeaderEditor } from './httpHeaderEditor'
import { httpCollectionVars, interpolateTemplate, maskSecretVars, packageEnvMarkers } from './httpInterpolate'
import { PackageEnvPicker } from './httpPackageEnv'
import { downloadHTTPCollection } from './httpCollectionTransfer'
import { bySortOrder, reorderByID, sortOrderPatches } from './httpSortOrder'
import { TemplateField } from './httpTemplate'
import type { EnvironmentLibrary, HTTPCollection, HTTPFolder, HTTPHistoryEntry, HTTPRequest, HTTPResult, MarketplaceInstance, Project, Snapshot, Stack } from './types'

type DragKind = 'collection' | 'request' | 'folder'
type DragGhost = { id: string; kind: DragKind; title: string; x: number; y: number; overID: string; overKind: string; overFolder: string }
type DragHit = { rowID: string; kind: string; folderID: string }

function dragHit(event: { clientX: number; clientY: number }): DragHit {
  const el = document.elementFromPoint(event.clientX, event.clientY)
  const row = el?.closest<HTMLElement>('[data-drag-id]')
  const folder = el?.closest<HTMLElement>('[data-folder-drop]')
  return { rowID: row?.dataset.dragId ?? '', kind: row?.dataset.dragKind ?? '', folderID: folder?.dataset.folderDrop ?? '' }
}

const methods: NonNullable<HTTPRequest['method']>[] = ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS']
const emptyRequest = (collectionID: string): HTTPRequest => ({
  id: '', collection_id: collectionID, name: 'Yeni istek', method: 'GET', url: '{{API_URL}}/', timeout_ms: 10000, sort_order: 0,
})
const PANEL_STORAGE_KEY = 'agentshell.http.panels'

function readCollapsedPanels(): { collections: boolean; requests: boolean } {
  try {
    const raw = localStorage.getItem(PANEL_STORAGE_KEY)
    if (!raw) return { collections: false, requests: false }
    const parsed = JSON.parse(raw) as { collections?: boolean; requests?: boolean }
    return { collections: !!parsed.collections, requests: !!parsed.requests }
  } catch {
    return { collections: false, requests: false }
  }
}

function writeCollapsedPanels(next: { collections: boolean; requests: boolean }) {
  try { localStorage.setItem(PANEL_STORAGE_KEY, JSON.stringify(next)) } catch { /* ignore quota / private mode */ }
}

const SELECTION_KEY = 'agentshell.http.selection'

// Seçili koleksiyon ve istek sayfa yenilense de korunur; yalnız bu tarayıcıya özeldir.
export function readHTTPSelection(): { collection: string; request: string } {
  try {
    const parsed = JSON.parse(localStorage.getItem(SELECTION_KEY) ?? '{}') as { collection?: unknown; request?: unknown }
    return { collection: typeof parsed.collection === 'string' ? parsed.collection : '', request: typeof parsed.request === 'string' ? parsed.request : '' }
  } catch {
    return { collection: '', request: '' }
  }
}

export function writeHTTPSelection(next: { collection: string; request: string }) {
  try { localStorage.setItem(SELECTION_KEY, JSON.stringify(next)) } catch { /* ignore quota / private mode */ }
}

const RAIL_WIDTH_KEY = 'agentshell.http.rail-widths'
const MIN_RAIL = 180
const MAX_RAIL = 480

function clampRail(value: unknown, fallback: number) {
  const width = Number(value)
  if (!Number.isFinite(width)) return fallback
  return Math.min(MAX_RAIL, Math.max(MIN_RAIL, Math.round(width)))
}

function readRailWidths(): { collections: number; requests: number } {
  try {
    const raw = localStorage.getItem(RAIL_WIDTH_KEY)
    if (!raw) return { collections: 252, requests: 248 }
    const parsed = JSON.parse(raw) as { collections?: number; requests?: number }
    return { collections: clampRail(parsed.collections, 252), requests: clampRail(parsed.requests, 248) }
  } catch {
    return { collections: 252, requests: 248 }
  }
}

export { formatHTTPBody }

function menuIcon(id: string) {
  if (id === 'rename') return <Pencil />
  if (id === 'duplicate') return <CopyPlus />
  if (id === 'delete') return <Trash2 />
  if (id === 'import') return <Upload />
  if (id === 'new') return <Plus />
  if (id === 'folder') return <FolderPlus />
  if (id.startsWith('folder-') || id === 'root') return <FolderInput />
  return null
}

function RowMenu({ testId, label, items, flush = false, className }: { testId: string; label: string; items: { id: string; label: string; testId?: string; onSelect: () => void }[]; flush?: boolean; className?: string }) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const close = (event: PointerEvent) => {
      if (!ref.current?.contains(event.target as Node)) setOpen(false)
    }
    window.addEventListener('pointerdown', close)
    return () => window.removeEventListener('pointerdown', close)
  }, [open])
  return <div className={cn('http-row-menu relative flex shrink-0 items-center', className)} ref={ref} onPointerDown={event => event.stopPropagation()}>
    <button type="button" className={cn(iconBtn28, !flush && 'mr-1')} data-testid={testId} aria-label={label} aria-expanded={open} title={label} onClick={event => { event.stopPropagation(); setOpen(current => !current) }}>
      <MoreHorizontal />
    </button>
    {open && <div className="absolute top-[30px] right-1 z-[6] grid min-w-[168px] rounded-lg border border-line bg-surface p-1 shadow-float" role="menu">
      {items.map(item => <button key={item.id} type="button" role="menuitem" className={cn('flex cursor-pointer items-center gap-2 rounded-md border-0 bg-transparent px-2.5 py-[7px] text-left text-[13px] leading-[1.35] text-inherit hover:bg-hover [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-muted', item.id === 'delete' && 'text-red-text hover:bg-red-soft [&_svg]:text-red-text')} data-testid={item.testId ?? `${testId}-${item.id}`} onClick={event => { event.stopPropagation(); setOpen(false); item.onSelect() }}>{menuIcon(item.id)}{item.label}</button>)}
    </div>}
  </div>
}

function SortableRow({
  id,
  kind,
  testId,
  dragTestId,
  active,
  title,
  drag,
  onDragStart,
  onSelect,
  menu,
  children,
  indented = false,
}: {
  id: string
  kind: DragKind
  testId: string
  dragTestId: string
  active: boolean
  title: string
  drag: DragGhost | null
  onDragStart: (event: { clientX: number; clientY: number }, id: string) => void
  onSelect: () => void
  menu: ReactNode
  children: ReactNode
  indented?: boolean
}) {
  const dragging = drag?.id === id && drag.kind === kind
  const drop = !!drag && drag.kind === kind && drag.id !== id && drag.overID === id && drag.overKind === kind
  return <div
    className={cn('group/row relative my-px flex w-auto min-w-0 items-stretch rounded-md mx-2', indented && 'pl-1', active && 'bg-green-soft shadow-[inset_0_0_0_1px_var(--green-border)]', dragging && 'opacity-[.45]', drop && 'bg-blue-soft shadow-[inset_0_2px_0_var(--blue)]')}
    data-drag-id={id}
    data-drag-kind={kind}
    onPointerDown={event => {
      if ((event.target as HTMLElement).closest('.http-row-menu, .http-drag-handle')) return
      const startX = event.clientX
      const startY = event.clientY
      const pointerId = event.pointerId
      const move = (pointer: PointerEvent) => {
        if (pointer.pointerId !== pointerId) return
        if (Math.hypot(pointer.clientX - startX, pointer.clientY - startY) < 5) return
        window.removeEventListener('pointermove', move)
        window.removeEventListener('pointerup', up)
        onDragStart(pointer, id)
      }
      const up = (pointer: PointerEvent) => {
        if (pointer.pointerId !== pointerId) return
        window.removeEventListener('pointermove', move)
        window.removeEventListener('pointerup', up)
      }
      window.addEventListener('pointermove', move)
      window.addEventListener('pointerup', up)
    }}
  >
    <button
      type="button"
      className="http-drag-handle flex w-4 shrink-0 cursor-grab items-center justify-center border-0 bg-transparent p-0 text-muted opacity-0 transition-opacity group-hover/row:opacity-100 focus-visible:opacity-100 active:cursor-grabbing [&_svg]:size-3.5"
      data-testid={dragTestId}
      aria-label={`Sırasını değiştir: ${title}`}
      title={`Sırasını değiştir: ${title}`}
      onPointerDown={event => {
        event.preventDefault()
        event.stopPropagation()
        onDragStart(event, id)
      }}
    >
      <GripVertical />
    </button>
    <button type="button" className="http-rail-pick flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 border-0 bg-transparent py-1.5 pr-2 pl-1 text-left text-inherit [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted" title={title} data-testid={testId} onClick={onSelect}>
      {children}
    </button>
    {menu}
  </div>
}

function responseStatusTone(status?: number, error?: string) {
  if (error || !status) return 'error'
  if (status >= 400) return 'error'
  if (status >= 300) return 'warn'
  return 'ok'
}

function CurlStrip({ curl, testId, copied, onCopy, dark = false }: { curl: string; testId: string; copied: boolean; onCopy: () => void; dark?: boolean }) {
  const collapsible = curlCanCollapse(curl)
  const [open, setOpen] = useState(false)
  useEffect(() => { setOpen(false) }, [curl])
  const shown = collapsible && !open ? curlPreviewLine(curl) : curl
  const curlText = cn(responsePre, dark ? 'text-terminal-text' : 'text-strong', collapsible && !open ? '!max-h-none !overflow-hidden !text-ellipsis !whitespace-nowrap' : 'max-h-[7.25em]')
  return <div className={cn('grid shrink-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2.5 px-3 py-2 max-[880px]:grid-cols-[auto_minmax(0,1fr)]', dark ? 'border-b border-terminal-line bg-terminal' : 'border-t border-line-soft bg-surface')}>
    <span className={cn('font-mono text-[12px] leading-[1.45] font-bold', dark ? 'text-terminal-green' : 'text-green')} aria-hidden="true">$</span>
    {collapsible ? <button type="button" className="grid min-w-0 cursor-pointer grid-cols-[minmax(0,1fr)_auto] items-start gap-2 border-0 bg-transparent p-0 text-left text-inherit max-[880px]:col-start-2" data-testid={`${testId}-curl`} aria-expanded={open} aria-label={open ? "curl'ü daralt" : "curl'ü genişlet"} onClick={() => setOpen(current => !current)}>
      <pre className={curlText}>{shown}</pre>
      <ChevronDown aria-hidden="true" className={cn('mt-px size-3.5 shrink-0 transition-transform duration-150 ease-[ease] motion-reduce:transition-none', dark ? 'text-terminal-muted' : 'text-muted', open && 'rotate-180')} />
    </button> : <pre className={curlText} data-testid={`${testId}-curl`}>{curl}</pre>}
    <button type="button" className={cn(dark ? paneButton : btnSmall, 'max-[880px]:col-span-full max-[880px]:justify-self-end')} data-testid={`${testId}-copy-request`} onClick={onCopy}>{copied ? 'Kopyalandı' : 'İsteği kopyala'}</button>
  </div>
}

// İstek kartının altındaki curl şeridi: kopyalama durumunu kendi tutar.
function RequestCurl({ curl, testId }: { curl: string; testId: string }) {
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(false), 1400)
    return () => window.clearTimeout(timer)
  }, [copied])
  return <CurlStrip curl={curl} testId={testId} copied={copied} onCopy={() => { void navigator.clipboard?.writeText(curl).then(() => setCopied(true)).catch(() => undefined) }} />
}

function formatBytes(size: number) {
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / (1024 * 1024)).toFixed(1)} MB`
}

type ResponseTab = 'body' | 'headers' | 'log'

export function HTTPResponsePane({ result, sending, pendingLabel, testId, empty, headerTestId, actions, curl, fill = false, className }: {
  result?: HTTPResult
  sending?: boolean
  pendingLabel?: string
  testId: string
  empty: string
  headerTestId?: string
  actions?: ReactNode
  curl?: string
  // Sayfada kalan yüksekliği doldurur; yoksa yükseklik ekranın yarısıyla sınırlı.
  fill?: boolean
  className?: string
}) {
  const headers = Object.entries(result?.headers ?? {})
  const rawBody = result?.body ?? ''
  const [beautified, setBeautified] = useState(false)
  const [tab, setTab] = useState<ResponseTab>('body')
  const formatted = rawBody ? formatHTTPBody(rawBody) : ''
  const body = rawBody ? (beautified ? beautifyHTTPBody(rawBody) : formatted) : ''
  const canBeautify = !!rawBody && beautifyHTTPBody(rawBody) !== body
  const tone = responseStatusTone(result?.status, result?.error)
  const [copied, setCopied] = useState<'request' | 'response' | 'body' | ''>('')
  // Tam ekranda panel body'ye taşınır: çekmece gibi transform'lu bir kabın içinde fixed konum kayar.
  const [expanded, setExpanded] = useState(false)
  const resultKey = `${result?.sent_at ?? ''}\n${result?.status ?? ''}\n${result?.error ?? ''}\n${rawBody}`
  useEffect(() => { setCopied(''); setBeautified(false); setTab('body') }, [resultKey])
  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(''), 1400)
    return () => window.clearTimeout(timer)
  }, [copied])
  const dump = result ? [result.script_log, result.error, result.status ? `HTTP ${result.status}` : '', ...headers.map(([key, value]) => `${key}: ${value}`), body].filter(Boolean).join('\n\n') : ''
  const summary = result ? `${result.method ?? ''} ${result.url ?? ''}`.trim() : ''
  const copy = (kind: 'request' | 'response' | 'body', text: string) => {
    if (!text) return
    void navigator.clipboard?.writeText(text).then(() => setCopied(kind)).catch(() => undefined)
  }

  const tabs: { id: ResponseTab; label: string; count?: number }[] = [
    { id: 'body', label: 'Gövde' },
    { id: 'headers', label: 'Başlıklar', count: headers.length },
    ...(result?.script_log ? [{ id: 'log' as const, label: 'Betik günlüğü' }] : []),
  ]
  const copyBody = 'inline-flex cursor-pointer items-center gap-[5px] rounded-full border border-terminal-muted/40 bg-transparent px-[9px] py-[5px] font-mono text-[11px] leading-none tracking-[.04em] text-terminal-muted hover:border-green-border hover:text-terminal-text focus-visible:!border-green-border focus-visible:!text-terminal-text focus-visible:!outline-2 focus-visible:!outline-offset-2 focus-visible:!outline-green disabled:!cursor-default disabled:opacity-[.45] disabled:hover:border-terminal-line disabled:hover:text-terminal-muted [&_svg]:size-[11px]'
  const pane = <section className={cn('flex min-w-0 flex-col overflow-hidden rounded-xl border border-terminal-line bg-terminal p-0', fill && 'min-h-0 flex-1', expanded && 'fixed inset-4 z-50 shadow-float', className)} data-testid={testId} aria-busy={sending || undefined}>
    {curl ? <CurlStrip dark curl={curl} testId={testId} copied={copied === 'request'} onCopy={() => copy('request', curl)} /> : null}
    <header className="flex min-h-[44px] min-w-0 shrink-0 flex-wrap items-center gap-x-2.5 gap-y-2 border-b border-terminal-line px-4 py-1.5">
      <div className="grid min-w-0 flex-[1_1_120px] gap-0.5">
        <strong className="text-[13px] text-white">Yanıt</strong>
        <small className="truncate font-mono text-[11px] leading-[1.3] text-terminal-muted" title={sending ? pendingLabel || undefined : summary || undefined}>{sending ? (pendingLabel || 'Gönderiliyor…') : (summary || 'boşta')}</small>
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-1.5">
        {dump && !sending ? <button type="button" className={paneButton} data-testid={`${testId}-copy-response`} onClick={() => copy('response', dump)}>{copied === 'response' ? 'Kopyalandı' : 'Yanıtı kopyala'}</button> : null}
        {actions}
        <button type="button" className={paneIconButton} data-testid={`${testId}-fullscreen`} aria-pressed={expanded} aria-label={expanded ? 'Tam ekrandan çık' : 'Tam ekran'} title={expanded ? 'Tam ekrandan çık (Esc)' : 'Tam ekran'} onClick={() => setExpanded(value => !value)}>{expanded ? <Minimize2 /> : <Maximize2 />}</button>
      </div>
    </header>
    {sending ? <div className="flex shrink-0 flex-wrap items-center gap-1.5 border-b border-terminal-line px-4 py-2"><span className={cn(pill, statusToneClass.sending)}>Gönderiliyor</span></div> : result ? <div className="flex shrink-0 flex-wrap items-center gap-1.5 border-b border-terminal-line px-4 py-2" data-testid={`${testId}-meta`}>
      <span className={cn(pill, statusToneClass[tone])}>{result.status || 'hata'}</span>
      {result.duration_ms ? <span className={cn(pill, paneNeutralPill)}>{result.duration_ms} ms</span> : null}
      {rawBody ? <span className={cn(pill, paneNeutralPill)}>{formatBytes(new TextEncoder().encode(rawBody).length)}</span> : null}
      {result.environment ? <span className={cn(pill, paneNeutralPill)}>{result.environment}</span> : null}
    </div> : null}
    {result && !sending ? <div className="flex shrink-0 items-center gap-1 border-b border-terminal-line px-3" role="tablist" aria-label="Yanıt">
      {tabs.map(item => <button key={item.id} type="button" role="tab" aria-selected={tab === item.id} data-testid={`${testId}-tab-${item.id}`} className={cn(tabButtonClass, '-mb-px h-10', tab === item.id ? 'border-b-accent font-bold text-white' : 'border-b-transparent font-semibold text-terminal-muted hover:text-white')} onClick={() => setTab(item.id)}>{item.label}{item.count ? <span className="rounded-full bg-terminal-line px-1.5 text-[11px] leading-[18px] font-semibold text-terminal-muted">{item.count}</span> : null}</button>)}
    </div> : null}
    <div className={cn('http-response-screen grid min-h-[168px] min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-3 overflow-auto bg-terminal px-4 py-3.5 text-terminal-text', fill || expanded ? 'min-h-0 flex-1' : 'max-h-[min(52vh,520px)]')}>
      {sending ? <div className="flex min-h-[140px] flex-col items-center justify-center gap-2.5 text-center text-terminal-muted" data-testid={`${testId}-pending`}>
        <Loader2 className={cn('size-[18px]', spin)} aria-hidden="true" />
        <p className="m-0 font-mono text-[13px] leading-[1.4] text-terminal-text">Yanıt bekleniyor…</p>
        {pendingLabel ? <small className="font-mono text-[11px] leading-[1.4]">{pendingLabel}</small> : null}
      </div> : !result ? <div className="flex min-h-[200px] flex-col items-center justify-center gap-3 p-6 text-center">
        <span className="flex size-[52px] items-center justify-center rounded-[14px] bg-terminal-line text-terminal-muted [&_svg]:size-6" aria-hidden="true"><Play /></span>
        <span className="text-[14px] leading-5 font-semibold text-white">Henüz yanıt yok</span>
        <p className="m-0 text-[13px] leading-[19px] text-terminal-muted">{empty}</p>
      </div> : <>
        {result.error && <pre className={cn(responsePre, 'text-terminal-red')}>{result.error}</pre>}
        {tab === 'log' && <pre className={cn(responsePre, 'text-terminal-muted')} data-testid={`${testId}-script-log`}>{result.script_log}</pre>}
        {tab === 'headers' && (headers.length ? <dl className="m-0 grid gap-1 p-0" data-testid={headerTestId}>{headers.map(([key, value]) => <div className="grid grid-cols-[minmax(80px,220px)_minmax(0,1fr)] gap-3 font-mono text-[12px] leading-[1.5]" key={key}><dt className="font-medium text-terminal-muted">{key}</dt><dd className="m-0 wrap-anywhere text-terminal-text">{value}</dd></div>)}</dl> : <p className="m-0 font-mono text-[12px] text-terminal-muted">Başlık yok</p>)}
        {tab === 'body' && !body && !result.error && <p className="m-0 font-mono text-[12px] text-terminal-muted">Gövde boş</p>}
        {tab === 'body' && body && <div className="grid min-w-0 gap-2">
          <div className="sticky top-0 left-0 z-[1] flex w-max items-center justify-start gap-2 bg-terminal py-0.5">
            <button type="button" className={copyBody} data-testid={`${testId}-copy-body`} aria-label={copied === 'body' ? 'Yanıt gövdesi kopyalandı' : 'Yanıt gövdesini kopyala'} onClick={() => copy('body', body)}><Copy />{copied === 'body' ? 'Kopyalandı' : 'Gövdeyi kopyala'}</button>
            <button type="button" className={copyBody} data-testid={`${testId}-beautify`} disabled={!canBeautify} onClick={() => setBeautified(true)}>Biçimlendir</button>
          </div>
          <pre className={cn('http-response-body', responsePre, 'text-terminal-text')}>{body}</pre>
        </div>}
        {result.truncated && <p className="m-0 font-mono text-[11px] leading-[1.5] text-terminal-muted">Gövde kısaltıldı</p>}
      </>}
    </div>
  </section>
  if (!expanded) return pane
  return createPortal(<>
    <button type="button" className={modalScrim} aria-label="Tam ekrandan çık" onClick={() => setExpanded(false)} />
    {pane}
  </>, document.body)
}

export function HTTPCollectionsPage({ data, api, busy, accepting, refresh, openStack, openTests, projects, workspaceID, wanted, onShown }: {
  data: Snapshot
  api: AgentShellApi
  busy: string
  accepting: boolean
  refresh: () => Promise<void>
  openStack: (stack: Stack) => void
  openTests: () => void
  projects?: Project[]
  workspaceID?: string
  // wanted dışarıdan (favorilerden) açılan istektir; seçilince onShown çağrılır.
  wanted?: { collection: string; request: string } | null
  onShown?: () => void
}) {
  const collections = useMemo(() => [...(data.http_collections ?? [])].sort(bySortOrder), [data.http_collections])
  const folders = useMemo(() => [...(data.http_folders ?? [])].sort(bySortOrder), [data.http_folders])
  // Veri sayfa açıldıktan sonra gelir; ilk değer saklanan seçimden okunur, yoksa ilk koleksiyon seçilir.
  const [selectedCollectionID, setSelectedCollectionID] = useState(() => readHTTPSelection().collection || (collections[0]?.id ?? ''))
  const [selectedRequestID, setSelectedRequestID] = useState(() => readHTTPSelection().request || (collections[0]?.requests?.[0]?.id ?? ''))
  useEffect(() => {
    if (selectedCollectionID) writeHTTPSelection({ collection: selectedCollectionID, request: selectedRequestID })
  }, [selectedCollectionID, selectedRequestID])
  const [drag, setDrag] = useState<DragGhost | null>(null)
  // Klasörler varsayılan olarak kapalı; yalnız açılanlar burada tutulur.
  const [openFolders, setOpenFolders] = useState<Record<string, boolean>>({})
  const [folderDraft, setFolderDraft] = useState<{ id?: string; name: string; parentID?: string } | null>(null)
  const [testDialogOpen, setTestDialogOpen] = useState(false)
  const [compareOpen, setCompareOpen] = useState(false)
  const [editorTab, setEditorTab] = useState<'headers' | 'body' | 'scripts' | 'settings'>('body')
  // Kurulu pazar yeri örnekleri: isteğin package_env listesi buradan seçilir; çıktı adları bilinen değişken sayılır.
  const [packageInstances, setPackageInstances] = useState<MarketplaceInstance[]>([])
  useEffect(() => {
    let cancelled = false
    api.marketplaceInstances().then(list => { if (!cancelled) setPackageInstances(list) }).catch(() => { /* pazar yeri yoksa liste boş kalır */ })
    return () => { cancelled = true }
  }, [api, editorTab])
  const [scriptsOpen, setScriptsOpen] = useState({ pre: true, post: true })
  const [library, setLibrary] = useState<EnvironmentLibrary>({ names: ['local', 'prod', 'stage', 'test'], keys: [], values: {} })
  const [draft, setDraft] = useState<HTTPRequestDraft>(() => draftFromRequest(emptyRequest('')))
  const [collectionName, setCollectionName] = useState('')
  const [curl, setCurl] = useState('')
  const [importOpen, setImportOpen] = useState(false)
  const [renamingBody, setRenamingBody] = useState<string | null>(null)
  const [copiedCurl, setCopiedCurl] = useState(false)
  useEffect(() => {
    if (!copiedCurl) return
    const timer = window.setTimeout(() => setCopiedCurl(false), 1400)
    return () => window.clearTimeout(timer)
  }, [copiedCurl])
  const [requestCurl, setRequestCurl] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [creating, setCreating] = useState(false)
  const [sending, setSending] = useState(false)
  const [saving, setSaving] = useState(false)
  const [collapsed, setCollapsed] = useState(readCollapsedPanels)
  const [railWidths, setRailWidths] = useState(readRailWidths)
  const railWidthsRef = useRef(railWidths)
  const [httpEnv, setHttpEnv] = useState('local')
  const draftRef = useRef(draft)
  const baselineRef = useRef<HTTPRequestDraft | null>(null)
  const curlFocusedRef = useRef(false)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const dragRef = useRef<DragGhost | null>(null)
  const dragListening = useRef(false)
  const collectionsRef = useRef(collections)
  const foldersRef = useRef(folders)
  const listedRequestsRef = useRef<HTTPRequest[]>([])
  draftRef.current = draft
  collectionsRef.current = collections
  foldersRef.current = folders

  const collection = collections.find(item => item.id === selectedCollectionID) ?? collections[0]
  const listedRequests = useMemo(() => [...(collection?.requests ?? [])].sort(bySortOrder), [collection])
  listedRequestsRef.current = listedRequests
  const request = listedRequests.find(item => item.id === selectedRequestID) ?? listedRequests[0]
  const stack = data.stacks.find(item => item.id === collection?.stack_id)
  // Geçmişten seçilen giriş bölmede gösterilir; istek değişince ya da yeni bir gönderim gelince son yanıta dönülür.
  const [viewEntry, setViewEntry] = useState<HTTPHistoryEntry | null>(null)
  const [historyCompare, setHistoryCompare] = useState<{ leftID: string; rightID: string } | null>(null)
  useEffect(() => { setViewEntry(null) }, [request?.id, request?.last_result?.sent_at])

  useEffect(() => { api.getEnvironments().then(setLibrary).catch(() => undefined) }, [api])
  useEffect(() => {
    const next = (stack ? stack.environment : collection?.environment) || 'local'
    setHttpEnv(next)
  }, [stack?.environment, collection?.id, collection?.environment])
  useEffect(() => {
    if (!collections.length) return
    const selected = collections.find(item => item.id === selectedCollectionID)
    if (!selected) {
      if (!selectedCollectionID) {
        setSelectedCollectionID(collections[0].id)
        setSelectedRequestID(collections[0].requests?.[0]?.id ?? '')
      }
      return
    }
    const next = selected.requests?.find(item => item.id === selectedRequestID) ?? selected.requests?.[0]
    if (next && next.id !== selectedRequestID) setSelectedRequestID(next.id)
  }, [collections, selectedCollectionID, selectedRequestID])
  useEffect(() => { if (collection) setCollectionName(collection.name) }, [collection?.id])
  // Seçili koleksiyon kapalı bir klasörde kalmasın: onu içeren klasör zincirini aç.
  useEffect(() => {
    const chain: Record<string, boolean> = {}
    let folderID = collection?.folder_id
    while (folderID && !chain[folderID]) {
      chain[folderID] = true
      folderID = folders.find(item => item.id === folderID)?.parent_id
    }
    if (Object.keys(chain).length) setOpenFolders(current => ({ ...current, ...chain }))
  }, [collection?.id, collection?.folder_id, folders])
  useEffect(() => {
    if (!request) return
    const next = draftFromRequest(request)
    setDraft(next)
    baselineRef.current = next
    setRequestCurl(curlFromDraft(next))
    setCurl('')
    setCopiedCurl(false)
    curlFocusedRef.current = false
    setError('')
  }, [request?.id])

  const resolved = useMemo(() => {
    if (!collection) return { vars: {} as Record<string, string>, preview: '', previewVars: {} as Record<string, string> }
    const { vars } = httpCollectionVars(library, { ...collection, environment: httpEnv }, stack ? { ...stack, environment: httpEnv } : undefined)
    // package_env örneklerinin çıktı adları {{AD}} işaretçisiyle bilinen değişkendir: önizleme ve curl adı gösterir, değer hiç tarayıcıya gelmez.
    Object.assign(vars, packageEnvMarkers(packageInstances.filter(item => draft.packageEnv.includes(item.id)).flatMap(item => item.connection.map(output => output.name))))
    const previewVars = maskSecretVars(vars, library.secret_keys)
    let preview = ''
    if (draft.url) {
      try { preview = interpolateTemplate(draft.url, previewVars) }
      catch (err) { preview = err instanceof Error ? err.message : 'Değişkenler yerine konamadı' }
    }
    return { vars, preview, previewVars }
  }, [collection, draft.url, draft.packageEnv, httpEnv, library, packageInstances, stack])

  // Kopyalanan curl değişkenleri gerçek değerleriyle taşır; secret'lar maskelenmez.
  const curlWithValues = () => {
    let headers: Record<string, string> = {}
    try { headers = JSON.parse(draft.headers || '{}') as Record<string, string> } catch { /* still copy method and URL */ }
    const timeout = Number(draft.timeout)
    return curlFromHTTPRequest({ method: draft.method, url: draft.url, headers, body: draft.body, timeout_ms: Number.isFinite(timeout) ? timeout : undefined }, resolved.vars)
  }

  const paneCurl = useMemo(() => {
    let headers: Record<string, string> = {}
    try { headers = JSON.parse(draft.headers || '{}') as Record<string, string> } catch { /* still show method and URL */ }
    const timeout = Number(draft.timeout)
    return curlFromHTTPRequest({
      method: draft.method,
      url: draft.url,
      headers,
      body: draft.body,
      timeout_ms: Number.isFinite(timeout) ? timeout : undefined,
    }, resolved.previewVars, request?.last_result)
  }, [draft.body, draft.headers, draft.method, draft.timeout, draft.url, request?.last_result, resolved.previewVars])

  useEffect(() => {
    if (curlFocusedRef.current) return
    setRequestCurl(curlFromDraft(draft))
  }, [draft])

  const persistDraft = async (target = request, next = draftRef.current) => {
    if (!target?.id) return false
    const baseline = baselineRef.current ?? draftFromRequest(target)
    if (!isDraftDirty(baseline, next)) return true
    let headers: Record<string, string> = {}
    try { headers = JSON.parse(next.headers || '{}') as Record<string, string> } catch { setError('Başlıklar bir JSON nesnesi olmalı'); return false }
    const timeout = Number(next.timeout)
    setError('')
    setSaving(true)
    try {
      await api.updateHTTPRequest(target.id, {
        name: next.name,
        method: next.method,
        url: next.url,
        headers,
        body: next.body,
        body_templates: next.bodyTemplates,
        active_body_id: next.activeBodyID,
        pre_script: next.preScript,
        post_script: next.postScript,
        timeout_ms: Number.isFinite(timeout) ? timeout : 10000,
        package_env: next.packageEnv,
      })
      baselineRef.current = next
      return true
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek kaydedilemedi')
      return false
    } finally {
      setSaving(false)
    }
  }

  const dirty = baselineRef.current ? isDraftDirty(baselineRef.current, draft) : false
  const saveLabel = saving ? 'Kaydediliyor…' : dirty ? 'Kaydedilmedi' : 'Kaydedildi'
  const headerCount = (() => {
    try { return Object.keys(JSON.parse(draft.headers || '{}') as object).length } catch { return 0 }
  })()
  const editorTabs: { id: typeof editorTab; label: string; badge?: string | number }[] = [
    { id: 'body', label: 'Gövde' },
    { id: 'headers', label: 'Başlıklar', badge: headerCount || undefined },
    { id: 'scripts', label: 'Betikler', badge: draft.preScript.trim() || draft.postScript.trim() ? '●' : undefined },
    { id: 'settings', label: 'Ayarlar' },
  ]

  // ⌘/Ctrl+Enter gönderir, ⌘/Ctrl+S kaydeder; son render'daki fonksiyonlar ref'ten okunur.
  const shortcutsRef = useRef({ send: () => {}, save: () => {} })
  shortcutsRef.current = { send: () => { void send() }, save: () => { void persistDraft() } }
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.altKey) return
      if (event.key === 'Enter') { event.preventDefault(); shortcutsRef.current.send() }
      if (event.key.toLowerCase() === 's') { event.preventDefault(); shortcutsRef.current.save() }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  useEffect(() => {
    const onLeave = (event: BeforeUnloadEvent) => {
      if (!dirty) return
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', onLeave)
    return () => window.removeEventListener('beforeunload', onLeave)
  }, [dirty])

  const confirmDiscard = () => {
    const baseline = baselineRef.current
    if (!baseline || !isDraftDirty(baseline, draftRef.current)) return true
    return window.confirm('Kaydedilmemiş değişikliklerin var. Yine de çıkılsın mı? Değişiklikler silinir.')
  }

  const saveRequestName = async () => {
    if (!request?.id) return true
    const name = draftRef.current.name.trim()
    if (!name) {
      setDraft(current => ({ ...current, name: request.name }))
      return true
    }
    if (name === request.name) {
      if (draftRef.current.name !== name) setDraft(current => ({ ...current, name }))
      return true
    }
    setError('')
    try {
      await api.updateHTTPRequest(request.id, { name })
      setDraft(current => ({ ...current, name }))
      if (baselineRef.current) baselineRef.current = { ...baselineRef.current, name }
      await refresh()
      return true
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek yeniden adlandırılamadı')
      return false
    }
  }

  // openRequest isteği açar; başka bir isteğe geçerken adı kaydeder ve kaydedilmemiş değişiklik varsa sorar.
  const openRequest = (collectionID: string, requestID: string) => {
    const open = () => { setSelectedCollectionID(collectionID); setSelectedRequestID(requestID) }
    if (!request || request.id === requestID) return open()
    void (async () => { if (await saveRequestName() && confirmDiscard()) open() })()
  }
  const selectRequest = (id: string) => openRequest(selectedCollectionID, id)
  const selectCollection = (id: string) => openRequest(id, collections.find(item => item.id === id)?.requests?.[0]?.id ?? '')
  useEffect(() => {
    if (!wanted) return
    onShown?.()
    openRequest(wanted.collection, wanted.request)
  }, [wanted]) // eslint-disable-line react-hooks/exhaustive-deps

  const createCollection = async () => {
    if (!confirmDiscard()) return
    setCreating(true)
    setError('')
    setNotice('')
    try {
      const created = await api.createHTTPCollection({ name: 'Yeni HTTP koleksiyonu', sort_order: collections.length, project_id: workspaceID || undefined })
      setSelectedCollectionID(created.id)
      setSelectedRequestID('')
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon oluşturulamadı')
    } finally {
      setCreating(false)
    }
  }

  const saveCollectionName = async () => {
    if (!collection || collectionName.trim() === collection.name) return
    setError('')
    try {
      await api.updateHTTPCollection(collection.id, { name: collectionName.trim() })
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon yeniden adlandırılamadı')
    }
  }

  const saveCollectionBind = async (stackID: string) => {
    if (!collection) return
    setError('')
    try {
      await api.updateHTTPCollection(collection.id, { stack_id: stackID })
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Yığın bağlanamadı')
    }
  }

  const saveCollectionWorkspace = async (projectID: string) => {
    if (!collection) return
    setError('')
    try {
      await api.updateHTTPCollection(collection.id, { project_id: projectID })
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon taşınamadı')
    }
  }

  const saveEnvironment = (environment: string) => {
    if (!collection) return
    setHttpEnv(environment)
    setError('')
    void (async () => {
      try {
        if (stack) await api.updateStack(stack.id, { environment })
        else await api.updateHTTPCollection(collection.id, { environment })
        await refresh()
      } catch (err) {
        setHttpEnv((stack ? stack.environment : collection?.environment) || 'local')
        setError(err instanceof Error ? err.message : 'Ortam ayarlanamadı')
      }
    })()
  }

  const saveVar = async (key: string, value: string) => {
    const saved = await api.updateEnvironments(setLibraryValue(library, key, httpEnv, value))
    setLibrary(saved)
  }

  const addRequest = async () => {
    if (!collection) return
    if (!confirmDiscard()) return
    setError('')
    try {
      const created = await api.createHTTPRequest({ ...emptyRequest(collection.id), sort_order: collection.requests?.length ?? 0 })
      setSelectedRequestID(created.id)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek eklenemedi')
    }
  }

  const exportCollection = async () => {
    if (!collection) return
    setError('')
    try {
      downloadHTTPCollection(await api.exportHTTPCollection(collection.id))
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon dışa aktarılamadı')
    }
  }

  const importCollectionFile = async (file: File | undefined) => {
    if (!file) return
    if (!confirmDiscard()) return
    setError('')
    setNotice('')
    try {
      const created = await api.importHTTPCollection(JSON.parse(await file.text()), workspaceID || undefined)
      if (created.warnings?.length) setNotice(created.warnings.join(' '))
      if (workspaceID && created.project_id !== workspaceID) await api.updateHTTPCollection(created.id, { project_id: workspaceID })
      await refresh()
      setSelectedCollectionID(created.id)
      setSelectedRequestID(created.requests?.[0]?.id ?? '')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon içe aktarılamadı')
    } finally {
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const importCurl = async () => {
    if (!collection) return
    if (!confirmDiscard()) return
    setError('')
    try {
      const created = await api.importHTTPRequest(collection.id, curl)
      setCurl('')
      setImportOpen(false)
      setSelectedRequestID(created.id)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'curl içe aktarılamadı')
    }
  }

  const send = async () => {
    if (!request || !accepting) return
    try { JSON.parse(draft.headers || '{}') } catch { setError('Başlıklar bir JSON nesnesi olmalı'); return }
    setSending(true)
    setError('')
    try {
      await api.sendHTTPRequest(request.id, sendOverlay(draft))
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek gönderilemedi')
    } finally {
      setSending(false)
    }
  }

  const removeCollection = async () => {
    if (!collection) return
    const typed = window.prompt(collectionDeletePrompt(collection.name))
    if (!confirmedHTTPCollectionDelete(collection.name, typed)) return
    try {
      await api.deleteHTTPCollection(collection.id)
      setSelectedCollectionID('')
      setSelectedRequestID('')
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon silinemedi')
    }
  }

  const removeRequest = async () => {
    if (!request) return
    if (!window.confirm(requestDeleteWarning(request.name))) return
    try {
      await api.deleteHTTPRequest(request.id)
      setSelectedRequestID('')
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek silinemedi')
    }
  }

  const persistRequestOrder = async (fromID: string, toID: string) => {
    const list = listedRequestsRef.current
    const patches = sortOrderPatches(list, reorderByID(list, fromID, toID))
    if (!patches.length) return
    setError('')
    await Promise.all(patches.map(patch => api.updateHTTPRequest(patch.id, { sort_order: patch.sort_order })))
    await refresh()
  }

  const persistFolderOrder = async (fromID: string, toID: string) => {
    const all = foldersRef.current
    const from = all.find(item => item.id === fromID)
    const target = all.find(item => item.id === toID)
    if (!from || !target || (from.parent_id ?? '') !== (target.parent_id ?? '')) return
    const list = all.filter(item => (item.parent_id ?? '') === (from.parent_id ?? ''))
    const patches = sortOrderPatches(list, reorderByID(list, fromID, toID))
    if (!patches.length) return
    setError('')
    await Promise.all(patches.map(patch => api.updateHTTPFolder(patch.id, { sort_order: patch.sort_order })))
    await refresh()
  }

  const dropCollection = async (fromID: string, toID: string) => {
    const list = collectionsRef.current
    const from = list.find(item => item.id === fromID)
    const target = list.find(item => item.id === toID)
    if (!from || !target) return
    setError('')
    try {
      if ((from.folder_id ?? '') !== (target.folder_id ?? '')) {
        await api.updateHTTPCollection(fromID, { folder_id: target.folder_id ?? '' })
      }
      const patches = sortOrderPatches(list, reorderByID(list, fromID, toID))
      await Promise.all(patches.map(patch => api.updateHTTPCollection(patch.id, { sort_order: patch.sort_order })))
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyonlar sıralanamadı')
    }
  }

  const moveCollectionToFolder = async (collectionID: string, folderID: string) => {
    const item = collectionsRef.current.find(value => value.id === collectionID)
    if (!item || (item.folder_id ?? '') === folderID) return
    setError('')
    try {
      await api.updateHTTPCollection(collectionID, { folder_id: folderID })
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon taşınamadı')
    }
  }

  const finishDrop = (current: DragGhost, hit: DragHit) => {
    if (current.kind === 'folder' && hit.rowID && hit.kind === 'folder' && hit.rowID !== current.id) {
      void persistFolderOrder(current.id, hit.rowID).catch(err => {
        setError(err instanceof Error ? err.message : 'Klasörler sıralanamadı')
      })
      return
    }
    if (current.kind === 'collection' && hit.rowID && hit.kind === 'collection' && hit.rowID !== current.id) {
      void dropCollection(current.id, hit.rowID)
      return
    }
    if (current.kind === 'collection' && hit.kind === 'folder' && hit.folderID) {
      void moveCollectionToFolder(current.id, hit.folderID)
      return
    }
    if (current.kind === 'request' && hit.rowID && hit.kind === 'request' && hit.rowID !== current.id) {
      void persistRequestOrder(current.id, hit.rowID).catch(err => {
        setError(err instanceof Error ? err.message : 'İstekler sıralanamadı')
      })
    }
  }

  const beginDrag = (kind: DragKind, title: string) => (event: { clientX: number; clientY: number }, id: string) => {
    const next: DragGhost = { id, kind, title, x: event.clientX, y: event.clientY, overID: '', overKind: '', overFolder: '' }
    dragRef.current = next
    setDrag(next)
    if (dragListening.current) return
    dragListening.current = true
    const move = (pointer: PointerEvent) => {
      const current = dragRef.current
      if (!current) return
      const hit = dragHit(pointer)
      const updated = { ...current, x: pointer.clientX, y: pointer.clientY, overID: hit.rowID, overKind: hit.kind, overFolder: hit.folderID }
      dragRef.current = updated
      setDrag(updated)
    }
    const up = (pointer: PointerEvent) => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      dragListening.current = false
      const current = dragRef.current
      dragRef.current = null
      setDrag(null)
      if (current) finishDrop(current, dragHit(pointer))
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }

  const renameCollection = async (item: HTTPCollection) => {
    const typed = window.prompt('Koleksiyonu yeniden adlandır', item.name)
    const name = typed?.trim() ?? ''
    if (!typed || !name || name === item.name) return
    setError('')
    try {
      await api.updateHTTPCollection(item.id, { name })
      if (item.id === collection?.id) setCollectionName(name)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon yeniden adlandırılamadı')
    }
  }

  const duplicateCollection = async (item: HTTPCollection) => {
    setError('')
    try {
      const created = await api.createHTTPCollection({
        name: `${item.name} kopyası`,
        description: item.description,
        project_id: item.project_id,
        stack_id: item.stack_id,
        environment: item.environment,
        folder_id: item.folder_id,
        sort_order: collections.length,
      })
      for (const saved of [...(item.requests ?? [])].sort(bySortOrder)) {
        await api.createHTTPRequest({
          collection_id: created.id,
          name: saved.name,
          method: saved.method,
          url: saved.url,
          headers: saved.headers,
          body: saved.body,
          body_templates: saved.body_templates,
          active_body_id: saved.active_body_id,
          pre_script: saved.pre_script,
          post_script: saved.post_script,
          timeout_ms: saved.timeout_ms,
          sort_order: saved.sort_order,
        })
      }
      setSelectedCollectionID(created.id)
      setSelectedRequestID('')
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon çoğaltılamadı')
    }
  }

  const removeCollectionItem = async (item: HTTPCollection) => {
    const typed = window.prompt(collectionDeletePrompt(item.name))
    if (!confirmedHTTPCollectionDelete(item.name, typed)) return
    try {
      await api.deleteHTTPCollection(item.id)
      if (item.id === collection?.id) {
        setSelectedCollectionID('')
        setSelectedRequestID('')
      }
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Koleksiyon silinemedi')
    }
  }

  const duplicateRequest = async (item: HTTPRequest) => {
    if (!collection) return
    setError('')
    try {
      const created = await api.createHTTPRequest({
        collection_id: collection.id,
        name: `${item.name} kopyası`,
        method: item.method,
        url: item.url,
        headers: item.headers,
        body: item.body,
        body_templates: item.body_templates,
        active_body_id: item.active_body_id,
        pre_script: item.pre_script,
        post_script: item.post_script,
        timeout_ms: item.timeout_ms,
        sort_order: listedRequests.length,
      })
      setSelectedRequestID(created.id)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek çoğaltılamadı')
    }
  }

  const renameRequest = async (item: HTTPRequest) => {
    const typed = window.prompt('İsteği yeniden adlandır', item.id === request?.id ? draft.name : item.name)
    const name = typed?.trim() ?? ''
    if (!typed || !name || name === item.name) return
    setError('')
    try {
      await api.updateHTTPRequest(item.id, { name })
      if (item.id === request?.id) {
        setDraft(current => ({ ...current, name }))
        if (baselineRef.current) baselineRef.current = { ...baselineRef.current, name }
      }
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek yeniden adlandırılamadı')
    }
  }

  const removeRequestItem = async (item: HTTPRequest) => {
    if (!window.confirm(requestDeleteWarning(item.name))) return
    try {
      await api.deleteHTTPRequest(item.id)
      if (item.id === request?.id) setSelectedRequestID('')
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek silinemedi')
    }
  }

  const saveFolderDraft = async () => {
    if (!folderDraft) return
    const name = folderDraft.name.trim()
    if (!name) return
    setError('')
    try {
      if (folderDraft.id) {
        const current = folders.find(folder => folder.id === folderDraft.id)
        if (current && name !== current.name) await api.updateHTTPFolder(folderDraft.id, { name })
      } else {
        const parent = folders.find(folder => folder.id === folderDraft.parentID)
        const siblings = folders.filter(folder => (folder.parent_id ?? '') === (folderDraft.parentID ?? ''))
        await api.createHTTPFolder({
          name,
          project_id: parent ? (parent.project_id || undefined) : (workspaceID || undefined),
          parent_id: folderDraft.parentID || undefined,
          sort_order: siblings.length,
        })
      }
      setFolderDraft(null)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Klasör kaydedilemedi')
    }
  }

  const removeFolder = async (folder: HTTPFolder) => {
    if (!window.confirm(`“${folder.name}” klasörü silinsin mi? İçindeki koleksiyonlar listede kalır, alt klasörler bir üste taşınır.`)) return
    setError('')
    try {
      await api.deleteHTTPFolder(folder.id)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Klasör silinemedi')
    }
  }

  const collectionMenu = (item: HTTPCollection) => {
    const moves = folders.filter(folder => folder.id !== item.folder_id).map(folder => ({
      id: `folder-${folder.id}`,
      label: `Taşı: ${folder.name}`,
      onSelect: () => { void moveCollectionToFolder(item.id, folder.id) },
    }))
    if (item.folder_id) moves.push({ id: 'unfolder', label: 'Klasörden çıkar', onSelect: () => { void moveCollectionToFolder(item.id, '') } })
    return [
      { id: 'rename', label: 'Yeniden adlandır', onSelect: () => { void renameCollection(item) } },
      { id: 'duplicate', label: 'Çoğalt', onSelect: () => { void duplicateCollection(item) } },
      ...moves,
      { id: 'delete', label: 'Sil', onSelect: () => { void removeCollectionItem(item) } },
    ]
  }

  const resizeRail = (panel: 'collections' | 'requests', event: ReactPointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    const startX = event.clientX
    const start = railWidthsRef.current[panel]
    const pointerId = event.pointerId
    const handle = event.currentTarget
    handle.dataset.active = 'true'
    const previousCursor = document.body.style.cursor
    const previousSelect = document.body.style.userSelect
    document.body.style.cursor = 'col-resize'
    document.body.style.userSelect = 'none'
    const move = (pointer: PointerEvent) => {
      if (pointer.pointerId !== pointerId) return
      const next = { ...railWidthsRef.current, [panel]: clampRail(start + pointer.clientX - startX, start) }
      railWidthsRef.current = next
      setRailWidths(next)
    }
    const up = (pointer: PointerEvent) => {
      if (pointer.pointerId !== pointerId) return
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      delete handle.dataset.active
      document.body.style.cursor = previousCursor
      document.body.style.userSelect = previousSelect
      try { localStorage.setItem(RAIL_WIDTH_KEY, JSON.stringify(railWidthsRef.current)) } catch { /* ignore quota / private mode */ }
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }

  const nudgeRail = (panel: 'collections' | 'requests', delta: number) => {
    const next = { ...railWidthsRef.current, [panel]: clampRail(railWidthsRef.current[panel] + delta, railWidthsRef.current[panel]) }
    railWidthsRef.current = next
    setRailWidths(next)
    try { localStorage.setItem(RAIL_WIDTH_KEY, JSON.stringify(next)) } catch { /* ignore quota / private mode */ }
  }

  const togglePanel = (panel: 'collections' | 'requests') => {
    setCollapsed(current => {
      const next = { ...current, [panel]: !current[panel] }
      writeCollapsedPanels(next)
      return next
    })
  }

  const envNames = [...(library.names ?? ['local'])]
  const envValue = (stack ? stack.environment : collection?.environment) || envNames[0] || 'local'
  if (envValue && !envNames.includes(envValue)) envNames.push(envValue)
  const workspaceProjects = projects ?? data.projects
  const workspaceStacks = data.stacks
  const folderIDs = new Set(folders.map(folder => folder.id))
  const looseCollections = collections.filter(item => !item.folder_id || !folderIDs.has(item.folder_id))
  const renderCollection = (item: HTTPCollection, indented = false) => {
    const bound = data.stacks.find(stackItem => stackItem.id === item.stack_id)
    const home = workspaceProjects.find(project => project.id === item.project_id)
    return <SortableRow key={item.id} id={item.id} kind="collection" indented={indented} testId={`http-collection-${item.id}`} dragTestId={`http-collection-drag-${item.id}`} active={item.id === collection?.id} title={item.name} drag={drag} onDragStart={beginDrag('collection', item.name)} onSelect={() => selectCollection(item.id)} menu={<RowMenu testId={`http-collection-menu-${item.id}`} label={`${item.name} eylemleri`} items={collectionMenu(item)} />}>
      <Globe2 />
      <span className="grid min-w-0"><strong className={cn('truncate text-[13px] leading-[18px]', item.id === collection?.id ? 'font-bold' : 'font-semibold')}>{item.name}</strong><small className="truncate text-[11px] leading-4 text-muted">{bound ? bound.name : home?.name ?? 'Tüm çalışma alanları'} · {item.requests?.length ?? 0} istek</small></span>
    </SortableRow>
  }
  const renderFolder = (folder: HTTPFolder): ReactNode => {
    const open = !!openFolders[folder.id]
    const dragging = drag?.kind === 'folder' && drag.id === folder.id
    const dropHere = !!drag && drag.id !== folder.id && drag.overKind === 'folder' && drag.overID === folder.id
    const children = folders.filter(item => item.parent_id === folder.id)
    const inside = collections.filter(item => item.folder_id === folder.id)
    return <div key={folder.id} data-testid={`http-folder-${folder.id}`}>
      <div
        className={cn('group/row mx-2 flex min-w-0 items-center gap-1.5 rounded-md py-0.5 pr-1 pl-0', dragging && 'opacity-[.45]', dropHere && 'bg-blue-soft shadow-[inset_0_2px_0_var(--blue)]')}
        data-folder-drop={folder.id}
        data-drag-id={folder.id}
        data-drag-kind="folder"
        onPointerDown={event => {
          if ((event.target as HTMLElement).closest('.http-row-menu, .http-drag-handle, .http-folder-toggle')) return
          const startX = event.clientX
          const startY = event.clientY
          const pointerId = event.pointerId
          const move = (pointer: PointerEvent) => {
            if (pointer.pointerId !== pointerId) return
            if (Math.hypot(pointer.clientX - startX, pointer.clientY - startY) < 5) return
            window.removeEventListener('pointermove', move)
            window.removeEventListener('pointerup', up)
            beginDrag('folder', folder.name)(pointer, folder.id)
          }
          const up = (pointer: PointerEvent) => {
            if (pointer.pointerId !== pointerId) return
            window.removeEventListener('pointermove', move)
            window.removeEventListener('pointerup', up)
          }
          window.addEventListener('pointermove', move)
          window.addEventListener('pointerup', up)
        }}
      >
        <button
          type="button"
          className="http-drag-handle flex w-4 shrink-0 cursor-grab items-center justify-center border-0 bg-transparent p-0 text-muted opacity-0 transition-opacity group-hover/row:opacity-100 focus-visible:opacity-100 active:cursor-grabbing [&_svg]:size-3.5"
          data-testid={`http-folder-drag-${folder.id}`}
          aria-label={`Sırasını değiştir: ${folder.name}`}
          title={`Sırasını değiştir: ${folder.name}`}
          onPointerDown={event => {
            event.preventDefault()
            event.stopPropagation()
            beginDrag('folder', folder.name)(event, folder.id)
          }}
        >
          <GripVertical />
        </button>
        <button type="button" className={cn(iconButtonGhost, 'http-folder-toggle size-6')} aria-expanded={open} aria-label={open ? `Daralt: ${folder.name}` : `Genişlet: ${folder.name}`} onClick={() => setOpenFolders(current => ({ ...current, [folder.id]: !open }))}>
          <ChevronDown className={cn('transition-transform duration-[120ms] ease-[ease]', !open && '-rotate-90')} />
        </button>
        <Folder className="size-4 shrink-0 text-faint" />
        <strong className="min-w-0 flex-1 truncate text-[13px] font-bold">{folder.name}</strong>
        <small className="text-[12px] font-semibold text-muted">{inside.length + children.length}</small>
        <RowMenu testId={`http-folder-menu-${folder.id}`} label={`${folder.name} eylemleri`} items={[
          { id: 'folder', label: 'Klasör', testId: `http-folder-create-${folder.id}`, onSelect: () => setFolderDraft({ name: '', parentID: folder.id }) },
          { id: 'rename', label: 'Yeniden adlandır', onSelect: () => setFolderDraft({ id: folder.id, name: folder.name }) },
          { id: 'delete', label: 'Sil', onSelect: () => { void removeFolder(folder) } },
        ]} />
      </div>
      {open && (children.length > 0 || inside.length > 0) && <div className="ml-[22px] border-l border-line-soft">
        {children.map(renderFolder)}
        {inside.map(item => renderCollection(item, true))}
      </div>}
    </div>
  }
  const rootFolders = folders.filter(folder => !folder.parent_id || !folderIDs.has(folder.parent_id))
  const allFoldersClosed = folders.length > 0 && folders.every(folder => !openFolders[folder.id])
  const toggleAllFolders = () => {
    setOpenFolders(allFoldersClosed ? Object.fromEntries(folders.map(folder => [folder.id, true])) : {})
  }

  const railHead = (isCollapsed: boolean) => cn('flex flex-nowrap items-center gap-1', isCollapsed ? 'justify-center px-1.5 py-3' : 'justify-between pt-4 pr-3 pb-2 pl-4')
  const oneColumn = 'max-[880px]:!grid-cols-1 @max-[880px]:!grid-cols-1'
  // Görünen kısım tek bir çizgi: üstüne gelince, klavyeyle odaklanınca ya da sürüklerken 3px vurgu rengine döner. Tutma alanı görünmez.
  const railSplitter = 'relative z-20 hidden h-full min-h-full w-1.5 cursor-col-resize touch-none self-stretch border-0 bg-transparent p-0 outline-none before:absolute before:inset-y-0 before:-inset-x-1 before:content-[""] after:pointer-events-none after:absolute after:inset-y-0 after:left-1/2 after:w-px after:-translate-x-1/2 after:bg-line-soft after:transition-colors hover:after:w-[3px] hover:after:bg-blue focus-visible:after:w-[3px] focus-visible:after:bg-blue data-[active=true]:after:w-[3px] data-[active=true]:after:bg-blue min-[881px]:block'
  return <section className={cn('grid min-h-[calc(100vh-120px)] min-w-0 min-[881px]:h-[calc(100vh-120px)] gap-0 overflow-hidden rounded-xl border border-line bg-surface', collapsed.collections ? 'grid-cols-[44px_minmax(0,1fr)]' : 'grid-cols-[var(--http-collections)_6px_minmax(0,1fr)]', oneColumn)} style={{ ['--http-collections' as string]: `${railWidths.collections}px` }} data-testid="http-page">
    <aside className={cn('http-rail', railPane(collapsed.collections), !collapsed.collections && 'pb-3 min-[881px]:border-r-0')}>
      <div className={railHead(collapsed.collections)}>
        <strong className={cn('min-w-0 flex-[1_1_auto] truncate text-[15px] leading-[22px] font-bold', collapsed.collections && 'hidden')}>Koleksiyonlar</strong>
        {!!folders.length && <button type="button" className={cn(iconBtn28, 'shrink-0', collapsed.collections && 'hidden')} data-testid="http-toggle-all-folders" aria-pressed={allFoldersClosed} aria-label={allFoldersClosed ? 'Tüm klasörleri genişlet' : 'Tüm klasörleri daralt'} title={allFoldersClosed ? 'Tüm klasörleri genişlet' : 'Tüm klasörleri daralt'} onClick={toggleAllFolders}>{allFoldersClosed ? <ChevronsUpDown /> : <ChevronsDownUp />}</button>}
        <input ref={fileInputRef} type="file" accept="application/json,.json" hidden data-testid="import-http-collection" onChange={event => { void importCollectionFile(event.target.files?.[0]) }} />
        <RowMenu flush className={cn(collapsed.collections && 'hidden')} testId="http-collections-menu" label="Koleksiyon eylemleri" items={[
          { id: 'import', label: 'İçe aktar', testId: 'import-http-collection-button', onSelect: () => fileInputRef.current?.click() },
          { id: 'new', label: 'Yeni', testId: 'new-http-collection', onSelect: () => { void createCollection() } },
          { id: 'folder', label: 'Klasör', testId: 'new-http-folder', onSelect: () => setFolderDraft({ name: '' }) },
        ]} />
        <button type="button" className={cn(iconBtn28, 'shrink-0')} data-testid="http-toggle-collections" aria-expanded={!collapsed.collections} aria-label={collapsed.collections ? 'Koleksiyonları göster' : 'Koleksiyonları gizle'} title={collapsed.collections ? 'Koleksiyonları göster' : 'Koleksiyonları gizle'} onClick={() => togglePanel('collections')}>
          {collapsed.collections ? <PanelLeftOpen /> : <PanelLeftClose />}
        </button>
      </div>
      {!collapsed.collections && !!notice && <p className="p-4 text-[12px] leading-[1.5] text-muted" data-testid="http-workspace-notice">{notice}</p>}
      {!collapsed.collections && !collections.length && !folders.length && <p className="p-4 text-[12px] leading-[1.5] text-muted">Henüz HTTP koleksiyonu yok. Bağımsız istek kaydetmek için bir tane oluştur.</p>}
      {!collapsed.collections && rootFolders.map(renderFolder)}
      {!collapsed.collections && looseCollections.map(item => renderCollection(item))}
    </aside>
    {!collapsed.collections && <div role="separator" aria-orientation="vertical" aria-label="Koleksiyon sütununu boyutlandır" aria-valuemin={MIN_RAIL} aria-valuemax={MAX_RAIL} aria-valuenow={railWidths.collections} tabIndex={0} data-testid="resize-http-collections" title="Boyutlandırmak için sürükle" className={railSplitter} onPointerDown={event => resizeRail('collections', event)} onKeyDown={event => { if (event.key === 'ArrowLeft') nudgeRail('collections', -16); if (event.key === 'ArrowRight') nudgeRail('collections', 16) }} />}
    {!collection ? <div className="grid place-content-center gap-2 p-4 text-center text-[13px] leading-[1.5] text-muted"><strong>HTTP koleksiyonları</strong><span>Kayıtlı API istekleri, Testlerden ayrı tutulur. Koleksiyonu bir projede tutmak için çalışma alanı seç; yığına bağlamak isteğe bağlı.</span></div> : <div className="@container/http flex min-h-0 min-w-0 flex-col">
      <header className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2 border-b border-line-soft px-5 py-2.5">
        <input className="max-w-[260px] min-w-[96px] flex-[1_1_100px] rounded-md border border-transparent bg-transparent px-1.5 py-1 text-[14px] leading-[1.3] font-semibold text-strong outline-none hover:border-line focus:border-blue" aria-label="Koleksiyon adı" data-testid="http-collection-name" value={collectionName} onChange={event => setCollectionName(event.target.value)} onBlur={saveCollectionName} />
        <label className={collectionField} title="Çalışma alanı"><span className={collectionFieldLabel}>Çalışma alanı</span><select className={collectionSelect} aria-label="Koleksiyonun çalışma alanı" data-testid="http-collection-workspace" value={collection.project_id ?? ''} onChange={event => saveCollectionWorkspace(event.target.value)}><option value="">Tüm çalışma alanları</option>{workspaceProjects.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
        <label className={collectionField} title="Yığın"><span className={collectionFieldLabel}>Yığın</span><select className={collectionSelect} aria-label="Bağlı yığın" data-testid="http-collection-stack" value={collection.stack_id ?? ''} onChange={event => saveCollectionBind(event.target.value)}><option value="">Yığın yok</option>{workspaceStacks.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
        {stack ? <button type="button" className={btnSmall} data-testid="http-open-stack" onClick={() => openStack(stack)}>Yığını aç</button> : null}
        <div className="ml-auto flex flex-wrap items-center gap-1.5 [&_.env-picker]:!w-auto [&_.env-picker]:min-w-0 [&_.env-picker-button]:!ml-0 [&_.env-picker-button]:!min-w-[112px]">
          <EnvPicker compact names={envNames} value={httpEnv} testId="http-collection-environment" ariaLabel={stack ? 'Yığın ortamı' : 'Koleksiyon ortamı'} onChange={saveEnvironment} />
          {request && <button type="button" className={btnSmall} data-testid="http-save-request" title={`Kaydet (${modKey}S)`} disabled={!dirty || saving} onClick={() => { void persistDraft() }}><Save /> Kaydet<kbd className="font-sans text-[11px] opacity-60">{modKey}S</kbd></button>}
          <button type="button" className={iconButton} data-testid="export-http-collection" aria-label="Koleksiyonu dışa aktar" title="Koleksiyonu dışa aktar" onClick={() => { void exportCollection() }}><Download /></button>
          <button type="button" className={cn(iconButton, 'text-red-text hover:border-red-border hover:bg-red-soft')} data-testid="delete-http-collection" aria-label="Koleksiyonu sil" title="Koleksiyonu sil" onClick={removeCollection}><Trash2 /></button>
        </div>
      </header>
      {error && <div className="bg-red-soft px-5 py-2 text-[13px] text-red-text" role="alert">{error}</div>}
      <div className={cn('grid min-h-0 min-w-0 flex-1', collapsed.requests ? 'grid-cols-[44px_minmax(0,1fr)]' : 'grid-cols-[var(--http-requests)_6px_minmax(0,1fr)]', oneColumn)} style={{ ['--http-requests' as string]: `${railWidths.requests}px` }}>
        <div className={cn('http-requests', railPane(collapsed.requests), !collapsed.requests && 'pb-3 min-[881px]:border-r-0')}>
          <div className={railHead(collapsed.requests)}>
            <strong className={cn('min-w-0 flex-[1_1_auto] truncate text-[15px] leading-[22px] font-bold', collapsed.requests && 'hidden')}>İstekler</strong>
            <button type="button" className={cn(iconBtn28, 'flex-none', collapsed.requests && 'hidden')} data-testid="new-http-request" aria-label="Yeni istek" title="Yeni istek" onClick={addRequest} disabled={!collection}><Plus /></button>
            <button type="button" className={cn(iconBtn28, 'shrink-0')} data-testid="http-toggle-requests" aria-expanded={!collapsed.requests} aria-label={collapsed.requests ? 'İstekleri göster' : 'İstekleri gizle'} title={collapsed.requests ? 'İstekleri göster' : 'İstekleri gizle'} onClick={() => togglePanel('requests')}>
              {collapsed.requests ? <PanelLeftOpen /> : <PanelLeftClose />}
            </button>
          </div>
          {!collapsed.requests && listedRequests.map(item => {
            const title = item.id === request?.id ? draft.name : item.name
            return <SortableRow key={item.id} id={item.id} kind="request" testId={`http-request-${item.id}`} dragTestId={`http-request-drag-${item.id}`} active={item.id === request?.id} title={title} drag={drag} onDragStart={beginDrag('request', title)} onSelect={() => selectRequest(item.id)} menu={<RowMenu testId={`http-request-menu-${item.id}`} label={`${title} eylemleri`} items={[
              { id: 'rename', label: 'Yeniden adlandır', onSelect: () => { void renameRequest(item) } },
              { id: 'duplicate', label: 'Çoğalt', onSelect: () => { void duplicateRequest(item) } },
              { id: 'delete', label: 'Sil', onSelect: () => { void removeRequestItem(item) } },
            ]} />}>
              <em className={cn('w-12 shrink-0 text-left font-mono text-[10px] leading-4 font-bold not-italic', methodTone[item.method ?? 'GET'] ?? 'text-muted')}>{item.method ?? 'GET'}</em><span className={cn('min-w-0 truncate text-[13px] leading-[18px]', item.id === request?.id && 'font-bold')}>{title}</span>
            </SortableRow>
          })}
        </div>
        {!collapsed.requests && <div role="separator" aria-orientation="vertical" aria-label="İstek sütununu boyutlandır" aria-valuemin={MIN_RAIL} aria-valuemax={MAX_RAIL} aria-valuenow={railWidths.requests} tabIndex={0} data-testid="resize-http-requests" title="Boyutlandırmak için sürükle" className={railSplitter} onPointerDown={event => resizeRail('requests', event)} onKeyDown={event => { if (event.key === 'ArrowLeft') nudgeRail('requests', -16); if (event.key === 'ArrowRight') nudgeRail('requests', 16) }} />}
        {request ? <div className="flex min-h-0 min-w-0 flex-col gap-4 px-5 pt-[18px] pb-5">
          <div className="flex min-w-0 shrink-0 flex-col gap-3.5">
          <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2">
            <div className="flex min-w-0 flex-[1_1_240px] items-center gap-2.5">
              <input className="m-0 min-w-0 flex-1 truncate rounded-md border border-transparent bg-transparent px-1.5 py-0.5 text-[20px] leading-7 font-bold text-strong outline-none hover:border-line focus:border-blue" aria-label="İstek adı" data-testid="http-request-name" value={draft.name} onChange={event => setDraft(current => ({ ...current, name: event.target.value }))} onBlur={() => { void saveRequestName() }} onKeyDown={event => { if (event.key === 'Enter') { event.preventDefault(); event.currentTarget.blur() } }} />
              <StarButton kind="http" id={request.id} title={request.name} />
              <span className={cn('inline-flex shrink-0 items-center gap-[5px] text-[12px] font-semibold whitespace-nowrap', saving ? 'text-muted' : dirty ? 'text-amber-text' : 'text-green')}><i className={cn('size-[7px] rounded-full', saving ? 'bg-muted' : dirty ? 'bg-amber' : 'bg-accent')} aria-hidden="true" /><span data-testid="http-save-state">{saveLabel}</span></span>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              <button type="button" className={btnSmall} data-testid="save-as-test" title="Bu isteği kayıtlı teste çevir" onClick={() => setTestDialogOpen(true)}><TestTube2 /> Test olarak kaydet</button>
              <button type="button" className={cn(btnSmall, importOpen && buttonPrimary)} data-testid="import-curl" aria-pressed={importOpen} title={importOpen ? "curl'ü gizle" : 'curl olarak düzenle ya da bir curl komutu içe aktar'} onClick={() => setImportOpen(open => !open)}><SquareTerminal /> curl</button>
              <button type="button" className={btnSmall} data-testid="compare-http-request" title="İki ortama gönder ve yanıtları karşılaştır" onClick={() => setCompareOpen(true)} disabled={!accepting}><GitCompare /> Karşılaştır</button>
              <button type="button" className={cn(iconButton, 'text-red-text hover:border-red-border hover:bg-red-soft')} data-testid="delete-http-request" aria-label="İsteği sil" title="İsteği sil" onClick={removeRequest}><Trash2 /></button>
            </div>
          </div>
          <div className="flex h-12 items-stretch overflow-hidden rounded-[10px] border border-line bg-surface focus-within:border-accent focus-within:shadow-[0_0_0_3px_var(--green-soft)]">
            <select className={cn('h-full w-[104px] shrink-0 cursor-pointer rounded-none border-0 border-r border-line-soft pl-3 font-mono text-[14px] font-extrabold outline-none', methodTone[draft.method], methodSoft[draft.method])} aria-label="HTTP yöntemi" value={draft.method} onChange={event => setDraft(current => ({ ...current, method: event.target.value as HTTPRequestDraft['method'] }))}>{methods.map(method => <option key={method}>{method}</option>)}</select>
            <TemplateField bare ariaLabel="İstek URL'si" testId="http-request-url" value={draft.url} vars={resolved.vars} envName={httpEnv} onDefineVar={saveVar} onChange={url => setDraft(current => ({ ...current, url }))} />
            <button type="button" className="flex shrink-0 cursor-pointer items-center gap-2 border-0 bg-accent px-5 text-[14px] font-bold text-on-primary hover:bg-accent-hover disabled:cursor-not-allowed disabled:opacity-50 [&_svg]:size-[15px]" data-testid="send-http-request" title={`Gönder (${modKey}Enter)`} onClick={send} disabled={sending || busy === request.id || !accepting}>{sending ? <Loader2 className={spin} /> : <Play />} {sending ? 'Gönderiliyor…' : 'Gönder'}<kbd className="font-sans text-[11px] font-semibold opacity-85 max-[620px]:hidden">{modKey}↵</kbd></button>
          </div>
          {envTone(httpEnv) === 'prod' && <div className="flex items-center gap-2.5 rounded-lg bg-red-soft px-3 py-2 text-[13px] leading-[19px] text-secondary" role="status"><TriangleAlert className="size-4 shrink-0 text-red" aria-hidden="true" /><span><strong className="text-red-text">prod</strong> ortamı seçili: bu istek canlı adrese gider.</span></div>}
          <p className="m-0 overflow-hidden font-mono text-[12px] leading-[1.4] text-ellipsis whitespace-nowrap text-muted" data-testid="http-url-preview" title={resolved.preview}>{resolved.preview}</p>
          {importOpen && <div className="grid gap-2 rounded-xl border border-line bg-subtle p-3">
            <div className={editorLabel}><div className="flex items-center justify-between gap-2"><span>Bu isteğin curl komutu</span><button type="button" className={btnSmall} data-testid="copy-curl" title="curl'ü, gizli olanlar dahil bütün değişkenler değerleriyle doldurulmuş olarak kopyalar" onClick={() => { void navigator.clipboard?.writeText(curlWithValues()).then(() => setCopiedCurl(true)) }}><Copy /> {copiedCurl ? 'Kopyalandı' : 'Kopyala'}</button></div><TemplateField multiline minHeight={90} ariaLabel="Bu isteğin curl komutu" testId="curl-preview" value={requestCurl} vars={resolved.vars} envName={httpEnv} onDefineVar={saveVar} onFocus={() => { curlFocusedRef.current = true }} onChange={value => {
              setRequestCurl(value)
              const next = applyCurlToDraft(value, draftRef.current)
              if (next) { setDraft(next); setError('') }
            }} onBlur={() => {
              curlFocusedRef.current = false
              const next = applyCurlToDraft(requestCurl, draftRef.current)
              if (next) {
                setDraft(next)
                setRequestCurl(curlFromDraft(next))
              } else if (requestCurl.trim()) setError('curl geçersiz')
            }} /></div>
            <label className={editorLabel}>Başka bir istek içe aktar<TemplateField multiline minHeight={90} ariaLabel="curl komutu" testId="curl-input" value={curl} vars={resolved.vars} envName={httpEnv} onDefineVar={saveVar} placeholder="Yeni istek eklemek için bir curl komutu yapıştır" onChange={setCurl} /></label>
            <button type="button" className={btnSmallPrimary} data-testid="import-curl-submit" onClick={importCurl} disabled={!curl.trim()}>İçe aktar</button>
          </div>}
          </div>
          <div className="flex min-h-0 flex-1 flex-col gap-4 @min-[960px]/http:flex-row">
          <section className="flex max-h-[55%] min-h-0 min-w-0 shrink-0 flex-col overflow-hidden rounded-xl border border-line @min-[960px]/http:max-h-none @min-[960px]/http:flex-1 @min-[960px]/http:basis-0 @min-[960px]/http:shrink" aria-label="İstek">
          <div className="flex shrink-0 items-center gap-1 border-b border-line-soft px-3" role="tablist" aria-label="İstek düzenleyici">
            {editorTabs.map(item => <button key={item.id} type="button" role="tab" aria-selected={editorTab === item.id} data-testid={`http-tab-${item.id}`} className={cn(tabButtonClass, editorTab === item.id ? 'border-b-accent font-bold text-strong' : 'border-b-transparent font-semibold text-muted hover:text-strong')} onClick={() => setEditorTab(item.id)}>{item.label}{item.badge ? <span className={tabBadge}>{item.badge}</span> : null}</button>)}
          </div>
          <div className="min-h-0 flex-1 overflow-auto">
          {editorTab === 'body' && <div className="flex h-full flex-col">
            {/* Kayıtlı gövdeler çip olarak: tıkla geç, çift tıkla adlandır, × ile sil, + ile mevcut gövdeden yenisini aç. */}
            <div className="flex min-w-0 flex-wrap items-center justify-between gap-2 px-3 py-2.5">
              <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-[12px] text-muted"><span>Örnek</span><div className="flex min-w-0 flex-wrap items-center gap-1.5" role="tablist" aria-label="Kayıtlı gövdeler" data-testid="http-body-template">
                {draft.bodyTemplates.map(item => {
                  const active = item.id === draft.activeBodyID
                  return <div key={item.id} className={cn('flex h-7 max-w-64 min-w-0 items-center rounded-full border border-line bg-surface text-[12px] leading-[1.35] font-semibold text-muted hover:border-line-strong', active && 'border-green-border bg-green-soft font-bold text-green-strong hover:border-green-border')}>
                    {renamingBody === item.id
                      ? <input className="m-0 w-auto max-w-56 min-w-20 border-0 bg-transparent px-2.5 py-1 text-[12px] leading-[1.35] text-strong outline-none [field-sizing:content]" autoFocus aria-label="Gövde şablonunun adı" data-testid="http-body-template-name" value={item.name}
                        onChange={event => setDraft(current => ({ ...current, bodyTemplates: current.bodyTemplates.map(template => template.id === item.id ? { ...template, name: event.target.value } : template) }))}
                        onBlur={() => { setDraft(current => renameBodyTemplate(current, item.id, item.name)); setRenamingBody(null) }}
                        onKeyDown={event => { if (event.key === 'Enter' || event.key === 'Escape') { event.preventDefault(); event.currentTarget.blur() } }} />
                      : <button type="button" role="tab" aria-selected={active} data-testid={`http-body-template-tab-${item.id}`} className="min-w-0 cursor-pointer truncate border-0 bg-transparent px-2.5 py-1 text-inherit" title={active ? `${item.name} · yeniden adlandırmak için çift tıkla` : item.name}
                        onClick={() => {
                          if (active) return
                          const next = switchBodyTemplate(draft, item.id)
                          setDraft(next)
                          if (!dirty) void persistDraft(request, next)
                        }}
                        onDoubleClick={() => { if (active) setRenamingBody(item.id) }}>{item.name}</button>}
                    {active && draft.bodyTemplates.length > 1 && <button type="button" className="-ml-1 mr-1 flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-inherit opacity-70 hover:bg-green-border/40 hover:opacity-100 [&_svg]:size-3" data-testid="http-delete-body-template" aria-label={`Sil: ${item.name}`} title={`Sil: ${item.name}`} onMouseDown={event => event.preventDefault()} onClick={() => { setRenamingBody(null); setDraft(current => removeBodyTemplate(current, item.id)) }}><X /></button>}
                  </div>
                })}
                <button type="button" className={cn(iconButtonGhost, 'size-7 rounded-full border border-dashed border-line-strong')} data-testid="http-add-body-template" aria-label="Yeni kayıtlı gövde" title="Şu anki gövdeden yeni kayıtlı gövde" disabled={draft.bodyTemplates.length >= MAX_BODY_TEMPLATES} onClick={() => {
                  const id = newBodyTemplateID()
                  setDraft(addBodyTemplate(draft, id, `Şablon ${draft.bodyTemplates.length + 1}`, draft.body))
                  setRenamingBody(id)
                }}><Plus /></button>
              </div></div>
              <button type="button" className={cn(btnSmall, 'min-h-7 px-2.5 text-[12px]')} data-testid="http-beautify-body" disabled={beautifyHTTPBody(draft.body) === draft.body} onClick={() => setDraft(current => {
                const body = beautifyHTTPBody(current.body)
                return { ...current, body, bodyTemplates: current.bodyTemplates.map(item => item.id === current.activeBodyID ? { ...item, body } : item) }
              })}>Biçimlendir</button>
            </div>
            <label className="flex min-h-0 flex-1 flex-col border-t border-line-soft bg-subtle" title="Gönder bu gövdeyi kaydetmeden kullanır. Kaydet seçili şablona yazar."><span className="sr-only">Gövde</span><TemplateField multiline flush fill minHeight={96} ariaLabel="İstek gövdesi" value={draft.body} vars={resolved.vars} envName={httpEnv} onDefineVar={saveVar} onChange={body => setDraft(current => ({
              ...current,
              body,
              bodyTemplates: current.bodyTemplates.map(item => item.id === current.activeBodyID ? { ...item, body } : item),
            }))} /></label>
          </div>}
          {editorTab === 'headers' && <div className="p-3"><HeaderEditor value={draft.headers} vars={resolved.vars} envName={httpEnv} onDefineVar={saveVar} onChange={headers => setDraft(current => ({ ...current, headers }))} /></div>}
          {editorTab === 'scripts' && <div className="grid gap-2 p-3">
            <section className="overflow-hidden rounded-lg border border-line-soft">
              <header className="flex items-center justify-between py-1.5 pr-2 pl-3">
                <span className="text-[13px] font-semibold">İstek öncesi</span>
                <button type="button" className={cn(iconButtonGhost, 'size-6')} data-testid="http-pre-script-toggle" aria-expanded={scriptsOpen.pre} aria-label={scriptsOpen.pre ? 'İstek öncesi betiğini daralt' : 'İstek öncesi betiğini genişlet'} onClick={() => setScriptsOpen(current => ({ ...current, pre: !current.pre }))}><ChevronDown className={cn('transition-transform duration-[120ms] ease-[ease]', !scriptsOpen.pre && '-rotate-90')} /></button>
              </header>
              {scriptsOpen.pre && <textarea className="min-h-[140px] w-full resize-y border-t border-line-soft bg-subtle px-3.5 py-3 font-mono text-[13px] leading-[22px] text-strong outline-none" aria-label="İstek öncesi betiği" data-testid="http-pre-script" spellCheck={false} placeholder={'package hook\n\nfunc Pre(req *Request) error {\n\treturn nil\n}'} value={draft.preScript} onChange={event => setDraft(current => ({ ...current, preScript: event.target.value }))} />}
            </section>
            <section className="overflow-hidden rounded-lg border border-line-soft">
              <header className="flex items-center justify-between py-1.5 pr-2 pl-3">
                <span className="text-[13px] font-semibold">Yanıt sonrası</span>
                <button type="button" className={cn(iconButtonGhost, 'size-6')} data-testid="http-post-script-toggle" aria-expanded={scriptsOpen.post} aria-label={scriptsOpen.post ? 'Yanıt sonrası betiğini daralt' : 'Yanıt sonrası betiğini genişlet'} onClick={() => setScriptsOpen(current => ({ ...current, post: !current.post }))}><ChevronDown className={cn('transition-transform duration-[120ms] ease-[ease]', !scriptsOpen.post && '-rotate-90')} /></button>
              </header>
              {scriptsOpen.post && <textarea className="min-h-[140px] w-full resize-y border-t border-line-soft bg-subtle px-3.5 py-3 font-mono text-[13px] leading-[22px] text-strong outline-none" aria-label="Yanıt sonrası betiği" data-testid="http-post-script" spellCheck={false} placeholder={'package hook\n\nfunc Post(req *Request, res *Response) error {\n\treturn nil\n}'} value={draft.postScript} onChange={event => setDraft(current => ({ ...current, postScript: event.target.value }))} />}
            </section>
          </div>}
          {editorTab === 'settings' && <>
          <div className="grid grid-cols-[160px] items-end gap-2 p-3">
            <label className={editorLabel}>Zaman aşımı (ms)<input className={field32} aria-label="İstek zaman aşımı" data-testid="http-request-timeout" inputMode="numeric" value={draft.timeout} onChange={event => setDraft(current => ({ ...current, timeout: event.target.value }))} /></label>
          </div>
          <PackageEnvPicker instances={packageInstances} selected={draft.packageEnv} onChange={packageEnv => setDraft(current => ({ ...current, packageEnv }))} />
          </>}
          </div>
          <RequestCurl curl={paneCurl} testId="http-response" />
          </section>
          <HTTPResponsePane fill className="@min-[960px]/http:flex-1 @min-[960px]/http:basis-0" testId="http-response" headerTestId="http-response-headers" result={viewEntry ? historyResult(viewEntry) : request.last_result} actions={<>{viewEntry && <HistoryViewing entry={viewEntry} onBack={() => setViewEntry(null)} />}<HTTPHistoryControl requestID={request.id} api={api} refreshKey={request.last_result?.sent_at} onView={setViewEntry} onCompare={(leftID, rightID) => setHistoryCompare({ leftID, rightID })} /></>} sending={sending} pendingLabel={`${draft.method} ${resolved.preview || draft.url}`.trim()} empty={`Yanıtı burada görmek için Gönder'e bas (${modKey}Enter).`} />
          </div>
        </div> : <div className="grid place-content-center gap-2 p-4 text-center text-[13px] leading-[1.5] text-muted"><strong>İstek yok</strong><span>Bir istek ekle ya da curl içe aktar.</span></div>}
      </div>
    </div>}
    {drag && <div className="pointer-events-none fixed top-0 left-0 z-40 max-w-[240px] translate-x-[14px] translate-y-4 overflow-hidden rounded-lg border border-line bg-surface px-3 py-2 text-[13px] text-ellipsis whitespace-nowrap shadow-float" style={{ left: drag.x, top: drag.y }}>{drag.title}</div>}
    {compareOpen && request && <HTTPCompareView request={request} collection={collection} stack={stack} library={library} dirty={dirty} api={api} close={() => setCompareOpen(false)} />}
    {historyCompare && request && <HTTPCompareView request={request} collection={collection} stack={stack} library={library} dirty={dirty} api={api} history={historyCompare} close={() => setHistoryCompare(null)} />}
    {testDialogOpen && request && <SaveAsTestDialog request={request} collection={collection} stacks={data.stacks} dirty={dirty} api={api} refresh={refresh} close={() => setTestDialogOpen(false)} openTests={openTests} />}
    {folderDraft && <>
      <button type="button" className={modalScrim} aria-label="Klasör penceresini kapat" onClick={() => setFolderDraft(null)} />
      <form className={cn(modalShell, 'w-[min(540px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="http-folder-title" data-testid="http-folder-dialog" onSubmit={event => { event.preventDefault(); void saveFolderDraft() }}>
        <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Pencereyi kapat" title="Kapat (Esc)" onClick={() => setFolderDraft(null)}><X /></button>        <span className={cn(modalIcon, modalIconSafe)}><Folder /></span>
        <h2 id="http-folder-title" className={modalTitle}>{folderDraft.id ? 'Klasörü yeniden adlandır' : 'Yeni klasör'}</h2>
        <p className={modalCopy}>{folderDraft.parentID ? `${folders.find(folder => folder.id === folderDraft.parentID)?.name ?? 'Bu klasör'} içinde bir klasör oluşturur.` : 'Bu sayfadaki koleksiyonları gruplar. İstekler kendi koleksiyonunda kalır.'}</p>
        <label className={modalLabel}>Ad<input className={modalControl} autoFocus data-testid="http-folder-name" value={folderDraft.name} placeholder="Müsaitlik" onChange={event => setFolderDraft(current => current ? { ...current, name: event.target.value } : current)} required /></label>
        <footer className={modalFoot}>
          <button type="button" className={btn} onClick={() => setFolderDraft(null)}>Vazgeç</button>
          <button type="submit" className={btnPrimary} data-testid="http-folder-save" disabled={!folderDraft.name.trim()}>{folderDraft.id ? 'Yeniden adlandır' : 'Oluştur'}</button>
        </footer>
      </form>
    </>}
  </section>
}

export function StackHTTPPanel({ collections, stack, library, environment, api, accepting, refresh, openHTTP }: {
  collections: HTTPCollection[]
  stack: Stack
  library: EnvironmentLibrary
  environment: string
  api: AgentShellApi
  accepting: boolean
  refresh: () => Promise<void>
  openHTTP: () => void
}) {
  const requests = collections.flatMap(item => (item.requests ?? []).map(request => ({ ...request, collectionName: item.name, collection: item })))
  const [selectedID, setSelectedID] = useState(requests[0]?.id ?? '')
  const [sending, setSending] = useState('')
  const [error, setError] = useState('')
  const selected = requests.find(item => item.id === selectedID) ?? requests[0]
  const selectedCurl = useMemo(() => {
    if (!selected) return ''
    const { vars } = httpCollectionVars(library, { ...selected.collection, environment }, { ...stack, environment })
    return curlFromHTTPRequest(selected, maskSecretVars(vars, library.secret_keys), selected.last_result)
  }, [environment, library, selected, stack])

  const send = async (id: string) => {
    if (!accepting) return
    setSending(id)
    setError('')
    try {
      const sent = await api.sendHTTPRequest(id)
      setSelectedID(sent.id)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'İstek gönderilemedi')
    } finally {
      setSending('')
    }
  }

  return <div className="grid gap-3" data-testid="stack-http-panel">
    <div className="flex items-start justify-between gap-3">
      <div><h3 className="mb-1.5 text-[13px]">Bağlı HTTP</h3><p className="m-0 text-[11px] leading-[1.45] text-muted">Koleksiyon isteklerini bu yığının ortamıyla gönder. Son sonuç bir süreç çalıştırması değildir.</p></div>
      <button type="button" className={btnSmall} data-testid="stack-open-http" onClick={openHTTP}>HTTP sayfasını aç</button>
    </div>
    {error && <div className="bg-red-soft px-4 py-2 text-[11px] text-red-text" role="alert">{error}</div>}
    {!requests.length ? <p className="p-4 text-[11px] leading-[1.5] text-muted">Bu yığına bağlı HTTP koleksiyonu yok. HTTP sayfasından bağla.</p> : <>
      <div className="overflow-hidden rounded-xl border border-line">
        {requests.map(item => <button key={item.id} type="button" className={cn('flex w-full cursor-pointer items-center gap-2.5 border-0 border-b border-line-soft bg-transparent px-3 py-2.5 text-left text-inherit last:border-b-0', item.id === selected?.id && 'bg-green-soft')} data-testid={`stack-http-request-${item.id}`} onClick={() => setSelectedID(item.id)}>
          <em className={cn('min-w-[46px] font-mono text-[10px] leading-normal font-bold not-italic', methodTone[item.method ?? 'GET'] ?? 'text-muted')}>{item.method ?? 'GET'}</em>
          <span className="grid min-w-0 gap-0.5"><strong className="truncate text-[12px]">{item.name}</strong><small className="text-[12px] text-muted">{item.collectionName}{item.last_result?.status ? ` · ${item.last_result.status}` : ''}</small></span>
        </button>)}
      </div>
      {selected && <HTTPResponsePane
        testId="stack-http-response"
        result={selected.last_result}
        sending={sending === selected.id}
        pendingLabel={`${selected.method ?? 'GET'} ${selected.url}`}
        empty="Son sonucu burada görmek için gönder."
        curl={selectedCurl}
        actions={<button type="button" className={btnSmallPrimary} data-testid={`stack-send-http-${selected.id}`} onClick={() => send(selected.id)} disabled={!!sending || !accepting}>{sending === selected.id ? <Loader2 className={spin} /> : <Play />} {sending === selected.id ? 'Gönderiliyor…' : 'Gönder'}</button>}
      />}
    </>}
  </div>
}
