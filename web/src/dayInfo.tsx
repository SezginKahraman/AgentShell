import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { clock, shortDuration } from './agents'
import type { AgentShellApi } from './api/client'
import { alarmNote, mutedText, repeatText } from './reminders'
import type { DayAlarm, DayBlock, DayTurn, DayWork } from './types'
import { whenLabel } from './when'
import { cn } from './ui'

// Takvimde üstünde durulan şeyi anlatan kartların içi: çalışma parçası, hatırlatma ve nöbet.

// FEW bu kadar konuşma birlikte yazılır; daha çoksa yalnız imlecin durduğu saatteki.
const FEW = 3
const OTHERS = 6
// SETTLED_MS bundan önce biten parçanın yazısı artık değişmez, bir kez okunur.
const SETTLED_MS = 20 * 60_000

export const blockRange = (from: number, to: number, live: boolean) => `${clock(from)}-${live ? 'şimdi' : clock(to)}`
export const blockTitle = (block: DayBlock, title?: string) => block.key ? `${block.key} ${title ?? ''}`.trim() : 'Maddesiz çalışma'

const ASKED: Record<string, string> = { user: 'Sen yazdın', lounge: "Meydan'dan yazdın", alarm: 'Kendi hatırlatması çaldı' }
const whoAsked = (turn: DayTurn) => !turn.from ? 'İşine devam etti' : turn.from === 'agent' ? `${turn.name || 'Başka bir sohbet'} yazdı` : ASKED[turn.from]

// useDayWork parçada konuşulanları okur. Daha önce okunan hemen görünür, arkadan yenilenir: kapanış yazısı parça bittikten sonra gelebilir.
function useDayWork(api: Pick<AgentShellApi, 'dayWork'>, known: Map<string, DayWork>, session: string, from: string, to: string) {
  const key = `${session} ${from}`
  const [work, setWork] = useState(known.get(key))
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    if (known.has(key) && to && Date.now() - Date.parse(to) > SETTLED_MS) return
    let current = true
    api.dayWork(session, from, to || new Date().toISOString()).then(next => { known.set(key, next); if (current) setWork(next) }, () => { if (current) setFailed(true) })
    return () => { current = false }
  }, [api, known, key, session, from, to])
  return { work, failed }
}

// turnsAt gösterilecek konuşmalardır. Ajan arka plandaki işinin sonucuyla sürdüyse hangi isteğin üstünde olduğu asked'dedir.
export function turnsAt(turns: DayTurn[], at: number): { turn: DayTurn; asked?: DayTurn }[] {
  const index = turns.length <= FEW ? -1 : Math.max(0, turns.filter(turn => Date.parse(turn.at) <= at).length - 1)
  return (index < 0 ? turns : [turns[index]]).map(turn => {
    const asked = turn.from || index < 0 ? undefined : turns.slice(0, index).filter(other => other.from).at(-1)
    return { turn, asked: asked?.from === 'alarm' ? undefined : asked }
  })
}

const Head = ({ time, note, name }: { time: string; note: string; name?: string }) => <p className="m-0 flex items-baseline gap-2 text-[14px] leading-5 text-secondary"><strong className="text-[15px] text-strong tabular-nums">{time}</strong><span>{note}</span>{name && <span className="ml-auto min-w-0 truncate">{name}</span>}</p>
const Title = ({ children }: { children: ReactNode }) => <p className="m-0 mt-1 line-clamp-2 text-[15px] leading-[22px] font-bold text-strong">{children}</p>
const Line = ({ children, className }: { children: ReactNode; className?: string }) => <p className={cn('m-0 text-[14px] leading-5 text-secondary', className)}>{children}</p>
const Asked = ({ turn }: { turn: DayTurn }) => <>
  <Line><span className="tabular-nums">{clock(Date.parse(turn.at))}</span> {whoAsked(turn)}</Line>
  {turn.ask && <Line className="line-clamp-2">“{turn.ask}”</Line>}
</>

// BlockInfo bir çalışma parçasını anlatır: ne zaman, hangi maddede, ne istendi, ajan ne dedi, ne yaptı. at imlecin gösterdiği andır.
export function BlockInfo({ api, known, session, name, block, live, now, at, titleOf }: { api: Pick<AgentShellApi, 'dayWork'>; known: Map<string, DayWork>; session: string; name: string; block: DayBlock; live: boolean; now: number; at: number; titleOf: (key: string) => string | undefined }) {
  const { work, failed } = useDayWork(api, known, session, block.from, live ? '' : block.to)
  const from = Date.parse(block.from), to = live ? now : Date.parse(block.to), others = block.others ?? [], turns = work?.turns ?? []
  return <>
    <Head time={blockRange(from, to, live)} note={shortDuration(to - from)} name={name} />
    <Title>{blockTitle(block, block.key && titleOf(block.key))}</Title>
    {others.length > 0 && <Line>Ayrıca {others.slice(0, OTHERS).join(', ')}{others.length > OTHERS && ` ve ${others.length - OTHERS} madde daha`}</Line>}
    {turnsAt(turns, at).map(({ turn, asked }) => <div key={turn.at} className="mt-2.5 border-0 border-t border-solid border-line-soft pt-2.5" data-testid="hover-turn">
      {asked && <Asked turn={asked} />}
      <Asked turn={turn} />
      {turn.said && <p className={cn('m-0 mt-1 text-[15px] leading-[22px] text-strong', turns.length > 1 && turns.length <= FEW ? 'line-clamp-3' : 'line-clamp-5')}>{turn.said}</p>}
    </div>)}
    {!!work?.facts.length && <Line className="mt-2.5 line-clamp-2 border-0 border-t border-solid border-line-soft pt-2.5">{work.facts.join(', ')}</Line>}
    {!work && <Line className="mt-2.5 text-muted">{failed ? 'Sohbetin kaydı okunamadı.' : 'Ne yaptığına bakılıyor…'}</Line>}
    {work && !turns.length && !work.facts.length && <Line className="mt-2.5 text-muted">Bu saatin konuşma kaydı yok.</Line>}
    {turns.length > FEW && <Line className="mt-2.5 text-[13px] text-muted">Burada {turns.length} konuşma var, imleci kaydırınca o saatteki gelir.</Line>}
  </>
}

// AlarmInfo çalmış ya da çalacak bir hatırlatmayı anlatır.
export function AlarmInfo({ alarm, at, now, titleOf }: { alarm: DayAlarm; at: number; now: number; titleOf: (key: string) => string | undefined }) {
  const muted = at >= now && mutedText(alarm)
  return <>
    <Head time={clock(at)} note={at < now ? 'çaldı' : muted ? '' : `çalacak, ${shortDuration(at - now)} sonra`} name={alarmNote(alarm)} />
    {muted && <Line className="font-semibold text-amber-text">{muted}</Line>}
    <Title>{alarm.title}</Title>
    {alarm.key && titleOf(alarm.key) && <Line>{alarm.key} {titleOf(alarm.key)}</Line>}
    {alarm.text.trim() !== alarm.title && <Line className="mt-1.5 line-clamp-6 whitespace-pre-line">{alarm.text}</Line>}
  </>
}

// WatchInfo çok sık çalan nöbetleri sayar.
export const WatchInfo = ({ alarms, now }: { alarms: DayAlarm[]; now: number }) => <div className="flex flex-col gap-2.5">{alarms.map(alarm => <div key={alarm.id}>
  <Head time={repeatText(alarm)} note={alarm.next ? `sıradaki ${whenLabel(alarm.next, now)}` : ''} />
  <Line className="line-clamp-3">{alarm.title}</Line>
</div>)}</div>
