import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { CalendarClock, ArrowRight, ChevronRight, Copy, ClipboardList, Clock, Columns3, Diamond, ExternalLink, FileCode, FileText, GitMerge, Hammer, Hourglass, Link2, List, MessageSquare, MessageSquarePlus, OctagonAlert, Plus, Server, Users } from 'lucide-react'
import type { ReactNode } from 'react'
import type { AgentShellApi } from './api/client'
import { agentColor, agoText, clientLabel, clock, dayKey, dayLabel, folderOf, latestRepo, shortDuration, shortId, stateText, stateTone } from './agents'
import { Markdown, safeHref } from './markdown'
import { ModalClose } from './modalClose'
import { CollapsibleList, InfoTip, PageActions, StatCard } from './pageKit'
import { useKept } from './places'
import { defaultSprint, formatDay } from './sprints'
import { eventIcon, NODE_STYLES, REF_COLOR_LABEL, REF_COLORS, REF_ICON_LABEL, REF_ICONS, refAppearance, refTypeName, typeIcon, typeOfEvent, typeOfRef } from './palette'
import { FollowUpSection } from './followUps'
import type { FollowUpApi } from './followUps'
import { PagesSection } from './loungePages'
import type { PagesApi } from './loungePages'
import { RefDetailsPanel } from './workRefPanel'
import type { RefPanelState } from './workRefPanel'
import { buildItemNetwork, daysText, refTreeOrder, journeyLanes, JourneyPanel, journeySummary, ItemNetworkPanel, REF_RELATION_LABEL, refRelation, reminderDraft } from './workNetwork'
import type { AgentEvent, AgentSession, AgentState, BoardConversation, BoardGroup, BoardItem, PhaseDuration, TimelineEntry, WorkAgent, WorkBoard, WorkFieldChange, WorkGroupID, WorkItemConversation, WorkItemDetail, SprintOverride, WorkItemPatch, WorkPhase, WorkRef, WorkRefInput, WorkRefRelation, WorkRefKind, WorkStep, WorkStepStatus, WorkUpdateSource } from './types'
import { StarButton } from './favorites'
import { button, buttonPrimary, buttonDangerSubtle, buttonSmall, card, cn, field as fieldControl, fieldSmall, modalControl, modalCopy, modalFoot, modalIcon, modalIconSafe, modalLabel, modalScrim, modalShell as baseModalShell, modalTitle, segmentItem, segmentItemActive, segmented } from './ui'

// Pano boşken gösterilen metin: madde bir sohbetten ya da "Madde ekle" ile eklenir (notlar okunmaz).
// Sunucunun İngilizce ad verdiği grup başlıkları burada Türkçeye çevrilir.
const GROUP_LABELS: Partial<Record<WorkGroupID, string>> = { development: 'Geliştirme · Kod incelemesi', testing: 'Test' }
const KANBAN_LABELS: Partial<Record<WorkGroupID, string>> = { ...GROUP_LABELS, blocked: 'Bloklu', uat: 'UAT', done: 'Canlıda' }
const UNKNOWN_HINT = "Bir sohbet bu maddeyi Jira'da okuyunca durumu dolar."
const EMPTY_BOARD = "Henüz madde yok. Bir sohbette 'HOT-123'ü AgentShell'e al' de ya da Madde ekle bağlantısını kullan."

// ---- Yardımcılar ----

// createTrailingThrottle sık gelen sinyalleri tek bir geç çağrıya toplar: ilk sinyal `ms` sonra fn'i çalıştırır, o arada gelenler aynı çağrıya katılır.
export function createTrailingThrottle(fn: () => void, ms: number) {
  let timer: ReturnType<typeof setTimeout> | undefined
  return {
    call() { if (timer === undefined) timer = setTimeout(() => { timer = undefined; fn() }, ms) },
    cancel() { if (timer !== undefined) clearTimeout(timer); timer = undefined },
  }
}

// workItemSuggestions tahtadaki maddeleri "Maddeye bağla" önerileri olarak düzleştirir (çocuklar üst kartın altında olduğu için yalnız kartlar).
export function workItemSuggestions(board: WorkBoard | null): { key: string; title: string }[] {
  return (board?.groups ?? []).flatMap(group => group.items.map(item => ({ key: item.key, title: item.title })))
}

// PHASE_LABELS fazların Türkçe adlarıdır.
export const PHASE_LABELS: Record<WorkPhase, string> = { unknown: 'Durum bilinmiyor', todo: 'Yapılacak', development: 'Geliştirme', review: 'Kod incelemesi', testing: 'Test', uat: 'UAT', live: 'Canlı' }
const SELECTABLE_PHASES: WorkPhase[] = ['todo', 'development', 'review', 'testing', 'uat', 'live']

// phaseMismatchText AgentShell fazı ile Jira fazı ikisi de biliniyorsa ve farklıysa "AgentShell: Geliştirme · Jira: Backlog" yazısıdır (Jira tarafında durum adı varsa o), yoksa boş.
export function phaseMismatchText(item: { agentshell_phase?: WorkPhase | ''; jira_phase?: WorkPhase; status?: string }): string {
  const own = item.agentshell_phase
  const jira = item.jira_phase
  if (!own || !jira || jira === 'unknown' || own === jira) return ''
  return `AgentShell: ${PHASE_LABELS[own]} · Jira: ${item.status || PHASE_LABELS[jira]}`
}

function PhaseMismatch({ item }: { item: { agentshell_phase?: WorkPhase | ''; jira_phase?: WorkPhase; status?: string } }) {
  const text = phaseMismatchText(item)
  return text ? <span className="w-fit max-w-full truncate rounded-full bg-amber-soft px-2 py-0.5 text-[11px] leading-4 font-semibold text-amber-text" data-testid="phase-mismatch" title={text}>{text}</span> : null
}

const WORK_PHASES: [WorkPhase, string][] = [['development', 'Geliştirme'], ['review', 'Kod incelemesi'], ['testing', 'Test'], ['uat', 'UAT'], ['live', 'Canlı']]

export interface PhaseSegment { phase: WorkPhase; label: string; state: 'done' | 'current' | 'todo'; seconds?: number }

// phaseBar beş aşamalı faz çubuğunu kurar: şu anki aşamadan öncekiler tamam, şu anki turuncu, sonrakiler boş. Canlıdaki madde tamamen tamamdır;
// Yapılacak ve Durum bilinmiyor aşamasındaki madde tamamen boştur (nötr). Süreler API'nin faz sürelerinden gelir.
export function phaseBar(phase: WorkPhase, durations: PhaseDuration[] = []): PhaseSegment[] {
  const current = WORK_PHASES.findIndex(([id]) => id === phase)
  return WORK_PHASES.map(([id, label], index) => {
    const seconds = durations.find(item => item.phase === id)?.seconds
    const state = phase === 'live' ? 'done' : index < current ? 'done' : index === current ? 'current' : 'todo'
    return { phase: id, label, state, ...(seconds ? { seconds } : {}) }
  })
}

const segmentTone = { done: 'bg-accent', current: 'bg-amber', todo: 'bg-line' }

// PhaseBar beş aşamalı çubuktur. labels açıkken (madde sayfası) her aşamanın altında adı ve geçirilen süre yazılır.
function PhaseBar({ phase, durations, labels = false }: { phase: WorkPhase; durations?: PhaseDuration[]; labels?: boolean }) {
  const segments = phaseBar(phase, durations)
  if (!labels) return <div data-testid="phase-bar" className="flex gap-[3px]">{segments.map(segment => <i key={segment.phase} data-testid={`phase-${segment.phase}`} data-state={segment.state} title={segment.label} className={cn('h-1.5 flex-1 rounded-[3px]', segmentTone[segment.state])} />)}</div>
  return <ol data-testid="phase-bar" aria-label="Aşamalar" className="m-0 grid list-none grid-cols-5 gap-1.5 p-0">{segments.map((segment, index) => <li key={segment.phase} className="flex min-w-0 flex-col gap-2">
    <i data-testid={`phase-${segment.phase}`} data-state={segment.state} className={cn('block h-1.5 rounded-[3px]', segmentTone[segment.state])} />
    <span className={cn('text-[13px] leading-[18px] [overflow-wrap:anywhere] text-muted max-[620px]:text-[12px]', segment.state === 'current' && 'font-bold text-strong')}><span aria-hidden="true" className="max-[620px]:hidden">{index + 1} · </span><span data-testid={`phase-label-${segment.phase}`}>{segment.label}{segment.seconds ? ` · ${shortDuration(segment.seconds * 1000, true)}` : ''}</span>{segment.state === 'current' && <span className="font-semibold text-amber-text max-[620px]:hidden"> — şu an</span>}</span>
  </li>)}</ol>
}

// StageLabel satırdaki çubuğun altındaki "Test 3/5" yazısıdır; Yapılacak ve Durum bilinmiyor aşamasında sıra numarası yoktur.
function StageLabel({ phase }: { phase: WorkPhase }) {
  const index = WORK_PHASES.findIndex(([id]) => id === phase)
  const label = index >= 0 ? WORK_PHASES[index][1] : phase === 'todo' ? 'Yapılacak' : 'Durum bilinmiyor'
  return <span className="flex justify-between gap-2 text-[12px] leading-4"><span className="font-bold text-strong">{label}</span>{index >= 0 && <span className="text-faint">{index + 1}/5</span>}</span>
}

const dotTone = (state: AgentState) => state === 'working' ? 'bg-accent' : state === 'needs_approval' || state === 'stale' ? 'bg-amber' : 'border border-line bg-inset'

const stateWord: Record<AgentState, string> = { working: 'çalışıyor', needs_approval: 'onay bekliyor', your_turn: 'boşta', stale: 'sessiz', dormant: 'uykuda', ended: 'bitti' }

// conversationSummary tahta satırındaki konuşma özetidir: "chat yok", "2 chat çalışıyor", "3 chat · 1 çalışıyor · 1 onay bekliyor · 1 uykuda".
export function conversationSummary(conversations: BoardConversation[]): string {
  if (!conversations.length) return 'sohbet yok'
  const counts = new Map<AgentState, number>()
  for (const item of conversations) counts.set(item.state, (counts.get(item.state) ?? 0) + 1)
  if (counts.size === 1) return `${conversations.length} sohbet ${stateWord[conversations[0].state]}`
  return `${conversations.length} sohbet · ${[...counts].map(([state, count]) => `${count} ${stateWord[state]}`).join(' · ')}`
}

// ---- Tahta ----

const keyChip = 'shrink-0 rounded bg-blue-soft px-2 py-0.5 text-[12px] leading-[18px] font-bold text-[color-mix(in_srgb,var(--blue-text)_65%,var(--text-strong))]'
const countPill = 'rounded-full bg-chip px-2 text-[12px] leading-[18px] font-bold text-secondary'
const groupTitle = 'm-0 text-[13px] leading-[18px] font-bold tracking-[.04em] text-secondary uppercase'
const groupDot: Record<WorkGroupID, string> = { blocked: 'bg-red', development: 'bg-blue', testing: 'bg-amber', uat: 'bg-purple', unknown: 'bg-faint', todo: 'bg-faint', done: 'bg-accent' }

function ChatPill({ conversations, compact = false, className }: { conversations: BoardConversation[]; compact?: boolean; className?: string }) {
  const tone = conversations.some(item => item.state === 'working') ? 'bg-green-soft text-green-strong'
    : conversations.some(item => item.state === 'needs_approval' || item.state === 'stale') ? 'bg-amber-soft text-amber-text'
    : 'bg-chip text-secondary'
  // Kart görünümünde dar sütuna "chat" sözcüğü sığmaz: tek durumda yalnız durum, karışıkta yalnız sayı yazılır; tam özet title'da kalır.
  const summary = conversationSummary(conversations)
  const states = new Set(conversations.map(item => item.state))
  const text = !compact || !conversations.length ? summary : states.size > 1 ? `${conversations.length} sohbet` : conversations.length > 1 ? `${conversations.length} ${stateWord[conversations[0].state]}` : stateWord[conversations[0].state]
  return <span title={compact ? summary : undefined} className={cn('inline-flex min-h-7 items-center gap-1.5 rounded-full px-2.5 text-[12px] leading-4 font-semibold', tone, className)}>
    {conversations.length
      ? <span className="flex items-center gap-1">{conversations.map(conversation => <span key={conversation.id} data-testid={`work-dot-${conversation.id}`} title={`${conversation.title} · ${stateWord[conversation.state]}`} className={cn('inline-block size-[7px] rounded-full', dotTone(conversation.state))} />)}</span>
      : <span className="inline-block size-[7px] rounded-full bg-faint" />}
    <span className="inline-block first-letter:uppercase">{text}</span>
  </span>
}

// BlockedNote kırmızı blokaj kutusudur: neden kalın, kim blokluyor altında. inline (liste satırı) kutusuzdur ve aynı satırda akar: satırın kendisi zaten kırmızıdır.
function BlockedNote({ item, inline = false }: { item: BoardItem; inline?: boolean }) {
  if (!item.blocked) return null
  if (inline) return <span className="flex items-start gap-1.5 text-[13px] leading-[19px]"><OctagonAlert className="mt-0.5 size-4 shrink-0 text-red-text" aria-hidden="true" />
    <span className="min-w-0 [overflow-wrap:anywhere]" data-testid="work-blocked"><strong className="font-bold text-red-text">{item.blocked_reason || 'Bloklu'}</strong>{item.blocked_by && <span className="text-muted" data-testid="work-blocked-by"> · Kim blokluyor: {item.blocked_by}</span>}</span>
  </span>
  return <span className="mt-0.5 flex items-start gap-2 rounded-lg bg-red-soft px-3 py-2 text-[13px] leading-[19px]"><OctagonAlert className="mt-0.5 size-4 shrink-0 text-red-text" aria-hidden="true" />
    <span className="min-w-0 [overflow-wrap:anywhere]" data-testid="work-blocked"><strong className="line-clamp-2 font-bold text-red-text" title={item.blocked_reason}>{item.blocked_reason || 'Bloklu'}</strong>{item.blocked_by && <span className="line-clamp-2 text-[12px] leading-[18px] text-muted" title={item.blocked_by} data-testid="work-blocked-by">Kim blokluyor: {item.blocked_by}</span>}</span>
  </span>
}

function Milestone({ item, now }: { item: BoardItem; now: Date }) {
  if (!item.last_milestone) return null
  return <span className="flex items-start gap-1.5 text-[12px] leading-[18px] text-faint" data-testid="work-milestone"><Clock className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" /><span className="min-w-0 truncate">son: {item.last_milestone.summary} · {agoText(item.last_milestone.at, now)}</span></span>
}

const rowBase = 'flex w-full cursor-pointer flex-wrap items-center gap-x-6 gap-y-3 border-0 border-t border-line-soft bg-transparent px-5 py-3 text-left text-inherit first:border-t-0 hover:bg-hover focus-within:bg-hover'
const titleButton = 'min-w-0 cursor-pointer truncate border-0 bg-transparent p-0 text-left text-inherit focus-visible:outline-2 focus-visible:outline-blue'

// RowActions kartın iç eylemleridir: eşlenmemiş durum çipi Ayarlar'ın eşleme bölümüne, "Jira'yı oku" Jira'sı hiç okunmamış maddenin okunmasını ister.
export interface RowActions { onMapStatus?: () => void; onReadJira?: (item: BoardItem) => void }

// UNREAD_REASON Jira durumu hiç öğrenilmemiş (faz bilinmiyor) kartın nedenidir.
export const UNREAD_REASON = 'Bu madde için Jira hiç okunmadı'

// itemDatesText madde başlığındaki sıkı tarih satırıdır: "Başladı 03.12 · Canlıya çıktı 08.12 · Bloklu toplam 3 g (2 kez)". Olmayan tarih yazılmaz.
// Canlıya çıkış (prod) ile Jira Done ayrı tarihlerdir; hiçbiri diğerinin yerine yazılmaz.
export function itemDatesText(detail: Pick<WorkItemDetail, 'started_at' | 'live_at' | 'done_at' | 'blocked_periods' | 'blocked_total_days'>, now: Date = new Date()): string {
  const count = detail.blocked_periods?.length ?? 0
  return [
    ...DATE_FIELDS.map(field => detail[field.id] && `${field.label} ${formatDay(detail[field.id]!, now)}`),
    count > 0 && `Bloklu toplam ${daysText(detail.blocked_total_days ?? 0)} (${count} kez)`,
  ].filter(Boolean).join(' · ')
}

