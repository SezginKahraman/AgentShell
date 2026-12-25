import { AlarmClock, ChevronUp, Repeat, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { clock } from './agents'
import type { AgentShellApi } from './api/client'
import { FollowUpRow, needsLook } from './followUps'
import { ReminderActions, ReminderForm } from './myReminders'
import type { MyReminderApi } from './myReminders'
import { ModalClose } from './modalClose'
import { plainClick } from './plainClick'
import { dateKey } from './sprints'
import type { DayAlarm, FollowUp, MyReminder, WorkDay } from './types'
import { dayOf, isTomorrow, longDay, whenLabel } from './when'
import { button, buttonPrimary, cn, iconButtonGhost, modalFoot, modalScrim, modalShell, modalTitle } from './ui'

// Hatırlatmaların iki sayfada ortak parçaları: takvimin verisi, zaman yazıları ve ayrıntı penceresi; Meydan'ın dar sütunundaki şerit ve ajanda.

export const HOUR = 3600_000
// DAY_END çizelgenin, daha geç bir şey yoksa bittiği saattir.
export const DAY_END = 19
const REFRESH_MS = 15_000


export const repeatText = (alarm: DayAlarm) => alarm.every_minutes ? `${alarm.every_minutes} dk'da bir`
  : alarm.recurring ? (alarm.times.length > 1 && Date.parse(alarm.times[1]) - Date.parse(alarm.times[0]) === HOUR ? 'her saat' : 'tekrarlar') : alarm.follow_up_id ? 'takip saati' : ''

// alarmNote kimin kurduğunu ve ne sıklıkla çaldığını, mutedText neden çalmayacağını söyler.
export const alarmNote = (alarm: DayAlarm) => [alarm.name, repeatText(alarm)].filter(Boolean).join(', ')
export const mutedText = (alarm: DayAlarm) => alarm.open || !alarm.next ? '' : alarm.follow_up_id ? 'Takip saatleri duraklatıldı, çalmaz' : 'Sohbet kapalı, çalmaz'

// useWorkDay takvimin bir gününü okur ve taze tutar. picked boşsa gün bugündür ve gece yarısı kendiliğinden yeni güne geçer.
export function useWorkDay(api: Pick<AgentShellApi, 'workDay'>, { projectID, picked = '', clockNow = Date.now }: { projectID?: string; picked?: string; clockNow?: () => number } = {}) {
  const [now, setNow] = useState(clockNow)
  const [loaded, setLoaded] = useState<WorkDay | null>(null)
  const [error, setError] = useState('')
  const [tick, setTick] = useState(0)
  const date = picked || dateKey(new Date(now))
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
  }, [api, projectID, date, clockNow, tick])
  return { now, date, loaded, error, reload: () => setTick(value => value + 1) }
}

// comingAlarms sırayla çalacak hatırlatmalardır; çok sık çalan nöbetler ayrı gösterilir.
export const comingAlarms = (alarms: DayAlarm[]) => alarms.filter(alarm => alarm.next && !alarm.every_minutes)
export const watchAlarms = (alarms: DayAlarm[]) => alarms.filter(alarm => alarm.next && alarm.every_minutes)

const dueReminders = (mine: MyReminder[]) => mine.filter(item => item.status === 'due')

interface Reminder { alarm?: DayAlarm; followUp?: FollowUp }

// reminderOf takvimdeki kaydın ayrıntısıdır: takip saatinde sonucu ve işlemleri taşıyan takip.
export const reminderOf = (alarm: DayAlarm, followUps: FollowUp[]): Reminder => ({ alarm, followUp: followUps.find(item => item.id === alarm.follow_up_id) })

interface ReminderDialogProps {
  // Takip saatinde followUp, ajanın kendi hatırlatmasında alarm doludur.
  reminder: Reminder
  api: Pick<AgentShellApi, 'actFollowUp'> & MyReminderApi
  now: number
  onClose: () => void
  onOpenItem: (key: string) => void
  onOpenChat: (id: string) => void
  onChanged?: () => void
}

