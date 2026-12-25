import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { AlarmClock, ChevronLeft, ChevronRight, MessageCircleQuestion, MessageSquareReply, ShieldQuestion } from 'lucide-react'
import { AgentBot, botStateOf } from './agentBot'
import { clock, shortDuration } from './agents'
import type { AgentShellApi } from './api/client'
import { ChatLink } from './chatLink'
import { QuestionActions } from './loungeQuestions'
import { ModalClose } from './modalClose'
import type { LoungeTarget } from './notices'
import { dateKey } from './sprints'
import type { AgentSession, DayAlarm, DayBlock, DayLane, LoungeSnapshot, WorkDay } from './types'
import { asksOf } from './waiting'
import type { Ask } from './waiting'
import { button, buttonPrimary, buttonSmall, card, cn, iconButtonGhost, modalFoot, modalScrim, modalShell, modalTitle } from './ui'

const MINUTE = 60_000, HOUR = 60 * MINUTE
const REFRESH_MS = 15_000
// Mesai dışı boşsa çizelge bu saatleri gösterir; iş ya da hatırlatma taşarsa genişler.
const DAY_START = 8, DAY_END = 19, NIGHT_END = 7
const LANES = 8
const ROWS = 6

const two = (value: number) => String(value).padStart(2, '0')
const dayOf = (key: string) => new Date(`${key}T00:00:00`)
const shiftDay = (key: string, days: number) => { const day = dayOf(key); day.setDate(day.getDate() + days); return dateKey(day) }
const longDay = (key: string) => dayOf(key).toLocaleDateString('tr-TR', { day: 'numeric', month: 'long', weekday: 'long' })

// dayHours çizelgenin ilk ve son saatidir. Gece işi (07:00 öncesi) yalnız istenince görünür, yoksa bütün gün daralırdı.
export function dayHours(times: number[], start: number, night: boolean): { from: number; to: number; hidden: boolean } {
  const hours = times.map(at => (at - start) / HOUR).filter(hour => hour >= 0 && hour <= 24)
  const early = hours.some(hour => hour < NIGHT_END), shown = hours.filter(hour => hour >= NIGHT_END)
  return { from: early && night ? 0 : Math.min(DAY_START, ...shown.map(Math.floor)), to: Math.min(24, Math.max(DAY_END, ...shown.map(Math.ceil))), hidden: early && !night }
}

export interface Mark { alarm: DayAlarm; at: number; left: number; past: boolean; label: '' | 'time' | 'full' }

const TIME_WIDTH = 66, FULL_WIDTH = 170

// placeAlarms hatırlatmaları şeride dizer. Her hatırlatmanın yalnız sıradaki çalışı yazılıdır, sonraki tekrarları noktadır; yazı başka bir hatırlatmanın üstüne binecekse o da nokta olur.
export function placeAlarms(alarms: DayAlarm[], position: (at: number) => number, width: number, now: number): Mark[] {
  const marks = alarms.flatMap(alarm => {
    const times = alarm.times.map(Date.parse), first = times.find(at => at >= now)
    return times.map(at => ({ alarm, at, left: position(at), past: at < now, first: at === first }))
  }).filter(mark => mark.left >= 0 && mark.left <= width).sort((a, b) => a.at - b.at)
  const out: Mark[] = []
  for (const { first, ...mark } of marks) {
    const room = (marks.find(other => other.at > mark.at && other.alarm !== mark.alarm)?.left ?? width) - mark.left
    const label = !first || room < TIME_WIDTH ? '' : room < FULL_WIDTH || mark.alarm.recurring ? 'time' : 'full'
    // Dar çizelgede kendi yazısının altında kalan tekrar çizilmez.
    if (!label && !mark.past && out.some(other => other.alarm === mark.alarm && other.label && mark.left - other.left < TIME_WIDTH + 8)) continue
    out.push({ ...mark, label })
  }
  return out
}