// localDay bir ISO anını yerel YYYY-MM-DD gününe çevirir (tarih girdisinin değeri).
const localDay = (iso?: string) => {
  if (!iso) return ''
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? '' : `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const DATE_FIELDS = [
  { id: 'started_at', label: 'Başladı', explicit: 'started_explicit' },
  { id: 'live_at', label: 'Canlıya çıktı', explicit: 'live_explicit' },
  { id: 'done_at', label: 'Jira Done', explicit: 'done_explicit' },
] as const

// ItemDatesBlock madde başlığındaki tarih bloğudur: sıkı satır ve küçük bir satır içi düzenleyici (Başladı, Canlıya çıktı, Jira Done için birer tarih girdisi ve "Temizle").
// Girdiyi değiştirmek açık değer yazar (kayıt işlemiyle, çizelgeye satır düşer); Temizle açık değeri kaldırır ve türetilene döner.
function ItemDatesBlock({ detail, save, now }: { detail: WorkItemDetail; save: SaveFn; now: Date }) {
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState('')
  const write = (patch: WorkItemPatch) => { setError(''); void save(patch).catch((reason: unknown) => setError(reason instanceof Error ? reason.message : 'Kaydedilemedi')) }
  const explicitNote = DATE_FIELDS.filter(field => detail[field.explicit]).map(field => `${field.label} elle yazıldı`).join(' · ')
  return <span className="inline-flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1" data-testid="work-item-dates-block">
    <span data-testid="work-item-dates" title={explicitNote || 'Geçişlerden ve güncellemelerden türetildi'}>{itemDatesText(detail, now)}</span>
    <button type="button" className="h-6 cursor-pointer border-0 bg-transparent px-1.5 text-[12px] font-semibold text-blue-text hover:underline" aria-expanded={editing} data-testid="work-item-dates-edit" onClick={() => setEditing(open => !open)}>{editing ? 'Kapat' : 'Tarihleri düzenle'}</button>
    {editing && <span className="flex w-full flex-wrap items-end gap-3 rounded-lg border border-line bg-surface p-2.5" data-testid="work-item-dates-editor">
      {DATE_FIELDS.map(field => <label key={field.id} className="flex flex-col gap-1 text-[12px] font-semibold text-secondary">{field.label}{detail[field.explicit] && <em className="font-normal text-muted not-italic">elle yazıldı</em>}
        <span className="flex items-center gap-1">
          <input type="date" className={cn(fieldControl, fieldSmall, 'w-40 font-normal')} value={localDay(detail[field.id])} data-testid={`date-input-${field.id}`} onChange={event => { if (event.target.value) write({ [field.id]: event.target.value }) }} />
          <button type="button" className={cn(button, buttonSmall)} disabled={!detail[field.explicit]} title="Elle yazılan değeri kaldır; tarih geçişlerden türetilene döner" data-testid={`date-clear-${field.id}`} onClick={() => write({ [field.id]: '' })}>Temizle</button>
        </span>
      </label>)}
      {error && <span className="text-[12px] text-red-text" role="alert" data-testid="work-item-dates-error">{error}</span>}
    </span>}
  </span>
}

// requestJiraRead "Jira'yı oku" düğmesinin işidir: web'den çalışan ve boşta (sırada sende, bitti, uykuda) bir konuşma varsa isteği sohbet çalıştırıcısıyla gönderir
// (send); yoksa ya da gönderilemezse metni panoya kopyalar (copy) ve kullanıcıya konuşmaya yapıştırmasını söyler. Dönen metin bildirimdir.
export async function requestJiraRead(item: Pick<BoardItem, 'key' | 'conversations'>, send: (id: string, text: string) => Promise<unknown>, copy: (text: string) => Promise<unknown>): Promise<string> {
  const text = `${item.key}'i jira_get_issue ile oku ve AgentShell'e statüsünü yaz`
  const target = item.conversations.find(conversation => conversation.web_run && ['your_turn', 'ended', 'dormant'].includes(conversation.state))
  if (target) {
    try { await send(target.id, text); return `İstek "${target.title.trim() || target.short_id}" sohbetine gönderildi` } catch { /* meşgul ya da gönderilemedi: panoya düşer */ }
  }
  try { await copy(text) } catch { return 'Pano kullanılamadı: isteği elle yaz' }
  return "İstek panoya kopyalandı; Jira'yı okuyacak konuşmaya yapıştır"
}

// CardNotes kart ve satırın faz çipi, eşlenmemiş durum çipi ve "Jira'yı oku" satırıdır; düğmeler kartın tıklamasını (maddeyi aç) tetiklemez.
function CardNotes({ item, actions }: { item: BoardItem; actions?: RowActions }) {
  const stop = (handler?: () => void) => (event: { stopPropagation: () => void }) => { event.stopPropagation(); handler?.() }
  // Tarihi yazan ya da kutusu görünen olay bir de sprint çipi olarak yinelenmez.
  const repeated: Record<string, boolean> = { live: !!item.live_at, done: !!item.done_at, blocked: item.blocked }
  return <span className="flex min-w-0 flex-wrap items-center gap-1.5 empty:hidden">
    <PhaseMismatch item={item} />
    {!!item.steps_total && !!item.step_index && <span className={cn(chipButton, 'bg-orange-soft text-orange-text')} data-testid="step-chip" title={item.step_title}>Adım {item.step_index}/{item.steps_total} · {item.step_title}</span>}
    {item.live_at && <span className={cn(chipButton, 'bg-indigo-soft text-indigo-text')} data-testid="card-live">Canlıya çıktı {formatDay(item.live_at)}</span>}
    {item.done_at && <span className={cn(chipButton, 'bg-green-soft text-green-strong')} data-testid="card-done">Jira Done {formatDay(item.done_at)}</span>}
    {(item.sprint_events ?? []).filter(event => !repeated[event]).map(event => <span key={event} className={cn(chipButton, SPRINT_CHIPS[event].tone)} data-testid={`sprint-chip-${event}`}>{SPRINT_CHIPS[event].text}</span>)}
    {item.status_unmapped && (actions?.onMapStatus
      ? <button type="button" className={cn(chipButton, 'bg-amber-soft text-amber-text')} data-testid="status-unmapped" title="Ayarlar'da bu durum adını bir faza eşle" onClick={stop(actions.onMapStatus)}>Bilinmeyen statü: {item.status} · eşle</button>
      : <span className={cn(chipButton, 'bg-amber-soft text-amber-text')} data-testid="status-unmapped">Bilinmeyen statü: {item.status}</span>)}
    {item.phase === 'unknown' && <span className="flex flex-wrap items-center gap-2 text-[12px] leading-[18px]" data-testid="work-unread">
      <span className="font-semibold text-amber-text" data-testid="work-unread-reason">{UNREAD_REASON}</span>
      {actions?.onReadJira && <button type="button" className={cn(button, buttonSmall)} data-testid={`work-read-jira-${item.key}`} onClick={stop(() => actions.onReadJira?.(item))}>Jira'yı oku</button>}
    </span>}
  </span>
}
const chipButton = 'inline-flex w-fit max-w-full items-center truncate rounded-full border-0 px-2 py-0.5 text-[11px] leading-4 font-semibold'

// BoardRow liste görünümünün satırıdır: anahtar, başlık, durum özeti, blokaj ya da son olay; sağda aşama çubuğu ve chat özeti.
// Satırın tamamı tıklanır (madde sayfasını açar); klavye için başlık gerçek bir düğmedir, içindeki eylem düğmeleri ayrıdır.
function BoardRow({ item, onOpen, now, actions }: { item: BoardItem; onOpen: (key: string) => void; now: Date; actions?: RowActions }) {
  return <div role="group" aria-label={`${item.key} ${item.title}`} data-testid={`work-row-${item.key}`} className={cn(rowBase, item.blocked && 'bg-red-soft/40 hover:bg-red-soft/70')} onClick={() => onOpen(item.key)}>
    <span className="flex min-w-[min(100%,300px)] flex-[999_1_480px] flex-col gap-1.5">
      <span className="flex min-w-0 items-baseline gap-2.5"><span className={keyChip}>{item.key}</span><button type="button" className={cn(titleButton, 'text-[15px] leading-[22px] font-semibold text-strong')}>{item.title}</button><StarButton kind="item" id={item.key} title={item.title || item.key} className="size-6 self-center" quiet="text-faint" /></span>
      {item.status_note && <span className="line-clamp-2 text-[13px] leading-[19px] text-muted" data-testid="work-status-note" title={item.status_note}>{item.status_note}</span>}
      <BlockedNote item={item} inline />
      {!item.blocked && item.waiting_reason && <span className="text-[12px] leading-[18px] font-semibold text-amber-text" data-testid="work-waiting">{item.waiting_reason}</span>}
      <CardNotes item={item} actions={actions} />
      {!item.blocked && <Milestone item={item} now={now} />}
    </span>
    <span className="ml-auto flex flex-wrap items-center justify-end gap-x-5 gap-y-3 max-[620px]:ml-0 max-[620px]:w-full max-[620px]:justify-start">
      <span className="flex w-[190px] flex-col gap-1.5 max-[620px]:w-full"><PhaseBar phase={item.phase} /><StageLabel phase={item.phase} /></span>
      <span className="flex w-[170px] max-[620px]:w-auto"><ChatPill conversations={item.conversations} className="max-w-full" /></span>
      <ChevronRight className="size-[18px] shrink-0 text-faint max-[620px]:ml-auto" aria-hidden="true" />
    </span>
  </div>
}

// BoardCard kart görünümündeki bir sütunun kartıdır; aynı veriyi dikey düzende gösterir.
function BoardCard({ item, onOpen, now, actions }: { item: BoardItem; onOpen: (key: string) => void; now: Date; actions?: RowActions }) {
  return <div role="group" aria-label={`${item.key} ${item.title}`} data-testid={`work-row-${item.key}`} className={cn('flex w-full shrink-0 cursor-pointer flex-col gap-2 rounded-[10px] border bg-surface p-3 text-left text-inherit shadow-card hover:border-line-strong focus-within:border-line-strong', item.blocked ? 'border-red-border' : 'border-line')} onClick={() => onOpen(item.key)}>
    <span className="flex flex-wrap items-center justify-between gap-2"><span className="flex items-center gap-1"><span className={keyChip}>{item.key}</span><StarButton kind="item" id={item.key} title={item.title || item.key} className="size-6" quiet="text-faint" /></span><ChatPill conversations={item.conversations} compact className="min-h-6" /></span>
    <button type="button" className={cn(titleButton, 'line-clamp-2 w-full whitespace-normal text-[14px] leading-5 font-bold text-strong')} title={item.title}>{item.title}</button>
    {item.status_note && <span className="line-clamp-2 text-[13px] leading-[19px] text-muted" data-testid="work-status-note" title={item.status_note}>{item.status_note}</span>}
    <BlockedNote item={item} />
    {!item.blocked && item.waiting_reason && <span className="text-[12px] leading-[18px] font-semibold text-amber-text" data-testid="work-waiting">{item.waiting_reason}</span>}
    <span className="flex flex-col gap-1.5 border-t border-line-soft pt-2.5"><PhaseBar phase={item.phase} /><StageLabel phase={item.phase} /><CardNotes item={item} actions={actions} /></span>
    {!item.blocked && <Milestone item={item} now={now} />}
  </div>
}

function UnlinkedRow({ agent, onLink, onOpenChat, now }: { agent: WorkAgent; onLink: (agent: WorkAgent) => void; onOpenChat?: (agent: WorkAgent) => void; now: Date }) {
  const repo = latestRepo(agent)
  const title = agent.title.trim() || `${agent.short_id}`
  return <div data-testid={`work-unlinked-${agent.id}`} className="flex flex-wrap items-center gap-x-6 gap-y-2 border-t border-line-soft px-5 py-3 first:border-t-0">
    <span className="min-w-[min(100%,260px)] flex-[999_1_360px] truncate text-[14px]">{onOpenChat ? <button type="button" data-testid={`chat-open-${agent.id}`} className="cursor-pointer border-0 bg-transparent p-0 text-left text-[14px] font-semibold text-strong hover:underline" onClick={() => onOpenChat(agent)}>{title}</button> : <strong className="font-semibold text-strong">{title}</strong>} <span className="text-[13px] text-muted">· {clientLabel(agent.client)} · <span className="font-mono">{agent.short_id}</span>{folderOf(agent) && <> · {folderOf(agent)}</>}{repo?.branch && <> / {repo.branch}</>}</span></span>
    <span className="ml-auto flex flex-wrap items-center justify-end gap-3">
      <span className="flex items-center gap-1.5 text-[12px]"><span className={cn('inline-block size-[9px] rounded-full', dotTone(agent.effective_state))} /><span className={stateTone(agent.effective_state)}>{stateText(agent, now)}</span></span>
      <button type="button" data-testid={`link-work-item-${agent.id}`} className={cn(button, buttonSmall)} onClick={() => onLink(agent)}><Link2 />maddeye bağla</button>
    </span>
  </div>
}

function UnlinkedSection({ agents, onLink, onOpenChat, now }: { agents: WorkAgent[]; onLink: (agent: WorkAgent) => void; onOpenChat?: (agent: WorkAgent) => void; now: Date }) {
  return <section data-testid="work-group-unlinked" className="flex flex-col gap-2">
    <div className="flex items-center gap-2.5 px-1"><span className="size-2.5 rounded-full bg-faint" /><h2 className={groupTitle}>Maddesiz sohbetler</h2><span className={countPill} data-testid="work-count-unlinked">{agents.length}</span></div>
    <div className={cn(card, 'overflow-hidden')}>{agents.map(agent => <UnlinkedRow key={agent.id} agent={agent} onLink={onLink} onOpenChat={onOpenChat} now={now} />)}</div>
  </section>
}

// boardStats özet satırının ve kartlarının sayılarını tahtadan çıkarır; sayılar tahtanın kapsamındakilerdir (sprint), seçili süzgeçten etkilenmez.
// "Senden bekleyen" kapsamdaki bekleme nedeni olan kartların sayısıdır (süzgeçle birebir aynı tanım).
function boardStats(board: WorkBoard) {
  const items = board.groups.flatMap(group => group.items)
  const states = [...items.flatMap(item => item.conversations.map(conversation => conversation.state)), ...board.unlinked.map(agent => agent.effective_state)]
  return { total: items.length, blocked: items.filter(item => item.blocked).length, working: states.filter(state => state === 'working').length, quiet: states.filter(state => state === 'stale').length, waiting: items.filter(item => !!item.waiting_reason).length }
}

// Özet sayılarının süzgeç olarak çalışması: bir seferde biri seçili; seçim URL'deki ?f= ile saklanır.
export type BoardFilter = 'blocked' | 'working' | 'quiet' | 'waiting'
export const BOARD_FILTERS: BoardFilter[] = ['blocked', 'working', 'quiet', 'waiting']
export const readBoardFilter = (): BoardFilter | null => {
  try { const value = new URLSearchParams(window.location.search).get('f'); return BOARD_FILTERS.find(id => id === value) ?? null } catch { return null }
}
// Tahta sorgusu: süzgeç (f), sprint, faz sekmesi (tab), görünüm (view) ve arama (q) adres çubuğunda durur ve sessionStorage'a yedeklenir. Bir maddeyi açıp
// geri dönünce (Work items bağlantısı ya da tarayıcı geri) süzgeç korunur: sorgu olmadan açılan tahta yedeği adrese geri yazar (replaceState).
// Varsayılan değerler yazılmaz (sprint=current, tab=all, view=cards); q gibi tahtanın bilmediği ama yedeklenen parametreler olduğu gibi taşınır.
export const BOARD_QUERY_KEY = 'agentshell.work.board-query'
const BOARD_QUERY_PARAMS = ['f', 'sprint', 'tab', 'view', 'q']
const SPRINT_PARAM = /^(current|all|\d{4}-\d{2})$/

// savedBoardQuery yedeklenen sorgunun "?f=blocked" biçimidir; yoksa boş metin.
export function savedBoardQuery(): string {
  try {
    const params = new URLSearchParams(window.sessionStorage.getItem(BOARD_QUERY_KEY) ?? '')
    const kept = new URLSearchParams()
    BOARD_QUERY_PARAMS.forEach(name => {
      const value = params.get(name)
      const valid = name === 'f' ? BOARD_FILTERS.some(id => id === value) : name === 'view' ? isWorkView(value) : name === 'sprint' ? !!value && SPRINT_PARAM.test(value) : !!value
      if (value && valid) kept.set(name, value)
    })
    const text = kept.toString()
    return text ? `?${text}` : ''
  } catch { return '' }
}
// restoreBoardQuery sorgusuz açılan tahtada yedeği adrese yazar (geçmiş kaydı eklemeden).
export function restoreBoardQuery() {
  try {
    const saved = savedBoardQuery()
    if (!saved || window.location.search) return
    window.history.replaceState(window.history.state, '', `${window.location.pathname}${saved}${window.location.hash}`)
  } catch { /* adres çubuğu yazılamıyorsa yedek kullanılmaz */ }
}
export function readBoardQuery(): { filter: BoardFilter | null; tab?: string; view?: WorkView; sprint?: string } {
  try {
    const params = new URLSearchParams(window.location.search)
    const view = params.get('view')
    const sprint = params.get('sprint')
    return { filter: readBoardFilter(), tab: params.get('tab') || undefined, view: isWorkView(view) ? view : undefined, sprint: sprint && SPRINT_PARAM.test(sprint) ? sprint : undefined }
  } catch { return { filter: null } }
}
// writeBoardQuery tahtanın durumunu adrese (replaceState: geçmişe kayıt eklemez, mevcut kayıt sorguyu taşır) ve sessionStorage'a yazar.
function writeBoardQuery(state: { filter: BoardFilter | null; sprint?: string; tab: string; view: WorkView }) {
  try {
    const url = new URL(window.location.href)
    const values: Record<string, string | undefined> = { f: state.filter ?? undefined, sprint: state.sprint && state.sprint !== 'current' ? state.sprint : undefined, tab: state.tab !== 'all' ? state.tab : undefined, view: state.view === 'list' || state.view !== readWorkView() ? state.view : undefined }
    BOARD_QUERY_PARAMS.forEach(name => { if (name === 'q') return; const value = values[name]; if (value) url.searchParams.set(name, value); else url.searchParams.delete(name) })
    window.history.replaceState(window.history.state, '', `${url.pathname}${url.search}${url.hash}`)
    const stored = new URLSearchParams()
    BOARD_QUERY_PARAMS.forEach(name => { const value = url.searchParams.get(name); if (value) stored.set(name, value) })
    if (stored.toString()) window.sessionStorage.setItem(BOARD_QUERY_KEY, stored.toString()); else window.sessionStorage.removeItem(BOARD_QUERY_KEY)
  } catch { /* adres çubuğu ya da depolama yazılamıyorsa süzgeç yalnız bellekte kalır */ }
}

// itemMatches bir kartın süzgece uyup uymadığıdır: bloklu, çalışan chat'i olan, sessiz (stale) chat'i olan ya da bekleme nedeni olan.
export function itemMatches(item: BoardItem, filter: BoardFilter): boolean {
  switch (filter) {
    case 'blocked': return item.blocked
    case 'working': return item.conversations.some(conversation => conversation.state === 'working')
    case 'quiet': return item.conversations.some(conversation => conversation.state === 'stale')
    case 'waiting': return !!item.waiting_reason
  }
}

// filterBoard tahtayı süzgece göre daraltır: kartlar itemMatches ile, maddesiz konuşmalar durumlarıyla (bloklu ve bekleyen süzgeçlerinde hiçbiri) süzülür.
function filterBoard(board: WorkBoard, filter: BoardFilter): WorkBoard {
  const state = filter === 'working' ? 'working' : filter === 'quiet' ? 'stale' : null
  return { ...board, groups: board.groups.map(group => ({ ...group, items: group.items.filter(item => itemMatches(item, filter)) })), unlinked: state ? board.unlinked.filter(agent => agent.effective_state === state) : [] }
}

type WorkView = 'day' | 'who' | 'list' | 'cards'
const isWorkView = (value: string | null): value is WorkView => value === 'day' || value === 'who' || value === 'list' || value === 'cards'

// Görünüm tercihi tarayıcıda saklanır; kayıt yoksa (ilk ziyaret) Takvim açılır. Anahtarın sonundaki 2: Takvim gelmeden saklanan tercih onu gizlemesin.
export const WORK_VIEW_KEY = 'agentshell.work.view2'
export function readWorkView(): WorkView {
  try { const saved = window.localStorage.getItem(WORK_VIEW_KEY); return isWorkView(saved) ? saved : 'day' } catch { return 'day' }
}
// Sprint seçimi (current, 2026-12 ya da all) tarayıcıda saklanır; kayıt yoksa Bu sprint.
export const WORK_SPRINT_KEY = 'agentshell.work.sprint'
export function readWorkSprint(): string {
  try { const value = window.localStorage.getItem(WORK_SPRINT_KEY); return value && (value === 'current' || value === 'all' || /^\d{4}-\d{2}$/.test(value)) ? value : 'current' } catch { return 'current' }
}
export function writeWorkSprint(ref: string) {
  try { window.localStorage.setItem(WORK_SPRINT_KEY, ref) } catch { /* depolama kapalı olabilir */ }
}

function writeWorkView(view: WorkView) {
  try { window.localStorage.setItem(WORK_VIEW_KEY, view) } catch { /* depolama kapalı olabilir */ }
}

const SPRINT_CHIPS: Record<'started' | 'live' | 'done' | 'blocked', { text: string; tone: string }> = {
  started: { text: 'bu sprintte başladı', tone: 'bg-blue-soft text-blue-text' },
  live: { text: 'bu sprintte canlıya çıktı', tone: 'bg-indigo-soft text-indigo-text' },
  done: { text: 'bu sprintte Jira Done oldu', tone: 'bg-green-soft text-green-strong' },
  blocked: { text: 'bu sprintte bloklandı', tone: 'bg-red-soft text-red-text' },
}

// SprintSelector "Bu sprint · önceki aylar · Tümü" seçicisidir; sprintler sunucunun verdiği listeden gelir (bugünün ayı ve önceki üç ay), seçim saklanır.
function SprintSelector({ board, sprint, onSprint }: { board: WorkBoard; sprint: string; onSprint: (ref: string) => void }) {
  const previous = [...(board.sprints ?? []).filter(item => !item.current)].reverse()
  const current = (board.sprints ?? []).find(item => item.current)
  const options: { ref: string; label: string; title?: string }[] = [{ ref: 'current', label: 'Bu sprint', title: current?.name }, ...previous.map(item => ({ ref: item.id, label: item.name })), { ref: 'all', label: 'Tümü' }]
  return <div className="flex flex-wrap items-center gap-3" data-testid="work-sprint">
    <span className="text-[12px] font-semibold text-muted">Sprint</span>
    <div role="group" aria-label="Sprint" className={cn(segmented, 'flex-wrap')}>
      {options.map(option => <button key={option.ref} type="button" title={option.title} data-testid={`work-sprint-${option.ref}`} aria-pressed={sprint === option.ref} className={cn(segmentItem, sprint === option.ref && segmentItemActive)} onClick={() => onSprint(option.ref)}>{option.label}</button>)}
    </div>
    {board.sprint && <span className="text-[12px] text-muted" data-testid="work-sprint-range">{board.sprint.name} · {formatDay(`${board.sprint.start}T12:00:00`)} – {formatDay(`${board.sprint.end}T12:00:00`)}</span>}
  </div>
}

// filterChip özet satırındaki süzgeç çipinin sınıfıdır: seçili çip koyu, seçilmemiş çip çerçeveli; sayısı 0 olan çip soluk ve tıklanmaz.
const filterChip = (pressed: boolean) => cn('inline-flex h-8 cursor-pointer items-center gap-1 rounded-full border px-3 text-[13px] leading-5 disabled:cursor-not-allowed disabled:opacity-50', pressed ? 'border-strong bg-strong text-surface [&_strong]:!text-surface' : 'border-line bg-surface text-secondary hover:border-line-strong')

// WorkBoardPage maddeleri gruplara bölerek listeler ya da sütunlu kartlar olarak gösterir; Tamamlananlar varsayılan kapalıdır. Boş gruplar gösterilmez.
export function WorkBoardPage({ board, onOpen, onLink, onCreate, onNewChat, onOpenChat, onMapStatus, onReadJira, sprint = 'all', onSprint, day, who, now = new Date() }: { board: WorkBoard | null; day?: (blocked: number, showBlocked: () => void) => ReactNode; who?: ReactNode; onOpen: (key: string) => void; onLink: (agent: WorkAgent) => void; onCreate?: () => void; onNewChat?: () => void; onOpenChat?: (agent: WorkAgent) => void; onMapStatus?: () => void; onReadJira?: (item: BoardItem) => Promise<string>; sprint?: string; onSprint?: (ref: string) => void; now?: Date }) {
  const [notice, setNotice] = useState('')
  const readJira = onReadJira ? (item: BoardItem) => { void onReadJira(item).then(setNotice).catch((reason: unknown) => setNotice(reason instanceof Error ? reason.message : "Jira'yı oku isteği gönderilemedi")); window.setTimeout(() => setNotice(''), 4500) } : undefined
  const actions: RowActions = { onMapStatus, onReadJira: readJira }
  const [doneOpen, setDoneOpen] = useKept('done-open', false)
  // Sorgusuz açılan tahta yedeği (maddeden dönüş) adrese geri yazar; başlangıç durumu adresten okunur.
  const [initial] = useState(() => { restoreBoardQuery(); return readBoardQuery() })
  // Süzgeçli ya da sekmeli adres kartlar içindir; takvim süzülmez.
  const [saved, setViewState] = useState<WorkView>(() => initial.view ?? (initial.filter || initial.tab ? 'cards' : readWorkView()))
  const view = (saved === 'day' && !day) || (saved === 'who' && !who) ? 'cards' : saved
  const setView = (next: WorkView) => { setViewState(next); writeWorkView(next) }
  const [tab, setTab] = useState(initial.tab ?? 'all')
  const [filter, setFilterState] = useState<BoardFilter | null>(initial.filter)
  const setFilter = (next: BoardFilter | null) => setFilterState(next)
  // "madde" çipi ve "Filtreyi kaldır": süzgeç ve faz sekmesi sıfırlanır; adres ve yedek de aynı yazımla temizlenir.
  const clearFilter = () => { setFilterState(null); setTab('all') }
  const querySprint = onSprint ? sprint : undefined
  useEffect(() => { if (onSprint && initial.sprint && initial.sprint !== sprint) onSprint(initial.sprint) }, []) // yalnız açılışta: adresteki sprint saklı seçimin önüne geçer
  useEffect(() => { writeBoardQuery({ filter, sprint: querySprint, tab, view }) }, [filter, querySprint, tab, view])
  if (!board) return <section className={cn(card, 'p-6 text-center text-[13px] text-muted')} data-testid="work-board">Yükleniyor…</section>
  const stats = boardStats(board)
  const scopeEmpty = !board.groups.some(group => group.items.length) && !board.unlinked.length
  // Süzgeç seçiliyse tahta daraltılır; sayılar (stats) ve kapsam boşluğu (scopeEmpty) süzülmemiş tahtadan gelir.
  const visible = filter ? filterBoard(board, filter) : board
  const groups = visible.groups.filter(group => group.items.length).map(group => ({ ...group, label: GROUP_LABELS[group.id] ?? group.label }))
  const empty = !groups.length && !visible.unlinked.length
  const filterEmpty = !!filter && empty && !scopeEmpty
  const sprintFiltered = !!onSprint && sprint !== 'all'
  // Süzgeç hiç madde bırakmadıysa (maddesiz sohbetler görünse bile) boş durum yine söylenir.
  const showEmpty = scopeEmpty || (sprintFiltered && !filter && !groups.length)
  const tabs: { id: string; label: string; count: number }[] = [{ id: 'all', label: 'Tümü', count: stats.total }, ...groups.map(group => ({ id: group.id, label: group.label, count: group.items.length })), ...(visible.unlinked.length ? [{ id: 'unlinked', label: 'Maddesiz sohbetler', count: visible.unlinked.length }] : [])]
  const activeTab = tabs.some(item => item.id === tab) ? tab : 'all'
  const shown = view === 'list' && activeTab !== 'all' ? groups.filter(group => group.id === activeTab) : groups
  const showUnlinked = visible.unlinked.length > 0 && (view === 'cards' || activeTab === 'all' || activeTab === 'unlinked')
  const active = shown.filter(group => group.id !== 'done')
  const done = shown.find(group => group.id === 'done')
  const doneShown = doneOpen || (view === 'list' && activeTab === 'done')
  const doneToggle = (done: BoardGroup) => <button type="button" data-testid="work-done-toggle" aria-expanded={doneShown} className="flex cursor-pointer items-center gap-2.5 border-0 bg-transparent p-0 text-left" onClick={() => setDoneOpen(!doneOpen)}>
    <ChevronRight className={cn('size-4 text-muted transition-transform', doneShown && 'rotate-90')} aria-hidden="true" /><span className={groupTitle}>{done.label}</span><span className={countPill} data-testid="work-count-done">{done.items.length}</span>
  </button>
  // Kart görünümü tasarımdaki beş eşit sütundur: Bloklu, Geliştirme · Kod incelemesi, Test, UAT · Canlıda ve Canlıda (biten maddeler). Tasarımda olmayan
  // "Durum bilinmiyor" ve "Yapılacak" sütunlara girmez: sütunların altında kendi satır listelerinde görünür.
  const columnIDs: WorkGroupID[] = ['blocked', 'development', 'testing', 'uat', 'done']
  const kanbanColumns = columnIDs.map(id => { const group = groups.find(item => item.id === id); return { id, label: KANBAN_LABELS[id] ?? group?.label ?? id, items: group?.items ?? [] } })
  const sideGroups = groups.filter(group => !columnIDs.includes(group.id))
  const pageActions = <PageActions>
    <div role="group" aria-label="Görünüm" className={cn(segmented, 'max-[620px]:[&_svg]:hidden')}>
      {day && <button type="button" data-testid="work-view-day" aria-pressed={view === 'day'} className={cn(segmentItem, view === 'day' && segmentItemActive)} onClick={() => { clearFilter(); setView('day') }}><CalendarClock className="size-4" aria-hidden="true" />Takvim</button>}
      {who && <button type="button" data-testid="work-view-who" aria-pressed={view === 'who'} className={cn(segmentItem, view === 'who' && segmentItemActive)} onClick={() => { clearFilter(); setView('who') }}><Users className="size-4" aria-hidden="true" />Kimde</button>}
      <button type="button" data-testid="work-view-list" aria-pressed={view === 'list'} className={cn(segmentItem, view === 'list' && segmentItemActive)} onClick={() => setView('list')}><List className="size-4" aria-hidden="true" />Liste</button>
      <button type="button" data-testid="work-view-cards" aria-pressed={view === 'cards'} className={cn(segmentItem, view === 'cards' && segmentItemActive)} onClick={() => setView('cards')}><Columns3 className="size-4" aria-hidden="true" />Kart</button>
    </div>
    {onCreate && <button type="button" className={button} data-testid="work-create-open" onClick={onCreate}><Plus /> Madde ekle</button>}
    {onNewChat && <button type="button" className={cn(button, buttonPrimary)} data-testid="work-new-chat" onClick={onNewChat}><MessageSquarePlus /> Yeni sohbet</button>}
  </PageActions>
  if (view === 'day' && day) return <div data-testid="work-board">{pageActions}{day(stats.blocked, () => { setFilter('blocked'); setViewState('cards') })}</div>
  if (view === 'who' && who) return <div data-testid="work-board">{pageActions}{who}</div>
  return <div className="flex flex-col gap-6" data-testid="work-board">
    {notice && <div className="rounded-lg border border-green-border bg-green-soft px-3 py-2 text-[13px] text-green-strong" role="status" data-testid="work-notice">{notice}</div>}
    {pageActions}
    {onSprint && <SprintSelector board={board} sprint={sprint} onSprint={onSprint} />}
    {(!scopeEmpty || sprintFiltered) && view === 'list' && <section aria-label="Özet" className="flex flex-wrap gap-3">
      <StatCard testId="work-stat-total" icon={<ClipboardList />} value={stats.total} label="Toplam madde" pressed={!filter} onClick={clearFilter} />
      <StatCard testId="work-stat-blocked" icon={<OctagonAlert />} value={stats.blocked} label="Bloklu" tone={stats.blocked ? 'red' : 'neutral'} pressed={filter === 'blocked'} disabled={!stats.blocked && filter !== 'blocked'} onClick={() => setFilter(filter === 'blocked' ? null : 'blocked')} />
      <StatCard testId="work-stat-working" icon={<MessageSquare />} value={stats.working} label="Çalışan sohbet" tone="green" pressed={filter === 'working'} disabled={!stats.working && filter !== 'working'} onClick={() => setFilter(filter === 'working' ? null : 'working')} />
      <StatCard testId="work-stat-quiet" icon={<Clock />} value={stats.quiet} label="Sessiz sohbet" tone="neutral" pressed={filter === 'quiet'} disabled={!stats.quiet && filter !== 'quiet'} onClick={() => setFilter(filter === 'quiet' ? null : 'quiet')} />
      <StatCard testId="work-stat-waiting" icon={<Hourglass />} value={stats.waiting} label="Senden bekleyen" tone="amber" pressed={filter === 'waiting'} disabled={!stats.waiting && filter !== 'waiting'} onClick={() => setFilter(filter === 'waiting' ? null : 'waiting')} />
    </section>}
    {(!scopeEmpty || sprintFiltered) && view === 'cards' && <div className="flex flex-wrap items-center gap-2 text-[13px] leading-5 text-secondary" role="group" aria-label="Özet ve süzgeç" data-testid="work-summary">
      <button type="button" className={filterChip(!filter)} aria-pressed={!filter} data-testid="work-filter-total" onClick={clearFilter}><strong className="text-strong">{stats.total}</strong> madde</button>
      {([
        ['blocked', stats.blocked, 'bloklu', stats.blocked ? 'text-red-text' : 'text-strong'],
        ['working', stats.working, 'sohbet çalışıyor', 'text-green-strong'],
        ['quiet', stats.quiet, 'sessiz', 'text-amber-text'],
        ['waiting', stats.waiting, 'senden bekleyen', 'text-amber-text'],
      ] as const).map(([id, count, text, tone]) => <button key={id} type="button" className={filterChip(filter === id)} aria-pressed={filter === id} disabled={!count && filter !== id} data-testid={`work-filter-${id}`} onClick={() => setFilter(filter === id ? null : id)}><strong className={tone}>{count}</strong> {text}</button>)}
    </div>}
    {filterEmpty && <div className={cn(card, 'flex min-h-32 flex-col items-center justify-center gap-3 p-6 text-center')} data-testid="work-filter-empty"><strong className="text-[13px] text-ink">Bu filtreye uyan madde yok</strong><button type="button" className={button} data-testid="work-filter-clear" onClick={clearFilter}>Filtreyi kaldır</button></div>}
    {!empty && view === 'list' && <nav aria-label="Filtre" className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex flex-wrap gap-2">{tabs.map(item => <button key={item.id} type="button" data-testid={`work-tab-${item.id}`} aria-pressed={activeTab === item.id} className={cn('inline-flex h-10 cursor-pointer items-center gap-2 rounded-full border px-3.5 text-[13px] font-semibold', activeTab === item.id ? 'border-strong bg-strong text-surface' : 'border-line bg-surface text-secondary hover:border-line-strong')} onClick={() => setTab(item.id)}>{item.label}<span className={cn('rounded-full px-[7px] text-[12px] font-bold', activeTab === item.id ? 'bg-surface/20 text-surface' : 'bg-chip text-secondary')}>{item.count}</span></button>)}</div>
      <div className="flex items-center gap-4 text-[12px] leading-[18px] text-muted" aria-hidden="true">{([['bg-accent', 'Tamamlandı'], ['bg-amber', 'Şu an'], ['bg-line', 'Sırada']] as const).map(([tone, text]) => <span key={text} className="flex items-center gap-1.5"><i className={cn('h-1.5 w-4 rounded-[3px]', tone)} />{text}</span>)}</div>
    </nav>}
    {showEmpty && <div className={cn(card, 'flex min-h-40 flex-col items-center justify-center gap-2 p-6 text-center text-faint [&_svg]:size-5')} data-testid="work-empty"><ClipboardList /><strong className="text-[13px] text-ink">{sprint !== 'all' && onSprint ? 'Bu sprintte madde yok. Önceki sprintlere ya da Tümü\'ne bak.' : EMPTY_BOARD}</strong></div>}
    {view === 'list' && <>
      {active.map(group => <section key={group.id} data-testid={`work-group-${group.id}`} className="flex flex-col gap-2">
        <div className="flex items-center gap-2.5 px-1"><span className={cn('size-2.5 rounded-full', groupDot[group.id])} /><h2 className={groupTitle}>{group.label}</h2><span className={countPill} data-testid={`work-count-${group.id}`}>{group.items.length}</span>{group.id === 'unknown' && <InfoTip text={UNKNOWN_HINT} label="Durum bilinmiyor açıklaması" testId="work-unknown-hint" />}</div>
        <div className={cn(card, 'overflow-hidden')}>{group.items.map(item => <BoardRow key={item.key} item={item} onOpen={onOpen} now={now} actions={actions} />)}</div>
      </section>)}
      {showUnlinked && <UnlinkedSection agents={visible.unlinked} onLink={onLink} onOpenChat={onOpenChat} now={now} />}
      {done && <section data-testid="work-group-done" className="flex flex-col gap-2">
        <div className="px-1">{doneToggle(done)}</div>
        {doneShown && <div className={cn(card, 'overflow-hidden')}>{done.items.map(item => <BoardRow key={item.key} item={item} onOpen={onOpen} now={now} actions={actions} />)}</div>}
      </section>}
    </>}
    {view === 'cards' && <>
      {groups.length > 0 && <div className="grid items-start gap-4 @[640px]:grid-cols-2 @[1000px]:max-h-[max(480px,calc(100dvh-262px))] @[1000px]:grid-cols-5 @[1000px]:grid-rows-[minmax(0,1fr)] @[1000px]:items-stretch" data-testid="work-kanban">
        {kanbanColumns.map(column => <section key={column.id} data-testid={`work-group-${column.id}`} className={cn('flex min-h-0 min-w-0 flex-col gap-2.5 rounded-xl p-3', column.id === 'blocked' ? 'bg-red-soft/50' : 'bg-inset/70')}>
          <div className="flex items-center gap-2.5 px-1 pt-1 pb-0.5"><span className={cn('size-2.5 shrink-0 rounded-full', groupDot[column.id])} /><h2 className={cn(groupTitle, 'min-w-0 flex-1')}>{column.label}</h2><span className={cn(countPill, 'border border-line bg-surface')} data-testid={`work-count-${column.id}`}>{column.items.length}</span></div>
          {column.items.length === 0 && <p className="m-0 px-1 py-2 text-[12px] text-faint">Madde yok</p>}
          {column.items.length > 0 && <div tabIndex={0} role="group" aria-label={`${column.label} maddeleri`} className="-mx-1.5 flex min-h-0 flex-col gap-2.5 overflow-y-auto px-1.5 pb-1 [scrollbar-width:thin]" data-testid={`work-column-${column.id}`}><CollapsibleList items={column.items} limit={column.id === 'done' ? 3 : 8} testId={`work-${column.id}-more`} render={item => <BoardCard key={item.key} item={item} onOpen={onOpen} now={now} actions={actions} />} /></div>}
        </section>)}
      </div>}
      {sideGroups.map(group => <section key={group.id} data-testid={`work-group-${group.id}`} className="flex flex-col gap-2">
        <div className="flex items-center gap-2.5 px-1"><span className={cn('size-2.5 rounded-full', groupDot[group.id])} /><h2 className={groupTitle}>{group.label}</h2><span className={countPill} data-testid={`work-count-${group.id}`}>{group.items.length}</span>{group.id === 'unknown' && <InfoTip text={UNKNOWN_HINT} label="Durum bilinmiyor açıklaması" testId="work-unknown-hint" />}</div>
        <div className={cn(card, 'overflow-hidden')}>{group.items.map(item => <BoardRow key={item.key} item={item} onOpen={onOpen} now={now} actions={actions} />)}</div>
      </section>)}
      {showUnlinked && <UnlinkedSection agents={visible.unlinked} onLink={onLink} onOpenChat={onOpenChat} now={now} />}
    </>}
  </div>
}

// ---- Zaman çizelgesi ----

export type TimelineRowModel =
  | { type: 'transition'; key: string; at: string; text: string; childKey?: string }
  | { type: 'event'; key: string; at: string; event: AgentEvent; who?: string; childKey?: string }
  | { type: 'activity'; key: string; at: string; sessionID: string; events: AgentEvent[]; label: string; who?: string }
  | { type: 'update'; key: string; at: string; summary: string; changes: WorkFieldChange[]; source: WorkUpdateSource; sessionID: string; color: number | null; actor: string; who?: string }
export interface TimelineDayModel { key: string; label: string; rows: TimelineRowModel[] }

// updateActor güncelleme satırını yazanın görünen adıdır.
export const updateActor = (update: { source: WorkUpdateSource; session: { title: string } | null }) =>
  update.session ? (update.session.title.trim() || 'Bir sohbet') : update.source === 'user' ? 'Sen' : 'Bir sohbet'

const fieldNames: Record<string, string> = { title: 'Başlık', phase: 'Faz', steps: 'Adımlar', started_at: 'Başlangıç', live_at: 'Canlıya çıkış', done_at: 'Jira Done', status_note: 'Durum', next_step: 'Sıradaki', blocked: 'Blokaj', blocked_reason: 'Blokaj nedeni', blocked_by: 'Kim blokluyor', waiting_on: 'Sıra kimde', open_points: 'Açık konular', details: 'Ayrıntılar', refs: 'Linkler' }

// changeText bir değişikliğin önceki/sonraki değerini gösterir: faz kimliği Türkçe ad olur, boş faz "Jira'dan" (AgentShell fazı yok) demektir.
const changeText = (field: string, value: string) => field === 'phase' ? (PHASE_LABELS[value as WorkPhase] ?? "Jira'dan") : /^(started_at|live_at|done_at)$/.test(field) ? value || 'türetilen' : value || '(boş)'

export const transitionText = (transition: { from_status?: string; to_status: string }) =>
  !transition.to_status ? 'Jira geçişi yapıldı' : transition.from_status ? `Jira: ${transition.from_status} → ${transition.to_status}` : `Jira: ${transition.to_status}`

// buildTimeline yeniden eskiye sıralı satırları günlere böler. Konuşma başlığı yalnız konuşan değiştiğinde yazılır (geçiş satırları konuşanı
// değiştirmez, gün başında sıfırlanır); aynı konuşmanın ardışık activity olayları tek satıra toplanır. complete açıksa (daha eski sayfa yok) bir
// konuşmanın en eski satırı activity ise "Başladı" ile başlar. Çocuk maddenin satırları kendi anahtarını taşır.
export function buildTimeline(entries: TimelineEntry[], itemKey: string, titleOf: (sessionID: string) => string, now: Date, complete = true): TimelineDayModel[] {
  const days: TimelineDayModel[] = []
  let speaker = ''
  for (const entry of entries) {
    const date = new Date(entry.at)
    let day = days[days.length - 1]
    if (!day || day.key !== dayKey(date)) {
      day = { key: dayKey(date), label: dayLabel(date, now), rows: [] }
      days.push(day)
      speaker = ''
    }
    if (entry.type === 'transition') {
      day.rows.push({ type: 'transition', key: entry.id, at: entry.at, text: transitionText(entry.transition), ...(entry.transition.key !== itemKey ? { childKey: entry.transition.key } : {}) })
      continue
    }
    if (entry.type === 'update') {
      // Güncelleme satırı: konuşma yazdıysa konuşmanın başlığı ve rengi, kullanıcıysa "Sen", sahipsiz ajan yazımı "Bir sohbet".
      const actor = updateActor(entry)
      const speakerKey = entry.session?.id ?? `source:${entry.source}`
      day.rows.push({ type: 'update', key: entry.id, at: entry.at, summary: entry.summary, changes: entry.changes, source: entry.source, sessionID: entry.session?.id ?? '', color: entry.session?.color ?? null, actor, ...(speaker === speakerKey ? {} : { who: actor }) })
      speaker = speakerKey
      continue
    }
    const event = entry.event
    const who = speaker === event.session_id ? undefined : titleOf(event.session_id)
    speaker = event.session_id
    const last = day.rows[day.rows.length - 1]
    if (event.kind === 'activity') {
      if (last?.type === 'activity' && last.sessionID === event.session_id) {
        last.events.push(event)
        continue
      }
      day.rows.push({ type: 'activity', key: entry.id, at: entry.at, sessionID: event.session_id, events: [event], label: '', ...(who ? { who } : {}) })
      continue
    }
    day.rows.push({ type: 'event', key: entry.id, at: entry.at, event, ...(who ? { who } : {}), ...(event.work_item && event.work_item !== itemKey ? { childKey: event.work_item } : {}) })
  }
  const oldest = new Map<string, TimelineRowModel>()
  for (const day of days) for (const row of day.rows) {
    if (row.type === 'event') oldest.set(row.event.session_id, row)
    else if (row.type === 'activity') oldest.set(row.sessionID, row)
  }
  for (const day of days) for (const row of day.rows) {
    if (row.type !== 'activity') continue
    const span = Math.max(...row.events.map(event => new Date(event.at).getTime())) - Math.min(...row.events.map(event => new Date(event.at).getTime()))
    const base = `${row.events.length} okuma ve düzenleme`
    row.label = complete && oldest.get(row.sessionID) === row ? `Başladı · ${base}` : `${base} · ${shortDuration(span)}`
  }
  return days
}

const rowTime = 'pt-1 text-[12px] leading-5 font-semibold tabular-nums text-muted'
const linkButton = 'cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline'

function Who({ title, color }: { title: string; color: string }) {
  return <><strong className="text-[13px] font-bold" data-testid="timeline-who" style={{ color }}>{title}</strong><br /></>
}

// TimelineRow Aktivite'nin tek satırıdır: saat, tür simgesi ve içerik. İki renk birlikte yaşar: sol kenardaki 3 px çubuk KİM'i (konuşmanın rengi; nokta çizgili çubuk
// Jira geçişidir), simge kutusu NE'yi (türün paleti: okuma gri, kayıt güncellemesi turuncu, Jira mavi, git yeşil, test turkuaz, deploy/build indigo) gösterir;
// başarısız olay kırmızı simge kutusu ve kırmızı zemin alır.
function TimelineRow({ at, kind, color, dotted, barTestId, tint, children, className }: { at: string; kind: string; color?: string; dotted?: boolean; barTestId?: string; tint?: boolean; children: ReactNode; className?: string }) {
  const type = typeOfEvent(kind)
  return <div data-testid={barTestId} className={cn('grid grid-cols-[44px_28px_minmax(0,1fr)] gap-3 rounded-r-lg border-l-[3px] py-2 pr-2 pl-3 hover:bg-hover/60', dotted && 'border-dotted', tint && 'bg-red-soft/40', className)} style={color ? { borderLeftColor: color } : undefined}>
    <span className={rowTime}>{clock(at)}</span>
    <span className={cn('flex size-7 items-center justify-center rounded-lg ring-1 ring-inset [&_svg]:size-4', tint ? 'bg-red-soft text-red-text ring-red-border' : cn(NODE_STYLES[type].soft, NODE_STYLES[type].ring))} data-testid={`timeline-icon-${type}`} data-failed={tint ? 'true' : undefined} aria-hidden="true">{eventIcon(kind)}</span>
    <div className="min-w-0 text-[13px] leading-[19px] [overflow-wrap:anywhere]">{children}</div>
  </div>
}

function TimelineEvent({ event, who, childKey, color, screenshotHref }: { event: AgentEvent; who?: string; childKey?: string; color: string; screenshotHref: (event: AgentEvent) => string }) {
  const screenshot = typeof event.refs?.screenshot === 'string' ? event.refs.screenshot : ''
  return <div data-testid={`timeline-event-${event.id}`} className={cn(!event.ok && '[&_.ev-text]:text-red-text')}>
    <TimelineRow at={event.at} kind={event.kind} color={color} barTestId="timeline-bar" tint={!event.ok}>
      <span className="ev-text">
        {who && <Who title={who} color={color} />}
        {childKey && <span className="mr-1 font-mono text-[12px] text-muted" data-testid="timeline-child-key">{childKey} ·</span>}
        {event.summary || event.tool_name}
        {event.mcp_server && <span className="ml-1 text-[12px] text-muted">· {event.mcp_server}</span>}
        {screenshot && <a className="ml-1 text-[12px] text-blue-text underline" href={screenshotHref(event)} target="_blank" rel="noreferrer">ekran görüntüsü</a>}
      </span>
    </TimelineRow>
  </div>
}

function TimelineActivity({ row, color, screenshotHref }: { row: Extract<TimelineRowModel, { type: 'activity' }>; color: string; screenshotHref: (event: AgentEvent) => string }) {
  const [open, setOpen] = useState(false)
  return <div data-testid="timeline-activity">
    <TimelineRow at={row.events[row.events.length - 1].at} kind="activity" color={color} barTestId="timeline-bar">
      <span className="text-muted">{row.who && <Who title={row.who} color={color} />}{row.label} <button type="button" className={linkButton} onClick={() => setOpen(value => !value)}>{open ? 'gizle' : 'göster'}</button></span>
    </TimelineRow>
    {open && <div className="ml-6">{row.events.map(event => <TimelineEvent key={event.id} event={event} color={color} screenshotHref={screenshotHref} />)}</div>}
  </div>
}

const updateBarColor = (row: Extract<TimelineRowModel, { type: 'update' }>) =>
  row.color !== null ? agentColor({ color: row.color }) : row.source === 'user' ? 'var(--blue)' : 'var(--amber)'

// TimelineUpdate madde kaydı güncellemesidir: özet satırı, açılınca değişen her alanın önceki ve sonraki metni.
function TimelineUpdate({ row }: { row: Extract<TimelineRowModel, { type: 'update' }> }) {
  const [open, setOpen] = useState(false)
  const color = updateBarColor(row)
  return <div data-testid="timeline-update" data-source={row.source}>
    <TimelineRow at={row.at} kind="item_update" color={color} barTestId="timeline-bar">
      {row.who && <Who title={row.who} color={color} />}
      <span data-testid="timeline-update-summary">{row.summary}</span>{' '}
      {row.changes.length > 0 && <button type="button" className={linkButton} data-testid="timeline-update-toggle" aria-expanded={open} onClick={() => setOpen(value => !value)}>{open ? 'gizle' : 'göster'}</button>}
      {open && <div className="mt-2 grid gap-2" data-testid="timeline-update-changes">{row.changes.map(change => <div key={change.field} className="rounded-lg border border-line bg-surface p-2.5">
        <div className="mb-1 text-[12px] font-bold text-muted">{fieldNames[change.field] ?? change.field}</div>
        <div className="grid gap-1 text-[13px]">
          <div><span className="mr-1 text-[12px] text-muted">Önce</span><span className="whitespace-pre-wrap text-red-text" data-testid="update-before">{changeText(change.field, change.before)}</span></div>
          <div><span className="mr-1 text-[12px] text-muted">Sonra</span><span className="whitespace-pre-wrap text-green-strong" data-testid="update-after">{changeText(change.field, change.after)}</span></div>
        </div>
      </div>)}</div>}
    </TimelineRow>
  </div>
}

// ItemTimeline günlere bölünmüş çizelgeyi çizer (yeniden eskiye). Geçiş satırları mavi ve noktalı çubukludur.
export function ItemTimeline({ entries, itemKey, agents, now = new Date(), complete = true, screenshotHref }: { entries: TimelineEntry[]; itemKey: string; agents: AgentSession[]; now?: Date; complete?: boolean; screenshotHref?: (event: AgentEvent) => string }) {
  const bySession = useMemo(() => new Map(agents.map(agent => [agent.id, agent])), [agents])
  const hrefOf = screenshotHref ?? ((event: AgentEvent) => `/api/agents/${encodeURIComponent(event.session_id)}/events/${encodeURIComponent(event.id)}/screenshot`)
  const titleOf = (id: string) => { const agent = bySession.get(id); return agent ? (agent.title.trim() || shortId(agent.id)) : shortId(id) }
  const colorOf = (id: string) => { const agent = bySession.get(id); return agent ? agentColor(agent) : agentColor({ color: 0 }) }
  const days = buildTimeline(entries, itemKey, titleOf, now, complete)
  if (!days.length) return <div className="py-6 text-center text-[13px] text-faint" data-testid="work-timeline-empty">Bu görünümde olay yok.</div>
  return <div className="flex flex-col gap-5" data-testid="work-timeline">{days.map((day, index) => <div key={`${day.key}-${index}`} data-testid="timeline-day">
    <div className="sticky top-0 z-[1] mb-1.5 flex items-center gap-3 bg-surface py-1" data-testid="timeline-day-header"><span className="text-[11px] leading-4 font-bold tracking-[.04em] text-muted uppercase">{day.label}</span><span className="h-px flex-1 bg-line-soft" /><span className="text-[11px] font-semibold text-faint">{day.rows.length} olay</span></div>
    {day.rows.map(row => {
      if (row.type === 'transition') {
        return <div key={row.key} data-testid="timeline-transition">
          <TimelineRow at={row.at} kind="jira_transition" dotted color="var(--blue)" barTestId="timeline-transition-bar" className="text-blue-text">
            {row.childKey && <span className="mr-1 font-mono text-[12px]">{row.childKey} ·</span>}<span className="text-blue-text">{row.text}</span>
          </TimelineRow>
        </div>
      }
      if (row.type === 'update') return <TimelineUpdate key={row.key} row={row} />
      const sessionID = row.type === 'activity' ? row.sessionID : row.event.session_id
      return row.type === 'activity'
        ? <TimelineActivity key={row.key} row={row} color={colorOf(sessionID)} screenshotHref={hrefOf} />
        : <TimelineEvent key={row.key} event={row.event} who={row.who} childKey={row.childKey} color={colorOf(sessionID)} screenshotHref={hrefOf} />
    })}
  </div>)}</div>
}

// ---- Madde sayfası ----

// endedDate "08.12" biçimindedir (gün.ay); toLocaleDateString ortama göre / ya da . koyduğu için elle yazılır.
const endedDate = (agent: AgentSession) => { const date = new Date(agent.ended_at ?? agent.last_event_at); return `${String(date.getDate()).padStart(2, '0')}.${String(date.getMonth() + 1).padStart(2, '0')}` }

function conversationStatus(agent: AgentSession, now: Date): { text: string; tone: string } {
  if (agent.effective_state === 'ended') return { text: `bitti · ${endedDate(agent)}`, tone: 'text-muted' }
  if (agent.effective_state === 'working') return { text: `çalışıyor · ${agoText(agent.last_event_at, now)}`, tone: stateTone('working') }
  if (agent.effective_state === 'needs_approval') return { text: `onay bekliyor · ${shortDuration(now.getTime() - new Date(agent.state_since).getTime(), true)}`, tone: stateTone('needs_approval') }
  return { text: stateText(agent, now), tone: stateTone(agent.effective_state) }
}

function ConversationRow({ conversation, selected, onToggle, onOpen, now }: { conversation: WorkItemConversation; selected: boolean; onToggle: (id: string) => void; onOpen?: (agent: WorkAgent) => void; now: Date }) {
  const agent = conversation.agent
  const repo = latestRepo(agent)
  const status = conversationStatus(agent, now)
  const subagents = agent.effective_state === 'ended' ? [] : (agent.subagents ?? []).filter(sub => !sub.stopped_at)
  return <div className="border-t border-line-soft first:border-t-0">
    <div data-testid={`work-conversation-${agent.id}`} className={cn('flex flex-col gap-1.5 px-5 py-3 text-[13px]', selected && 'bg-selected')}>
      <button type="button" data-testid={`chat-open-${agent.id}`} className="min-w-0 cursor-pointer border-0 bg-transparent p-0 text-left text-[13px] leading-[19px] text-inherit" onClick={() => onOpen?.(agent)}><span className="mr-1.5 inline-block size-2.5 rounded-full align-[-1px]" style={{ backgroundColor: agentColor(agent) }} aria-hidden="true" /><strong className="font-bold text-strong">{agent.title.trim() || agent.short_id}</strong> <span className="text-muted">· {clientLabel(agent.client)} · <span className="font-mono">{agent.short_id}</span>{folderOf(agent) && <> · {folderOf(agent)}</>}{repo?.branch && <> · {repo.branch}</>}</span>{agent.tracked === false && <span className="ml-2 rounded border border-line px-1.5 py-px text-[11px] text-muted" data-testid="work-untracked">takipte değil</span>}</button>
      <span className="flex items-center justify-between gap-2">
        <span className={cn('text-[12px] font-semibold', status.tone)}>{status.text}</span>
        <button type="button" data-testid={`filter-conversation-${agent.id}`} aria-pressed={selected} title="Çizelgeyi yalnız bu sohbete daralt" className={cn(button, buttonSmall, 'min-h-7 px-2.5 text-[12px]', selected && 'border-green-border bg-green-soft text-green-strong')} onClick={() => onToggle(agent.id)}>süz</button>
      </span>
    </div>
    {subagents.map(sub => <div key={sub.agent_id} className="py-1 pr-5 pb-2 pl-10 text-[12px] text-muted">└ alt ajan <strong className="font-semibold text-ink">{sub.agent_type || sub.agent_id}</strong> · {sub.tool_count} araç çağrısı</div>)}
  </div>
}

const TIMELINE_PAGE = 50

// ---- Madde kaydı: Durum, Sıradaki, Kim blokluyor, Linkler, Açık konular, Ayrıntılar ----

const EMPTY_HINT = "Sohbetten 'maddenin güncel halini AgentShell'e yaz' diyebilirsin."
const editLink = 'inline-flex h-8 cursor-pointer items-center border-0 bg-transparent px-2 text-[13px] font-semibold text-blue-text hover:underline'
const asideCard = cn(card, 'flex flex-col gap-1 py-5')
const asideTitle = 'm-0 text-[16px] leading-6 font-bold'

type SaveFn = (patch: WorkItemPatch) => Promise<void>

// useSection bir bölümün düzenleme durumunu (açık mı, kaydediliyor mu, hata) yönetir.
function useSection(save: SaveFn) {
  const [editing, setEditing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const run = async (patch: WorkItemPatch): Promise<boolean> => {
    setBusy(true); setError('')
    try { await save(patch); setEditing(false); return true } catch (reason) { setError(reason instanceof Error ? reason.message : 'Kaydedilemedi'); return false } finally { setBusy(false) }
  }
  return { editing, setEditing, busy, error, setError, run }
}

function SectionEditorButtons({ busy, onCancel, testid }: { busy: boolean; onCancel: () => void; testid: string }) {
  return <div className="mt-2 flex gap-2"><button type="submit" className={cn(button, buttonSmall, buttonPrimary)} data-testid={`${testid}-save`} disabled={busy}>Kaydet</button><button type="button" className={cn(button, buttonSmall)} data-testid={`${testid}-cancel`} disabled={busy} onClick={onCancel}>Vazgeç</button></div>
}

const textArea = cn(fieldControl, 'h-auto w-full py-2.5 font-mono text-[13px] leading-5')
const textInput = cn(fieldControl, fieldSmall, 'w-full')

// RecordText tek metin alanlı bölümdür (Durum, Sıradaki, Açık konular, Ayrıntılar): görünümde Markdown, düzenlemede textarea.
// Durum ve Sıradaki küçük başlıklı, çerçevesiz hücrelerdir (üst kart çerçeveyi verir); diğerleri kendi kartıdır. className çerçeveyi ezer.
export function RecordText({ label, field, value, save, rows = 4, collapsible = false, testid, className }: { label: string; field: 'status_note' | 'next_step' | 'open_points' | 'details'; value: string; save: SaveFn; rows?: number; collapsible?: boolean; testid: string; className?: string }) {
  const section = useSection(save)
  const [draft, setDraft] = useState(value)
  const [open, setOpen] = useState(!collapsible)
  const cell = field === 'status_note' || field === 'next_step'
  const heading = cell
    ? <h3 className={cn('m-0 flex items-center gap-1.5 text-[14px] leading-5 font-bold', field === 'next_step' ? 'text-green-strong' : 'text-muted')}>{field === 'next_step' && <ArrowRight className="size-3.5" aria-hidden="true" />}{label}</h3>
    : <h3 className="m-0 text-[16px] leading-6 font-bold">{label}</h3>
  return <div className={cn('flex flex-col gap-2', cell ? 'px-6 py-5' : cn(card, 'px-6 py-5'), className)} data-testid={testid}>
    <div className="flex items-center justify-between gap-2">
      {heading}
      <span className="flex gap-1">
        {collapsible && value && !section.editing && <button type="button" className={cn(button, buttonSmall, 'min-h-8')} data-testid={`${testid}-toggle`} aria-expanded={open} onClick={() => setOpen(current => !current)}>{open ? 'Gizle' : 'Göster'}</button>}
        {!section.editing && <button type="button" className={editLink} data-testid={`${testid}-edit`} onClick={() => { setDraft(value); setOpen(true); section.setEditing(true) }}>Düzenle</button>}
      </span>
    </div>
    {section.editing
      ? <form onSubmit={event => { event.preventDefault(); void section.run({ [field]: draft }) }}>
          <textarea className={textArea} rows={rows} value={draft} data-testid={`${testid}-input`} onChange={event => setDraft(event.target.value)} autoFocus />
          {section.error && <div className="mt-2 text-[13px] text-red-text" role="alert" data-testid={`${testid}-error`}>{section.error}</div>}
          <SectionEditorButtons busy={section.busy} onCancel={() => { section.setEditing(false); section.setError('') }} testid={testid} />
        </form>
      : value
        ? (open ? <Markdown text={value} className={cell ? 'text-[16px] leading-6' : 'text-[14px] leading-[21px]'} /> : <div className="text-[13px] leading-[19px] text-muted">Gizli · {value.length} karakter</div>)
        : <div className="flex items-center gap-1 text-[13px] leading-[19px] text-faint" data-testid={`${testid}-empty`}>Henüz yazılmadı<InfoTip text={EMPTY_HINT} label={`${label} nasıl dolar`} /></div>}
  </div>
}

// RecordBlocked blokaj bandıdır: yalnız madde bloklu olduğunda (ya da düzenlenirken) görünür, doluyken kaydın en üstüne çıkar. Bloklu değilken yalnız küçük bir "Blokaj ekle" bağlantısı kalır.
// kim (anahtar, rol ya da ekip) ve neden alanları ikisi de boşaltılırsa blokaj kalkar.
export function RecordBlocked({ blockedBy, reason, blocked = false, blockerRef, itemKey = '', itemTitle = '', save }: { blockedBy: string; reason: string; blocked?: boolean; blockerRef?: WorkRef; itemKey?: string; itemTitle?: string; save: SaveFn }) {
  const section = useSection(save)
  const [toast, setToast] = useState('')
  const [by, setBy] = useState(blockedBy)
  const [why, setWhy] = useState(reason)
  const filled = blocked || Boolean(blockedBy || reason)
  const submit = () => {
    const patch: WorkItemPatch = { blocked_by: by, blocked_reason: why }
    patch.blocked = by.trim() !== '' || why.trim() !== ''
    void section.run(patch)
  }
  // Hatırlatma yaz: bloklayana gidecek kısa Türkçe taslağı panoya kopyalar; hiçbir şey göndermez, hiçbir uç çağırmaz.
  const remind = async () => {
    const draft = reminderDraft({ key: itemKey, title: itemTitle, waitingFor: blockerRef?.label || blockerRef?.title || blockedBy || 'bir blokaj', owner: blockerRef?.owner, since: blockerRef?.since, note: blockerRef?.note, reason })
    try { await navigator.clipboard.writeText(draft); setToast('Hatırlatma taslağı panoya kopyalandı') } catch { setToast('Pano kullanılamadı: taslak kopyalanamadı') }
    window.setTimeout(() => setToast(''), 3500)
  }
  if (!filled && !section.editing) return <div className="!basis-auto"><button type="button" className={editLink} data-testid="record-blocked-add" onClick={() => { setBy(''); setWhy(''); section.setEditing(true) }}>+ Blokaj ekle</button></div>
  return <div className={cn(filled ? 'order-first rounded-xl border border-red-border bg-red-soft px-5 py-4' : cn(card, 'px-5 py-3'))} data-testid="record-blocked">
    <div className="flex items-center justify-between gap-2">
      <span className={cn('flex items-center gap-2 text-[12px] leading-[18px] font-bold tracking-[.04em] uppercase', filled ? 'text-red-text' : 'text-muted')}>{filled && <OctagonAlert className="size-4" aria-hidden="true" />}Kim blokluyor</span>
      {!section.editing && <button type="button" className={editLink} data-testid="record-blocked-edit" onClick={() => { setBy(blockedBy); setWhy(reason); section.setEditing(true) }}>Düzenle</button>}
    </div>
    {section.editing
      ? <form onSubmit={event => { event.preventDefault(); submit() }} className="mt-2 grid gap-2">
          <input className={textInput} value={by} placeholder="DEV-21407, DevOps ya da bir ekip" data-testid="record-blocked-by-input" onChange={event => setBy(event.target.value)} autoFocus />
          <input className={textInput} value={why} placeholder="Neden bloklu" data-testid="record-blocked-reason-input" onChange={event => setWhy(event.target.value)} />
          {section.error && <div className="text-[13px] text-red-text" role="alert">{section.error}</div>}
          <SectionEditorButtons busy={section.busy} onCancel={() => { section.setEditing(false); section.setError('') }} testid="record-blocked" />
        </form>
      : <>
          <div className="mt-1 text-[15px] leading-[22px]" data-testid="record-blocked-view">{blockedBy && <strong className="font-bold text-red-text">{blockedBy}</strong>}{blockedBy && reason && ' · '}{reason || (!blockedBy && 'Bloklu')}</div>
          {blockerRef && (blockerRef.owner || blockerRef.since || blockerRef.note) && <div className="mt-1 text-[13px] leading-[19px] text-secondary" data-testid="record-blocked-waiting">Bekleniyor: {[blockerRef.label || blockerRef.title, blockerRef.owner, blockerRef.since && `${blockerRef.since.slice(0, 10)}'den beri`, blockerRef.note].filter(Boolean).join(' · ')}</div>}
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <button type="button" className={cn(button, buttonSmall)} data-testid="record-blocked-remind" onClick={() => void remind()}><Copy /> Hatırlatma yaz</button>
            {toast && <span className="text-[12px] font-semibold text-green-strong" role="status" data-testid="record-blocked-toast">{toast}</span>}
          </div>
        </>}
  </div>
}

