import type { ReactNode } from 'react'
import { agoText, stateText } from './agents'
import { GraphCanvas } from './graph'
import type { GraphEdgeModel, GraphNodeModel } from './graph'
import { InfoTip } from './pageKit'
import type { JourneyEvent, WorkItem, WorkItemConversation, WorkJourney, WorkRef } from './types'
import { card, cn } from './ui'

// Madde sayfasının Bağlantılar ağı ve Yolculuk paneli: veri GET /api/work-items/{key} yanıtındandır (refs, conversations, children, parent_key, journey).

const SHORT = (text: string, max: number) => (text.length > max ? `${text.slice(0, max - 1).trimEnd()}…` : text)
const MAX_CHATS = 3
const MAX_RELATED = 5
const MAX_FAMILY = 3

export const REF_RELATION_LABEL: Record<string, string> = { blocked_by: 'Bloklayan', blocks: 'Bloklar', related: 'İlişkili', source: 'Kaynak' }
const kindLabel: Record<string, string> = { jira: 'Jira', mr: 'MR', build: 'Build', env: 'Ortam', snippet: 'Snippet', doc: 'Doküman', analysis: 'Analiz', external: 'Dış', other: 'Diğer' }

// refRelation eski kayıtlarda boş olabilen ilişkiyi related sayar.
export const refRelation = (ref: WorkRef) => ref.relation ?? 'related'
const refName = (ref: WorkRef) => ref.label || ref.title || ref.url.split('/').pop() || ref.url
const edgeLabelOf = (ref: WorkRef) => {
  const words = (ref.note ?? '').trim().split(/\s+/).filter(Boolean).slice(0, 3).join(' ')
  return SHORT(words || (kindLabel[ref.kind] ?? 'ilişkili'), 22)
}

export interface ItemNetworkInput {
  item: Pick<WorkItem, 'key' | 'title' | 'status' | 'parent_key'>
  refs: WorkRef[]
  conversations: WorkItemConversation[]
  children: string[]
  siblings: string[]
  journey?: WorkJourney
  titleOf?: (key: string) => string | undefined
  now: Date
  onOpenChat?: (id: string) => void
}
export interface ItemNetwork { nodes: GraphNodeModel[]; edges: GraphEdgeModel[]; hasRelations: boolean }

// codeLine merkez düğümün "kod" satırıdır: bilinen en ileri olay (prod deploy, stage deploy, MR); hiçbiri yoksa "kod yok".
export function codeLine(journey?: WorkJourney): string {
  const prod = journey?.deploy_prod
  if (prod) return `prod: ${prod.version ?? prod.summary}`
  const stage = journey?.deploy_stage
  if (stage) return `stage: ${stage.version ?? stage.summary}`
  if (journey?.mr) return journey.mr.summary
  return 'kod yok'
}

