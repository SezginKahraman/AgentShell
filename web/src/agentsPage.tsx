import { ArrowRight, Bot, Ellipsis, ListChecks, MessageSquarePlus, PackageCheck, ShieldAlert, X } from 'lucide-react'
import { useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { MouseEvent as ReactMouseEvent } from 'react'
import { agentTitle, baseName, clientLabel, filterLabels, filterMatch, folderOf, latestRepo, shortId } from './agents'
import type { AgentFilter } from './agents'
import { AgentBot, AsksContext, botColors, botLabel, botStateOf } from './agentBot'
import type { BotState } from './agentBot'
import { resumeCommand } from './chat'
import { inApp, openInApp, openLabel } from './chatApp'
import { requesterLabel } from './marketplaceKit'
import type { AgentSession, MarketplaceInstall, PendingApproval } from './types'
import { useKept } from './places'
import { plainClick } from './plainClick'
import { favoriteLabel, useFavorite } from './favorites'
import { card, cn } from './ui'
import { useUntrackFlow } from './untrack'
import type { UntrackFn } from './untrack'

// Agents sayfası "karakterli" tasarımdır: başlık ve sekmeler, kullanıcıyı en çok bekleyen agent için koyu "hero" kartı ve diğerleri için 3 sütunlu karakter kartları.

const DISPLAY = "font-['DM_Sans','Open_Sans',sans-serif]"

// waits agent'ın kullanıcıdan bir şey beklediğini söyler: izin ya da cevaplanacak kart (asks). Turu biten agent boştadır.
const waits = (agent: AgentSession, asks: ReadonlySet<string>) => agent.effective_state === 'needs_approval' || agent.effective_state !== 'working' && asks.has(agent.id)

// waitingRank kullanıcıyı bekleyen agent'ları sıralar: önce onay bekleyenler, sonra kartı olanlar; her grupta en uzun bekleyen önce (state_since en eski).
export function waitingRank(agents: AgentSession[], asks: ReadonlySet<string>): AgentSession[] {
  const waiting = agents.filter(agent => waits(agent, asks))
  const group = (agent: AgentSession) => (agent.effective_state === 'needs_approval' ? 0 : 1)
  return waiting.sort((a, b) => group(a) - group(b) || a.state_since.localeCompare(b.state_since))
}

// pickHero kullanıcıyı en çok bekleyen agent'ı (yoksa null) ve bekleyenlerin tam listesini döner.
export function pickHero(agents: AgentSession[], asks: ReadonlySet<string>): { hero: AgentSession | null; waiting: AgentSession[] } {
  const waiting = waitingRank([...agents], asks)
  return { hero: waiting[0] ?? null, waiting }
}

// accusative bir sayıya belirtme hâli ekini (kesme işaretiyle) getirir: 1'i, 2'yi, 3'ü, 4'ü, 5'i, 6'yı, 7'yi, 8'i, 9'u, 10'u.
export function accusative(count: number): string {
  const ones = ['ı', 'i', 'yi', 'ü', 'ü', 'i', 'yı', 'yi', 'i', 'u']
  const tens: Record<number, string> = { 1: 'u', 2: 'yi', 3: 'u', 4: 'ı', 5: 'yi', 6: 'ı', 7: 'i', 8: 'i', 9: 'ı' }
  const n = Math.abs(Math.trunc(count))
  const suffix = n % 10 === 0 && n >= 10 ? tens[Math.floor(n / 10) % 10] ?? 'u' : ones[n % 10]
  return `${count}'${suffix}`
}

// agentKey kartın "KEY" satırıdır: bağlı madde, yoksa kısa kimlik; agentRepo repo adı (yoksa klasör).
const agentKey = (agent: AgentSession) => agent.work_item || shortId(agent.id)
const agentRepo = (agent: AgentSession) => baseName(latestRepo(agent)?.repo_root) || folderOf(agent)

const DOT: Record<BotState, string> = { working: 'bg-accent', approval: 'bg-orange', waiting: 'bg-blue', idle: 'bg-amber', sleeping: 'bg-faint', done: 'bg-faint' }

// useDismiss açık bir açılır menüyü dışarı tıklama ve Escape ile kapatır.
function useDismiss(open: boolean, close: () => void) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const onDown = (event: MouseEvent) => { if (ref.current && !ref.current.contains(event.target as Node)) close() }
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') close() }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => { document.removeEventListener('mousedown', onDown); document.removeEventListener('keydown', onKey) }
  }, [open, close])
  return ref
}