const REF_KINDS: [WorkRefKind, string][] = [['jira', 'Jira'], ['mr', 'MR'], ['build', 'Build'], ['env', 'Ortam'], ['snippet', 'Snippet'], ['doc', 'Doküman'], ['analysis', 'Analiz'], ['external', 'Dış'], ['other', 'Diğer']]
const REF_RELATIONS: [WorkRefRelation, string][] = [['related', 'İlişkili'], ['blocked_by', 'Bloklayan'], ['blocks', 'Bloklar'], ['source', 'Kaynak']]
const kindLabel = (kind: string) => REF_KINDS.find(([id]) => id === kind)?.[1] ?? 'Diğer'
// refLook Linkler simgesinin rengi ve çizimi: renk grafikteki düğümle aynı paletten (palette.tsx) gelir; snippet ve diğer, doküman rengini koruyup kendi simgesini taşır.
const refLook = (kind: string): { icon: ReactNode; tone: string } => {
  const type = typeOfRef(kind)
  return { icon: kind === 'snippet' ? <FileCode /> : kind === 'other' ? <Link2 /> : typeIcon(type), tone: NODE_STYLES[type].soft }
}

// RefLabel linkin adıdır: http(s) adresi yeni sekmede açılan bağlantı, yerel yol ya da başka şema düz kod metnidir.
function RefLabel({ reference }: { reference: WorkRef }) {
  if (!reference.url) return <strong className="font-bold text-strong" data-testid="ref-external">{reference.label || reference.title || 'Adressiz bağ'}</strong>
  const href = safeHref(reference.url)
  const text = reference.label || reference.url
  if (!href) return <code className="rounded bg-inset px-1 py-0.5 font-mono text-[12px] font-normal [overflow-wrap:anywhere]" data-testid="ref-path" title={reference.url}>{reference.label && reference.label !== reference.url ? `${reference.label} · ${reference.url}` : reference.url}</code>
  return <a href={href} target="_blank" rel="noopener noreferrer" className="font-bold text-blue-text hover:underline [overflow-wrap:anywhere]" data-testid="ref-link">{text}</a>
}

