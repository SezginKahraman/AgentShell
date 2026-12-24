import { ChevronsLeft, ChevronsRight, MessageSquarePlus, Search, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { agentTitle, agoText } from './agents'
import { AgentBot, botStateOf } from './agentBot'
import type { AgentSession, AgentState } from './types'
import { modKey, shiftKey } from './shortcuts'
import { cn } from './ui'
import { useUntrackFlow } from './untrack'
import type { UntrackFn } from './untrack'

// Sohbet sayfasının sol sütunu: takipteki konuşmalar, en yeni etkinlik önce. Satıra tıklamak sohbeti yerinde değiştirir (sayfa yenilenmez, liste kaydırması korunur).

export const RAIL_KEY = 'agentshell.chat.rail'
export const PANEL_KEY = 'agentshell.chat.panel'

// readFlag tarayıcıda saklanan açık/kapalı tercihini okur; kayıt yoksa fallback.
export function readFlag(key: string, fallback: boolean): boolean {
  try { const value = window.localStorage.getItem(key); return value === 'open' ? true : value === 'closed' ? false : fallback } catch { return fallback }
}
export function writeFlag(key: string, open: boolean) {
  try { window.localStorage.setItem(key, open ? 'open' : 'closed') } catch { /* depolama kapalı olabilir */ }
}

// useMediaQuery bir ortam sorgusunun anlık sonucudur; matchMedia olmayan ortamda (test) false.
export function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() => typeof window !== 'undefined' && !!window.matchMedia?.(query).matches)
  useEffect(() => {
    const media = window.matchMedia?.(query)
    if (!media) return
    const update = () => setMatches(media.matches)
    update()
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [query])
  return matches
}

export interface RailBadge { label: string; pill: string; dot: string; pulse?: boolean }

// railBadge satırın durum rozetidir: çalışıyor yeşil (nabızlı), sırada sende mavi, onay bekliyor turuncu, sessiz ve gerisi gri.
export function railBadge(state: AgentState): RailBadge {
  switch (state) {
    case 'working': return { label: 'çalışıyor', pill: 'bg-green-soft text-green-strong', dot: 'bg-accent', pulse: true }
    case 'your_turn': return { label: 'sırada sende', pill: 'bg-blue-soft text-blue-text', dot: 'bg-blue' }
    case 'needs_approval': return { label: 'onay bekliyor', pill: 'bg-orange-soft text-orange-text', dot: 'bg-orange' }
    case 'stale': return { label: 'sessiz', pill: 'bg-chip text-muted', dot: 'bg-faint' }
    case 'dormant': return { label: 'uykuda', pill: 'bg-chip text-muted', dot: 'bg-faint' }
    default: return { label: 'bitti', pill: 'bg-chip text-muted', dot: 'bg-faint' }
  }
}

// railAgents takipteki konuşmaları en yeni etkinlik önce sıralar ve başlığa ya da madde anahtarına göre süzer (büyük küçük harf önemsiz).
export function railAgents(agents: AgentSession[], query: string): AgentSession[] {
  const needle = query.trim()
  // Hem düz hem Türkçe küçük harfe çevirme denenir: "PROVIDER" ve "Işık" (ı/İ) aynı yazımla bulunur.
  const has = (text: string) => !needle || text.toLowerCase().includes(needle.toLowerCase()) || text.toLocaleLowerCase('tr').includes(needle.toLocaleLowerCase('tr'))
  return agents
    .filter(agent => agent.tracked !== false)
    .filter(agent => has(agentTitle(agent)) || has(agent.work_item ?? ''))
    .sort((a, b) => b.last_event_at.localeCompare(a.last_event_at))
}

export interface AgentRailProps {
  agents: AgentSession[]
  currentID: string
  collapsed: boolean
  onCollapsed: (collapsed: boolean) => void
  onSwitch: (id: string) => void
  onNewChat?: () => void
  // onUntrack satırın "×" düğmesi ve Delete/Backspace ile hızlı bırakmadır; bakılan sohbet bırakılırsa liste sıradaki konuşmaya geçer.
  onUntrack?: UntrackFn
  now: Date
}

