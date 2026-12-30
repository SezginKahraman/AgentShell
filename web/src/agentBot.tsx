import { createContext, useEffect, useId, useMemo, useState, type ReactNode } from 'react'
import { shortDuration } from './agents'
import type { AgentSession } from './types'
import { cn } from './ui'

// Agent karakteri: kapsül gövdeli, vizörlü küçük robot. Aynı bileşen Agents sayfasında, sohbet listesinde ve Oturum panelinde çizilir; bir agent her yerde aynı görünür.

// BOT_COLORS konuşmanın renk dizinini (0..7) gövde gradyanına eşler: tasarımın altı çifti, ardından mavi ve limon.
export const BOT_COLORS: readonly (readonly [string, string])[] = [
  ['#a6f2d3', '#17a57a'], ['#ffd9a3', '#ff7a59'], ['#dcc2ff', '#7b4dff'], ['#fff0a6', '#efa01e'],
  ['#ffbccd', '#e3466d'], ['#aef4ff', '#178fb8'], ['#9fd6ff', '#2f6bff'], ['#d9f58a', '#6aa31a'],
]

export const botColors = (index: number): readonly [string, string] => BOT_COLORS[((index % BOT_COLORS.length) + BOT_COLORS.length) % BOT_COLORS.length]

// BotState karakterin hâlidir: çalışıyor (meşgul), onay bekliyor ve seni bekliyor (cevaplanacak kartı var), boşta, uyuyor (uzun sessizlik) ve bitti.
export type BotState = 'working' | 'approval' | 'waiting' | 'idle' | 'sleeping' | 'done'

// SLEEP_AFTER_MS sessiz bir agent'ın uyuyor sayıldığı süredir (12 saat).
export const SLEEP_AFTER_MS = 12 * 3600_000

// AsksContext cevaplanacak sorusu ya da kartı olan sohbetlerdir (waiting.ts askingChats): "seni bekliyor" her sayfada yalnız bunlar için yazar.
export const AsksContext = createContext<ReadonlySet<string>>(new Set())

// AsksProvider kümeyi yalnız içindekiler değişince yeniler: her Meydan olayında bütün kartlar yeniden çizilmesin.
export function AsksProvider({ ids, children }: { ids: string[]; children: ReactNode }) {
  const key = [...new Set(ids)].sort().join(' ')
  const asks = useMemo(() => new Set(key.split(' ').filter(Boolean)), [key])
  return <AsksContext.Provider value={asks}>{children}</AsksContext.Provider>
}

// botStateOf gerçek veriden karakter hâlini çıkarır: onay bekliyor doğrudan; asks (cevaplanacak kartı var) seni bekliyor; çalışıyor çalışıyor; bitti bitti; kalanı
// (turu biten, sessiz, uykuda) son olaydan geçen süreye göre boşta (12 saatten az) ya da uyuyor (12 saat ve üzeri, uykuda dahil).
export function botStateOf(agent: Pick<AgentSession, 'effective_state' | 'last_event_at'>, now: Date, asks = false): BotState {
  if (agent.effective_state === 'needs_approval') return 'approval'
  if (agent.effective_state === 'working') return 'working'
  if (asks) return 'waiting'
  switch (agent.effective_state) {
    case 'ended': return 'done'
    case 'dormant': return 'sleeping'
    default: return now.getTime() - new Date(agent.last_event_at).getTime() >= SLEEP_AFTER_MS ? 'sleeping' : 'idle'
  }
}

// botLabel karakterin durum yazısıdır ("Seni bekliyor · 19 dk", "Boşta · 2 sa", "Uyuyor · 21 sa").
export function botLabel(agent: Pick<AgentSession, 'effective_state' | 'last_event_at' | 'state_since'>, now: Date, asks = false): string {
  const state = botStateOf(agent, now, asks)
  const since = (iso: string) => shortDuration(now.getTime() - new Date(iso).getTime(), true)
  switch (state) {
    case 'working': return 'Çalışıyor'
    case 'approval': return `Onay bekliyor · ${since(agent.state_since)}`
    case 'waiting': return `Seni bekliyor · ${since(agent.state_since)}`
    case 'idle': return `Boşta · ${since(agent.last_event_at)}`
    case 'sleeping': return `Uyuyor · ${since(agent.last_event_at)}`
    default: return 'Bitti'
  }
}