// ReminderDialog hatırlatmanın tamamıdır. Takip saatinde sonucu ve işlemleri, ajanın kendi hatırlatmasında yazdığı metni gösterir.
export function ReminderDialog({ reminder: { alarm, followUp }, api, now, onClose, onOpenItem, onOpenChat, onChanged }: ReminderDialogProps) {
  if (followUp) return <Dialog title={`${followUp.key} takip saati`} onClose={onClose}>
    <ul className="m-0 list-none p-0"><FollowUpRow item={followUp} api={api} now={new Date(now)} onOpenChat={onOpenChat} onChanged={() => { onClose(); onChanged?.() }} /></ul>
    <div className={modalFoot}><button type="button" className={button} onClick={() => onOpenItem(followUp.key)}>{followUp.key} maddesini aç</button></div>
  </Dialog>
  if (!alarm) return null
  const when = alarm.next ? [alarm.every_minutes ? '' : whenLabel(alarm.next, now), repeatText(alarm)].filter(Boolean).join(', ') : `${clock(alarm.times[0])} için kurulmuştu`
  return <Dialog title={alarm.title} onClose={onClose}>
    <p className="m-0 text-[15px] leading-6 text-secondary">{[when, alarm.name].filter(Boolean).join(', ')}</p>
    {mutedText(alarm) && <p className="mt-1 mb-0 text-[15px] leading-6 font-semibold text-amber-text">{mutedText(alarm)}</p>}
    {alarm.reminder_id
      ? <ReminderActions id={alarm.reminder_id} due={!alarm.next} api={api} now={now} onChanged={() => { onClose(); onChanged?.() }} />
      : <p className="mt-4 mb-0 max-h-[46vh] overflow-y-auto rounded-lg bg-inset px-4 py-3 text-[14px] leading-6 whitespace-pre-wrap text-secondary [overflow-wrap:anywhere]">{alarm.text}</p>}
    <div className={modalFoot}>
      {alarm.key && <button type="button" className={button} onClick={() => onOpenItem(alarm.key!)}>{alarm.key} maddesini aç</button>}
      {alarm.session_id && <button type="button" className={cn(button, buttonPrimary)} onClick={() => onOpenChat(alarm.session_id!)}>Sohbeti aç</button>}
    </div>
  </Dialog>
}

// Dialog sayfanın köküne çizilir: takvim penceresinin içinden açılınca da onun üstünde durur, içinde kaymaz.
function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  return createPortal(<>
    <button type="button" className={cn(modalScrim, 'z-[59]')} aria-label="Hatırlatmayı kapat" onClick={onClose} />
    <div role="dialog" aria-modal="true" aria-label={title} className={cn(modalShell, 'z-[60] w-[min(620px,calc(100vw-28px))]')} data-testid="alarm-dialog">
      <ModalClose />
      <h2 className={cn(modalTitle, 'mt-0 pr-10')}>{title}</h2>
      {children}
    </div>
  </>, document.body)
}

// ReminderStrip Meydan'ın sağ sütununun altındaki ince şerittir: sıradaki hatırlatma ve günün kalan saatleri. Tıklayınca ajanda açılır.
function ReminderStrip({ alarms, waiting, paused, now, onOpen }: { alarms: DayAlarm[]; waiting: number; paused: boolean; now: number; onOpen: () => void }) {
  const next = comingAlarms(alarms).find(alarm => alarm.open)
  return <button type="button" className="block w-full shrink-0 cursor-pointer border-0 border-t border-solid border-line-soft bg-transparent px-4 pt-3 pb-2.5 text-left hover:bg-hover" aria-expanded={false} aria-label="Hatırlatmaları aç" data-testid="reminder-strip" onClick={onOpen}>
    <span className="flex items-center gap-2 text-[15px] leading-6">
      <AlarmClock className="size-[18px] shrink-0 text-muted" aria-hidden="true" />
      {next ? <><strong className="shrink-0 text-blue-text tabular-nums">{whenLabel(next.next!, now)}</strong><span className="min-w-0 truncate text-strong">{next.title}</span></> : <span className="text-muted">Kurulu hatırlatma yok</span>}
      <span className="ml-auto flex shrink-0 items-center gap-1.5 text-muted">{waiting > 0 && <span className="rounded-full bg-amber-soft px-2 text-[13px] leading-5 font-bold text-amber-text">{waiting} bekliyor</span>}{paused && <span className="text-[13px] text-amber-text">duraklatıldı</span>}<ChevronUp className="size-4" aria-hidden="true" /></span>
    </span>
    <RestOfDay alarms={alarms} now={now} />
  </button>
}

// RestOfDay şimdiden mesai sonuna kadar olan küçük saat çizgisidir; kalan saat azsa ya da çalacak bir şey yoksa çizilmez.
function RestOfDay({ alarms, now }: { alarms: DayAlarm[]; now: number }) {
  const start = dayOf(dateKey(new Date(now))).getTime()
  const times = [...new Set(alarms.filter(alarm => alarm.open).flatMap(alarm => alarm.times.map(Date.parse)).filter(at => at >= now))]
  const end = start + Math.min(24, Math.max(DAY_END, ...times.map(at => Math.ceil((at - start) / HOUR)))) * HOUR
  if (!times.length || end - now < HOUR) return null
  const left = (at: number) => `${(at - now) / (end - now) * 100}%`
  const step = end - now > 6 * HOUR ? 2 : 1, first = Math.floor((now - start) / HOUR) + 1
  const hours = Array.from({ length: 24 }, (_, index) => first + index * step).filter(hour => start + hour * HOUR < end - HOUR / 4 && start + hour * HOUR > now + HOUR / 4)
  return <span className="relative mt-1.5 block h-8" aria-hidden="true" data-testid="rest-of-day">
    <i className="absolute inset-x-0 top-[7px] h-0.5 rounded-full bg-line" />
    <i className="absolute top-0 left-0 h-4 w-0.5 bg-strong" />
    {times.map(at => <i key={at} className="absolute top-1 size-2 -translate-x-1/2 rounded-full bg-blue" style={{ left: left(at) }} />)}
    {hours.map(hour => <span key={hour} className="absolute top-[17px] -translate-x-1/2 text-[12px] leading-4 text-muted tabular-nums" style={{ left: left(start + hour * HOUR) }}>{hour}</span>)}
  </span>
}

