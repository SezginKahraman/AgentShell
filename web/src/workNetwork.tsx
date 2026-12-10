import { ArrowRight, Copy } from 'lucide-react'
import type { ReactNode } from 'react'
import { agoText, stateText } from './agents'
import { GraphCanvas } from './graph'
import type { GraphEdgeModel, GraphNodeModel } from './graph'
import { safeHref } from './markdown'
import { InfoTip } from './pageKit'
import { boxClass, ClaudeMark, NODE_STYLES, PaletteLegend, refAppearance, typeIcon } from './palette'
import type { NodeType } from './palette'
import { formatDay } from './sprints'
import type { BlockedPeriod, JourneyEvent, WorkStep, WorkStepStatus, WorkItem, WorkItemConversation, WorkJourney, WorkRef } from './types'
import { card, cn } from './ui'

// Madde sayfasının Bağlantılar ağı ve Yolculuk paneli: veri GET /api/work-items/{key} yanıtındandır (refs, conversations, children, parent_key, journey).

const SHORT = (text: string, max: number) => (text.length > max ? `${text.slice(0, max - 1).trimEnd()}…` : text)
// Katman numaraları: merkez 1; sol kökler 0 (çocukları -1, -2), sağ kökler 2 (çocukları 3, 4). Boş katmanlar yerleşimde sıkıştırılır.
const LEFT_ROOT = 0
const RIGHT_ROOT = 2
const RefTreeDepthMax = 3
const JIRA_KEY = /\b([A-Z][A-Z0-9]+-\d+)\b/

export const REF_RELATION_LABEL: Record<string, string> = { blocked_by: 'Bloklayan', blocks: 'Bloklar', related: 'İlişkili', source: 'Kaynak' }
const kindLabel: Record<string, string> = { jira: 'Jira', mr: 'MR', build: 'Build', env: 'Ortam', snippet: 'Snippet', doc: 'Doküman', analysis: 'Analiz', external: 'Dış', other: 'Diğer' }

// refRelation eski kayıtlarda boş olabilen ilişkiyi related sayar.
export const refRelation = (ref: WorkRef) => ref.relation ?? 'related'
const refName = (ref: WorkRef) => ref.label || ref.title || ref.url.split('/').pop() || ref.url
// cleanLabel kenar etiketinin sonundaki noktalamayı ("Aynı kod yolu:") atar ve ~28 karakterde "…" ile keser; tam metin etiketin title'ında kalır.
export const cleanLabel = (text: string, max = 28) => {
  const trimmed = text.trim().replace(/[\s:;,.\-–—]+$/u, '')
  return trimmed.length > max ? `${trimmed.slice(0, max - 1).trimEnd().replace(/[\s:;,.\-–—]+$/u, '')}…` : trimmed
}
const edgeLabelOf = (ref: WorkRef) => {
  const words = (ref.note ?? '').trim().split(/\s+/).filter(Boolean).slice(0, 5).join(' ')
  return cleanLabel(words) || (kindLabel[ref.kind] ?? 'ilişkili')
}

// NodeAction düğüme tıklanınca olanı söyler. Kural (tek ve tüm türler için aynı): adres http(s) ise yeni sekmede açılır; yerel yol (/ ya da ~ ile başlar)
// tarayıcı yerel dosya açamadığı için panoya kopyalanır; adresi olmayan ya da başka şemalı (javascript:, data:, ssh:) düğüm tıklanmaz.
export type NodeAction = { kind: 'open'; href: string } | { kind: 'copy'; text: string } | { kind: 'none' }

export function refAction(ref: Pick<WorkRef, 'url'>): NodeAction {
  const href = safeHref(ref.url)
  if (href) return { kind: 'open', href }
  const path = ref.url.trim()
  if (/^[/~]/.test(path)) return { kind: 'copy', text: path }
  return { kind: 'none' }
}

// jiraUrlFor başka bir Jira anahtarının adresini bu maddenin adresinden (work_item_url_template ile kurulmuştur) türetir: sondaki anahtar değiştirilir.
export function jiraUrlFor(key: string, item: Pick<WorkItem, 'key' | 'url'>): string | undefined {
  const base = item.url ? safeHref(item.url) : null
  if (!base || !item.key || !base.endsWith(item.key)) return undefined
  return `${base.slice(0, base.length - item.key.length)}${key}`
}