// Seçim kipi (toplu bırakma) ve hızlı bırakma: quickUntrack kartın köşe "×"idir; select doluysa kart ve hero onay kutusu taşır, tıklama seçer.
export interface Selection { active: boolean; ids: Set<string>; toggle: (id: string) => void }

export interface AgentActions {
  onOpen: (agent: AgentSession) => void
  onQuickUntrack?: (agent: AgentSession) => void
  onResume?: (agent: AgentSession) => void
  onDetails?: (agent: AgentSession) => void
  onLink?: (agent: AgentSession) => void
  onUntrack?: (agent: AgentSession) => void
}

// AgentMenu kartın küçük "⋯" menüsüdür: önceki Agents sayfasındaki eylemler (chat'i aç, uygulamasında aç, maddeye bağla, ayrıntılar, takibi bırak) burada kalır.
function AgentMenu({ agent, actions, className, dark }: { agent: AgentSession; actions: AgentActions; className?: string; dark?: boolean }) {
  const [open, setOpen] = useState(false)
  const ref = useDismiss(open, () => setOpen(false))
  const star = useFavorite({ kind: 'chat', id: agent.id, title: agentTitle(agent) })
  const item = 'flex h-9 w-full cursor-pointer items-center gap-2 rounded-lg border-0 bg-transparent px-3 text-left text-[13px] font-semibold text-strong hover:bg-hover'
  const run = (fn?: (agent: AgentSession) => void) => () => { setOpen(false); fn?.(agent) }
  return <div ref={ref} className={cn('absolute z-10', className)}>
    <button type="button" aria-haspopup="menu" aria-expanded={open} aria-label={`${agentTitle(agent)} eylemleri`} data-testid={`agent-menu-${agent.id}`}
      className={cn('inline-flex size-8 cursor-pointer items-center justify-center rounded-full border-0 [&_svg]:size-4', dark ? 'bg-white/10 text-white hover:bg-white/20' : 'bg-surface/85 text-secondary hover:bg-surface hover:text-strong')} onClick={() => setOpen(value => !value)}><Ellipsis /></button>
    {open && <div role="menu" className="absolute top-9 right-0 w-52 rounded-xl border border-line bg-surface p-1 shadow-card" data-testid={`agent-menu-list-${agent.id}`}>
      <button type="button" role="menuitem" className={item} onClick={run(actions.onOpen)}>Chat'i aç</button>
      {star && <button type="button" role="menuitem" className={item} data-testid="agent-menu-star" onClick={run(star.toggle)}>{favoriteLabel(star.on)}</button>}
      {actions.onResume && <button type="button" role="menuitem" className={item} onClick={run(actions.onResume)}>{openLabel(agent.app)}</button>}
      {actions.onLink && <button type="button" role="menuitem" className={item} data-testid="agent-menu-link" onClick={run(actions.onLink)}>Maddeye bağla</button>}
      {actions.onDetails && <button type="button" role="menuitem" className={item} data-testid="agent-menu-details" onClick={run(actions.onDetails)}>Ayrıntılar ve etkinlik</button>}
      {actions.onUntrack && <button type="button" role="menuitem" className={cn(item, 'text-red-text')} data-testid="agent-menu-untrack" onClick={run(actions.onUntrack)}>Takibi bırak</button>}
    </div>}
  </div>
}

