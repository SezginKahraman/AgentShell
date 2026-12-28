import { Check, MoonStar, Sun, X } from 'lucide-react'
import { useState } from 'react'
import type { AgentShellApi } from './api/client'
import { comingAlarms, useWorkDay } from './reminders'
import { dateKey } from './sprints'
import type { LoungeSnapshot } from './types'
import { asksOf } from './waiting'
import { isToday, whenLabel } from './when'
import { card, cn, iconButtonGhost } from './ui'

const SEEN_KEY = 'agentshell.digest'
const SHOWN = 3

// digestSlot saate göre özetin türüdür; bildirimle aynı pencereler (internal/runtime/digest.go).
export function digestSlot(now: Date): '' | 'morning' | 'evening' {
  if (now.getDay() === 0 || now.getDay() === 6) return ''
  const hour = now.getHours()
  return hour >= 9 && hour < 12 ? 'morning' : hour >= 18 && hour < 22 ? 'evening' : ''
}

interface DigestProps { api: Pick<AgentShellApi, 'workDay'>; lounge: LoungeSnapshot | null; now: number; onOpenItem: (key: string) => void; onOpenCalendar: () => void }

// DigestCard sabah "bugün ne bekliyor", akşam "ne bitti, ne kaldı" kartıdır. Kapatılınca sıradaki özete kadar görünmez.
export function DigestCard(props: DigestProps) {
  const at = new Date(props.now), slot = digestSlot(at), name = `${dateKey(at)} ${slot}`
  const [seen, setSeen] = useState(() => { try { return localStorage.getItem(SEEN_KEY) } catch { return null } })
  if (!slot || seen === name) return null
  return <Digest {...props} slot={slot} onClose={() => { try { localStorage.setItem(SEEN_KEY, name) } catch { /* depolama kapalı olabilir */ } setSeen(name) }} />
}

function Digest({ api, lounge, now, slot, onClose, onOpenItem, onOpenCalendar }: DigestProps & { slot: 'morning' | 'evening'; onClose: () => void }) {
  const { loaded } = useWorkDay(api)
  if (!loaded) return null
  const asks = asksOf(lounge, now), done = loaded.done ?? []
  const rings = comingAlarms(loaded.alarms).filter(alarm => alarm.open && isToday(dateKey(new Date(alarm.next!)), now))
  if (!asks.length && !(slot === 'morning' ? rings : done).length) return null
  const line = 'm-0 line-clamp-1 max-[1000px]:line-clamp-2 text-[15px] leading-6 text-secondary [&_strong]:text-strong [overflow-wrap:anywhere]'
  return <section className={cn(card, 'relative flex flex-wrap items-start gap-x-3 py-3 pr-14 pl-5')} aria-label={slot === 'morning' ? 'Günün başı' : 'Günün sonu'} data-testid="digest">
    {slot === 'morning' ? <Sun className="mt-0.5 size-5 shrink-0 text-amber" aria-hidden="true" /> : <MoonStar className="mt-0.5 size-5 shrink-0 text-indigo-text" aria-hidden="true" />}
    <div className="min-w-0 flex-1">
      {slot === 'evening' && <p className={line}>{done.length ? <><strong>Bugün biten {done.length}:</strong> {done.map((item, index) => <span key={item.key}>{index > 0 && ', '}<button type="button" title={`${item.title ?? ''} · ${item.what}`} className="cursor-pointer border-0 bg-transparent p-0 text-blue-text hover:underline" onClick={() => onOpenItem(item.key)}>{item.key}</button></span>)}</> : 'Bugün kapanan madde yok.'}</p>}
      <p className={line}>{asks.length ? <><strong>{slot === 'morning' ? 'Seni bekleyen' : 'Kalan'} {asks.length}:</strong> {asks.slice(0, SHOWN).map(ask => [ask.key, ask.text].filter(Boolean).join(' ')).map(text => text.length > 70 ? `${text.slice(0, 69)}…` : text).join(' · ')}{asks.length > SHOWN && ` · ${asks.length - SHOWN} tane daha`}</> : <><Check className="mr-1 inline size-4 text-green" aria-hidden="true" />Seni bekleyen bir şey yok.</>}</p>
      {slot === 'morning' && rings.length > 0 && <p className={line}><strong>Çalacak:</strong> {rings.slice(0, SHOWN).map(alarm => `${whenLabel(alarm.next!, now)} ${alarm.title}`).join(' · ')}{rings.length > SHOWN && ` · ${rings.length - SHOWN} tane daha`}</p>}
    </div>
    <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[14px] leading-6 font-semibold text-blue-text hover:underline max-[1000px]:ml-8 max-[1000px]:basis-full max-[1000px]:text-left" onClick={onOpenCalendar}>Takvimde bak</button>
    <button type="button" className={cn(iconButtonGhost, 'absolute top-2 right-2')} aria-label="Özeti kapat" title="Özeti kapat" onClick={onClose}><X /></button>
  </section>
}