export interface ItemNetworkInput {
  item: Pick<WorkItem, 'key' | 'title' | 'status' | 'parent_key'> & Partial<Pick<WorkItem, 'url' | 'blocked'>>
  refs: WorkRef[]
  conversations: WorkItemConversation[]
  children: string[]
  siblings: string[]
  journey?: WorkJourney
  // steps maddenin planıdır; ref'i olan adım o linkin düğümüne numara ve durum (tamam, şu an, sırada, bloklu) verir.
  steps?: WorkStep[]
  titleOf?: (key: string) => string | undefined
  now: Date
  onOpenChat?: (id: string) => void
  // onOpenItem panodaki bir maddenin kendi sayfasını açar; titleOf bilinen anahtarı panoda sayılır.
  onOpenItem?: (key: string) => void
  onCopy?: (text: string) => void
}
export interface ItemNetwork { nodes: GraphNodeModel[]; edges: GraphEdgeModel[]; hasRelations: boolean }

// codeLine merkez düğümün "kod" satırıdır: bilinen en ileri olay (prod deploy, stage deploy, MR); hiçbiri yoksa "kod yok".
// Olay görülmediyse bağlı linkler konuşur (Yolculuk ile aynı kural): mr linkleri varsa "7 MR", yoksa "kod yok".
export function codeLine(journey?: WorkJourney, refs: WorkRef[] = []): string {
  const prod = journey?.deploy_prod
  if (prod) return `prod: ${prod.version ?? prod.summary}`
  const stage = journey?.deploy_stage
  if (stage) return `stage: ${stage.version ?? stage.summary}`
  if (journey?.mr) return journey.mr.summary
  const mrs = refs.filter(ref => ref.kind === 'mr').length
  return mrs ? `${mrs} MR` : 'kod yok'
}

const STEP_CHIP: Record<WorkStepStatus, { text: string; tone: string }> = {
  done: { text: '✓ tamam', tone: 'bg-green-soft text-green-strong' },
  current: { text: 'şu an', tone: 'bg-orange text-on-primary' },
  todo: { text: 'sırada', tone: 'bg-chip text-muted' },
  skipped: { text: 'atlandı', tone: 'bg-chip text-muted line-through' },
  blocked: { text: 'bloklu', tone: 'bg-red text-on-primary' },
}
// stepFrame adımın durumunu düğüm çerçevesine işler: şu anki adım turuncu halka, sıradaki ve atlanan soluk; bloklu kırmızı kenarı refNode verir.
const STEP_FRAME: Record<WorkStepStatus, string> = { done: '', current: 'ring-2 ring-orange', todo: 'opacity-80', skipped: 'opacity-60', blocked: '' }