interface ReminderAgendaProps extends Omit<ReminderDialogProps, 'reminder'> {
  alarms: DayAlarm[]
  error: string
  followUps: FollowUp[]
  // mine kullanıcının kendi hatırlatmalarıdır; notices bildirimlerin açık olduğunu söyler.
  mine: MyReminder[]
  notices: boolean
  paused: boolean
  onPause: (paused: boolean) => void
  // calendarHref takvimin tam sayfa adresidir (Cmd ile tıklanınca açılır); düz tıklama onOpenCalendar'ı çağırır.
  calendarHref: string
  onOpenCalendar: () => void
}

// ReminderAgenda sütunun tamamını kaplayan ajandadır: önce kullanıcıyı bekleyen sonuçlar, sonra şimdiden ileriye saat saat hatırlatmalar, en altta sürekli nöbetler.
function ReminderAgenda({ alarms, followUps, mine, notices, api, now, error, paused, onPause, calendarHref, onOpenCalendar, onClose, onOpenItem, onOpenChat, onChanged }: ReminderAgendaProps) {
  const [opened, setOpened] = useState<Reminder | null>(null)
  const coming = comingAlarms(alarms), watches = watchAlarms(alarms), waiting = needsLook(followUps)
  const row = (alarm: DayAlarm) => ({ id: alarm.id, title: alarm.title, note: alarmNote(alarm), muted: mutedText(alarm), onOpen: () => setOpened(reminderOf(alarm, followUps)) })
  const days = [...new Set([dateKey(new Date(now)), ...coming.map(alarm => dateKey(new Date(alarm.next!)))])]
  return <section className="flex min-h-0 flex-1 flex-col max-[1000px]:flex-none" aria-label="Hatırlatmalar" data-testid="reminder-agenda">
    <header className="flex min-h-12 shrink-0 items-center gap-2 border-0 border-b border-solid border-line-soft pr-2 pl-4">
      <h2 className="m-0 flex-1 text-[17px] leading-6 font-bold">Hatırlatmalar</h2>
      <a href={calendarHref} className="px-1 text-[14px] font-semibold text-blue-text no-underline hover:underline" onClick={event => plainClick(event, onOpenCalendar)}>Takvimi aç</a>
      <button type="button" aria-label="Ajan listesine dön" title="Ajan listesine dön" className={iconButtonGhost} onClick={onClose}><X /></button>
    </header>
    <div className="min-h-0 flex-1 overflow-y-auto pb-3 max-[1000px]:flex-none">
      {error && <p role="alert" className="mx-4 mt-3 mb-0 text-[14px] text-red-text">{error}</p>}
      <ReminderForm api={api} now={now} muted={!notices} className="px-3 pt-3" onAdded={onChanged} />
      {dueReminders(mine).map(item => <div key={item.id} className="mx-3 mt-3 rounded-lg border border-solid border-amber-border bg-amber-soft px-3 py-2.5" data-testid={`agenda-due-${item.id}`}>
        <span className="block text-[15px] leading-6 text-strong [overflow-wrap:anywhere]"><strong className="tabular-nums">{whenLabel(item.at, now)}</strong> {item.text}</span>
        <ReminderActions id={item.id} due api={api} now={now} onChanged={onChanged} />
      </div>)}
      {waiting.map(item => <button key={item.id} type="button" className="mx-3 mt-3 block w-[calc(100%-24px)] cursor-pointer rounded-lg border border-solid border-amber-border bg-amber-soft px-3 py-2.5 text-left hover:border-amber" data-testid={`agenda-result-${item.id}`} onClick={() => setOpened({ followUp: item })}>
        <span className="flex items-baseline justify-between gap-2 text-[14px] leading-5"><strong className="text-strong">{item.key}</strong><span className="font-semibold text-amber-text">seni bekliyor</span></span>
        <span className="mt-0.5 line-clamp-3 text-[14px] leading-5 text-secondary [overflow-wrap:anywhere]">{item.result || item.question}</span>
      </button>)}
      {days.map((key, index) => { const list = coming.filter(alarm => dateKey(new Date(alarm.next!)) === key); return <div key={key}>
        <h3 className="m-0 px-4 pt-4 pb-1 text-[14px] leading-5 font-bold text-secondary">{index === 0 ? 'Bugün' : isTomorrow(key, now) ? 'Yarın' : longDay(key)}</h3>
        <ul className="m-0 list-none p-0">
          {index === 0 && <RailRow time={clock(now)} now title={list.length ? 'Şimdi' : 'Bugün başka hatırlatma yok'} last={!list.length} />}
          {list.map((alarm, at) => <RailRow key={alarm.id} {...row(alarm)} time={clock(alarm.next!)} first={index > 0 && at === 0} last={at === list.length - 1} />)}
        </ul>
      </div> })}
      {watches.length > 0 && <>
        <h3 className="m-0 px-4 pt-4 pb-1 text-[14px] leading-5 font-bold text-secondary">Sürekli nöbet</h3>
        <ul className="m-0 list-none p-0">{watches.map(alarm => <RailRow key={alarm.id} {...row(alarm)} time={<Repeat className="size-4" aria-hidden="true" />} plain />)}</ul>
      </>}
    </div>
    <label className="flex min-h-11 shrink-0 cursor-pointer items-center gap-2 border-0 border-t border-solid border-line-soft px-4 text-[14px] text-secondary" title="Kapalıyken maddelere kurulan takip saatleri çalmaz; ajanların kendi hatırlatmaları çalar."><input type="checkbox" checked={!paused} onChange={event => onPause(!event.target.checked)} className="size-4 accent-[var(--accent)]" />Takip saatlerine kendiliğinden bak</label>
    {opened && <ReminderDialog reminder={opened} api={api} now={now} onClose={() => setOpened(null)} onOpenItem={onOpenItem} onOpenChat={onOpenChat} onChanged={onChanged} />}
  </section>
}