// QuickUntrack kartın köşesindeki "×"tir: üzerine gelince ya da odaklanınca görünür, tek tıkla bırakır (çalışan agent'ta önce sorulur).
function QuickUntrack({ agent, actions, className, dark }: { agent: AgentSession; actions: AgentActions; className?: string; dark?: boolean }) {
  if (!actions.onQuickUntrack) return null
  return <button type="button" aria-label="Takipten çıkar" title="Takipten çıkar" data-testid={`agent-untrack-${agent.id}`}
    className={cn('absolute z-10 inline-flex size-8 cursor-pointer items-center justify-center rounded-full border-0 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 [&_svg]:size-4 max-[700px]:opacity-100', dark ? 'bg-white/10 text-white hover:bg-white/20' : 'bg-surface/85 text-secondary hover:bg-surface hover:text-red-text', className)}
    onClick={() => actions.onQuickUntrack?.(agent)}><X /></button>
}

// SelectBox seçim kipinde kartın onay kutusudur.
function SelectBox({ agent, selection, className }: { agent: AgentSession; selection: Selection; className?: string }) {
  return <label className={cn('absolute z-10 flex size-8 cursor-pointer items-center justify-center rounded-full bg-surface/90', className)}>
    <input type="checkbox" className="size-4 cursor-pointer accent-accent" checked={selection.ids.has(agent.id)} onChange={() => selection.toggle(agent.id)} aria-label={`${agentTitle(agent)} seç`} data-testid={`agents-select-${agent.id}`} />
  </label>
}

function HeroCard({ agent, text, extra, onMore, actions, selection, leaving, now }: { agent: AgentSession; text: string; extra: number; onMore: () => void; actions: AgentActions; selection: Selection; leaving: boolean; now: Date }) {
  const asks = useContext(AsksContext).has(agent.id), state = botStateOf(agent, now, asks)
  const [c1] = botColors(agent.color)
  const approval = state === 'approval'
  const repo = agentRepo(agent)
  const branch = latestRepo(agent)?.branch
  const label = botLabel(agent, now, asks)
  return <section className={cn('group relative flex flex-wrap items-center gap-x-9 gap-y-6 rounded-3xl bg-hero px-9 py-8  text-white shadow-[0_28px_56px_-28px_rgba(20,60,140,.55)] transition-all duration-200 max-[700px]:flex-col max-[700px]:items-start max-[700px]:px-5 max-[700px]:py-6', leaving && 'pointer-events-none scale-[.98] opacity-0')} data-leaving={leaving ? 'true' : undefined} data-testid="agents-hero" data-agent-id={agent.id} data-state={state}>
    <div className="relative flex h-[170px] w-[150px] shrink-0 items-end justify-center">
      <span className="agbot-halo absolute top-5 left-[15px] size-[120px] rounded-full" style={{ background: `radial-gradient(circle, color-mix(in srgb, ${c1} 55%, transparent) 0%, transparent 70%)` }} aria-hidden="true" />
      <AgentBot color={agent.color} state={state} size={130} label={`${agentTitle(agent)} agent, ${approval ? 'onay bekliyor' : 'seni bekliyor'}`} className="relative" />
      <span className={cn('absolute top-1.5 -right-1.5 inline-flex size-[30px] items-center justify-center rounded-full text-[15px] font-extrabold text-white shadow-[0_0_0_4px_var(--hero)]', approval ? 'bg-orange' : 'bg-[#0087ff]')} aria-hidden="true" data-testid="agents-hero-badge">!</span>
    </div>
    <div className="flex min-w-[min(480px,100%)] flex-[1_1_480px] flex-col gap-4">
      <div className="flex flex-col gap-1">
        <span className={cn('inline-flex items-center gap-2 text-[12px] font-bold tracking-[.06em] uppercase', approval ? 'text-[#ffc27a]' : 'text-[#8cc8ff]')} data-testid="agents-hero-state"><span className={cn('size-[7px] rounded-full', approval ? 'bg-orange' : 'bg-[#0087ff]')} aria-hidden="true" />{label}</span>
        <h2 className={cn(DISPLAY, 'm-0 text-[30px] leading-9 font-bold tracking-[-0.02em] [overflow-wrap:anywhere]')} data-testid="agents-hero-title"><a href={`/agents/${agent.id}`} data-testid={`agent-row-${agent.id}`} className="text-inherit no-underline hover:underline" onClick={event => plainClick(event, () => actions.onOpen(agent))}>{agentTitle(agent)}</a></h2>
        <span className="text-[13px] text-[#939d9a]" data-testid="agents-hero-meta">{[clientLabel(agent.client), repo, branch].filter(Boolean).join(' · ')}{agent.work_item && <> · <span className="font-mono text-[#8cc8ff]">{agent.work_item}</span></>}</span>
      </div>
      {text && <div className="relative max-w-[560px] self-start rounded-[4px_18px_18px_18px] bg-white px-[18px] py-3.5 text-[16px] leading-[25px] text-[#131717] [overflow-wrap:anywhere]" data-testid="agents-hero-bubble">{text}</div>}
      <div className="flex flex-wrap items-center gap-2.5">
        <a href={`/agents/${agent.id}`} className="inline-flex h-[42px] items-center gap-2 rounded-xl bg-[#0087ff] px-[18px] text-[14px] font-bold text-white no-underline hover:bg-[#0070d3] [&_svg]:size-3.5" data-testid="agents-hero-reply" onClick={event => plainClick(event, () => actions.onOpen(agent))}>Yanıtla<ArrowRight /></a>
        {actions.onResume && <button type="button" className="inline-flex h-[42px] cursor-pointer items-center rounded-xl border border-[#424846] bg-transparent px-4 text-[14px] font-semibold text-[#dee1e0] hover:bg-white/10" data-testid="agents-hero-vscode" onClick={() => actions.onResume?.(agent)}>{openLabel(agent.app)}</button>}
        {extra > 0 && <button type="button" className="cursor-pointer border-0 bg-transparent px-1 text-[13px] font-semibold text-[#8cc8ff] underline-offset-2 hover:underline" data-testid="agents-more-waiting" onClick={onMore}>+{extra} daha seni bekliyor</button>}
      </div>
    </div>
    {selection.active
      ? <SelectBox agent={agent} selection={selection} className="top-4 right-4" />
      : <><QuickUntrack agent={agent} actions={actions} className="top-4 right-14" dark /><AgentMenu agent={agent} actions={actions} className="top-4 right-4" dark /></>}
  </section>
}