// buildItemNetwork sabit üç sütunlu ağı kurar: solda konuşmalar (en çok üç, çalışan önce, fazlası "+N") ve kaynak dosyalar, ortada madde,
// sağda bloklayanlar, bloklananlar, ilişkililer ve üst/alt/kardeş maddeler. Veri yoksa düğüm uydurulmaz. Her düğüm türüne göre boyanır (palette.tsx)
// ve eylemi refAction kuralıyla belirlenir; Jira kökenli düğümler (üst, alt, kardeş, Jira linkleri) Jira'yı açar, panodaki maddeler ayrıca kendi sayfasına ikinci eylem verir.
export function buildItemNetwork(input: ItemNetworkInput): ItemNetwork {
  const { item, refs, conversations, children, siblings, journey, steps = [], titleOf, now, onOpenChat, onOpenItem, onCopy } = input
  const nodes: GraphNodeModel[] = []
  const edges: GraphEdgeModel[] = []
  const name = item.key
  nodes.push({ id: 'item', layer: 1, title: item.key, subtitle: SHORT(item.title || 'Başlıksız madde', 48), tone: 'info', className: boxClass('item', item.blocked), icon: typeIcon('item'), testId: 'network-node-item', extra: <span className="truncate text-[11px] leading-4 text-white/75">{item.status ? `Jira: ${item.status}` : 'Jira durumu bilinmiyor'} · {codeLine(journey, refs)}</span> })

  // refNode bir linkin düğümünü türüne göre boyar ve eylemini kurar.
  const idOf = (ref: WorkRef) => ref.ref_id ?? ref.url
  const stepOf = new Map(steps.filter(step => step.ref).map(step => [step.ref as string, step]))
  const refNode = (ref: WorkRef, layer: number, fields: Pick<GraphNodeModel, 'title' | 'subtitle' | 'tone'>): GraphNodeModel => {
    const step = stepOf.get(idOf(ref))
    const blocked = refRelation(ref) === 'blocked_by' || step?.status === 'blocked'
    const look = refAppearance(ref, blocked)
    const action = refAction(ref)
    const key = ref.kind === 'jira' ? JIRA_KEY.exec(ref.label || ref.url)?.[1] : undefined
    const node: GraphNodeModel = { id: `ref:${idOf(ref)}`, layer, ...fields, badge: ref.type?.trim() || kindLabel[ref.kind], className: cn(look.className, step && STEP_FRAME[step.status]), icon: look.icon, testId: `network-node-ref:${idOf(ref)}` }
    if (step) node.extra = <span className={cn('w-fit rounded px-1.5 text-[10px] leading-4 font-bold', STEP_CHIP[step.status].tone)} data-testid="network-step-badge" data-status={step.status}>Adım {step.position} · {STEP_CHIP[step.status].text}</span>
    if (action.kind === 'open') { node.href = action.href; node.hint = 'Yeni sekmede aç' }
    if (action.kind === 'copy' && onCopy) { node.onSelect = () => onCopy(action.text); node.trailing = <Copy />; node.hint = 'Yolu kopyala' }
    if (key && key !== item.key && onOpenItem && titleOf?.(key) !== undefined) node.secondary = { onSelect: () => onOpenItem(key), label: `${key} madde sayfasını aç`, icon: <ArrowRight /> }
    return node
  }

  // Sol: konuşmalar (hepsi; çalışanlar önce, sonra son olaya göre).
  const rank = (conversation: WorkItemConversation) => (conversation.agent.effective_state === 'working' || conversation.agent.effective_state === 'needs_approval' ? 0 : 1)
  const sorted = [...conversations].sort((a, b) => rank(a) - rank(b) || b.agent.last_event_at.localeCompare(a.agent.last_event_at))
  sorted.forEach(conversation => {
    const agent = conversation.agent
    const id = `chat:${agent.id}`
    const live = agent.effective_state === 'working' || agent.effective_state === 'needs_approval'
    nodes.push({ id, layer: LEFT_ROOT, title: agent.title.trim() || agent.short_id, subtitle: `${stateText(agent, now)} · ${agoText(agent.last_event_at, now)}`, badge: 'chat', tone: live ? 'running' : 'neutral', className: boxClass('chat'), icon: <ClaudeMark />, testId: `network-node-${id}`, onSelect: onOpenChat ? () => onOpenChat(agent.id) : undefined, hint: onOpenChat ? 'Sohbeti aç' : undefined })
    edges.push({ from: id, to: 'item', label: 'chat', arrow: false, description: `${agent.title.trim() || agent.short_id} sohbeti ${name} üzerinde çalışıyor` })
  })

  // Linkler: her link bir düğümdür (kısaltma yok). parent'ı olan link, üst linkinin bir sütun ötesine çizilir ve ona bağlanır (merkeze değil); relation kenarın
  // anlamını, parent nereye asıldığını söyler. Kaynak (source) kökleri solda, diğerleri sağdadır; çocuk kökünün tarafında kalır. Üst linki bu maddede olmayan
  // parent yok sayılır (doğrudan maddeye bağlanır); döngü ve üç düzeyden derin zincir de kesilir.
  const known = new Set(refs.map(idOf))
  const byId = new Map(refs.map(ref => [idOf(ref), ref]))
  // Bağımlılık: depends_on bu maddede olan, kendisi olmayan linklerdir. Sağdaki bir linkin katmanı hiçbir zaman önkoşulundan ve üstünden önce olmaz (ok hep sağa gider);
  // zincir kendi sütunlarına dizilir (SQL Request 1 → Deployment → SQL Request 2). Katman numaraları yerleşimde sıkıştırılır.
  const depsOf = (ref: WorkRef) => (ref.depends_on ?? []).filter(id => id !== idOf(ref) && known.has(id))
  const floors = new Map<string, number>()
  const floorOf = (ref: WorkRef, trail: string[] = []): number => {
    const id = idOf(ref)
    const cached = floors.get(id)
    if (cached !== undefined) return cached
    if (trail.includes(id)) return RIGHT_ROOT // döngü olmamalı; olursa sonsuz özyinelemeyi keser
    const next = [...trail, id]
    let layer = RIGHT_ROOT
    const above = ref.parent && ref.parent !== id ? byId.get(ref.parent) : undefined
    if (above && refRelation(above) !== 'source') layer = Math.max(layer, floorOf(above, next) + 1)
    for (const dependency of depsOf(ref)) {
      const target = byId.get(dependency)
      if (target && refRelation(target) !== 'source') layer = Math.max(layer, floorOf(target, next) + 1)
    }
    floors.set(id, layer)
    return layer
  }
  const childrenOf = new Map<string, WorkRef[]>()
  const isChild = (ref: WorkRef) => !!ref.parent && ref.parent !== idOf(ref) && known.has(ref.parent)
  refs.forEach(ref => { if (isChild(ref)) childrenOf.set(ref.parent as string, [...(childrenOf.get(ref.parent as string) ?? []), ref]) })
  const emitted = new Set<string>()
  const emit = (ref: WorkRef, depth: number, side: 'left' | 'right', parentNode: GraphNodeModel | null) => {
    if (emitted.has(idOf(ref))) return
    emitted.add(idOf(ref))
    const relation = refRelation(ref)
    const layer = side === 'left' ? LEFT_ROOT + 1 - depth : floorOf(ref)
    let fields: Pick<GraphNodeModel, 'title' | 'subtitle' | 'tone'>
    let edge: Pick<GraphEdgeModel, 'label' | 'tone' | 'line' | 'arrow' | 'description' | 'title' | 'faint'>
    switch (relation) {
      case 'blocked_by':
        fields = { title: SHORT(refName(ref), 30), subtitle: [ref.owner, ref.since && `${ref.since.slice(0, 10)}'den beri`].filter(Boolean).join(' · ') || ref.note || undefined, tone: 'failed' }
        edge = { label: 'bloklayan', tone: 'danger', line: 'solid', description: `${name}, ${refName(ref)} tarafından bloklanıyor` }
        break
      case 'blocks':
        fields = { title: SHORT(refName(ref), 30), subtitle: ref.note || ref.status, tone: 'pending' }
        edge = { label: 'blokluyor', tone: 'danger', line: 'dashed', description: `${name}, ${refName(ref)} işini blokluyor` }
        break
      case 'source':
        fields = { title: SHORT(refName(ref), 30), subtitle: ref.note || ref.url, tone: 'neutral' }
        edge = { label: 'kaynak', arrow: false, line: 'solid', description: `${refName(ref)} dosyası ${name} için kaynak` }
        break
      default:
        fields = { title: SHORT(ref.title ? `${refName(ref)} · ${ref.title}` : refName(ref), 34), subtitle: [ref.status, ref.note].filter(Boolean).join(' · ') || undefined, tone: 'neutral' }
        edge = { label: edgeLabelOf(ref), title: ref.note?.trim() || undefined, tone: 'neutral', line: 'dashed', description: `${name} ile ${refName(ref)} ilişkili` }
    }
    const node = refNode(ref, layer, fields)
    if (parentNode) {
      const chip = <span className="w-fit rounded bg-surface/70 px-1.5 text-[10px] leading-4 font-bold text-secondary" data-testid="network-child-chip">{relation === 'related' ? 'alt bilet' : REF_RELATION_LABEL[relation].toLowerCase()}</span>
      node.extra = node.extra ? <span className="flex flex-wrap items-center gap-1">{chip}{node.extra}</span> : chip
    }
    // Önkoşulu olan düğümün maddeyle bağı soluk ve etiketsiz çizilir; asıl okuma önkoşul oklarıdır ("sonra"). Bloklayan/bloklanan kenarlar anlamını korur.
    if (!parentNode && side === 'right' && depsOf(ref).length && relation !== 'blocked_by' && relation !== 'blocks') edge = { ...edge, label: undefined, title: undefined, faint: true, arrow: false }
    nodes.push(node)
    const toward = side === 'left' ? { from: node.id, to: parentNode?.id ?? 'item', arrow: false } : { from: parentNode?.id ?? 'item', to: node.id }
    // Çocuğun bağlantısı ince çizilir ve üst linkin açıklamasına bağlanır; kenar rengi ve çizgisi kendi relation'ından gelir.
    edges.push({ ...edge, ...toward, ...(parentNode ? { thin: true, description: `${refName(ref)}, ${parentNode.title} altında (${edge.label ?? 'alt bilet'})` } : {}) })
    if (depth < RefTreeDepthMax) (childrenOf.get(idOf(ref)) ?? []).forEach(child => emit(child, depth + 1, side, node))
  }
  refs.filter(ref => !isChild(ref) && refRelation(ref) === 'source').forEach(ref => emit(ref, 1, 'left', null))
  for (const relation of ['blocked_by', 'blocks', 'related'] as const) refs.filter(ref => !isChild(ref) && refRelation(ref) === relation).forEach(ref => emit(ref, 1, 'right', null))
  // Döngüdeki ya da derinliği aşan linkler kökten ulaşılamaz; kaybolmasın diye doğrudan maddeye bağlanır.
  refs.filter(ref => !emitted.has(idOf(ref))).forEach(ref => emit({ ...ref, parent: undefined }, 1, refRelation(ref) === 'source' ? 'left' : 'right', null))
  // Önkoşul okları: önkoşuldan bu linke, düz çizgi ve "sonra" etiketiyle. Aynı iki düğüm arasında zaten bir kenar varsa (üst-alt) ikinci kenar çizilmez.
  refs.forEach(ref => depsOf(ref).forEach(dependency => {
    const from = `ref:${dependency}`
    const to = `ref:${idOf(ref)}`
    if (edges.some(edge => edge.from === from && edge.to === to)) return
    edges.push({ from, to, label: 'sonra', tone: 'prereq', line: 'solid', description: `${refName(ref)}, ${refName(byId.get(dependency) as WorkRef)} bittikten sonra başlar` })
  }))

  // Üst, alt ve kardeş maddeler Jira kökenlidir: tıklayınca Jira açılır; panodaysa köşedeki ikinci eylem kendi sayfamızı açar.
  const family = (id: string, key: string, label: string, sentence: string) => {
    const href = jiraUrlFor(key, item)
    const onBoard = titleOf?.(key) !== undefined
    const node: GraphNodeModel = { id, layer: RIGHT_ROOT, title: key, subtitle: titleOf?.(key) ? SHORT(titleOf(key) as string, 40) : undefined, badge: 'Jira', tone: 'info', className: boxClass('jira'), icon: typeIcon('jira'), testId: `network-node-${id}` }
    if (href) {
      node.href = href; node.hint = "Jira'da aç"
      if (onBoard && onOpenItem) node.secondary = { onSelect: () => onOpenItem(key), label: `${key} madde sayfasını aç`, icon: <ArrowRight /> }
    } else if (onBoard && onOpenItem) {
      node.onSelect = () => onOpenItem(key); node.hint = 'Madde sayfasını aç'
    }
    nodes.push(node)
    edges.push({ from: 'item', to: id, label, tone: 'info', line: 'dotted', description: sentence })
  }
  if (item.parent_key) family('parent', item.parent_key, 'üst madde', `${item.parent_key}, ${name} maddesinin üst maddesi`)
  children.forEach(key => family(`child:${key}`, key, 'alt madde', `${key}, ${name} maddesinin alt maddesi`))
  siblings.forEach(key => family(`sibling:${key}`, key, 'kardeş', `${key}, ${name} ile aynı üst maddenin altında`))
  return { nodes, edges, hasRelations: nodes.length > 1 }
}