const refTitle = (reference: WorkRef) => reference.label || reference.title || reference.url
// refStyleLook Linkler satırının simge kutusudur: tür/renk/simge verildiyse onlar, yoksa kind'ın paleti (refLook).
const refStyleLook = (reference: WorkRef): { icon: ReactNode; tone: string } => {
  if (!refTypeName(reference) && !reference.color && !reference.icon) return refLook(reference.kind)
  const look = refAppearance(reference)
  return { icon: look.icon, tone: look.soft }
}
// styleValue satır düzenlemesinde bir stil alanının gidecek değeridir: değişmediyse undefined (dokunulmaz), boşaltıldıysa "none" (sunucuda temizler).
const styleValue = (draft: string, stored: string | undefined): string | undefined => {
  const next = draft.trim()
  if (next === (stored ?? '')) return undefined
  return next === '' ? 'none' : next
}

// RefStyleFields tür (serbest metin), renk ve simge (kapalı listeler) alanlarıdır; ekleme formu ve satır düzenleme aynısını kullanır.
function RefStyleFields({ prefix, type, color, icon, onType, onColor, onIcon }: { prefix: string; type: string; color: string; icon: string; onType: (value: string) => void; onColor: (value: string) => void; onIcon: (value: string) => void }) {
  return <div className="grid grid-cols-[1fr_120px_120px] gap-2 max-[620px]:grid-cols-1">
    <input className={textInput} value={type} maxLength={40} placeholder="Tür (SQL Request, Deployment…)" aria-label="Tür" data-testid={`${prefix}-type-input`} onChange={event => onType(event.target.value)} />
    <select className={textInput} value={color} aria-label="Renk" data-testid={`${prefix}-color-select`} onChange={event => onColor(event.target.value)}><option value="">Renk: varsayılan</option>{REF_COLORS.map(name => <option key={name} value={name}>{REF_COLOR_LABEL[name]}</option>)}</select>
    <select className={textInput} value={icon} aria-label="Simge" data-testid={`${prefix}-icon-select`} onChange={event => onIcon(event.target.value)}><option value="">Simge: varsayılan</option>{REF_ICONS.map(name => <option key={name} value={name}>{REF_ICON_LABEL[name]}</option>)}</select>
  </div>
}