function AgentCard({ agent, actions, selection, leaving, now }: { agent: AgentSession; actions: AgentActions; selection: Selection; leaving: boolean; now: Date }) {
  const asks = useContext(AsksContext).has(agent.id), state = botStateOf(agent, now, asks)
  const [c1] = botColors(agent.color)
  const quiet = state === 'sleeping' || state === 'done'
  const picked = selection.ids.has(agent.id)
  return <div className={cn('agcard group relative flex flex-col overflow-hidden rounded-[20px] bg-surface shadow-[0_1px_2px_rgba(19,23,23,.04),0_12px_28px_-18px_rgba(19,23,23,.28)] transition-[opacity,transform] duration-200', quiet && 'opacity-95', picked && 'ring-2 ring-accent', leaving && 'pointer-events-none scale-95 opacity-0')} data-leaving={leaving ? 'true' : undefined} data-selected={picked ? 'true' : undefined} data-testid="agents-card" data-state={state}>
    <a href={`/agents/${agent.id}`} data-testid={`agent-row-${agent.id}`} className="flex flex-col text-inherit no-underline focus-visible:outline-2 focus-visible:outline-blue" onClick={event => plainClick(event, () => (selection.active ? selection.toggle(agent.id) : actions.onOpen(agent)))}>
      <span className="relative flex h-32 items-center justify-center" style={{ background: `linear-gradient(180deg, color-mix(in srgb, ${c1} 33%, transparent) 0%, color-mix(in srgb, ${c1} 13%, transparent) 100%)` }}>
        <AgentBot color={agent.color} state={state} size={64} label={`${agentTitle(agent)} agent, ${botLabel(agent, now, asks)}`} />
        <span className={cn('absolute top-3 left-3 inline-flex h-6 items-center gap-1.5 rounded-full bg-surface/85 px-[9px] text-[11px] font-bold', quiet ? 'text-muted' : 'text-secondary')} data-testid="agents-card-badge"><span className={cn('size-1.5 rounded-full', DOT[state])} aria-hidden="true" />{botLabel(agent, now, asks)}</span>
      </span>
      <span className="flex flex-col gap-2 px-[18px] pt-4 pb-[18px]">
        <span className={cn(DISPLAY, 'line-clamp-2 text-[17px] leading-[23px] font-bold tracking-[-0.01em] text-strong')}>{agentTitle(agent)}</span>
        <span className="flex min-w-0 items-center gap-2 text-[12px] text-faint"><span className="shrink-0 font-mono font-bold text-secondary">{agentKey(agent)}</span><span className="truncate">{agentRepo(agent)}</span></span>
      </span>
    </a>
    {selection.active
      ? <SelectBox agent={agent} selection={selection} className="top-3 right-3" />
      : <><QuickUntrack agent={agent} actions={actions} className="top-3 right-[52px]" /><AgentMenu agent={agent} actions={actions} className="top-3 right-3" /></>}
  </div>
}