function LegendLine({ tone, dashed }: { tone: 'red' | 'grey' | 'purple'; dashed?: boolean }) {
  return <span className={cn('inline-block w-[22px] border-t-2', tone === 'red' ? 'border-red' : tone === 'purple' ? 'border-purple' : 'border-muted', dashed && 'border-dashed')} aria-hidden="true" />
}

const EMPTY_NETWORK_HINT = "Bir sohbete 'bu maddeyi neyin beklettiğini, ilişkili işleri ve baktığın dosyaları AgentShell'e linklerle yaz' diyebilirsin (blokaj için relation=blocked_by, owner ve since)."

// NetworkSection "Bağlantılar" bölümüdür: açıklama, gösterge (renkler ve çizgiler), ağ ya da tek satırlık boş durum. notice kopyalama gibi bir eylemin kısa geri bildirimidir.
export function NetworkSection({ network, notice }: { network: ItemNetwork; notice?: string }) {
  return <section className={cn(card, 'flex flex-col gap-3 px-6 py-5')} data-testid="work-network">
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div className="min-w-0">
        <h3 className="m-0 text-[16px] leading-6 font-bold">Bağlantılar</h3>
        <p className="m-0 text-[13px] leading-[19px] text-muted">Bu maddeyi neyin beklettiği, kimin üzerinde çalıştığı ve hangi işlerle ilişkili olduğu. Düğümlere tıklayınca ilgili sayfa açılır. Ctrl/Cmd + tekerlek ya da sıkıştırarak yakınlaştır, sürükleyerek kaydır, "Sığdır" ile hepsini gör.</p>
      </div>
      {notice && <span className="rounded-full bg-green-soft px-2.5 py-0.5 text-[12px] leading-5 font-semibold text-green-strong" role="status" data-testid="work-network-notice">{notice}</span>}
    </div>
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2" data-testid="work-network-legend">
      <PaletteLegend />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] leading-[18px] text-secondary" aria-hidden="true">
        <span className="flex items-center gap-1.5"><LegendLine tone="red" />Bloklayan</span>
        <span className="flex items-center gap-1.5"><LegendLine tone="grey" dashed />İlişkili</span>
        <span className="flex items-center gap-1.5"><LegendLine tone="grey" />Kaynak · chat</span>
        <span className="flex items-center gap-1.5"><LegendLine tone="purple" />Sonra (önkoşul)</span>
      </div>
    </div>
    {network.hasRelations
      ? <GraphCanvas testId="work-network-graph" ariaLabel="Madde bağlantı ağı" nodes={network.nodes} edges={network.edges} options={{ direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 190, gapCross: 14, padding: 20 }} zoomable />
      : <div className="flex items-center gap-1 text-[13px] leading-[19px] text-faint" data-testid="work-network-empty">Henüz bağlantı yok<InfoTip text={EMPTY_NETWORK_HINT} label="Bağlantılar nasıl eklenir" testId="work-network-hint" /></div>}
  </section>
}