// RefRow Linkler listesinin bir satırıdır: simge, ad, tür/ilişki/önkoşul çipleri, "Düzenle" (tür, renk, simge, önkoşul) ve "Kaldır".
function RefRow({ reference, depth, refs, save }: { reference: WorkRef; depth: number; refs: WorkRef[]; save: SaveFn }) {
  const section = useSection(save)
  const others = refs.filter(candidate => (candidate.ref_id ?? candidate.url) !== (reference.ref_id ?? reference.url))
  const names = new Map(refs.map(candidate => [candidate.ref_id ?? candidate.url, refTitle(candidate)]))
  const dependencies = reference.depends_on ?? []
  const [type, setType] = useState(reference.type ?? '')
  const [color, setColor] = useState(reference.color ?? '')
  const [icon, setIcon] = useState(reference.icon ?? '')
  const [after, setAfter] = useState(dependencies[0] ?? '')
  const open = () => { setType(reference.type ?? ''); setColor(reference.color ?? ''); setIcon(reference.icon ?? ''); setAfter(dependencies[0] ?? ''); section.setError(''); section.setEditing(true) }
  const submit = () => {
    const changes = { type: styleValue(type, reference.type), color: styleValue(color, reference.color), icon: styleValue(icon, reference.icon) }
    const dependsChanged = after !== (dependencies[0] ?? '')
    if (!changes.type && !changes.color && !changes.icon && !dependsChanged) { section.setEditing(false); return }
    // add_refs aynı adresi (adressizde etiketi) günceller; ad, tür ve not olduğu gibi geri gönderilir, yalnız değişen stil alanları ve önkoşul eklenir.
    const input: WorkRefInput = { url: reference.url, label: reference.label ?? '', kind: reference.kind, note: reference.note ?? '', ...(changes.type ? { type: changes.type } : {}), ...(changes.color ? { color: changes.color } : {}), ...(changes.icon ? { icon: changes.icon } : {}), ...(dependsChanged ? { depends_on: after ? [after] : [] } : {}) }
    void section.run({ add_refs: [input] })
  }
  const look = refStyleLook(reference)
  return <div className="flex flex-col border-t border-line-soft first:border-t-0" style={depth ? { paddingLeft: depth * 24 } : undefined} data-depth={depth} data-testid="record-ref-row">
    <div className="flex items-start gap-3 py-2.5">
      <span className={cn('flex size-8 shrink-0 items-center justify-center rounded-lg [&_svg]:size-4', look.tone)} aria-hidden="true">{look.icon}</span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="min-w-0 text-[14px] leading-5"><RefLabel reference={reference} /></span>
        <span className="flex flex-wrap items-center gap-1.5 text-[12px] leading-[18px] text-muted"><span className="rounded bg-chip px-1.5 font-semibold text-secondary" data-testid="ref-kind">{kindLabel(reference.kind)}</span>{refTypeName(reference) && <span className={cn('rounded px-1.5 font-semibold', look.tone)} data-testid="ref-type">{refTypeName(reference)}</span>}{refRelation(reference) !== 'related' && <span className={cn('rounded px-1.5 font-semibold', refRelation(reference) === 'blocked_by' ? 'bg-red-soft text-red-text' : 'bg-inset text-secondary')} data-testid="ref-relation">{REF_RELATION_LABEL[refRelation(reference)]}</span>}{reference.status && <span>{reference.status}</span>}{reference.note && <span>{reference.note}</span>}{dependencies.length > 0 && <span className="font-semibold text-purple-text" data-testid="ref-depends">Şundan sonra: {dependencies.map(id => names.get(id) ?? id).join(', ')}</span>}</span>
      </div>
      <button type="button" className={cn(editLink, 'h-7 shrink-0 px-1.5 text-[12px] text-muted')} aria-label={`${refTitle(reference)} linkini düzenle`} data-testid="ref-edit" disabled={section.busy || section.editing} onClick={open}>Düzenle</button>
      <button type="button" className={cn(editLink, 'h-7 shrink-0 px-1.5 text-[12px] text-muted')} aria-label={`${refTitle(reference)} linkini kaldır`} data-testid="ref-remove" disabled={section.busy} onClick={() => void section.run({ remove_refs: [reference.ref_id || reference.url] })}>Kaldır</button>
    </div>
    {section.editing && <form className="mb-2 grid gap-2 rounded-lg bg-inset p-3" data-testid="ref-edit-form" onSubmit={event => { event.preventDefault(); submit() }}>
      <RefStyleFields prefix="ref-edit" type={type} color={color} icon={icon} onType={setType} onColor={setColor} onIcon={setIcon} />
      {others.length > 0 && <select className={textInput} value={after} aria-label="Şundan sonra" data-testid="ref-edit-depends-select" onChange={event => setAfter(event.target.value)}><option value="">Şundan sonra: önkoşul yok</option>{others.map(candidate => <option key={candidate.ref_id ?? candidate.url} value={candidate.ref_id ?? candidate.url}>{`Şundan sonra: ${refTitle(candidate)}`}</option>)}</select>}
      {dependencies.length > 1 && <span className="text-[12px] text-muted">Birden çok önkoşulu var; buradan yalnız ilki değiştirilir, çoğu için ajan kullanılır.</span>}
      {section.error && <div className="text-[13px] text-red-text" role="alert" data-testid="ref-edit-error">{section.error}</div>}
      <SectionEditorButtons busy={section.busy} onCancel={() => section.setEditing(false)} testid="ref-edit" />
    </form>}
  </div>
}

