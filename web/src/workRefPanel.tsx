import { ExternalLink, X } from 'lucide-react'
import { useEffect } from 'react'
import type { ReactNode } from 'react'
import { agoText } from './agents'
import { upperLang } from './labels'
import { safeHref } from './markdown'
import { COLOR_STYLES, REF_COLOR_LABEL, REF_COLORS, refAppearance, refTypeName } from './palette'
import type { RefColor } from './palette'
import type { JourneyEvent, WorkItemConversation, WorkRef } from './types'
import { cn, iconButtonGhost, modalScrim, modalShell } from './ui'
import { refKindLabel, refName } from './workNetwork'

// Bir linkin ayrıntı paneli: küme düğümünün üyeleri ve Yolculuk'taki MR listesi aynı pencereyi kullanır. Boş alan gösterilmez.
// Canlı GitLab verisi (pipeline, onay, birleşme durumu) burada yoktur; panel yalnız ajanların yazdığı kaydı gösterir.

export interface RefPanelState { title: string; refs: WorkRef[]; focus?: string; event?: JourneyEvent }

const OPEN_LABEL: Record<string, string> = { mr: "GitLab'da aç", snippet: "GitLab'da aç", jira: "Jira'da aç", analysis: "Jira'da aç", build: "Jenkins'te aç" }
const idOf = (ref: WorkRef) => ref.ref_id ?? ref.url
const isColor = (value?: string): value is RefColor => !!value && (REF_COLORS as readonly string[]).includes(value)

function Row({ label, children }: { label: string; children: ReactNode }) {
  return <div className="flex gap-2"><dt className="w-[74px] shrink-0 text-muted">{label}</dt><dd className="m-0 min-w-0 text-secondary [overflow-wrap:anywhere]">{children}</dd></div>
}

function RefCard({ entry, focused, allRefs, conversations, now }: { entry: WorkRef; focused: boolean; allRefs: WorkRef[]; conversations: WorkItemConversation[]; now: Date }) {
  const href = safeHref(entry.url)
  const chat = entry.session_id ? conversations.find(conversation => conversation.agent.id === entry.session_id)?.agent : undefined
  const chatTitle = chat ? chat.title.trim() || chat.short_id : ''
  const depends = (entry.depends_on ?? []).map(id => allRefs.find(candidate => idOf(candidate) === id)).filter((found): found is WorkRef => !!found).map(refName)
  const color = isColor(entry.color) ? entry.color : undefined
  const look = refAppearance(entry)
  return <li className={cn('flex flex-col gap-1.5 rounded-lg border bg-raised p-3', focused ? 'border-blue' : 'border-line', look.edge && `border-l-4 ${look.edge}`)} data-testid={`ref-detail-${idOf(entry)}`} aria-current={focused ? 'true' : undefined}>
    <div className="flex flex-wrap items-center gap-1.5">
      <strong className="text-[14px] leading-5 text-strong [overflow-wrap:anywhere]">{refName(entry)}</strong>
      <span className={cn('inline-flex items-center gap-1 rounded px-1.5 text-[10px] leading-4 font-bold tracking-[.04em] uppercase [&_svg]:size-3', look.edge ? look.soft : 'bg-chip text-secondary')} lang={upperLang(refTypeName(entry) ?? refKindLabel[entry.kind])} data-testid="ref-detail-type">{look.edge && <span aria-hidden="true">{look.icon}</span>}{refTypeName(entry) ?? refKindLabel[entry.kind]}</span>
      {color && <span className={cn('rounded px-1.5 text-[10px] leading-4 font-bold', COLOR_STYLES[color].soft)}>{REF_COLOR_LABEL[color]}</span>}
    </div>
    {entry.title && entry.title !== refName(entry) && <div className="text-[13px] leading-[18px] text-strong">{entry.title}</div>}
    <dl className="m-0 flex flex-col gap-0.5 text-[12px] leading-[18px]">
      {entry.status && <Row label="Durum">{entry.status}</Row>}
      {entry.note?.trim() && <Row label="Not">{entry.note.trim()}</Row>}
      {entry.owner && <Row label="Sahip">{entry.owner}</Row>}
      {entry.since && <Row label="Bekleme">{entry.since.slice(0, 10)}'den beri</Row>}
      {!Number.isNaN(Date.parse(entry.added_at)) && <Row label="Eklenme"><span title={entry.added_at}>{agoText(entry.added_at, now)}</span></Row>}
      {chatTitle && <Row label="Sohbet">{chatTitle}</Row>}
      {entry.type?.trim() && <Row label="Tür">{entry.type.trim()}</Row>}
      {color && <Row label="Renk">{REF_COLOR_LABEL[color]}</Row>}
      {depends.length > 0 && <Row label="Bağımlı">{depends.join(' · ')}</Row>}
    </dl>
    {href
      ? <a href={href} target="_blank" rel="noopener noreferrer" className="inline-flex w-fit items-center gap-1 text-[12px] font-bold text-blue-text hover:underline [&_svg]:size-3" data-testid={`ref-detail-${idOf(entry)}-link`}>{OPEN_LABEL[entry.kind] ?? 'Aç'}<ExternalLink aria-hidden="true" /></a>
      : null}
  </li>
}

// RefDetailsPanel ortada açılan penceredir (mevcut modal kabuğu); örtüye, kapat düğmesine ve Esc'ye basınca kapanır.
export function RefDetailsPanel({ state, allRefs, conversations, now, onClose }: { state: RefPanelState; allRefs: WorkRef[]; conversations: WorkItemConversation[]; now: Date; onClose: () => void }) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])
  const { event } = state
  const eventHref = event?.url ? safeHref(event.url) : null
  return <>
    <button type="button" className={modalScrim} aria-label="Vazgeç" onClick={onClose} />
    <div className={cn(modalShell, 'w-[min(640px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="ref-panel-title" data-testid="ref-panel">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Kapat" title="Kapat (Esc)" onClick={onClose}><X /></button>
      <h2 className="m-0 pr-10 text-[18px] leading-7 font-bold" id="ref-panel-title">{state.title}</h2>
      <p className="m-0 mb-3 text-[12px] leading-4 text-muted">Bilgiyi ajanlar günceller</p>
      {event && <div className="mb-3 flex flex-col gap-0.5 rounded-lg border border-line bg-inset p-3 text-[12px] leading-[18px]" data-testid="ref-panel-event">
        <strong className="text-[11px] leading-4 tracking-[.04em] text-muted uppercase">Son MR olayı</strong>
        <span className="text-[13px] font-semibold text-strong [overflow-wrap:anywhere]">{event.summary}</span>
        <span className="text-secondary">{[event.version, agoText(event.at, now)].filter(Boolean).join(' · ')}{eventHref && <> · <a href={eventHref} target="_blank" rel="noopener noreferrer" className="font-bold text-blue-text hover:underline">Aç</a></>}</span>
      </div>}
      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {state.refs.map(ref => <RefCard key={idOf(ref)} entry={ref} focused={state.focus === idOf(ref)} allRefs={allRefs} conversations={conversations} now={now} />)}
      </ul>
    </div>
  </>
}