// ---- Yolculuk ----

// link şeridin bağlantılı başlığıdır (yalnız http/https); mark '…' şeridin linklerden (olay görülmeden) kurulduğunu ya da henüz bitmediğini söyler.
export interface JourneyLane { lines?: string[]; id: string; type: NodeType; mark: '✓' | '!' | '–' | '…'; lane: string; title: string; meta?: string; link?: { href: string; text: string } }

const dayText = (iso: string, now: Date) => agoText(iso, now)

// refTreeOrder linkleri ağaç sırasında döner (kök, altındakiler, sonraki kök) ve her birinin derinliğini (0 kök) verir; Linkler listesi çocukları girintiler.
// Üst linki bu listede olmayan ya da döngüde kalan link kök sayılır, hiçbir link kaybolmaz.
export function refTreeOrder(refs: WorkRef[]): { ref: WorkRef; depth: number }[] {
  const idOf = (ref: WorkRef) => ref.ref_id ?? ref.url
  const known = new Set(refs.map(idOf))
  const childrenOf = new Map<string, WorkRef[]>()
  const isChild = (ref: WorkRef) => !!ref.parent && ref.parent !== idOf(ref) && known.has(ref.parent)
  refs.forEach(ref => { if (isChild(ref)) childrenOf.set(ref.parent as string, [...(childrenOf.get(ref.parent as string) ?? []), ref]) })
  const out: { ref: WorkRef; depth: number }[] = []
  const seen = new Set<string>()
  const walk = (ref: WorkRef, depth: number) => {
    if (seen.has(idOf(ref))) return
    seen.add(idOf(ref))
    out.push({ ref, depth })
    ;(childrenOf.get(idOf(ref)) ?? []).forEach(child => walk(child, depth + 1))
  }
  refs.filter(ref => !isChild(ref)).forEach(ref => walk(ref, 0))
  refs.forEach(ref => walk(ref, 0)) // döngüdekiler
  return out
}