// RecordRefs Linkler listesidir: tür simgesi, ad (bağlantı), tür ve "ne işe yarıyor"; link eklenebilir, düzenlenebilir ve kaldırılabilir.
export function RecordRefs({ refs, save }: { refs: WorkRef[]; save: SaveFn }) {
  const ordered = useMemo(() => refTreeOrder(refs), [refs])
  const [parent, setParent] = useState('')
  const section = useSection(save)
  const [url, setUrl] = useState('')
  const [label, setLabel] = useState('')
  const [kind, setKind] = useState<WorkRefKind>('other')
  const [note, setNote] = useState('')
  const [relation, setRelation] = useState<WorkRefRelation>('related')
  const [owner, setOwner] = useState('')
  const [since, setSince] = useState('')
  const [type, setType] = useState('')
  const [color, setColor] = useState('')
  const [icon, setIcon] = useState('')
  const [after, setAfter] = useState('')
  const reset = () => { setUrl(''); setLabel(''); setKind('other'); setNote(''); setRelation('related'); setOwner(''); setSince(''); setParent(''); setType(''); setColor(''); setIcon(''); setAfter(''); section.setError('') }
  const add = () => {
    const input: WorkRefInput = { url: url.trim(), label: label.trim(), kind, note: note.trim(), relation, ...(owner.trim() ? { owner: owner.trim() } : {}), ...(since.trim() ? { since: since.trim() } : {}), ...(parent ? { parent } : {}), ...(type.trim() ? { type: type.trim() } : {}), ...(color ? { color } : {}), ...(icon ? { icon } : {}), ...(after ? { depends_on: [after] } : {}) }
    // Adres yalnız "Dış" türünde (kişi, ekip, dış iş) boş olabilir; o zaman ad zorunludur.
    if (!input.url && !(kind === 'external' && input.label)) { section.setError(kind === 'external' ? 'Ad boş olamaz' : 'Adres boş olamaz'); return }
    if (since.trim() && !/^\d{4}-\d{2}-\d{2}(T.*)?$/.test(since.trim())) { section.setError('Tarih 2026-12-02 biçiminde olmalı'); return }
    void section.run({ add_refs: [input] }).then(ok => { if (ok) reset() })
  }
  return <div className={cn(asideCard, 'px-5')} data-testid="record-refs">
    <div className="mb-1 flex items-center justify-between gap-2"><h3 className={asideTitle}>Linkler</h3>{!section.editing && <button type="button" className={editLink} data-testid="record-refs-add" onClick={() => section.setEditing(true)}>+ Link ekle</button>}</div>
    {refs.length > 0
      ? <CollapsibleList items={ordered} limit={5} testId="record-refs" render={({ ref: reference, depth }) => <RefRow key={reference.ref_id ?? reference.url} reference={reference} depth={depth} refs={refs} save={save} />} />
      : !section.editing && <div className="flex items-center gap-1 text-[13px] leading-[19px] text-faint" data-testid="record-refs-empty">Henüz link yok<InfoTip text={EMPTY_HINT} label="Linkler nasıl dolar" /></div>}
    {section.editing && <form className="mt-2 grid gap-2" onSubmit={event => { event.preventDefault(); add() }}>
      <input className={textInput} value={url} placeholder={kind === 'external' ? 'Adres (isteğe bağlı)' : 'https://… ya da yerel yol'} data-testid="ref-url-input" onChange={event => setUrl(event.target.value)} autoFocus />
      <div className="grid grid-cols-[1fr_130px] gap-2 max-[620px]:grid-cols-1"><input className={textInput} value={label} placeholder="Ad" data-testid="ref-label-input" onChange={event => setLabel(event.target.value)} /><select className={textInput} value={kind} data-testid="ref-kind-select" onChange={event => setKind(event.target.value as WorkRefKind)}>{REF_KINDS.map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select></div>
      <input className={textInput} value={note} placeholder="Ne işe yarıyor" data-testid="ref-note-input" onChange={event => setNote(event.target.value)} />
      <RefStyleFields prefix="ref" type={type} color={color} icon={icon} onType={setType} onColor={setColor} onIcon={setIcon} />
      <select className={textInput} value={relation} aria-label="İlişki" data-testid="ref-relation-select" onChange={event => setRelation(event.target.value as WorkRefRelation)}>{REF_RELATIONS.map(([id, text]) => <option key={id} value={id}>{text}</option>)}</select>
      {refs.length > 0 && <select className={textInput} value={parent} aria-label="Bağlı olduğu" data-testid="ref-parent-select" onChange={event => setParent(event.target.value)}><option value="">Bağlı olduğu: doğrudan madde</option>{refs.map(candidate => <option key={candidate.ref_id ?? candidate.url} value={candidate.ref_id ?? candidate.url}>{`Altında: ${refTitle(candidate)}`}</option>)}</select>}
      {refs.length > 0 && <select className={textInput} value={after} aria-label="Şundan sonra" data-testid="ref-depends-select" onChange={event => setAfter(event.target.value)}><option value="">Şundan sonra: önkoşul yok</option>{refs.map(candidate => <option key={candidate.ref_id ?? candidate.url} value={candidate.ref_id ?? candidate.url}>{`Şundan sonra: ${refTitle(candidate)}`}</option>)}</select>}
      {relation === 'blocked_by' && <div className="grid grid-cols-2 gap-2 max-[620px]:grid-cols-1"><input className={textInput} value={owner} placeholder="Sahibi (ekip ya da rol)" data-testid="ref-owner-input" onChange={event => setOwner(event.target.value)} /><input className={textInput} value={since} placeholder="Ne zamandan beri (2026-12-02)" data-testid="ref-since-input" onChange={event => setSince(event.target.value)} /></div>}
      {section.error && <div className="text-[13px] text-red-text" role="alert" data-testid="ref-error">{section.error}</div>}
      <SectionEditorButtons busy={section.busy} onCancel={() => { section.setEditing(false); reset() }} testid="ref" />
    </form>}
  </div>
}

const STEP_STYLES: Record<WorkStepStatus, { dot: string; text: string; label: string }> = {
  done: { dot: 'bg-green-soft text-green-strong', text: 'text-muted', label: 'tamam' },
  current: { dot: 'bg-orange text-on-primary ring-4 ring-orange-soft', text: 'font-bold text-orange-text', label: 'şu an' },
  todo: { dot: 'border border-line-strong bg-surface text-muted', text: 'text-secondary', label: 'sırada' },
  skipped: { dot: 'bg-chip text-muted', text: 'text-muted line-through', label: 'atlandı' },
  blocked: { dot: 'bg-red text-on-primary', text: 'font-semibold text-red-text', label: 'bloklu' },
}

// STEP_COLLAPSE_AFTER bir gruptaki baştan tamamlanmış adım sayısı bunu aşarsa o adımlar tek satırda ("N adım tamamlandı") toplanır.
export const STEP_COLLAPSE_AFTER = 3
const STEP_GROUP_SEPARATOR = ' · '
const STEP_GROUP_MAX = 24

export interface StepRow { step: WorkStep; index: number; title: string }
export interface StepGroup { name: string; rows: StepRow[] }

// groupSteps adımları ardışık "<grup> · " öneklerine göre gruplar ("Faz 1 · Branch sync" -> grup "Faz 1", başlık "Branch sync"). Önek ilk " · "ten bölünür; aynı önekli en az
// iki ardışık adım grup olur, tek kalan ya da öneksiz adım adını olduğu gibi korur ve adsız ("") grupta durur. index adımın planındaki 0 tabanlı sırasıdır.
export function groupSteps(steps: WorkStep[]): StepGroup[] {
  const parsed = steps.map((step, index) => {
    const at = step.title.indexOf(STEP_GROUP_SEPARATOR)
    const prefix = at > 0 ? step.title.slice(0, at).trim() : ''
    const rest = at > 0 ? step.title.slice(at + STEP_GROUP_SEPARATOR.length).trim() : ''
    return { step, index, prefix: prefix && rest && prefix.length <= STEP_GROUP_MAX ? prefix : '', rest }
  })
  const groups: StepGroup[] = []
  for (let i = 0; i < parsed.length;) {
    let end = i + 1
    if (parsed[i].prefix) while (end < parsed.length && parsed[end].prefix === parsed[i].prefix) end++
    const run = parsed.slice(i, end)
    if (run[0].prefix && run.length >= 2) groups.push({ name: run[0].prefix, rows: run.map(row => ({ step: row.step, index: row.index, title: row.rest })) })
    else {
      const rows = run.map(row => ({ step: row.step, index: row.index, title: row.step.title }))
      const last = groups[groups.length - 1]
      if (last && last.name === '') last.rows.push(...rows)
      else groups.push({ name: '', rows })
    }
    i = end
  }
  return groups
}

// leadingDone baştan kesintisiz tamamlanmış adım sayısıdır.
const leadingDone = (rows: StepRow[]) => { let n = 0; while (n < rows.length && rows[n].step.status === 'done') n++; return n }

function StepItem({ row, last }: { row: StepRow; last: boolean }) {
  const { step, index, title } = row
  const style = STEP_STYLES[step.status]
  const href = step.url ? safeHref(step.url) : null
  const text = <span className={cn('text-[13px] leading-[18px] [overflow-wrap:anywhere]', style.text)}>{title}</span>
  return <li className={cn('relative min-w-0 rounded-lg py-1.5 pr-3 pl-10', step.status === 'current' && 'bg-orange-soft/60')} data-testid={`work-step-${step.id}`} data-status={step.status} aria-current={step.status === 'current' ? 'step' : undefined} title={step.note || style.label}>
    {!last && <span className="absolute top-[30px] -bottom-1.5 left-[19px] w-px bg-line-strong" aria-hidden="true" data-testid="work-step-connector" />}
    <span className={cn('absolute top-1.5 left-2 flex size-6 items-center justify-center rounded-full text-[11px] font-bold', style.dot)} aria-hidden="true">{step.status === 'done' ? '✓' : index + 1}</span>
    <span className="block">{href ? <a href={href} target="_blank" rel="noopener noreferrer" className="hover:underline">{text}</a> : text}{step.status === 'current' && <span className="ml-2 rounded-full border border-orange-border bg-orange-soft px-1.5 py-px align-middle text-[10px] leading-4 font-bold text-orange-text" data-testid="work-step-now">şu an</span>}</span>
    <span className="sr-only"> ({style.label})</span>
  </li>
}

function StepGroupList({ group }: { group: StepGroup }) {
  const [open, setOpen] = useState(false)
  const uid = useId()
  const headingId = `${uid}-heading`
  const listId = `${uid}-list`
  const done = group.rows.filter(row => row.step.status === 'done').length
  const lead = leadingDone(group.rows)
  const foldable = lead > STEP_COLLAPSE_AFTER
  const collapsed = foldable && !open
  const visible = collapsed ? group.rows.slice(lead) : group.rows
  return <div className="flex flex-col gap-1" data-testid={group.name ? `work-step-group-${group.name}` : undefined}>
    {group.name && <h3 id={headingId} className="m-0 flex items-baseline gap-1.5 text-[12px] font-bold text-strong" data-testid="work-step-group-heading">{group.name}<span className="font-semibold text-muted"> · {done}/{group.rows.length}</span></h3>}
    <ol id={listId} className="m-0 flex list-none flex-col p-0" aria-labelledby={group.name ? headingId : undefined} aria-label={group.name ? undefined : 'Adımlar'}>
      {foldable && <li className="relative min-w-0 py-1.5 pr-3 pl-10">
        {visible.length > 0 && <span className="absolute top-[30px] -bottom-1.5 left-[19px] w-px bg-line-strong" aria-hidden="true" data-testid="work-step-connector" />}
        <span className={cn('absolute top-1.5 left-2 flex size-6 items-center justify-center rounded-full text-[11px] font-bold', STEP_STYLES.done.dot)} aria-hidden="true">✓</span>
        <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[13px] leading-[18px] text-muted hover:text-strong hover:underline focus-visible:outline-2 focus-visible:outline-blue" aria-expanded={!collapsed} aria-controls={listId} data-testid="work-steps-toggle" onClick={() => setOpen(value => !value)}>{collapsed ? `${lead} adım tamamlandı` : 'tamamlananları gizle'}</button>
      </li>}
      {visible.map((row, i) => <StepItem key={row.step.id} row={row} last={i === visible.length - 1} />)}
    </ol>
  </div>
}

// StepsBar maddenin kendi planıdır (Jira fazından bağımsız): dikey bir adım listesi; "<grup> · " önekli adımlar başlık altında toplanır, şu anki adım turuncu ve etiketli,
// çok sayıda tamamlanmış adım tek satıra katlanır; adresi olan adım yeni sekmede açılır. Liste tek sütundur (en çok 720 px): grupların adım sayısı farklıdır, iki sütun
// hizasızlık ve bağlantı çizgisi karışıklığı getirirdi, uzun başlıklar da dar sütunda fazla kırılırdı.
export function StepsBar({ steps }: { steps: WorkStep[] }) {
  if (!steps.length) return null
  const current = steps.find(step => step.status === 'current')
  return <section className="flex max-w-[720px] flex-col gap-2" aria-label="Adımlar" data-testid="work-steps">
    <div className="flex items-baseline gap-2 text-[12px] font-bold tracking-[.04em] text-muted uppercase">Adımlar{current && <span className="font-semibold tracking-normal text-orange-text normal-case" data-testid="work-steps-summary">Adım {current.position}/{steps.length} · {current.title}</span>}</div>
    <div className="flex flex-col gap-3">
      {groupSteps(steps).map((group, i) => <StepGroupList key={`${group.name}:${i}`} group={group} />)}
    </div>
  </section>
}

// PhaseSelector AgentShell fazını seçtirir: boş seçenek fazı Jira durumundan türetir. Seçim kaynağı "user" olarak yazılır (PUT); hata satırda gösterilir.
function PhaseSelector({ item, onChange }: { item: { agentshell_phase?: WorkPhase | ''; jira_phase?: WorkPhase; jira_phase_label?: string; status?: string }; onChange: (phase: WorkPhase | '') => Promise<unknown> }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const change = (value: WorkPhase | '') => {
    setBusy(true); setError('')
    onChange(value).catch((reason: unknown) => setError(reason instanceof Error ? reason.message : 'Faz yazılamadı')).finally(() => setBusy(false))
  }
  const jiraLabel = item.jira_phase ? PHASE_LABELS[item.jira_phase] : item.jira_phase_label
  const jira = item.status ? `${item.status} · ${jiraLabel ?? ''}`.replace(/ · $/, '') : (jiraLabel ?? 'Durum bilinmiyor')
  return <div className="flex !basis-auto flex-wrap items-center gap-x-3 gap-y-1.5 text-[13px]" data-testid="work-phase-control">
    <label className="flex items-center gap-2 font-semibold text-secondary">Faz
      <select className={cn(fieldControl, fieldSmall, 'w-auto min-w-[200px] font-normal')} value={item.agentshell_phase ?? ''} disabled={busy} data-testid="work-phase-select" onChange={event => change(event.target.value as WorkPhase | '')}>
        <option value="">{`Jira'dan türet (${jira})`}</option>
        {SELECTABLE_PHASES.map(phase => <option key={phase} value={phase}>{PHASE_LABELS[phase]}</option>)}
      </select>
    </label>
    <span className="text-muted">{item.agentshell_phase ? 'AgentShell fazı elle seçildi; Jira durumunu değiştirmez.' : 'Faz Jira durumundan geliyor.'}</span>
    {error && <span className="text-red-text" role="alert" data-testid="work-phase-error">{error}</span>}
  </div>
}

// ActivitySection Yolculuk'un yanındaki Aktivite bölümüdür: konuşma süzgeci çipleri ve gün gün çizelge, daha eski olaylar sayfalanır.
function ActivitySection({ entries, itemKey, agents, session, onFilter, now, complete, hasMore, onMore, screenshotHref }: { entries: TimelineEntry[]; itemKey: string; agents: AgentSession[]; session: string; onFilter: (id: string) => void; now: Date; complete: boolean; hasMore: boolean; onMore: () => Promise<unknown>; screenshotHref?: (event: AgentEvent) => string }) {
  // Kayan alan boş kalmasın: ilk sayfa alanı doldurmuyorsa ve daha eski sayfa varsa kaynak tükenene ya da alan dolana kadar kendiliğinden okunur; kullanıcı aşağı
  // kaydırdıkça (alt kenara 240 px kala) sonraki sayfa gelir. "Daha eski olaylar" düğmesi yedek olarak altta kalır (ör. otomatik okuma hata verdiyse).
  const scrollRef = useRef<HTMLDivElement>(null)
  const loading = useRef(false)
  const fetchMore = useCallback(async () => {
    if (loading.current) return
    loading.current = true
    try { await onMore() } finally { loading.current = false }
  }, [onMore])
  useEffect(() => {
    const area = scrollRef.current
    // Yerleşim yoksa (clientHeight 0) alan ölçülemez; otomatik doldurma yalnız gerçek yerleşimde çalışır.
    if (!area || !hasMore || area.clientHeight === 0) return
    // Alan dolmadıysa ya da alt kenara 240 px'ten yakınsa bir sayfa daha okunur (art arda gelen okuma olayları aynı satırda birleştiği için içerik uzamasa da sayfa ilerler).
    if (area.scrollHeight - area.scrollTop - area.clientHeight < 240) void fetchMore()
  }, [entries, hasMore, fetchMore])
  // İçerik alanı 880 px ve genişse (pencere genişliği değil, kenar çubuğu açık ya da kapalı fark etmez) kart Yolculuk'la aynı yüksekliktedir (h-0 + min-h-full: kendi içeriği satır yüksekliğini belirlemez) ve satırlar kartın içinde kayar;
  // dar alanda doğal yükseklikte, en çok 560 px'lik kayan bir alandır. "Daha eski olaylar" kayan alanın altında, her an görünür durur.
  return <section className={cn(card, 'flex min-h-[320px] flex-col gap-3 px-6 py-5 @[880px]:h-0 @[880px]:min-h-full')} data-testid="work-activity">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="min-w-0"><h3 className="m-0 text-[16px] leading-6 font-bold">Aktivite</h3><p className="m-0 text-[13px] leading-[19px] text-muted">Maddede olan her şey: sohbetlerin işleri, kayıt güncellemeleri ve Jira geçişleri; en yeni üstte.</p></div>
      {agents.length > 0 && <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Konuşmaya göre süz" data-testid="work-activity-filter">
        {agents.map(agent => <button key={agent.id} type="button" aria-pressed={session === agent.id} data-testid={`activity-filter-${agent.id}`} className={cn('inline-flex h-7 max-w-[200px] cursor-pointer items-center gap-1.5 rounded-full border px-2.5 text-[12px] font-semibold', session === agent.id ? 'border-strong bg-hover text-strong' : 'border-line bg-surface text-secondary hover:bg-hover')} onClick={() => onFilter(agent.id)}><span className="size-2 shrink-0 rounded-full" style={{ backgroundColor: agentColor(agent) }} /><span className="truncate">{agent.title.trim() || shortId(agent.id)}</span></button>)}
      </div>}
    </div>
    <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto pr-1 @max-[879px]:max-h-[560px]" data-testid="work-activity-scroll" onScroll={event => { const area = event.currentTarget; if (hasMore && area.scrollHeight - area.scrollTop - area.clientHeight < 240) void fetchMore() }}>
      <ItemTimeline entries={entries} itemKey={itemKey} agents={agents} now={now} complete={complete} screenshotHref={screenshotHref} />
    </div>
    {hasMore && <button type="button" className={cn(button, 'self-start')} data-testid="work-events-more" onClick={() => void fetchMore()}>Daha eski olaylar</button>}
  </section>
}

// WorkItemPage madde sayfasıdır: başlık, faz çubuğu, kayıt bölümleri, konuşma satırları (tıklayınca çizelgeyi o konuşmaya daraltır, yeniden tıklayınca kaldırır) ve gün gün çizelge.
// refreshToken değişince (agent olayları) madde ve çizelgenin ilk sayfası yeniden okunur.
// mergeTimelineEntries sonraki sayfayı listeye ekler ve zaten görünen satırları (kimliğe göre) atar: kaydırma, otomatik doldurma ve düğme aynı imleçle
// art arda istek atabildiğinden aynı sayfa iki kez gelirse satırlar ikilenmez. Yeni satır yoksa aynı liste döner (gereksiz yeniden çizim olmaz).
export function mergeTimelineEntries(current: TimelineEntry[], incoming: TimelineEntry[]): TimelineEntry[] {
  const seen = new Set(current.map(entry => entry.id))
  const fresh = incoming.filter(entry => !seen.has(entry.id))
  return fresh.length ? [...current, ...fresh] : current
}

export function WorkItemPage({ api, itemKey, refreshToken = 0, onChanged, onOpenChat, onNewChat, onOpenItem, onMapStatus, titleOf, now = new Date(), screenshotHref }: { api: Pick<AgentShellApi, 'getWorkItem' | 'workItemTimeline' | 'updateWorkItem'> & Partial<FollowUpApi & PagesApi>; itemKey: string; refreshToken?: number; onChanged?: () => void; onOpenChat?: (agent: WorkAgent) => void; onNewChat?: () => void; onOpenItem?: (key: string) => void; onMapStatus?: () => void; titleOf?: (key: string) => string | undefined; now?: Date; screenshotHref?: (event: AgentEvent) => string }) {
  const [detail, setDetail] = useState<WorkItemDetail | null>(null)
  const [entries, setEntries] = useState<TimelineEntry[]>([])
  const [next, setNext] = useState('')
  const [session, setSession] = useState('')
  const [error, setError] = useState('')
  const [edits, setEdits] = useState(0)
  const [siblings, setSiblings] = useState<string[]>([])
  const [notice, setNotice] = useState('')
  // Küme düğümü ya da Kod şeridi bir link listesinin ayrıntı panelini açar (aynı anda tek panel).
  const [refPanel, setRefPanel] = useState<RefPanelState | null>(null)
  useEffect(() => {
    let cancelled = false
    api.getWorkItem(itemKey).then(value => { if (!cancelled) { setDetail(value); setError('') } }).catch((reason: unknown) => { if (!cancelled) setError((reason as { status?: number } | null)?.status === 404 || (reason instanceof Error && /not found|bulunamad/i.test(reason.message)) ? 'Madde bulunamadı' : reason instanceof Error ? reason.message : 'Madde okunamadı') })
    return () => { cancelled = true }
  }, [api, itemKey, refreshToken])
  // Kardeşler: üst maddenin çocukları (kendisi hariç). Üst madde okunamazsa (panoda yoksa) kardeş gösterilmez.
  const parentKey = detail?.item.parent_key
  useEffect(() => {
    let cancelled = false
    if (!parentKey) { setSiblings([]); return }
    api.getWorkItem(parentKey).then(parent => { if (!cancelled) setSiblings(parent.children.filter(key => key !== itemKey)) }).catch(() => { if (!cancelled) setSiblings([]) })
    return () => { cancelled = true }
  }, [api, itemKey, parentKey])
  // Sayfalama durumu ref'lerdedir (React yeniden çizmeden önce de doğru olsun): nextRef bir sayfa inince eşzamanlı güncellenen imleç, generation madde, süzgeç ya da
  // yenileme değişince artan sayaç (eski yanıt yeni listeye karışmasın), inflight uçuştaki tek "daha eski" isteği.
  const nextRef = useRef('')
  const generation = useRef(0)
  const inflight = useRef<Promise<unknown> | null>(null)
  useEffect(() => {
    const mine = ++generation.current
    nextRef.current = ''
    inflight.current = null
    api.workItemTimeline(itemKey, { session: session || undefined, limit: TIMELINE_PAGE }).then(page => { if (mine === generation.current) { nextRef.current = page.next_cursor; setEntries(page.entries); setNext(page.next_cursor) } }).catch(() => undefined)
  }, [api, itemKey, session, refreshToken, edits])
  const reload = useCallback(() => { void api.getWorkItem(itemKey).then(setDetail).catch(() => undefined) }, [api, itemKey])
  // Kayıt düzenlemesi sunucuya yazılır, dönen madde sayfaya konur ve çizelgenin ilk sayfası (yeni güncelleme satırı için) yenilenir.
  const save = useCallback(async (patch: WorkItemPatch) => {
    const next = await api.updateWorkItem(itemKey, patch)
    setDetail(next)
    setEdits(count => count + 1)
    onChanged?.()
  }, [api, itemKey, onChanged])
  // Daha eski sayfa: aynı anda tek istek uçar (ikinci çağrı aynı vaadi alır), imleç ref'ten okunur ve boş sayfa geçmişi bitmiş sayar (otomatik doldurma sonsuz dönmesin).
  // Madde, süzgeç ya da yenileme istek sürerken değiştiyse gelen yanıt atılır.
  const more = useCallback((): Promise<unknown> => {
    if (inflight.current) return inflight.current
    const cursor = nextRef.current
    if (!cursor) return Promise.resolve()
    const mine = generation.current
    const request: Promise<unknown> = api.workItemTimeline(itemKey, { cursor, session: session || undefined, limit: TIMELINE_PAGE }).then(page => {
      if (mine !== generation.current) return
      nextRef.current = page.entries.length ? page.next_cursor : ''
      setEntries(current => mergeTimelineEntries(current, page.entries))
      setNext(nextRef.current)
    }).catch(() => undefined).finally(() => { if (inflight.current === request) inflight.current = null })
    inflight.current = request
    return request
  }, [api, itemKey, session])
  const toggle = (id: string) => setSession(current => current === id ? '' : id)
  // Yerel yol düğümü tarayıcıda açılamaz: yol panoya kopyalanır ve kısa bir bildirim gösterilir.
  const copyPath = useCallback((text: string) => {
    void navigator.clipboard.writeText(text).then(() => setNotice(`Yol kopyalandı: ${text}`), () => setNotice('Pano kullanılamadı: yol kopyalanamadı'))
    window.setTimeout(() => setNotice(''), 3500)
  }, [])
  const agents = useMemo(() => (detail?.conversations ?? []).map(conversation => conversation.agent), [detail])
  if (!detail) return <section className={cn(card, 'p-6 text-center text-[13px] text-muted')} data-testid="work-item-page"><span data-testid={error === 'Madde bulunamadı' ? 'work-item-missing' : undefined}>{error ? (error === 'Madde bulunamadı' ? `Madde bulunamadı: ${itemKey}` : error) : 'Yükleniyor…'}</span></section>
  const item = detail.item
  const network = buildItemNetwork({ item, refs: detail.refs, conversations: detail.conversations, children: detail.children, siblings, issueTypes: detail.issue_types, journey: detail.journey, steps: detail.steps, titleOf, now, onOpenItem, onCopy: copyPath, onOpenRefs: (title, refs) => setRefPanel({ title, refs }), onOpenChat: onOpenChat ? id => { const found = detail.conversations.find(conversation => conversation.agent.id === id); if (found) onOpenChat(found.agent) } : undefined })
  const lanes = journeyLanes({ item, refs: detail.refs, blockedBy: detail.record.blocked_by, journey: detail.journey, blockedPeriods: detail.blocked_periods, steps: detail.steps, now })
  const meta = [item.parent_key && `üst madde ${item.parent_key}`, detail.children.length > 0 && `alt maddeler ${detail.children.join(', ')}`].filter(Boolean)
  return <div className="flex flex-col gap-5 pt-4" data-testid="work-item-page">
    <header className="flex flex-wrap items-start justify-between gap-4">
      <div className="flex min-w-0 flex-[999_1_560px] flex-col gap-2.5">
        <div className="flex items-start gap-1.5"><h1 className="m-0 text-[28px] leading-9 font-bold tracking-[-0.01em] [overflow-wrap:anywhere] max-[620px]:text-[22px] max-[620px]:leading-7" data-testid="work-item-title">{item.key} · {item.title || 'Başlıksız madde'}</h1><StarButton kind="item" id={item.key} title={item.title || item.key} className="[&_svg]:size-5" /></div>
        <div className="flex flex-wrap items-center gap-2 text-[13px] text-muted">
          <span className={cn('rounded-full px-2.5 py-0.5 text-[12px] leading-5 font-semibold', item.status ? 'bg-amber-soft text-amber-text' : 'bg-chip text-muted')} data-testid="work-item-status" title={phaseMismatchText(item)}>{phaseMismatchText(item) || item.status || 'Durum bilinmiyor'}</span>
          {item.status_unmapped && (onMapStatus
            ? <button type="button" className={cn(chipButton, 'cursor-pointer bg-amber-soft px-2.5 text-[12px] text-amber-text hover:underline')} data-testid="status-unmapped" title="Ayarlar'da bu durum adını bir faza eşle" onClick={onMapStatus}>Bilinmeyen statü · eşle</button>
            : <span className={cn(chipButton, 'bg-amber-soft px-2.5 text-[12px] text-amber-text')} data-testid="status-unmapped">Bilinmeyen statü</span>)}
          {item.blocked && <span className="inline-flex items-center gap-1.5 rounded-full bg-red-soft px-2.5 py-0.5 text-[12px] leading-5 font-bold text-red-text"><span className="size-[7px] rounded-full bg-red" />Bloklu</span>}
          {!item.blocked && detail.waiting_reason && <span className="rounded-full bg-amber-soft px-2.5 py-0.5 text-[12px] leading-5 font-semibold text-amber-text" data-testid="work-item-waiting">{detail.waiting_reason}</span>}
          {meta.map(part => <span key={String(part)}>{part}</span>)}
          <ItemDatesBlock detail={detail} save={save} now={now} />
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        {item.url && <a className={button} href={item.url} target="_blank" rel="noreferrer" data-testid="work-item-jira">Jira'da aç <ExternalLink className="!size-4" /></a>}
        {onNewChat && <button type="button" className={cn(button, buttonPrimary)} data-testid="work-item-new-chat" onClick={onNewChat}><MessageSquarePlus /> Yeni sohbet</button>}
      </div>
    </header>
    <PhaseBar phase={item.phase} durations={detail.phase_durations} labels />
    {/* Çocuklar tam satırdır; yalnız faz seçimi ve "Blokaj ekle" aynı satırı paylaşır (basis-auto). Genişlik değil basis: içerideki pencere (RefDetailsPanel) kendi eninde kalsın. */}
    <div className="flex flex-wrap items-center gap-5 *:min-w-0 *:basis-full" data-testid="work-record">
      <section className={cn(card, 'grid grid-cols-1 overflow-hidden @[640px]:grid-cols-2')}>
        <RecordText label="Durum" field="status_note" value={detail.record.status_note} save={save} testid="record-status" />
        <RecordText label="Sıradaki" field="next_step" value={detail.record.next_step} save={save} rows={3} testid="record-next" className="border-t border-line-soft bg-green-soft/40 @[640px]:border-t-0 @[640px]:border-l" />
      </section>
      <PhaseSelector item={item} onChange={phase => save({ phase })} />
      <RecordBlocked blockedBy={detail.record.blocked_by} reason={item.blocked_reason ?? ''} blocked={item.blocked} blockerRef={detail.refs.find(ref => refRelation(ref) === 'blocked_by')} itemKey={item.key} itemTitle={item.title} save={save} />
      <StepsBar steps={detail.steps ?? []} />
      {refPanel && <RefDetailsPanel state={refPanel} allRefs={detail.refs} conversations={detail.conversations} now={now} onClose={() => setRefPanel(null)} />}
      <div className="grid items-start gap-5 @[880px]:grid-cols-2 @[880px]:items-stretch" data-testid="work-journey-activity">
        <JourneyPanel lanes={lanes} summary={journeySummary(detail.journey, detail.refs)} onOpenRefs={(lane, focus) => setRefPanel({ title: `Merge request'ler (${lane.refs?.length ?? 0})`, refs: lane.refs ?? [], focus, event: lane.event })} />
        <ActivitySection entries={entries} itemKey={itemKey} agents={agents} session={session} onFilter={toggle} now={now} complete={!next} hasMore={!!next} onMore={more} screenshotHref={screenshotHref} />
      </div>
      <ItemNetworkPanel key={`network-${item.key}`} network={network} notice={notice} />
      <div className="grid items-start gap-5 @[960px]:grid-cols-[minmax(0,1fr)_minmax(320px,380px)]">
        <div className="flex min-w-0 flex-col gap-5">
          <RecordText label="Açık konular" field="open_points" value={detail.record.open_points} save={save} rows={5} testid="record-open" />
          <RecordText label="Ayrıntılar" field="details" value={detail.record.details} save={save} rows={10} collapsible testid="record-details" />
        </div>
        <aside className="flex min-w-0 flex-col gap-5">
          {api.addFollowUp && api.actFollowUp && <FollowUpSection itemKey={item.key} items={detail.follow_ups ?? []} api={api as FollowUpApi} now={now} chats={detail.conversations.map(conversation => conversation.agent.id)} onOpenChat={onOpenChat ? id => { const found = detail.conversations.find(conversation => conversation.agent.id === id); if (found) onOpenChat(found.agent) } : undefined} onChanged={reload} />}
          {api.loungePage && <PagesSection key={`pages-${item.key}`} pages={detail.pages ?? []} api={api as PagesApi} onChanged={reload} />}
          <RecordRefs refs={detail.refs} save={save} />
          <section className={asideCard} data-testid="work-conversations">
            <div className="mb-1 flex items-center gap-2 px-5"><h3 className={asideTitle}>Konuşmalar</h3><span className={countPill}>{detail.conversations.length}</span></div>
            {detail.conversations.length
              ? <CollapsibleList items={detail.conversations} limit={5} testId="work-conversations" className="mx-5" render={conversation => <ConversationRow key={conversation.agent.id} conversation={conversation} selected={session === conversation.agent.id} onToggle={toggle} onOpen={onOpenChat} now={now} />} />
              : <div className="px-5 py-2 text-[13px] text-faint">Bu maddeye bağlı konuşma yok.</div>}
          </section>
        </aside>
      </div>
    </div>
  </div>
}

// ---- Durum eşlemesi (Ayarlar) ----

interface PhaseMapRow { id: number; name: string; phase: WorkPhase }

const phaseMapRows = (map: Record<string, string>): PhaseMapRow[] =>
  Object.entries(map)
    .map(([name, phase], index) => ({ id: index, name, phase: phase as WorkPhase }))
    .sort((a, b) => SELECTABLE_PHASES.indexOf(a.phase) - SELECTABLE_PHASES.indexOf(b.phase) || a.name.localeCompare(b.name, 'tr'))

// phaseMapProblem tabloyu kaydetmeden önce kontrol eder: boş ad ya da aynı adın (büyük küçük harf önemsiz) iki kez yazılması hatadır.
export function phaseMapProblem(rows: { name: string }[]): string {
  const seen = new Set<string>()
  for (const row of rows) {
    const key = row.name.trim().toLowerCase()
    if (!key) return 'Durum adı boş olamaz'
    if (seen.has(key)) return `"${row.name.trim()}" iki kez yazılmış`
    seen.add(key)
  }
  return ''
}

// PhaseMapSetting Jira durum adı -> faz eşlemesini düzenletir (work_item_phase_map). İlk değer yerleşik adlardır; tablodan çıkarılan ad "bilinmeyen statü" olur
// ve kategoriye düşer. Yalnız panelden yazılır (konuşmalar bu ayarı değiştiremez).
export function PhaseMapSetting({ api, onSaved }: { api: Partial<Pick<AgentShellApi, 'getSettings' | 'updateSettings'>>; onSaved?: () => void }) {
  const [rows, setRows] = useState<PhaseMapRow[]>([])
  const [saved, setSaved] = useState('')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ tone: 'ok' | 'error'; text: string } | null>(null)
  const signature = (list: { name: string; phase: string }[]) => JSON.stringify(list.map(row => [row.name.trim(), row.phase]).sort())
  useEffect(() => {
    let cancelled = false
    void api.getSettings?.().then(settings => { if (cancelled) return; const next = phaseMapRows(settings.work_item_phase_map ?? {}); setRows(next); setSaved(signature(next)) }).catch(() => undefined)
    return () => { cancelled = true }
  }, [api])
  const problem = phaseMapProblem(rows)
  const dirty = signature(rows) !== saved
  const nextID = () => rows.reduce((max, row) => Math.max(max, row.id), 0) + 1
  const save = async () => {
    if (!api.updateSettings || problem) return
    setBusy(true); setMessage(null)
    try {
      const settings = await api.updateSettings({ work_item_phase_map: Object.fromEntries(rows.map(row => [row.name.trim(), row.phase])) })
      const next = phaseMapRows(settings.work_item_phase_map ?? {})
      setRows(next); setSaved(signature(next))
      setMessage({ tone: 'ok', text: 'Eşleme kaydedildi' })
      onSaved?.()
    } catch (reason) { setMessage({ tone: 'error', text: reason instanceof Error ? reason.message : 'Kaydedilemedi' }) } finally { setBusy(false) }
  }
  return <div className="flex flex-col gap-3 px-6 py-5 max-[620px]:px-4" data-testid="phase-map">
    <p className="m-0 text-[13px] leading-[19px] text-muted">Jira durum adı hangi faza denk geliyor? Tahta ve faz çubuğu bunu kullanır. Tabloda olmayan bir ad kartta "Bilinmeyen statü" olarak işaretlenir ve Jira kategorisine göre yerleşir.</p>
    <ul className="m-0 flex list-none flex-col gap-2 p-0">
      {rows.map(row => <li key={row.id} className="flex flex-wrap items-center gap-2" data-testid="phase-map-row">
        <input className={cn(fieldControl, fieldSmall, 'min-w-48 flex-1')} aria-label="Durum adı" value={row.name} placeholder="Jira durum adı" data-testid="phase-map-name" onChange={event => { setMessage(null); setRows(list => list.map(item => item.id === row.id ? { ...item, name: event.target.value } : item)) }} />
        <select className={cn(fieldControl, fieldSmall, 'w-40')} aria-label={`${row.name || 'Durum'} fazı`} value={row.phase} data-testid="phase-map-phase" onChange={event => { setMessage(null); setRows(list => list.map(item => item.id === row.id ? { ...item, phase: event.target.value as WorkPhase } : item)) }}>
          {SELECTABLE_PHASES.map(phase => <option key={phase} value={phase}>{PHASE_LABELS[phase]}</option>)}
        </select>
        <button type="button" className={cn(button, buttonSmall, buttonDangerSubtle)} aria-label={`${row.name || 'Satırı'} kaldır`} data-testid="phase-map-remove" onClick={() => { setMessage(null); setRows(list => list.filter(item => item.id !== row.id)) }}>Kaldır</button>
      </li>)}
    </ul>
    <div className="flex flex-wrap items-center gap-2">
      <button type="button" className={button} data-testid="phase-map-add" onClick={() => { setMessage(null); setRows(list => [...list, { id: nextID(), name: '', phase: 'todo' }]) }}><Plus /> Durum ekle</button>
      <button type="button" className={cn(button, buttonPrimary)} data-testid="phase-map-save" disabled={busy || !dirty || !!problem || !api.updateSettings} onClick={() => void save()}>Kaydet</button>
      {problem && <span className="text-[13px] text-red-text" role="alert" data-testid="phase-map-problem">{problem}</span>}
      {message && <span className={cn('text-[13px]', message.tone === 'ok' ? 'text-green-strong' : 'text-red-text')} role={message.tone === 'ok' ? 'status' : 'alert'} data-testid="phase-map-message">{message.text}</span>}
    </div>
  </div>
}

// ---- Sprintler (Ayarlar) ----

interface SprintRow { id: string; name: string; start: string; end: string; current: boolean }

// sprintOverridesOf satırlardan yalnız varsayılandan farklı olanları değişiklik olarak çıkarır (varsayılana dönen satır kaydedilmez).
export function sprintOverridesOf(rows: Pick<SprintRow, 'id' | 'name' | 'start' | 'end'>[]): Record<string, SprintOverride> {
  const out: Record<string, SprintOverride> = {}
  for (const row of rows) {
    const base = defaultSprint(row.id)
    const override: SprintOverride = {}
    if (row.name.trim() && row.name.trim() !== base.name) override.name = row.name.trim()
    if (row.start && row.start !== base.start) override.start = row.start
    if (row.end && row.end !== base.end) override.end = row.end
    if (Object.keys(override).length) out[row.id] = override
  }
  return out
}

// SprintSettings Ayarlar'ın "Sprintler" bölümüdür: son altı ay, bu ay ve gelecek üç ay; ad ve tarihler düzenlenir, "Varsayılana dön" takvim ayına döndürür.
// Yalnız panelden yazılır. Kaydedince tahta yeniden okunur (onSaved).
export function SprintSettings({ api, onSaved }: { api: Pick<AgentShellApi, 'workSprints' | 'updateSettings' | 'getSettings'>; onSaved?: () => void }) {
  const [rows, setRows] = useState<SprintRow[]>([])
  const [saved, setSaved] = useState('')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ tone: 'ok' | 'error'; text: string } | null>(null)
  const load = useCallback(async () => {
    const list = await api.workSprints()
    const next = list.map(item => ({ id: item.id, name: item.name, start: item.start, end: item.end, current: item.current }))
    setRows(next); setSaved(JSON.stringify(sprintOverridesOf(next)))
  }, [api])
  useEffect(() => { void load().catch(() => undefined) }, [load])
  const overrides = sprintOverridesOf(rows)
  const dirty = JSON.stringify(overrides) !== saved
  const invalid = rows.find(row => row.start && row.end && row.start > row.end)
  const edit = (id: string, patch: Partial<SprintRow>) => { setMessage(null); setRows(list => list.map(row => row.id === id ? { ...row, ...patch } : row)) }
  const save = async () => {
    setBusy(true); setMessage(null)
    try {
      await api.updateSettings({ work_sprints: overrides })
      await load()
      setMessage({ tone: 'ok', text: 'Sprintler kaydedildi' })
      onSaved?.()
    } catch (reason) { setMessage({ tone: 'error', text: reason instanceof Error ? reason.message : 'Kaydedilemedi' }) } finally { setBusy(false) }
  }
  return <div className="flex flex-col gap-3 px-6 py-5 max-[620px]:px-4" data-testid="sprint-settings">
    <p className="m-0 text-[13px] leading-[19px] text-muted">Sprintler takvim aylarıdır (yerel saat). Adı ya da tarihleri değiştirebilirsin; Work items tahtası ve liste seçilen sprinte göre süzülür. Bir madde, sprintte bir şey olduysa ya da o sırada açıksa o sprintte sayılır.</p>
    <ul className="m-0 flex list-none flex-col gap-2 p-0">
      {rows.map(row => {
        const base = defaultSprint(row.id)
        const changed = row.name !== base.name || row.start !== base.start || row.end !== base.end
        return <li key={row.id} className="flex flex-wrap items-center gap-2" data-testid={`sprint-row-${row.id}`}>
          <input className={cn(fieldControl, fieldSmall, 'min-w-44 flex-1')} aria-label={`${row.id} adı`} value={row.name} data-testid="sprint-name" onChange={event => edit(row.id, { name: event.target.value })} />
          <input type="date" className={cn(fieldControl, fieldSmall, 'w-40')} aria-label={`${row.name} başlangıcı`} value={row.start} data-testid="sprint-start" onChange={event => edit(row.id, { start: event.target.value })} />
          <input type="date" className={cn(fieldControl, fieldSmall, 'w-40')} aria-label={`${row.name} bitişi`} value={row.end} data-testid="sprint-end" onChange={event => edit(row.id, { end: event.target.value })} />
          {row.current && <span className="rounded-full bg-green-soft px-2 py-0.5 text-[11px] font-semibold text-green-strong">bu sprint</span>}
          <button type="button" className={cn(button, buttonSmall)} disabled={!changed} data-testid="sprint-reset" onClick={() => edit(row.id, { name: base.name, start: base.start, end: base.end })}>Varsayılana dön</button>
        </li>
      })}
    </ul>
    <div className="flex flex-wrap items-center gap-2">
      <button type="button" className={cn(button, buttonPrimary)} data-testid="sprint-save" disabled={busy || !dirty || !!invalid} onClick={() => void save()}>Kaydet</button>
      {invalid && <span className="text-[13px] text-red-text" role="alert" data-testid="sprint-problem">{invalid.name}: başlangıç bitişten sonra olamaz</span>}
      {message && <span className={cn('text-[13px]', message.tone === 'ok' ? 'text-green-strong' : 'text-red-text')} role={message.tone === 'ok' ? 'status' : 'alert'} data-testid="sprint-message">{message.text}</span>}
    </div>
  </div>
}