// buildItemNetwork sabit üç sütunlu ağı kurar: solda konuşmalar (en çok üç, çalışan önce, fazlası "+N") ve kaynak dosyalar, ortada madde,
// sağda bloklayanlar, bloklananlar, ilişkililer ve üst/alt/kardeş maddeler. Veri yoksa düğüm uydurulmaz.
export function buildItemNetwork(input: ItemNetworkInput): ItemNetwork {
  const { item, refs, conversations, children, siblings, journey, titleOf, now, onOpenChat } = input
  const nodes: GraphNodeModel[] = []
  const edges: GraphEdgeModel[] = []
  const name = item.key
  nodes.push({ id: 'item', layer: 1, title: item.key, subtitle: SHORT(item.title || 'Başlıksız madde', 48), tone: 'info', testId: 'network-node-item', extra: <span className="truncate text-[11px] leading-4 text-secondary">{item.status ? `Jira: ${item.status}` : 'Jira durumu bilinmiyor'} · {codeLine(journey)}</span> })

  // Sol: konuşmalar. Çalışanlar önce, sonra son olaya göre.
  const rank = (conversation: WorkItemConversation) => (conversation.agent.effective_state === 'working' || conversation.agent.effective_state === 'needs_approval' ? 0 : 1)
  const sorted = [...conversations].sort((a, b) => rank(a) - rank(b) || b.agent.last_event_at.localeCompare(a.agent.last_event_at))
  sorted.slice(0, MAX_CHATS).forEach(conversation => {
    const agent = conversation.agent
    const id = `chat:${agent.id}`
    const live = agent.effective_state === 'working' || agent.effective_state === 'needs_approval'
    nodes.push({ id, layer: 0, title: agent.title.trim() || agent.short_id, subtitle: `${stateText(agent, now)} · ${agoText(agent.last_event_at, now)}`, badge: 'chat', tone: live ? 'running' : 'neutral', testId: `network-node-${id}`, onSelect: onOpenChat ? () => onOpenChat(agent.id) : undefined })
    edges.push({ from: id, to: 'item', label: 'chat', arrow: false, description: `${agent.title.trim() || agent.short_id} sohbeti ${name} üzerinde çalışıyor` })
  })
  if (sorted.length > MAX_CHATS) {
    nodes.push({ id: 'chat:more', layer: 0, title: `+${sorted.length - MAX_CHATS} chat`, subtitle: 'Konuşmalar listesinde', tone: 'neutral', testId: 'network-node-chat-more' })
    edges.push({ from: 'chat:more', to: 'item', arrow: false, description: `${sorted.length - MAX_CHATS} sohbet daha ${name} üzerinde çalıştı` })
  }
  // Sol: kaynak dosyalar.
  refs.filter(ref => refRelation(ref) === 'source').forEach(ref => {
    const id = `ref:${ref.ref_id ?? ref.url}`
    nodes.push({ id, layer: 0, title: SHORT(refName(ref), 30), subtitle: ref.note || ref.url, badge: kindLabel[ref.kind], tone: 'neutral', testId: `network-node-${id}` })
    edges.push({ from: id, to: 'item', label: 'kaynak', arrow: false, line: 'solid', description: `${refName(ref)} dosyası ${name} için kaynak` })
  })

  // Sağ: bloklayanlar (kırmızı, düz), bloklananlar, ilişkililer (gri kesikli), üst/alt/kardeş.
  refs.filter(ref => refRelation(ref) === 'blocked_by').forEach(ref => {
    const id = `ref:${ref.ref_id ?? ref.url}`
    nodes.push({ id, layer: 2, title: SHORT(refName(ref), 30), subtitle: [ref.owner, ref.since && `${ref.since.slice(0, 10)}'den beri`].filter(Boolean).join(' · ') || ref.note || undefined, badge: kindLabel[ref.kind], tone: 'failed', testId: `network-node-${id}` })
    edges.push({ from: 'item', to: id, label: 'bloklayan', tone: 'danger', line: 'solid', description: `${name}, ${refName(ref)} tarafından bloklanıyor` })
  })
  refs.filter(ref => refRelation(ref) === 'blocks').forEach(ref => {
    const id = `ref:${ref.ref_id ?? ref.url}`
    nodes.push({ id, layer: 2, title: SHORT(refName(ref), 30), subtitle: ref.note || ref.status, badge: kindLabel[ref.kind], tone: 'pending', testId: `network-node-${id}` })
    edges.push({ from: 'item', to: id, label: 'blokluyor', tone: 'danger', line: 'dashed', description: `${name}, ${refName(ref)} işini blokluyor` })
  })
  const related = refs.filter(ref => refRelation(ref) === 'related')
  related.slice(0, MAX_RELATED).forEach(ref => {
    const id = `ref:${ref.ref_id ?? ref.url}`
    const sub = [ref.status, ref.note].filter(Boolean).join(' · ')
    nodes.push({ id, layer: 2, title: SHORT(ref.title ? `${refName(ref)} · ${ref.title}` : refName(ref), 34), subtitle: sub || undefined, badge: kindLabel[ref.kind], tone: 'neutral', testId: `network-node-${id}` })
    edges.push({ from: 'item', to: id, label: edgeLabelOf(ref), tone: 'neutral', line: 'dashed', description: `${name} ile ${refName(ref)} ilişkili` })
  })
  if (related.length > MAX_RELATED) {
    nodes.push({ id: 'ref:more', layer: 2, title: `+${related.length - MAX_RELATED} ilişkili`, subtitle: 'Linkler listesinde', tone: 'neutral', testId: 'network-node-ref-more' })
    edges.push({ from: 'item', to: 'ref:more', tone: 'neutral', line: 'dashed', description: `${related.length - MAX_RELATED} ilişkili link daha var` })
  }
  const family = (id: string, key: string, label: string, sentence: string) => {
    nodes.push({ id, layer: 2, title: key, subtitle: titleOf?.(key) ? SHORT(titleOf(key) as string, 40) : undefined, badge: 'Jira', tone: 'info', testId: `network-node-${id}` })
    edges.push({ from: 'item', to: id, label, tone: 'info', line: 'dotted', description: sentence })
  }
  if (item.parent_key) family('parent', item.parent_key, 'üst madde', `${item.parent_key}, ${name} maddesinin üst maddesi`)
  children.slice(0, MAX_FAMILY).forEach(key => family(`child:${key}`, key, 'alt madde', `${key}, ${name} maddesinin alt maddesi`))
  if (children.length > MAX_FAMILY) {
    nodes.push({ id: 'child:more', layer: 2, title: `+${children.length - MAX_FAMILY} alt madde`, tone: 'info', testId: 'network-node-child-more' })
    edges.push({ from: 'item', to: 'child:more', tone: 'info', line: 'dotted', description: `${children.length - MAX_FAMILY} alt madde daha var` })
  }
  siblings.slice(0, MAX_FAMILY).forEach(key => family(`sibling:${key}`, key, 'kardeş', `${key}, ${name} ile aynı üst maddenin altında`))
  if (siblings.length > MAX_FAMILY) {
    nodes.push({ id: 'sibling:more', layer: 2, title: `+${siblings.length - MAX_FAMILY} kardeş`, tone: 'info', testId: 'network-node-sibling-more' })
    edges.push({ from: 'item', to: 'sibling:more', tone: 'info', line: 'dotted', description: `${siblings.length - MAX_FAMILY} kardeş madde daha var` })
  }
  return { nodes, edges, hasRelations: nodes.length > 1 }
}