const isToday = (key: string, now: number) => key === dateKey(new Date(now))
const repeatText = (alarm: DayAlarm) => alarm.every_minutes ? `${alarm.every_minutes} dk'da bir`
  : alarm.recurring ? (alarm.times.length > 1 && Date.parse(alarm.times[1]) - Date.parse(alarm.times[0]) === HOUR ? 'her saat' : 'tekrarlar') : alarm.follow_up ? 'takip saati' : ''

function useWidth(fallback: number) {
  const ref = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(fallback)
  useEffect(() => {
    if (!ref.current || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width || fallback))
    observer.observe(ref.current)
    return () => observer.disconnect()
  }, [fallback])
  return [ref, width] as const
}

export interface WorkDayProps {
  api: Pick<AgentShellApi, 'workDay' | 'answerQuestion' | 'actFollowUp'>
  projectID?: string
  lounge: LoungeSnapshot | null
  agents: AgentSession[]
  titleOf: (key: string) => string | undefined
  // blocked başkasını bekleyen maddelerin sayısıdır.
  blocked: number
  onShowBlocked: () => void
  onOpenItem: (key: string) => void
  onOpenChat: (id: string) => void
  onOpenLounge: (target: LoungeTarget) => void
  onRefresh?: () => void
  clockNow?: () => number
}

// WorkDayView günün takvimidir. Şimdi çizgisinin solu yapılan iş, sağı çalacak hatırlatmalardır. Gri bitti, yeşil şu an, mavi gelecek, sarı kullanıcının sırası.
export function WorkDayView({ api, projectID, lounge, agents, titleOf, blocked, onShowBlocked, onOpenItem, onOpenChat, onOpenLounge, onRefresh, clockNow = Date.now }: WorkDayProps) {
  const [now, setNow] = useState(clockNow)
  // picked boşken takvim bugündedir ve gece yarısı kendiliğinden yeni güne geçer.
  const [picked, setPicked] = useState('')
  const [loaded, setLoaded] = useState<WorkDay | null>(null)
  const [error, setError] = useState('')
  const [opened, setOpened] = useState<DayAlarm | null>(null)
  const date = picked || dateKey(new Date(now)), today = isToday(date, now)
  useEffect(() => {
    let current = true
    const load = () => {
      if (document.hidden) return
      setNow(clockNow())
      api.workDay(date, projectID).then(next => { if (current) { setLoaded(next); setError('') } }, cause => { if (current) setError(cause instanceof Error ? cause.message : 'Takvim okunamadı') })
    }
    load()
    const timer = window.setInterval(load, REFRESH_MS)
    document.addEventListener('visibilitychange', load)
    return () => { current = false; window.clearInterval(timer); document.removeEventListener('visibilitychange', load) }
  }, [api, projectID, date, clockNow])
  // Başka güne geçince o gün gelene dek eski günün işi yeni tarihin altında görünmez.
  const day = loaded?.date === date ? loaded : null
  const asks = useMemo(() => asksOf(lounge, now), [lounge, now])
  const working = lounge?.members.filter(member => member.state === 'working').length ?? 0
  const upcoming = useMemo(() => (day?.alarms ?? []).filter(alarm => alarm.next && !alarm.every_minutes), [day])
  const next = upcoming.find(alarm => alarm.open)
  const headline = today
    ? [working ? `${working} ajan çalışıyor` : 'Şu an çalışan ajan yok', asks.length ? `${asks.length} konu seni bekliyor` : 'senden beklenen bir şey yok'].join(', ') + '.' + (next ? ` Sıradaki hatırlatma ${whenLabel(next.next!, now)}.` : '')
    : longDay(date)
  return <div className="flex flex-col gap-5" data-testid="work-day">
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
      <h2 className="m-0 min-w-0 flex-[1_1_420px] text-[20px] leading-7 font-bold text-strong" data-testid="day-headline">{headline}</h2>
      <WeekStrip date={date} now={now} week={loaded?.week ?? []} onPick={key => setPicked(isToday(key, now) ? '' : key)} />
    </div>
    {error && <p role="alert" className="m-0 text-[14px] text-red-text">{error}</p>}
    {day ? <Timetable day={day} today={today} now={now} asks={asks} agents={agents} titleOf={titleOf} onOpenItem={onOpenItem} onOpenChat={onOpenChat} onOpenAlarm={setOpened} />
      : <div className={cn(card, 'h-64')} aria-busy="true" aria-label="Takvim yükleniyor" />}
    <div className={cn('grid items-start gap-5', today && '@[900px]:grid-cols-2')}>
      {today && <Section title="Senden beklenen" count={asks.length} testId="day-asks">
        {asks.length ? <Rows items={asks} render={ask => <AskRow key={ask.id} ask={ask} api={api} now={now} onOpenItem={onOpenItem} onOpenChat={onOpenChat} onOpenLounge={onOpenLounge} onDone={onRefresh} />} /> : <Empty>Cevap, izin ya da onay bekleyen yok.</Empty>}
        {blocked > 0 && <button type="button" className="w-full cursor-pointer border-0 border-t border-solid border-line-soft bg-transparent px-5 py-3 text-left text-[14px] leading-5 text-secondary hover:bg-hover" onClick={onShowBlocked}><strong className="text-red-text">{blocked} madde bloklu</strong>, başkasını bekliyor</button>}
      </Section>}
      {day && <AlarmList alarms={today ? upcoming : day.alarms.filter(alarm => alarm.times.length)} watches={day.alarms.filter(alarm => alarm.every_minutes && alarm.next)} today={today} now={now} title={today ? 'Sıradaki hatırlatmalar' : dayOf(date).getTime() > now ? 'O gün çalacaklar' : 'O günün hatırlatmaları'} onOpen={setOpened} />}
    </div>
    {opened && <AlarmDialog alarm={opened} now={now} onClose={() => setOpened(null)} onOpenItem={onOpenItem} onOpenChat={onOpenChat} />}
  </div>
}