// ---- Maddeye bağla ----

const modalShell = cn(baseModalShell, 'w-[min(460px,calc(100vw-28px))]')
const KEY_PATTERN = /^[A-Z][A-Z0-9]+-\d+$/

// linkErrorText 409'u kullanıcının yapacağı işle anlatır; diğer hatalar sunucunun mesajıyla gösterilir.
export function linkErrorText(error: unknown): string {
  if ((error as { status?: number } | null)?.status === 409) return 'Bu sohbet takipte değil; önce /agentshell:track yaz.'
  return error instanceof Error ? error.message : 'Bağlanamadı'
}

// LinkWorkItemDialog bir konuşmayı elle bir maddeye bağlar. Öneriler tahtadaki maddelerdir; canRemove açıkken "Bağlantıyı kaldır" açık bağı temizler.
export function LinkWorkItemDialog({ agent, suggestions, canRemove, onClose, onLink }: { agent: Pick<AgentSession, 'id' | 'title' | 'work_item'>; suggestions: { key: string; title: string }[]; canRemove?: boolean; onClose: () => void; onLink: (key: string) => Promise<void> }) {
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const key = value.trim().toUpperCase()
  const shown = suggestions.filter(item => !key || item.key.includes(key) || item.title.toLowerCase().includes(value.trim().toLowerCase())).slice(0, 6)
  const removable = canRemove ?? !!agent.work_item
  const submit = async (next: string) => {
    if (next && !KEY_PATTERN.test(next)) { setError('Madde anahtarı HOT-123 biçiminde olmalı.'); return }
    setBusy(true); setError('')
    try { await onLink(next); onClose() } catch (reason) { setError(linkErrorText(reason)); setBusy(false) }
  }
  return <><button className={modalScrim} aria-label="Vazgeç" onClick={onClose} /><form className={modalShell} role="dialog" aria-modal="true" aria-labelledby="link-work-title" data-testid="link-dialog" onSubmit={event => { event.preventDefault(); void submit(key) }}><ModalClose />
    <span className={cn(modalIcon, modalIconSafe)}><Link2 /></span>
    <h2 className={modalTitle} id="link-work-title">Maddeye bağla</h2>
    <p className={modalCopy}><strong className="text-ink">{agent.title.trim() || shortId(agent.id)}</strong> konuşmasının hangi maddeyle ilgili olduğunu yaz. Bağ, sen değiştirene kadar kalır.</p>
    <label className={modalLabel}>Madde anahtarı<input data-testid="link-key-input" className={cn(modalControl, 'font-mono')} value={value} placeholder="HOT-38017" autoFocus autoComplete="off" onChange={event => { setValue(event.target.value); setError('') }} /></label>
    {shown.length > 0 && <ul className="mt-2 mb-0 list-none overflow-hidden rounded-lg border border-line p-0" data-testid="link-suggestions">{shown.map(item => <li key={item.key}><button type="button" className="flex w-full cursor-pointer gap-2 border-0 border-b border-line-soft bg-transparent px-3 py-2 text-left text-[13px] text-inherit hover:bg-hover" onClick={() => { setValue(item.key); setError('') }}><span className="font-mono font-semibold text-strong">{item.key}</span><span className="min-w-0 truncate text-muted">{item.title}</span></button></li>)}</ul>}
    {error && <div className="mt-3 rounded-lg border border-red-border bg-red-soft p-2.5 text-[13px] text-red-text" role="alert" data-testid="link-error">{error}</div>}
    <footer className={cn(modalFoot, 'items-center')}>
      {removable && <button type="button" className={cn(button, buttonDangerSubtle, 'mr-auto')} data-testid="link-remove" disabled={busy} onClick={() => void submit('')}>Bağlantıyı kaldır</button>}
      <button type="button" className={button} onClick={onClose} disabled={busy}>Vazgeç</button>
      <button type="submit" className={cn(button, buttonPrimary)} data-testid="link-submit" disabled={busy || !key}>Bağla</button>
    </footer>
  </form></>
}