// daysText bir sürenin kısa yazısıdır: bir günden azsa "<1 g", yoksa tam gün.
export const daysText = (days: number) => (days < 1 ? '<1 g' : `${Math.round(days)} g`)

// refsOf bir türdeki linkleri en yeni önce (added_at) döner.
const refsOf = (refs: WorkRef[], match: (ref: WorkRef) => boolean) => refs.filter(match).sort((a, b) => b.added_at.localeCompare(a.added_at))

const newestLink = (ref: WorkRef): JourneyLane['link'] => {
  const href = safeHref(ref.url)
  return href ? { href, text: refName(ref) } : undefined
}

// eventLane olay görüldüyse onu (olay linkten önceliklidir), görülmediyse bağlı linklerden kurulan özeti, o da yoksa "görülmedi" der.
const eventLane = (id: string, type: NodeType, lane: string, event: JourneyEvent | undefined, none: string, now: Date, linked: WorkRef[] = [], linkedWord = ''): JourneyLane => {
  if (event) {
    const href = event.url ? safeHref(event.url) : null
    return { id, type, mark: event.ok ? '✓' : '!', lane, title: event.version ? `${event.summary} · ${event.version}` : event.summary, meta: dayText(event.at, now), ...(href ? { link: { href, text: 'Aç' } } : {}) }
  }
  if (linked.length) {
    const newest = linked[0]
    const link = newestLink(newest)
    return { id, type, mark: '…', lane, title: `${linked.length} ${linkedWord} bağlı`, meta: `Olay görülmedi; linklerden${link ? '' : ` · en yeni ${refName(newest)}`}`, ...(link ? { link } : {}) }
  }
  return { id, type, mark: '–', lane, title: none, meta: 'Bu maddeye bağlı bir olay görülmedi' }
}