// whenLabel bugünse saati, değilse günüyle saati söyler.
function whenLabel(at: string, now: number): string {
  const key = dateKey(new Date(at))
  if (isToday(key, now)) return clock(at)
  return `${key === shiftDay(dateKey(new Date(now)), 1) ? 'yarın' : dayOf(key).toLocaleDateString('tr-TR', { day: 'numeric', month: 'short', weekday: 'short' })} ${clock(at)}`
}

function WeekStrip({ date, now, week, onPick }: { date: string; now: number; week: WorkDay['week']; onPick: (key: string) => void }) {
  const monday = shiftDay(date, -((dayOf(date).getDay() + 6) % 7))
  return <nav aria-label="Gün seç" className="flex flex-wrap items-center gap-1" data-testid="day-week">
    {!isToday(date, now) && <button type="button" className={cn(button, buttonSmall, 'mr-1')} onClick={() => onPick(dateKey(new Date(now)))}>Bugün</button>}
    <button type="button" aria-label="Önceki hafta" title="Önceki hafta" className={iconButtonGhost} onClick={() => onPick(shiftDay(date, -7))}><ChevronLeft /></button>
    {Array.from({ length: 7 }, (_, index) => shiftDay(monday, index)).map(key => {
      const alarms = week.find(item => item.date === key)?.alarms ?? 0, chosen = key === date
      return <button key={key} type="button" aria-pressed={chosen} aria-label={`${longDay(key)}${alarms ? `, ${alarms} hatırlatma` : ''}`} title={alarms ? `${alarms} hatırlatma` : undefined} data-testid={`day-${key}`}
        className={cn('flex h-14 w-11 cursor-pointer max-[620px]:w-9 flex-col items-center justify-center gap-0.5 rounded-lg border-0 bg-transparent p-0 text-secondary hover:bg-control-hover', chosen && 'bg-strong text-surface hover:bg-strong')} onClick={() => onPick(key)}>
        <span className="text-[12px] leading-4">{dayOf(key).toLocaleDateString('tr-TR', { weekday: 'short' })}</span>
        <span className={cn('text-[16px] leading-5 font-bold tabular-nums', isToday(key, now) && !chosen && 'text-green-strong')}>{dayOf(key).getDate()}</span>
        <i className={cn('h-1 rounded-full', alarms ? (chosen ? 'bg-surface' : 'bg-blue') : 'bg-transparent')} style={{ width: Math.min(24, 4 + alarms * 2) }} aria-hidden="true" />
      </button>
    })}
    <button type="button" aria-label="Sonraki hafta" title="Sonraki hafta" className={iconButtonGhost} onClick={() => onPick(shiftDay(date, 7))}><ChevronRight /></button>
  </nav>
}