// ---- Madde oluştur ----

// CreateWorkItemDialog tahtadaki "+ Madde" penceresidir: anahtar ve başlıkla elle madde oluşturur.
export function CreateWorkItemDialog({ onClose, onCreate }: { onClose: () => void; onCreate: (key: string, title: string) => Promise<void> }) {
  const [key, setKey] = useState('')
  const [title, setTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const cleanKey = key.trim().toUpperCase()
  const submit = async () => {
    if (!KEY_PATTERN.test(cleanKey)) { setError('Madde anahtarı HOT-123 biçiminde olmalı.'); return }
    if (!title.trim()) { setError('Başlık boş olamaz.'); return }
    setBusy(true); setError('')
    try { await onCreate(cleanKey, title.trim()); onClose() } catch (reason) {
      setError((reason as { status?: number } | null)?.status === 409 ? 'Bu madde zaten panoda.' : reason instanceof Error ? reason.message : 'Oluşturulamadı')
      setBusy(false)
    }
  }
  return <><button className={modalScrim} aria-label="Vazgeç" onClick={onClose} /><form className={modalShell} role="dialog" aria-modal="true" aria-labelledby="create-work-title" data-testid="create-dialog" onSubmit={event => { event.preventDefault(); void submit() }}><ModalClose />
    <span className={cn(modalIcon, modalIconSafe)}><Plus /></span>
    <h2 className={modalTitle} id="create-work-title">Madde ekle</h2>
    <p className={modalCopy}>Jira anahtarı ve kısa bir başlık yaz. Durum, sıradaki ve linkleri madde sayfasından ya da bir sohbetten doldurabilirsin.</p>
    <label className={modalLabel}>Madde anahtarı<input data-testid="create-key-input" className={cn(modalControl, 'font-mono')} value={key} placeholder="HOT-38017" autoFocus autoComplete="off" onChange={event => { setKey(event.target.value); setError('') }} /></label>
    <label className={modalLabel}>Başlık<input data-testid="create-title-input" className={modalControl} value={title} onChange={event => { setTitle(event.target.value); setError('') }} /></label>
    {error && <div className="mt-3 rounded-lg border border-red-border bg-red-soft p-2.5 text-[13px] text-red-text" role="alert" data-testid="create-error">{error}</div>}
    <footer className={modalFoot}><button type="button" className={button} onClick={onClose} disabled={busy}>Vazgeç</button><button type="submit" className={cn(button, buttonPrimary)} data-testid="create-submit" disabled={busy}>Ekle</button></footer>
  </form></>
}