// journeyLanes Yolculuk şeritlerini eldeki veriden kurar; bilinmeyen şerit "bilinmiyor" ya da "görülmedi" der, hiçbir şey uydurulmaz.
export function journeyLanes(input: { item: Pick<WorkItem, 'status' | 'blocked' | 'blocked_reason'>; refs: WorkRef[]; blockedBy: string; journey?: WorkJourney; blockedPeriods?: BlockedPeriod[]; steps?: WorkStep[]; now: Date }): JourneyLane[] {
  const { item, refs, blockedBy, journey, blockedPeriods = [], steps = [], now } = input
  // Bloklu dönemler Blokaj şeridinde satır satır listelenir ("03.12 – 05.12 (2 g)", sürüyorsa "devam").
  const periodLines = blockedPeriods.map(period => `${formatDay(period.start, now)} – ${period.end ? formatDay(period.end, now) : 'devam'} (${daysText(period.days)})`)
  const analysis = refs.find(ref => ref.kind === 'analysis')
  const blocker = refs.find(ref => refRelation(ref) === 'blocked_by')
  const lanes: JourneyLane[] = []
  lanes.push(analysis
    ? { id: 'analysis', type: 'analysis', mark: '…', lane: 'Analiz', title: `${refName(analysis)}${analysis.status ? ` · ${analysis.status}` : ''}`, meta: analysis.title || analysis.note || undefined }
    : { id: 'analysis', type: 'analysis', mark: '–', lane: 'Analiz', title: 'bilinmiyor', meta: 'Analiz kartı bağlı değil' })
  lanes.push(item.status
    ? { id: 'jira', type: 'jira', mark: '✓', lane: 'Jira', title: item.status }
    : { id: 'jira', type: 'jira', mark: '–', lane: 'Jira', title: 'bilinmiyor', meta: 'Bir sohbet bileti Jira\'dan okuyunca dolar' })
  if (item.blocked) {
    const waiting = blocker ? refName(blocker) : blockedBy || item.blocked_reason || 'Bloklu'
    lanes.push({ id: 'blocker', type: 'external', mark: '!', lane: 'Blokaj', title: waiting, meta: [blocker?.owner, blocker?.since && `${blocker.since.slice(0, 10)}'den beri`, blocker?.note].filter(Boolean).join(' · ') || item.blocked_reason || undefined, ...(periodLines.length ? { lines: periodLines } : {}) })
  } else {
    lanes.push({ id: 'blocker', type: 'external', mark: '–', lane: 'Blokaj', title: 'Blokaj yok', ...(periodLines.length ? { lines: periodLines, meta: 'Daha önce bloklandı' } : {}) })
  }
  // Adım şeridi: maddenin kendi planındaki şu anki adım ("Adım 2/3 · Deployment"), sıradaki adım ve adımın adresi; plan yoksa şerit yoktur.
  if (steps.length) {
    const current = steps.find(step => step.status === 'current')
    const next = steps.find(step => step.status === 'todo')
    const done = steps.filter(step => step.status === 'done' || step.status === 'skipped').length
    const link = current?.url ? safeHref(current.url) : null
    if (current) lanes.push({ id: 'step', type: 'doc', mark: '…', lane: 'Adım', title: `Adım ${current.position}/${steps.length} · ${current.title}`, meta: next ? `Sıradaki: ${next.title}` : 'Son adım', ...(link ? { link: { href: link, text: 'Aç' } } : {}) })
    else if (done === steps.length) lanes.push({ id: 'step', type: 'doc', mark: '✓', lane: 'Adım', title: `${steps.length}/${steps.length} adım tamam` })
    else lanes.push({ id: 'step', type: 'doc', mark: '–', lane: 'Adım', title: `Şu anki adım yok · ${done}/${steps.length} tamam`, meta: next ? `Sıradaki: ${next.title}` : undefined })
  }
  // Olay görülmediyse linkler konuşur: mr linkleri Kod şeridini, build linkleri Jenkins şeritlerini, env linkleri "Ortam" bilgisini doldurur.
  // Build linki adında ya da adresinde "prod" geçiyorsa (stage geçmiyorsa) prod şeridine, diğerleri stage şeridine yazılır.
  const builds = refsOf(refs, ref => ref.kind === 'build')
  const isProd = (ref: WorkRef) => /prod/i.test(`${ref.label ?? ''} ${ref.url}`) && !/stage/i.test(`${ref.label ?? ''} ${ref.url}`)
  lanes.push(eventLane('code', 'git', 'Kod · GitLab', journey?.mr, 'MR görülmedi', now, refsOf(refs, ref => ref.kind === 'mr'), 'MR'))
  lanes.push(eventLane('stage', 'build', 'Jenkins · stage', journey?.deploy_stage, 'Deploy görülmedi', now, builds.filter(ref => !isProd(ref)), 'build'))
  lanes.push(eventLane('prod', 'build', 'Jenkins · prod', journey?.deploy_prod, 'Deploy görülmedi', now, builds.filter(isProd), 'build'))
  const envs = refsOf(refs, ref => ref.kind === 'env')
  if (envs.length) lanes.push({ id: 'env', type: 'build', mark: '…', lane: 'Ortam', title: `${envs.length} ortam bağlı`, meta: envs.slice(0, 3).map(refName).join(' · ') })
  return lanes
}