function LegendLine({ tone, dashed }: { tone: 'red' | 'grey'; dashed?: boolean }) {
  return <span className={cn('inline-block w-[22px] border-t-2', tone === 'red' ? 'border-red' : 'border-muted', dashed && 'border-dashed')} aria-hidden="true" />
}

const EMPTY_NETWORK_HINT = "Bir sohbete 'bu maddeyi neyin beklettiğini, ilişkili işleri ve baktığın dosyaları AgentShell'e linklerle yaz' diyebilirsin (blokaj için relation=blocked_by, owner ve since)."

// NetworkSection "Bağlantılar" bölümüdür: açıklama, gösterge ve ağ ya da tek satırlık boş durum.
export function NetworkSection({ network }: { network: ItemNetwork }) {
  return <section className={cn(card, 'flex flex-col gap-3 px-6 py-5')} data-testid="work-network">
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div className="min-w-0">
        <h3 className="m-0 text-[16px] leading-6 font-bold">Bağlantılar</h3>
        <p className="m-0 text-[13px] leading-[19px] text-muted">Bu maddeyi neyin beklettiği, kimin üzerinde çalıştığı ve hangi işlerle ilişkili olduğu.</p>
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] leading-[18px] text-secondary" aria-hidden="true" data-testid="work-network-legend">
        <span className="flex items-center gap-1.5"><LegendLine tone="red" />Bloklayan</span>
        <span className="flex items-center gap-1.5"><LegendLine tone="grey" dashed />İlişkili</span>
        <span className="flex items-center gap-1.5"><LegendLine tone="grey" />Kaynak · chat</span>
      </div>
    </div>
    {network.hasRelations
      ? <GraphCanvas testId="work-network-graph" ariaLabel="Madde bağlantı ağı" nodes={network.nodes} edges={network.edges} options={{ direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 150, gapCross: 14, padding: 20 }} />
      : <div className="flex items-center gap-1 text-[13px] leading-[19px] text-faint" data-testid="work-network-empty">Henüz bağlantı yok<InfoTip text={EMPTY_NETWORK_HINT} label="Bağlantılar nasıl eklenir" testId="work-network-hint" /></div>}
  </section>
}

// ---- Yolculuk ----

export interface JourneyLane { id: string; mark: '✓' | '!' | '–' | '…'; lane: string; title: string; meta?: string }

const dayText = (iso: string, now: Date) => agoText(iso, now)

const eventLane = (id: string, lane: string, event: JourneyEvent | undefined, none: string, now: Date): JourneyLane =>
  event
    ? { id, mark: event.ok ? '✓' : '!', lane, title: event.version ? `${event.summary} · ${event.version}` : event.summary, meta: dayText(event.at, now) }
    : { id, mark: '–', lane, title: none, meta: 'Bu maddeye bağlı bir olay görülmedi' }