const lastWork = (lane: DayLane) => lane.blocks.length ? Date.parse(lane.blocks[lane.blocks.length - 1].to) : 0

function Timetable({ day, today, now, asks, agents, titleOf, onOpenItem, onOpenChat, onOpenAlarm }: { day: WorkDay; today: boolean; now: number; asks: Ask[]; agents: AgentSession[]; titleOf: (key: string) => string | undefined; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void; onOpenAlarm: (alarm: DayAlarm) => void }) {
  const [night, setNight] = useState(false)
  const [all, setAll] = useState(false)
  const [track, width] = useWidth(840)
  const start = dayOf(day.date).getTime()
  const times = [...day.lanes.flatMap(lane => lane.blocks.flatMap(block => [Date.parse(block.from), Date.parse(block.to)])), ...day.alarms.flatMap(alarm => alarm.times.map(Date.parse)), ...(today ? [now] : [])]
  const { from, to, hidden } = dayHours(times, start, night)
  const position = (at: number) => (at - start - from * HOUR) / ((to - from) * HOUR) * width
  const hourWidth = width / (to - from), hourStep = hourWidth < 24 ? 3 : hourWidth < 44 ? 2 : 1
  const hours = Array.from({ length: to - from }, (_, index) => from + index)
  const waits = new Set(asks.map(ask => ask.sessionID))
  // Sırası kullanıcıda olan en üstte, sonra çalışan, sonra bugün hatırlatması çalacak olan.
  const rings = new Set(day.alarms.filter(alarm => alarm.times.some(time => Date.parse(time) >= now)).map(alarm => alarm.session_id))
  const rank = (lane: DayLane) => today && waits.has(lane.session_id) ? 0 : today && lane.state === 'working' ? 1 : rings.has(lane.session_id) ? 2 : lane.open ? 3 : 4
  const lanes = [...day.lanes].sort((a, b) => rank(a) - rank(b) || lastWork(b) - lastWork(a))
  const shown = all ? lanes : lanes.slice(0, LANES)
  if (!lanes.length) return <section className={cn(card, 'px-5 py-10 text-center text-[15px] text-muted')} data-testid="day-empty">{start > now ? 'Bu gün için kurulmuş hatırlatma yok.' : 'Bu gün çalışan ajan yok.'}</section>
  return <section className={cn(card, 'overflow-hidden')} aria-label="Ajanların günü" data-testid="day-timetable">
    <div className="overflow-x-auto"><div className="grid min-w-[720px] grid-cols-[176px_minmax(0,1fr)] @[900px]:grid-cols-[304px_minmax(0,1fr)]">
      <div className="flex items-center border-0 border-b border-solid border-line px-3 @[900px]:px-5">{(hidden || night) && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" onClick={() => setNight(value => !value)}>{night ? 'Geceyi gizle' : 'Gece çalışması da var'}</button>}</div>
      <div ref={track} className="relative h-10 border-0 border-b border-solid border-line text-[13px] text-muted tabular-nums">
        {hours.map((hour, index) => index % hourStep === 0 && !(today && Math.abs(index * hourWidth + 14 - position(now)) < 38) && <span key={hour} className="absolute top-2.5 pl-1.5 leading-5" style={{ left: index * hourWidth }}>{two(hour)}</span>)}
        {today && <span className="absolute top-2 z-10 -translate-x-1/2 rounded-md bg-strong px-1.5 text-[13px] leading-6 font-bold text-surface" style={{ left: Math.min(width - 24, Math.max(24, position(now))) }} data-testid="day-now">{clock(now)}</span>}
      </div>
      {shown.map(lane => {
        const alarms = day.alarms.filter(alarm => alarm.session_id === lane.session_id && !alarm.follow_up)
        const watch = lane.open && start + 24 * HOUR > now ? alarms.filter(alarm => alarm.every_minutes && alarm.next) : []
        return <div key={lane.session_id} className="group contents" role="group" aria-label={lane.name} data-testid={`lane-${lane.session_id}`}>
          <LaneName lane={lane} today={today} waiting={waits.has(lane.session_id)} agent={agents.find(item => item.id === lane.session_id)} now={now} titleOf={titleOf} onOpenItem={onOpenItem} onOpenChat={onOpenChat} />
          <div className="relative h-[54px] overflow-hidden border-0 border-b border-solid border-line-soft group-last:border-b-0">
            {hours.slice(1).map((hour, index) => <i key={hour} className="absolute inset-y-0 w-px bg-line-soft" style={{ left: (index + 1) * hourWidth }} aria-hidden="true" />)}
            {watch.length > 0 && <div className="absolute top-1/2 flex items-center" style={{ left: today ? position(now) : 0, right: 0 }} data-testid="lane-watch"><i className="h-0 min-w-0 flex-1 border-0 border-t-2 border-dashed border-blue-border" aria-hidden="true" /></div>}
            {lane.blocks.map(block => <Block key={block.from} block={block} live={today && lane.state === 'working' && now - Date.parse(block.to) < 5 * MINUTE} now={now} position={position} title={titleOf(block.key ?? '')} onOpenItem={onOpenItem} />)}
            {today && <i className="absolute inset-y-0 z-10 w-0.5 -translate-x-1/2 bg-strong" style={{ left: position(now) }} aria-hidden="true" />}
            {placeAlarms(alarms, position, width, now).map(mark => <AlarmMark key={`${mark.alarm.id}-${mark.at}`} mark={mark} open={lane.open} onOpen={onOpenAlarm} />)}
            {watch.length > 0 && <button type="button" className="absolute top-1/2 right-3 z-10 -translate-y-1/2 cursor-pointer rounded-md border-0 bg-surface px-2 text-[13px] leading-6 font-semibold text-blue-text hover:underline" title={watch.map(alarm => `${repeatText(alarm)}: ${alarm.title}`).join('\n')} onClick={() => onOpenAlarm(watch[0])}>{watch.map(alarm => alarm.every_minutes).join(' ve ')} dk&apos;da bir nöbet</button>}
          </div>
        </div>
      })}
    </div></div>
    {lanes.length > LANES && <button type="button" className="w-full cursor-pointer border-0 border-t border-solid border-line-soft bg-transparent px-5 py-3 text-left text-[14px] font-semibold text-blue-text hover:bg-hover" aria-expanded={all} onClick={() => setAll(value => !value)}>{all ? 'Daha az göster' : `${lanes.length - LANES} ajan daha`}</button>}
  </section>
}

function LaneName({ lane, today, waiting, agent, now, titleOf, onOpenItem, onOpenChat }: { lane: DayLane; today: boolean; waiting: boolean; agent?: AgentSession; now: number; titleOf: (key: string) => string | undefined; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void }) {
  const key = (today && lane.work_item) || lane.blocks.at(-1)?.key || lane.work_item
  const [state, tone] = !today ? ['', ''] : waiting || lane.state === 'needs_approval' ? ['seni bekliyor', 'text-amber-text'] : lane.state === 'working' ? ['çalışıyor', 'text-green-strong'] : lane.open ? ['boşta', 'text-muted'] : ['kapalı', 'text-muted']
  return <div className="flex min-w-0 items-center gap-3 border-0 border-r border-b border-solid border-line-soft px-3 group-last:border-b-0 @[900px]:px-5">
    <ChatLink id={lane.session_id} name={lane.name} onOpenChat={onOpenChat} hidden><AgentBot color={agent?.color ?? 0} state={agent ? botStateOf(agent, new Date(now)) : lane.open ? 'idle' : 'done'} size={26} animate={today && lane.state === 'working'} /></ChatLink>
    <div className="min-w-0 flex-1">
      <div className="flex items-baseline gap-2"><ChatLink id={lane.session_id} name={lane.name} onOpenChat={onOpenChat} className="min-w-0 truncate text-[15px] leading-5 font-bold text-strong">{lane.name}</ChatLink>{state && <span className={cn('ml-auto shrink-0 text-[13px] leading-5 font-semibold', tone)}>{state}</span>}</div>
      {key ? <button type="button" title={`${key} ${titleOf(key) ?? ''}`.trim()} className="block w-full cursor-pointer truncate border-0 bg-transparent p-0 text-left text-[13px] leading-5 text-secondary hover:underline" onClick={() => onOpenItem(key)}>{key} {titleOf(key)}</button> : <span className="block text-[13px] leading-5 text-muted">Maddesiz</span>}
    </div>
  </div>
}

function Block({ block, live, now, position, title, onOpenItem }: { block: DayBlock; live: boolean; now: number; position: (at: number) => number; title?: string; onOpenItem: (key: string) => void }) {
  const from = Date.parse(block.from), to = live ? now : Date.parse(block.to)
  const left = Math.max(0, position(from)), width = position(to) - left
  if (position(to) < 0) return null
  const others = block.others?.length ?? 0
  const label = [`${clock(from)}-${live ? 'şimdi' : clock(to)}`, block.key ? `${block.key} ${title ?? ''}`.trim() : 'Maddesiz çalışma', others ? `Ayrıca: ${block.others!.join(', ')}` : ''].filter(Boolean).join('\n')
  return <button type="button" title={label} aria-label={label.replaceAll('\n', ', ')} disabled={!block.key} data-testid="day-block" data-live={live || undefined}
    className={cn('@container absolute top-2.5 h-[34px] overflow-hidden rounded-md border border-solid border-line bg-inset p-0 text-left text-[13px] leading-8 font-semibold text-secondary enabled:cursor-pointer enabled:hover:border-line-strong', live && 'rounded-r-none border-green-border bg-green-soft text-green-strong')}
    style={{ left, width: Math.max(5, width) }} onClick={() => onOpenItem(block.key!)}>
    <span className="hidden truncate px-2 @[84px]:block">{block.key}{others > 0 && <span className="font-normal"> +{others}</span>}<span className="hidden font-normal @[190px]:inline"> {title}</span></span>
  </button>
}

function AlarmMark({ mark, open, onOpen }: { mark: Mark; open: boolean; onOpen: (alarm: DayAlarm) => void }) {
  const { alarm, at, left, past, label } = mark
  const text = `${clock(at)} ${alarm.title}${!past && !open ? ' (sohbet kapalı, çalmaz)' : ''}`
  if (!label) return <button type="button" title={text} aria-label={text} data-testid="day-alarm" data-past={past || undefined} className={cn('absolute z-10 flex size-4 -translate-x-1/2 cursor-pointer items-center justify-center border-0 bg-transparent p-0', past ? 'top-[1px]' : 'top-1/2 -translate-y-1/2')} style={{ left }} onClick={() => onOpen(alarm)}><i className={cn('size-2 rounded-full', past ? 'bg-line-strong' : open ? 'bg-blue' : 'bg-line-strong')} /></button>
  return <button type="button" title={text} aria-label={text} data-testid="day-alarm" className={cn('absolute top-1/2 z-10 flex h-7 -translate-y-1/2 cursor-pointer items-center gap-1 overflow-hidden rounded-full border border-solid border-blue-border bg-blue-soft px-2 text-[13px] font-bold whitespace-nowrap text-blue-text tabular-nums hover:border-blue [&_svg]:size-3.5 [&_svg]:shrink-0', !open && 'border-line bg-inset text-muted line-through')} style={{ left: left + 2 }} onClick={() => onOpen(alarm)}>
    <AlarmClock aria-hidden="true" />{clock(at)}{label === 'full' && alarm.key && <span className="font-semibold">{alarm.key}</span>}
  </button>
}

function Section({ title, count, testId, children }: { title: string; count: number; testId: string; children: ReactNode }) {
  return <section className={cn(card, 'overflow-hidden')} aria-label={title} data-testid={testId}>
    <h3 className="m-0 flex items-baseline gap-2 px-5 pt-4 pb-2 text-[17px] leading-6 font-bold">{title}{count > 0 && <span className="text-[15px] font-semibold text-muted tabular-nums">{count}</span>}</h3>
    {children}
  </section>
}

const Empty = ({ children }: { children: ReactNode }) => <p className="m-0 px-5 pt-1 pb-5 text-[15px] leading-6 text-muted">{children}</p>

function Rows<T>({ items, render }: { items: T[]; render: (item: T) => ReactNode }) {
  const [all, setAll] = useState(false)
  return <>
    <ul className="m-0 list-none p-0">{(all ? items : items.slice(0, ROWS)).map(render)}</ul>
    {items.length > ROWS && <button type="button" className="w-full cursor-pointer border-0 border-t border-solid border-line-soft bg-transparent px-5 py-3 text-left text-[14px] font-semibold text-blue-text hover:bg-hover" aria-expanded={all} onClick={() => setAll(value => !value)}>{all ? 'Daha az göster' : `${items.length - ROWS} tane daha`}</button>}
  </>
}

const ASK_ICONS = { approval: <ShieldQuestion />, question: <MessageCircleQuestion />, reply: <MessageSquareReply />, follow_up: <AlarmClock /> }

function AskRow({ ask, api, now, onOpenItem, onOpenChat, onOpenLounge, onDone }: { ask: Ask; api: Pick<AgentShellApi, 'answerQuestion' | 'actFollowUp'>; now: number; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void; onOpenLounge: (target: LoungeTarget) => void; onDone?: () => void }) {
  const lastAnswer = useRef(0)
  const [error, setError] = useState('')
  // Uzun açıklaması ya da sohbete yazılacak cümlesi olan soru Meydan'da okunup cevaplanır; kısa soru burada.
  const quick = ask.question && !ask.question.block && !ask.question.question?.say_in_chat
  return <li className="flex gap-3 border-0 border-t border-solid border-line-soft px-5 py-3.5 first:border-t-0 [&>svg]:mt-0.5 [&>svg]:size-5 [&>svg]:shrink-0 [&>svg]:text-amber-text" data-testid={`ask-${ask.id}`}>
    {ASK_ICONS[ask.kind]}
    <div className="min-w-0 flex-1">
      <p className="m-0 line-clamp-3 text-[15px] leading-6 text-strong [overflow-wrap:anywhere]" title={ask.text}>{ask.text}</p>
      <p className="m-0 flex flex-wrap gap-x-3 text-[13px] leading-5 text-muted">
        <ChatLink id={ask.sessionID} name={ask.who ?? ''} onOpenChat={onOpenChat} className="font-semibold text-secondary">{ask.who}</ChatLink>
        {ask.key && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-blue-text hover:underline" onClick={() => onOpenItem(ask.key!)}>{ask.key}</button>}
        <span>{shortDuration(now - Date.parse(ask.at), true)} bekliyor</span>
        {ask.target && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-blue-text hover:underline" onClick={() => onOpenLounge(ask.target!)}>{ask.kind === 'reply' ? 'Cevabı oku ve onayla' : "Meydan'da aç"}</button>}
        {ask.kind === 'approval' && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-blue-text hover:underline" onClick={() => onOpenChat(ask.sessionID!)}>Sohbeti aç</button>}
        {ask.followUp && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-blue-text hover:underline" onClick={() => { setError(''); api.actFollowUp(ask.followUp!, 'done').then(onDone, cause => setError(cause instanceof Error ? cause.message : 'Kapatılamadı')) }}>Gördüm, kapat</button>}
      </p>
      {error && <p role="alert" className="m-0 text-[14px] text-red-text">{error}</p>}
      {quick && <QuestionActions item={ask.question!} api={api} lastAnswer={lastAnswer} onDone={onDone} />}
    </div>
  </li>
}

function AlarmList({ alarms, watches, today, now, title, onOpen }: { alarms: DayAlarm[]; watches: DayAlarm[]; today: boolean; now: number; title: string; onOpen: (alarm: DayAlarm) => void }) {
  const row = (alarm: DayAlarm, when: string) => <li key={alarm.id} className="border-0 border-t border-solid border-line-soft first:border-t-0">
    <button type="button" className="flex w-full cursor-pointer items-baseline gap-4 border-0 bg-transparent px-5 py-3 text-left hover:bg-hover" data-testid={`alarm-${alarm.id}`} onClick={() => onOpen(alarm)}>
      <span className={cn('w-[124px] shrink-0 text-[15px] leading-6 font-bold tabular-nums', alarm.next && alarm.open ? 'text-blue-text' : 'text-muted')}>{when}</span>
      <span className="min-w-0 flex-1"><span className="block truncate text-[15px] leading-6 text-strong">{alarm.title}</span><span className="block truncate text-[13px] leading-5 text-muted">{[alarm.name, alarm.every_minutes ? '' : repeatText(alarm)].filter(Boolean).join(', ')}</span>{!alarm.open && alarm.next && <strong className="block text-[13px] leading-5 text-amber-text">Sohbet kapalı, çalmaz</strong>}</span>
    </button>
  </li>
  return <Section title={title} count={alarms.length} testId="day-alarms">
    {alarms.length ? <Rows items={alarms} render={alarm => row(alarm, today ? whenLabel(alarm.next!, now) : clock(alarm.times[0]))} /> : <Empty>{today ? 'Kurulmuş hatırlatma yok. Bir ajana "15:00\'te şuna bak" dersen burada görünür.' : 'Hatırlatma yok.'}</Empty>}
    {today && watches.length > 0 && <ul className="m-0 list-none border-0 border-t border-solid border-line p-0" aria-label="Sürekli nöbetler">{watches.map(alarm => row(alarm, repeatText(alarm)))}</ul>}
  </Section>
}

function AlarmDialog({ alarm, now, onClose, onOpenItem, onOpenChat }: { alarm: DayAlarm; now: number; onClose: () => void; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void }) {
  const when = alarm.next ? `${alarm.every_minutes ? repeatText(alarm) : whenLabel(alarm.next, now)}${alarm.recurring && !alarm.every_minutes ? `, ${repeatText(alarm)}` : ''}` : `${clock(alarm.times[0])} için kurulmuştu`
  return <>
    <button type="button" className={modalScrim} aria-label="Hatırlatmayı kapat" onClick={onClose} />
    <div role="dialog" aria-modal="true" aria-label={alarm.title} className={cn(modalShell, 'w-[min(620px,calc(100vw-28px))]')} data-testid="alarm-dialog">
      <ModalClose />
      <h2 className={cn(modalTitle, 'mt-0 pr-10')}>{alarm.title}</h2>
      <p className="m-0 text-[15px] leading-6 text-secondary">{[when, alarm.name].filter(Boolean).join(', ')}</p>
      {!alarm.open && alarm.next && <p className="mt-1 mb-0 text-[15px] leading-6 font-semibold text-amber-text">Bu sohbet kapalı. Açmazsan hatırlatma çalmaz.</p>}
      <p className="mt-4 mb-0 max-h-[46vh] overflow-y-auto rounded-lg bg-inset px-4 py-3 text-[14px] leading-6 whitespace-pre-wrap text-secondary [overflow-wrap:anywhere]">{alarm.text}</p>
      <div className={modalFoot}>
        {alarm.key && <button type="button" className={button} onClick={() => onOpenItem(alarm.key!)}>{alarm.key} maddesini aç</button>}
        {alarm.session_id && <button type="button" className={cn(button, buttonPrimary)} onClick={() => onOpenChat(alarm.session_id!)}>Sohbeti aç</button>}
      </div>
    </div>
  </>
}