// AgentRail sol sütundur: arama, "Yeni sohbet" ve konuşma satırları. ⌘/Ctrl+Shift+K aramaya odaklanır; Alt+↑/↓ listede önceki/sonraki konuşmaya geçer.
export function AgentRail({ agents, currentID, collapsed, onCollapsed, onSwitch, onNewChat, onUntrack, now }: AgentRailProps) {
  const [query, setQuery] = useState('')
  const narrow = useMediaQuery('(max-width: 899px)')
  const icons = collapsed || narrow
  const search = useRef<HTMLInputElement>(null)
  const wantFocus = useRef(false)
  const list = useMemo(() => railAgents(agents, query), [agents, query])

  // Bakılan konuşma bırakılırsa önce sıradakine (yoksa öncekine) geçilir, sonra bırakılır: sayfa "bulunamadı"ya düşmez.
  const railUntrack: UntrackFn | undefined = onUntrack && (async (items, options) => {
    const gone = new Set(items.map(item => item.id))
    if (gone.has(currentID)) {
      const at = list.findIndex(agent => agent.id === currentID)
      const target = [...list.slice(at + 1), ...list.slice(0, at).reverse()].find(agent => !gone.has(agent.id))
      if (target) onSwitch(target.id)
    }
    await onUntrack(items, options)
  })
  const flow = useUntrackFlow(railUntrack)

  // Kısayollar sayfa açıkken her yerde çalışır (yazı alanındayken de): ⌘/Ctrl+Shift+K arama, Alt+↑/↓ konuşma değiştirme.
  const move = useRef({ list, currentID, onSwitch })
  move.current = { list, currentID, onSwitch }
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.shiftKey && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        if (search.current) search.current.focus()
        else { wantFocus.current = true; onCollapsed(false) }
        return
      }
      if (event.altKey && (event.key === 'ArrowUp' || event.key === 'ArrowDown')) {
        const { list: items, currentID: current, onSwitch: change } = move.current
        const at = items.findIndex(agent => agent.id === current)
        const target = items[event.key === 'ArrowDown' ? at + 1 : at - 1] ?? (at < 0 ? items[0] : undefined)
        if (!target) return
        event.preventDefault()
        change(target.id)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onCollapsed])
  useEffect(() => { if (!icons && wantFocus.current) { wantFocus.current = false; search.current?.focus() } }, [icons])

  return <aside className={cn('flex min-h-0 shrink-0 flex-col border-r border-line-soft bg-raised', icons ? 'w-[60px]' : 'w-[280px]')} aria-label="Sohbetler" data-testid="chat-rail" data-collapsed={icons ? 'true' : 'false'}>
    <div className={cn('flex flex-col gap-2.5 p-3', icons && 'items-center px-2')}>
      <div className={cn('flex items-center', icons ? 'justify-center' : 'justify-between')}>
        {!icons && <h2 className="m-0 text-[13px] leading-5 font-bold text-strong">Sohbetler <span className="ml-1 font-semibold text-muted" data-testid="rail-count">{list.length}</span></h2>}
        <button type="button" className="inline-flex size-8 cursor-pointer items-center justify-center rounded-lg border-0 bg-transparent text-muted hover:bg-hover hover:text-strong disabled:cursor-default disabled:opacity-40 [&_svg]:size-4" aria-label={icons ? 'Sohbet listesini genişlet' : 'Sohbet listesini daralt'} title={icons ? 'Genişlet' : 'Daralt'} disabled={narrow} data-testid="rail-toggle" onClick={() => onCollapsed(!collapsed)}>{icons ? <ChevronsRight /> : <ChevronsLeft />}</button>
      </div>
      {!icons && <label className="flex h-9 items-center gap-2 rounded-lg border border-line bg-surface px-2.5 text-muted focus-within:border-blue focus-within:shadow-[0_0_0_3px_var(--blue-soft)]">
        <Search className="size-4 shrink-0" aria-hidden="true" />
        <input ref={search} className="h-full min-w-0 flex-1 border-0 bg-transparent text-[13px] text-strong outline-none placeholder:text-faint" placeholder="Başlık ya da madde ara" aria-label="Sohbetlerde ara" data-testid="rail-search" value={query} onChange={event => setQuery(event.target.value)} />
        <kbd className="shrink-0 rounded border border-line-soft px-1 font-sans text-[10px] leading-4 text-faint" aria-hidden="true">{modKey}{shiftKey}K</kbd>
      </label>}
      {onNewChat && (icons
        ? <button type="button" className="inline-flex size-9 cursor-pointer items-center justify-center rounded-lg border border-line bg-surface text-strong hover:bg-hover [&_svg]:size-4" aria-label="Yeni sohbet" title="Yeni sohbet" data-testid="rail-new-chat" onClick={onNewChat}><MessageSquarePlus /></button>
        : <button type="button" className="inline-flex h-9 cursor-pointer items-center justify-center gap-2 rounded-lg border border-line bg-surface px-3 text-[13px] font-semibold text-strong hover:bg-hover [&_svg]:size-4" data-testid="rail-new-chat" onClick={onNewChat}><MessageSquarePlus /> Yeni sohbet</button>)}
    </div>
    <ul className="m-0 flex min-h-0 flex-1 list-none flex-col gap-0.5 overflow-y-auto p-2 pt-0" data-testid="rail-list">
      {list.map(agent => {
        const current = agent.id === currentID
        const badge = railBadge(agent.effective_state)
        const bot = botStateOf(agent, now)
        const title = agentTitle(agent)
        return <li key={agent.id} className="group relative">
          <button type="button" aria-current={current ? 'true' : undefined} onKeyDown={event => { if (railUntrack && (event.key === 'Delete' || event.key === 'Backspace')) { event.preventDefault(); flow.request([agent]) } }} title={icons ? `${title} · ${badge.label}` : undefined} data-testid={`rail-agent-${agent.id}`} data-state={agent.effective_state}
            className={cn('flex w-full cursor-pointer rounded-lg border-0 text-left text-inherit', icons ? 'items-center justify-center p-1.5' : 'flex-col gap-1 px-2.5 py-2', current ? 'bg-surface shadow-[inset_0_0_0_1px_var(--line)]' : 'bg-transparent hover:bg-hover')}
            onClick={() => onSwitch(agent.id)}>
            {icons
              ? <span className="relative flex size-8 items-center justify-center" aria-hidden="true"><AgentBot color={agent.color} state={bot} size={24} animate={bot === 'working'} /><span className={cn('absolute -right-0.5 -bottom-0.5 size-2.5 rounded-full border-2 border-raised', badge.dot, badge.pulse && 'animate-pulse')} /></span>
              : <>
                <span className="flex min-w-0 items-center gap-2">
                  <span className="shrink-0" aria-hidden="true" data-testid="rail-color"><AgentBot color={agent.color} state={bot} size={24} animate={bot === 'working'} /></span>
                  <strong className={cn('min-w-0 flex-1 truncate text-[13px] leading-5', current ? 'font-bold text-strong' : 'font-semibold text-strong')}>{title}</strong>
                  {agent.work_item && <span className="shrink-0 rounded bg-chip px-1.5 font-mono text-[10.5px] leading-4 font-bold text-secondary" data-testid="rail-item">{agent.work_item}</span>}
                </span>
                <span className="flex items-center justify-between gap-2 pl-4">
                  <span className={cn('inline-flex items-center gap-1.5 rounded-full px-2 text-[11px] leading-[18px] font-semibold', badge.pill)} data-testid="rail-badge"><span className={cn('size-1.5 rounded-full', badge.dot, badge.pulse && 'animate-pulse')} aria-hidden="true" />{badge.label}</span>
                  <span className="shrink-0 text-[11px] leading-4 text-faint" data-testid="rail-time">{agoText(agent.last_event_at, now)}</span>
                </span>
              </>}
          </button>
          {railUntrack && !icons && <button type="button" aria-label="Takipten çıkar" title="Takipten çıkar" data-testid={`rail-untrack-${agent.id}`}
            className="absolute top-1.5 right-1.5 z-10 inline-flex size-6 cursor-pointer items-center justify-center rounded-md border-0 bg-surface/90 text-muted opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 hover:text-red-text [&_svg]:size-3.5" onClick={event => { event.stopPropagation(); flow.request([agent]) }}><X /></button>}
        </li>
      })}
      {!list.length && !icons && <li className="px-2 py-6 text-center text-[12px] text-faint" data-testid="rail-empty">{query.trim() ? 'Eşleşen sohbet yok' : 'Takipte sohbet yok'}</li>}
    </ul>
    {flow.dialog}
  </aside>
}