// usePrefersReducedMotion kullanıcının hareket azaltma tercihini izler (matchMedia yoksa false).
export function usePrefersReducedMotion(): boolean {
  const query = '(prefers-reduced-motion: reduce)'
  const [reduced, setReduced] = useState(() => typeof window !== 'undefined' && !!window.matchMedia?.(query).matches)
  useEffect(() => {
    const media = window.matchMedia?.(query)
    if (!media) return
    const update = () => setReduced(media.matches)
    update()
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [])
  return reduced
}

export interface AgentBotProps {
  // color konuşmanın renk dizinidir (0..7).
  color: number
  state: BotState
  // size gövdenin piksel genişliğidir (yükseklik 1,25 katı).
  size?: number
  // animate kapalıysa karakter durağandır; açıkken bile hareket azaltma tercihi hareketi kapatır.
  animate?: boolean
  // colors verilirse gövde bu iki renkle çizilir (Meydan aynı renge düşen ajanları ayırır).
  colors?: readonly [string, string]
  label?: string
  className?: string
}

const OPEN_EYES = new Set<BotState>(['working', 'approval', 'waiting', 'idle'])

// AgentBot karakteri çizer. Çalışıyor: göz açık, hızlı sallanma ve küçük yeşil nabız noktası. Onay bekliyor ve seni bekliyor: göz açık, etrafa bakar. Boşta: yavaş sallanma.
// Uyuyor: kapalı gözler, nefes alma, soluk renk ve uçuşan "zz". Bitti: kapalı gözler, durağan, soluk.
export function AgentBot({ color, state, size = 64, animate = true, colors, label, className }: AgentBotProps) {
  const reduced = usePrefersReducedMotion()
  const moving = animate && !reduced
  const [c1, c2] = colors ?? botColors(color)
  const id = useId().replace(/[^a-zA-Z0-9]/g, '')
  const hero = size >= 100
  const open = OPEN_EYES.has(state)
  const desaturated = state === 'sleeping' || state === 'done'
  const body = moving ? (state === 'working' ? 'agbot-bob-fast' : state === 'sleeping' ? 'agbot-breathe' : state === 'done' ? '' : 'agbot-bob') : ''
  const eyes = moving && open ? 'agbot-blink' : ''
  const look = moving && (state === 'approval' || state === 'waiting' || state === 'idle') ? 'agbot-look' : ''
  const text = label ?? `agent, ${{ working: 'çalışıyor', approval: 'onay bekliyor', waiting: 'seni bekliyor', idle: 'boşta', sleeping: 'uyuyor', done: 'bitti' }[state]}`
  return <span className={cn('agbot-hop relative inline-flex shrink-0', className)} data-testid="agent-bot" data-state={state} data-color={((color % 8) + 8) % 8} data-animated={moving ? 'true' : 'false'}>
    <svg role="img" aria-label={text} width={size} height={Math.round(size * 1.25)} viewBox="0 0 100 124" className={body} style={desaturated ? { filter: 'saturate(.7)' } : undefined}>
      <defs><linearGradient id={`g${id}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor={c1} /><stop offset="1" stopColor={c2} /></linearGradient></defs>
      <ellipse cx="50" cy="118" rx={hero ? 26 : 24} ry="4" fill={hero ? '#000000' : '#131717'} opacity={hero ? 0.45 : 0.12} />
      <rect x="18" y="8" width="64" height="104" rx="32" fill={`url(#g${id})`} />
      <ellipse cx="34" cy="26" rx="7" ry="11" fill="#ffffff" opacity={hero ? 0.35 : 0.4} />
      <rect x="26" y="40" width="48" height="30" rx="15" fill={hero ? '#0d1220' : '#1a1f2b'} />
      {open
        ? <g className={look}>
          <rect className={eyes} x={hero ? 35 : 36} y={hero ? 48 : 50} width={hero ? 9 : 8} height={hero ? 14 : 11} rx={hero ? 4.5 : 4} fill={hero ? '#bfe6ff' : '#e9f6ff'} />
          <rect className={eyes} x={hero ? 56 : 56} y={hero ? 48 : 50} width={hero ? 9 : 8} height={hero ? 14 : 11} rx={hero ? 4.5 : 4} fill={hero ? '#bfe6ff' : '#e9f6ff'} />
        </g>
        : <g fill="none" stroke="#e9f6ff" strokeWidth="3" strokeLinecap="round" data-testid="agent-bot-closed-eyes"><path d="M35 55 q5 4 10 0" /><path d="M55 55 q5 4 10 0" /></g>}
    </svg>
    {state === 'working' && size >= 40 && <span className={cn('absolute top-1 right-1 size-2.5 rounded-full bg-accent shadow-[0_0_0_3px_var(--green-glow)]', moving && 'agbot-pulse')} aria-hidden="true" data-testid="agent-bot-pulse" />}
    {state === 'sleeping' && size >= 48 && <span className={cn('absolute font-bold text-secondary', moving && 'agbot-zz')} style={{ left: '62%', top: '14%', fontFamily: "'DM Sans', 'Open Sans', sans-serif", fontSize: Math.max(11, Math.round(size * 0.22)), opacity: moving ? undefined : 0.8 }} aria-hidden="true" data-testid="agent-bot-zz">z<span style={{ fontSize: '70%', marginLeft: 1 }}>z</span></span>}
  </span>
}