// journeyLanes Yolculuk şeritlerini eldeki veriden kurar; bilinmeyen şerit "bilinmiyor" ya da "görülmedi" der, hiçbir şey uydurulmaz.
export function journeyLanes(input: { item: Pick<WorkItem, 'status' | 'blocked' | 'blocked_reason'>; refs: WorkRef[]; blockedBy: string; journey?: WorkJourney; now: Date }): JourneyLane[] {
  const { item, refs, blockedBy, journey, now } = input
  const analysis = refs.find(ref => ref.kind === 'analysis')
  const blocker = refs.find(ref => refRelation(ref) === 'blocked_by')
  const lanes: JourneyLane[] = []
  lanes.push(analysis
    ? { id: 'analysis', mark: '…', lane: 'Analiz', title: `${refName(analysis)}${analysis.status ? ` · ${analysis.status}` : ''}`, meta: analysis.title || analysis.note || undefined }
    : { id: 'analysis', mark: '–', lane: 'Analiz', title: 'bilinmiyor', meta: 'Analiz kartı bağlı değil' })
  lanes.push(item.status
    ? { id: 'jira', mark: '✓', lane: 'Jira', title: item.status }
    : { id: 'jira', mark: '–', lane: 'Jira', title: 'bilinmiyor', meta: 'Bir sohbet bileti Jira\'dan okuyunca dolar' })
  if (item.blocked) {
    const waiting = blocker ? refName(blocker) : blockedBy || item.blocked_reason || 'Bloklu'
    lanes.push({ id: 'blocker', mark: '!', lane: 'Blokaj', title: waiting, meta: [blocker?.owner, blocker?.since && `${blocker.since.slice(0, 10)}'den beri`, blocker?.note].filter(Boolean).join(' · ') || item.blocked_reason || undefined })
  } else {
    lanes.push({ id: 'blocker', mark: '–', lane: 'Blokaj', title: 'Blokaj yok' })
  }
  lanes.push(eventLane('code', 'Kod · GitLab', journey?.mr, 'MR görülmedi', now))
  lanes.push(eventLane('stage', 'Jenkins · stage', journey?.deploy_stage, 'Deploy görülmedi', now))
  lanes.push(eventLane('prod', 'Jenkins · prod', journey?.deploy_prod, 'Deploy görülmedi', now))
  return lanes
}

const markTone: Record<JourneyLane['mark'], string> = { '✓': 'bg-green-soft text-green-strong', '!': 'bg-red-soft text-red-text', '–': 'bg-chip text-muted', '…': 'bg-amber-soft text-amber-text' }

// JourneyPanel sağ sütundaki "Yolculuk" kartıdır.
export function JourneyPanel({ lanes, summary }: { lanes: JourneyLane[]; summary: string }): ReactNode {
  return <section className={cn(card, 'flex flex-col gap-1 px-5 py-5')} data-testid="work-journey">
    <div className="mb-1 flex flex-wrap items-baseline justify-between gap-2"><h3 className="m-0 text-[16px] leading-6 font-bold">Yolculuk</h3><span className="text-[12px] text-muted" data-testid="work-journey-summary">{summary}</span></div>
    <ol className="m-0 flex list-none flex-col p-0">
      {lanes.map(lane => <li key={lane.id} data-testid={`journey-${lane.id}`} className="flex items-start gap-3 border-t border-line-soft py-2.5 first:border-t-0">
        <span className={cn('flex size-6 shrink-0 items-center justify-center rounded-full text-[12px] font-bold', markTone[lane.mark])} aria-hidden="true">{lane.mark}</span>
        <span className="flex min-w-0 flex-col gap-0.5"><span className="text-[11px] leading-4 font-bold tracking-[.04em] text-muted uppercase">{lane.lane}</span><span className="text-[13px] leading-[18px] font-semibold text-strong [overflow-wrap:anywhere]">{lane.title}</span>{lane.meta && <span className="text-[12px] leading-4 text-muted [overflow-wrap:anywhere]">{lane.meta}</span>}</span>
      </li>)}
    </ol>
  </section>
}

export const journeySummary = (journey?: WorkJourney) => `${journey?.mr ? 'MR var' : 'MR görülmedi'} · ${journey?.deploy_stage || journey?.deploy_prod ? 'deploy var' : 'deploy görülmedi'}`

// ---- Hatırlatma yaz ----

const MONTHS = ['Ocak', 'Şubat', 'Mart', 'Nisan', 'Mayıs', 'Haziran', 'Temmuz', 'Ağustos', 'Eylül', 'Ekim', 'Kasım', 'Aralık']
const sinceText = (since: string) => {
  const date = new Date(since.length === 10 ? `${since}T12:00:00` : since)
  return Number.isNaN(date.getTime()) ? since : `${date.getDate()} ${MONTHS[date.getMonth()]}`
}

// reminderDraft bloklayana gidecek kısa Türkçe taslağı kurar: kim, neyi bekliyoruz, ne zamandır, ne gerekiyor. Hiçbir şey göndermez.
export function reminderDraft(input: { key: string; title: string; waitingFor: string; owner?: string; since?: string; note?: string; reason?: string }): string {
  const { key, title, waitingFor, owner, since, note, reason } = input
  const who = owner ? `Merhaba ${owner}` : 'Merhaba'
  const when = since ? `, ${sinceText(since)} tarihinden beri` : ''
  const context = note ? ` ${note.replace(/[.\s]+$/, '')}.` : ''
  const need = reason ? ` Gereken: ${reason.replace(/[.\s]+$/, '')}.` : ''
  return `${who}, ${key}${title ? ` (${title})` : ''} işi ${waitingFor} bekliyor${when}.${context}${need} Durumu ve tahmini tarihi paylaşabilir misiniz? Teşekkürler.`
}