// AgentsPage: başlık ("N agent açık · M'i seni bekliyor"), sekmeler, "Yeni sohbet", hero ve karakter kartları. Hero kullanıcıyı en çok bekleyen agent'tır (yoksa hero yok ve
// liste "Agent'lar" başlığını taşır); birden çok bekleyen varsa "+N daha seni bekliyor" listeyi bekleyenlere süzer. loadLastMessage hero için son asistan mesajının özetini getirir.
export function AgentsPage({ agents, onOpen, onNewChat, onResume, onDetails, onLink, onUntrack, loadLastMessage, pluginUsable, onOpenPluginSettings, pendingInstalls = [], onOpenInstall, installHref, pendingApprovals = [], onOpenApproval, approvalHref, now = new Date() }: Omit<AgentActions, 'onUntrack' | 'onQuickUntrack'> & { pendingInstalls?: MarketplaceInstall[]; onOpenInstall?: (install: MarketplaceInstall) => void; installHref?: (install: MarketplaceInstall) => string; pendingApprovals?: PendingApproval[]; onOpenApproval?: (approval: PendingApproval) => void; approvalHref?: (approval: PendingApproval) => string; agents: AgentSession[]; onNewChat?: () => void; onUntrack?: UntrackFn; loadLastMessage?: (id: string) => Promise<string>; pluginUsable?: () => Promise<boolean>; onOpenPluginSettings?: () => void; now?: Date }) {
  const asks = useContext(AsksContext)
  const [filter, setFilter] = useKept<AgentFilter>('agents-filter', 'active')
  const [onlyWaiting, setOnlyWaiting] = useState(false)
  const [notice, setNotice] = useState('')
  // Hızlı bırakma: bırakılan kart çıkarken (istek sürerken) soluklaşır; hata olursa geri gelir. Seç kipi toplu bırakmak içindir.
  const [leaving, setLeaving] = useState<Set<string>>(new Set())
  const [selecting, setSelecting] = useState(false)
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const untrack: UntrackFn | undefined = onUntrack && (async (list, options) => {
    const ids = list.map(item => item.id)
    setLeaving(current => new Set([...current, ...ids]))
    try { await onUntrack(list, options) } catch (error) {
      setNotice(error instanceof Error ? error.message : 'Takipten çıkarılamadı')
      window.setTimeout(() => setNotice(''), 4000)
    } finally { setLeaving(current => new Set([...current].filter(id => !ids.includes(id)))) }
  })
  const flow = useUntrackFlow(untrack)
  const selection: Selection = { active: selecting, ids: picked, toggle: id => setPicked(current => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next }) }
  const stopSelecting = () => { setSelecting(false); setPicked(new Set()) }
  const shown = useMemo(() => agents.filter(filterMatch[filter]), [agents, filter])
  const { hero, waiting } = useMemo(() => pickHero(shown, asks), [shown, asks])
  const activeCount = agents.filter(filterMatch.active).length
  // Onay bekleyen kurulum istekleri ve bağlayıcı yazma onayları (pazar yeri) de "senden bekleyen" sayısına girer.
  const waitingAll = agents.filter(filterMatch.active).filter(agent => waits(agent, asks)).length + pendingInstalls.length + pendingApprovals.length
  const waitingSet = new Set(waiting.map(agent => agent.id))
  const grid = (onlyWaiting && hero ? shown.filter(agent => waitingSet.has(agent.id)) : shown).filter(agent => agent.id !== hero?.id)

  // Hero'nun son mesajı: yalnız hero için ve bu istekte okunur (sunucuda saklanmaz); okunamazsa balon gizlenir.
  const [messages, setMessages] = useState<Record<string, string>>({})
  const heroID = hero?.id
  useEffect(() => {
    if (!heroID || !loadLastMessage || messages[heroID] !== undefined) return
    let cancelled = false
    void loadLastMessage(heroID).then(text => { if (!cancelled) setMessages(current => ({ ...current, [heroID]: text })) }).catch(() => { if (!cancelled) setMessages(current => ({ ...current, [heroID]: '' })) })
    return () => { cancelled = true }
  }, [heroID, loadLastMessage, messages])

  // /agentshell:track eklentiyle gelir: liste boşken eklentinin durumu okunur, okunamazsa genel ipucu kalır.
  const [pluginMissing, setPluginMissing] = useState(false)
  const empty = agents.length === 0
  useEffect(() => {
    if (!empty || !pluginUsable) return
    let cancelled = false
    void pluginUsable().then(usable => { if (!cancelled) setPluginMissing(!usable) }).catch(() => { if (!cancelled) setPluginMissing(false) })
    return () => { cancelled = true }
  }, [empty, pluginUsable])

  // Penceresi açılamayan (terminaldeki, paneldeki) sohbette devam komutu kopyalanır.
  const resume = onResume ?? (async (agent: AgentSession) => {
    if (inApp(agent.app)) return openInApp(agent.id, agent.app)
    try { await navigator.clipboard.writeText(resumeCommand(agent)) } catch { /* pano yoksa komut yine de bildirilir */ }
    setNotice(`Panoya kopyalandı: ${resumeCommand(agent)}`)
    window.setTimeout(() => setNotice(''), 4000)
  })
  const actions: AgentActions = { onOpen, onResume: resume, onDetails, onLink, onUntrack: untrack ? agent => flow.request([agent]) : undefined, onQuickUntrack: untrack ? agent => flow.request([agent]) : undefined }
  const tabs = filterLabels.map(([id, label]) => ({ id, label, count: agents.filter(filterMatch[id]).length }))
  const switchTab = (id: AgentFilter) => { setFilter(id); setOnlyWaiting(false); stopSelecting() }
  const bulk = agents.filter(item => picked.has(item.id))

  return <section className="mx-auto flex w-full max-w-[1120px] flex-col gap-7 pt-2 pb-6" data-testid="agents-page">
    <header className="flex flex-wrap items-center justify-between gap-4">
      <div className="flex flex-col gap-0.5">
        <h1 className={cn(DISPLAY, 'm-0 text-[32px] leading-10 font-bold tracking-[-0.02em]')}>Agents</h1>
        <span className="text-[14px] text-muted" data-testid="agents-subline">{activeCount} agent açık · {waitingAll > 0 ? `${accusative(waitingAll)} seni bekliyor` : 'hiçbiri seni beklemiyor'}</span>
      </div>
      <div className="flex flex-wrap items-center gap-2.5">
        <div role="tablist" aria-label="Sohbetler" className="flex gap-0.5 rounded-xl bg-inset p-1">
          {tabs.map(tab => {
            const active = filter === tab.id
            return <button key={tab.id} type="button" role="tab" aria-selected={active} data-testid={`agents-filter-${tab.id}`} className={cn('h-8 cursor-pointer rounded-[9px] border-0 px-3.5 text-[13px] text-strong', active ? 'bg-surface font-bold shadow-[0_1px_2px_rgba(0,0,0,.08)]' : 'bg-transparent font-semibold text-secondary hover:text-strong')} onClick={() => switchTab(tab.id)}>{tab.label} · {tab.count}</button>
          })}
        </div>
        {onUntrack && shown.length > 0 && <button type="button" aria-pressed={selecting} className={cn('inline-flex h-10 cursor-pointer items-center gap-2 rounded-xl border px-3.5 text-[14px] font-semibold [&_svg]:size-4', selecting ? 'border-strong bg-hover text-strong' : 'border-line bg-surface text-secondary hover:text-strong')} data-testid="agents-select-toggle" onClick={() => (selecting ? stopSelecting() : setSelecting(true))}><ListChecks />Seç</button>}
        {onNewChat && <button type="button" className="inline-flex h-10 cursor-pointer items-center gap-2 rounded-xl border-0 bg-strong px-4 text-[14px] font-bold text-surface hover:opacity-90 [&_svg]:size-3.5" data-testid="agents-new-chat" onClick={onNewChat}><MessageSquarePlus />Yeni sohbet</button>}
      </div>
    </header>
    {selecting && <div className="flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface px-4 py-2.5" data-testid="agents-bulk">
      <span className="text-[13px] font-semibold text-secondary" data-testid="agents-bulk-count">{picked.size} seçili</span>
      <button type="button" className="inline-flex h-9 cursor-pointer items-center rounded-lg border-0 bg-strong px-3.5 text-[13px] font-bold text-surface hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-40" disabled={!picked.size} data-testid="agents-bulk-untrack" onClick={() => { flow.request(bulk); stopSelecting() }}>Takipten çıkar ({picked.size})</button>
      <button type="button" className="inline-flex h-9 cursor-pointer items-center rounded-lg border border-line bg-surface px-3 text-[13px] font-semibold text-secondary hover:text-strong" data-testid="agents-bulk-cancel" onClick={stopSelecting}>Vazgeç</button>
    </div>}
    {notice && <div className="rounded-lg border border-green-border bg-green-soft px-3 py-2 text-[13px] text-green-strong" role="status" data-testid="agents-notice">{notice}</div>}
    {pendingInstalls.length > 0 && <section className="flex flex-col gap-2.5" aria-label="Onay bekleyen kurulumlar" data-testid="agents-pending-installs">
      <h2 className="m-0 text-[13px] leading-[18px] font-bold text-muted">Onay bekleyen kurulumlar · {pendingInstalls.length}</h2>
      <div className="grid grid-cols-1 gap-2.5 min-[700px]:grid-cols-2">{pendingInstalls.map(install => <a key={install.id} href={installHref ? installHref(install) : `/marketplace/installs/${encodeURIComponent(install.id)}`} data-testid={`pending-install-${install.id}`} className="flex items-center gap-3 rounded-xl border border-amber-border bg-amber-soft px-4 py-3 text-inherit no-underline hover:border-amber [&_svg]:size-5 [&_svg]:shrink-0" onClick={event => plainClick(event, () => onOpenInstall?.(install))}>
        <PackageCheck className="text-amber-text" />
        <span className="flex min-w-0 flex-1 flex-col"><strong className="truncate text-[14px] text-strong">{install.name}</strong><span className="truncate text-[12px] text-secondary">{requesterLabel(install.requested_by)} kurulum onayı bekliyor</span></span>
        <ArrowRight className="text-amber-text" />
      </a>)}</div>
    </section>}
    {pendingApprovals.length > 0 && <section className="flex flex-col gap-2.5" aria-label="Onay bekleyen bağlayıcı çağrıları" data-testid="agents-pending-approvals">
      <h2 className="m-0 text-[13px] leading-[18px] font-bold text-muted">Onay bekleyen bağlayıcı çağrıları · {pendingApprovals.length}</h2>
      <div className="grid grid-cols-1 gap-2.5 min-[700px]:grid-cols-2">{pendingApprovals.map(approval => <a key={approval.id} href={approvalHref ? approvalHref(approval) : '/marketplace/installed'} data-testid={`pending-approval-${approval.id}`} className="flex items-center gap-3 rounded-xl border border-amber-border bg-amber-soft px-4 py-3 text-inherit no-underline hover:border-amber [&_svg]:size-5 [&_svg]:shrink-0" onClick={event => plainClick(event, () => onOpenApproval?.(approval))}>
        <ShieldAlert className="text-amber-text" />
        <span className="flex min-w-0 flex-1 flex-col"><strong className="truncate font-mono text-[14px] text-strong">{approval.tool}</strong><span className="truncate text-[12px] text-secondary">{requesterLabel(approval.caller)} yazma çağrısı için onay bekliyor</span></span>
        <ArrowRight className="text-amber-text" />
      </a>)}</div>
    </section>}
    {hero && <HeroCard agent={hero} text={messages[hero.id] ?? ''} extra={waiting.length - 1} onMore={() => setOnlyWaiting(true)} actions={actions} selection={selection} leaving={leaving.has(hero.id)} now={now} />}
    {shown.length > 0
      ? <section className="flex flex-col gap-3.5" aria-label="Agent'lar">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="m-0 text-[13px] leading-[18px] font-bold text-muted" data-testid="agents-grid-title">{hero ? "Diğer agent'lar" : "Agent'lar"} · {grid.length}</h2>
          {onlyWaiting && <button type="button" className="inline-flex h-6 cursor-pointer items-center gap-1 rounded-full border-0 bg-blue-soft px-2.5 text-[11px] font-bold text-blue-text [&_svg]:size-3" data-testid="agents-waiting-filter" onClick={() => setOnlyWaiting(false)}>Yalnız seni bekleyenler<X aria-hidden="true" /></button>}
        </div>
        <div className="grid grid-cols-1 gap-4 min-[700px]:grid-cols-2 min-[1100px]:grid-cols-3" data-testid="agents-grid">{grid.map(agent => <AgentCard key={agent.id} agent={agent} actions={actions} selection={selection} leaving={leaving.has(agent.id)} now={now} />)}</div>
      </section>
      : <div className={cn(card, 'flex min-h-40 flex-col items-center justify-center gap-1.5 text-faint [&_svg]:size-5')} data-testid="agents-empty"><Bot />
        <strong className="text-[13px] text-ink">{agents.length ? 'Bu sekmede sohbet yok' : 'Henüz takip edilen sohbet yok'}</strong>
        {agents.length
          ? <span className="text-[13px]">Başka bir sekme seç.</span>
          : <span className="text-[13px]" data-testid="agents-empty-hint">{pluginMissing ? 'Önce Claude Code eklentisini kur ya da etkinleştir, sonra yeni bir sohbete ' : 'Takip etmek istediğin sohbete '}<code className="rounded bg-inset px-1 py-0.5 font-mono text-ink">/agentshell:track</code> yaz.</span>}
        {empty && pluginMissing && onOpenPluginSettings && <button type="button" className="mt-1.5 inline-flex h-9 cursor-pointer items-center rounded-lg border border-line bg-surface px-3 text-[13px] font-semibold text-secondary hover:text-strong" data-testid="agents-plugin-settings" onClick={onOpenPluginSettings}>Claude Code ayarlarını aç</button>}
      </div>}
    {flow.dialog}
  </section>
}