const markTone: Record<JourneyLane['mark'], string> = { '✓': 'bg-green-soft text-green-strong', '!': 'bg-red-soft text-red-text', '–': 'bg-chip text-muted', '…': 'bg-amber-soft text-amber-text' }

// JourneyPanel sağ sütundaki "Yolculuk" kartıdır.
export function JourneyPanel({ lanes, summary }: { lanes: JourneyLane[]; summary: string }): ReactNode {
  return <section className={cn(card, 'flex flex-col gap-1 px-5 py-5')} data-testid="work-journey">
    <div className="mb-1 flex flex-wrap items-baseline justify-between gap-2"><h3 className="m-0 text-[16px] leading-6 font-bold">Yolculuk</h3><span className="text-[12px] text-muted" data-testid="work-journey-summary">{summary}</span></div>
    <ol className="m-0 flex list-none flex-col p-0">
      {lanes.map(lane => <li key={lane.id} data-testid={`journey-${lane.id}`} className="flex items-start gap-3 border-t border-line-soft py-2.5 first:border-t-0">
        <span className={cn('relative flex size-7 shrink-0 items-center justify-center rounded-lg [&_svg]:size-4', NODE_STYLES[lane.type].soft)} data-testid={`journey-type-${lane.type}`} aria-hidden="true">{typeIcon(lane.type)}<span className={cn('absolute -right-1 -bottom-1 flex size-3.5 items-center justify-center rounded-full border border-surface text-[9px] leading-none font-bold', markTone[lane.mark])}>{lane.mark}</span></span>
        <span className="flex min-w-0 flex-col gap-0.5"><span className="text-[11px] leading-4 font-bold tracking-[.04em] text-muted uppercase">{lane.lane}</span><span className="text-[13px] leading-[18px] font-semibold text-strong [overflow-wrap:anywhere]">{lane.title}{lane.link && <> · <a href={lane.link.href} target="_blank" rel="noopener noreferrer" className="font-bold text-blue-text hover:underline" data-testid={`journey-${lane.id}-link`}>{lane.link.text}</a></>}</span>{lane.meta && <span className="text-[12px] leading-4 text-muted [overflow-wrap:anywhere]">{lane.meta}</span>}{lane.lines?.map(line => <span key={line} className="text-[12px] leading-4 text-secondary" data-testid="journey-blocked-period">{line}</span>)}</span>
      </li>)}
    </ol>
  </section>
}

export const journeySummary = (journey?: WorkJourney, refs: WorkRef[] = []) => `${journey?.mr || refs.some(ref => ref.kind === 'mr') ? 'MR var' : 'MR görülmedi'} · ${journey?.deploy_stage || journey?.deploy_prod || refs.some(ref => ref.kind === 'build') ? 'deploy var' : 'deploy görülmedi'}`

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