// LoungeReminders Meydan'ın hatırlatma bölümüdür: kapalıyken sütunun altındaki şerit, açıkken sütunun tamamı. Takvimi kendisi yeniler, sayfa yeniden çizilmez.
export function LoungeReminders({ open, api, onOpen, onChanged, ...rest }: Omit<ReminderAgendaProps, 'alarms' | 'error' | 'now' | 'api'> & { open: boolean; api: Pick<AgentShellApi, 'workDay' | 'actFollowUp'> & MyReminderApi; onOpen: () => void }) {
  const { loaded, now, error, reload } = useWorkDay(api)
  const alarms = loaded?.alarms ?? []
  return open
    ? <ReminderAgenda {...rest} api={api} alarms={alarms} now={now} error={error} onChanged={() => { reload(); onChanged?.() }} />
    : <ReminderStrip alarms={alarms} waiting={needsLook(rest.followUps).length + dueReminders(rest.mine).length} paused={rest.paused} now={now} onOpen={onOpen} />
}

// RailRow saat çizgisindeki tek satırdır: solda saat, ortada çizgi ve nokta, sağda ne olacağı. plain çizgisizdir.
function RailRow({ id, time, title, note, now, muted, first, last, plain, onOpen }: { id?: string; time: ReactNode; title: string; note?: string; now?: boolean; muted?: string; first?: boolean; last?: boolean; plain?: boolean; onOpen?: () => void }) {
  const starts = now || first
  const body = <>
    <span className={cn('flex w-11 shrink-0 justify-end text-[15px] leading-6 font-bold tabular-nums', now ? 'text-strong' : muted || plain ? 'text-muted' : 'text-blue-text', plain && 'pt-1')}>{time}</span>
    <span className="relative w-2 shrink-0 self-stretch" aria-hidden="true">{!plain && <>
      {!(starts && last) && <i className={cn('absolute left-[3px] w-0.5 bg-line', starts ? 'top-3' : '-top-2', last ? 'h-5' : '-bottom-2')} />}
      <i className={cn('absolute top-2 left-0 size-2 rounded-full', now ? 'bg-strong' : muted ? 'bg-line-strong' : 'bg-blue')} /></>}</span>
    <span className="min-w-0 flex-1">
      <span className={cn('line-clamp-2 text-[15px] leading-6 [overflow-wrap:anywhere]', now ? 'text-muted' : 'text-strong')}>{title}</span>
      {note && <span className="block truncate text-[13px] leading-5 text-muted">{note}</span>}
      {muted && <strong className="block text-[13px] leading-5 text-amber-text">{muted}</strong>}
    </span>
  </>
  const row = 'flex w-full items-start gap-2.5 border-0 bg-transparent py-2 pr-4 pl-3 text-left'
  return <li>{onOpen ? <button type="button" className={cn(row, 'cursor-pointer hover:bg-hover')} data-testid={`agenda-${id}`} onClick={onOpen}>{body}</button> : <div className={row}>{body}</div>}</li>
}
