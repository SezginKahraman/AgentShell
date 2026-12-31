// Kullanım sayfası: hesapların sınırları, gün gün hangi modelin ne kadar kullanıldığı ve kimin kullandığı. Para gösterilmez; sunucudaki maliyet yalnız ağırlıktır.
import { ChevronDown, ChevronRight } from 'lucide-react'
import { useEffect, useState } from 'react'
import { clock } from './agents'
import type { AgentShellApi } from './api/client'
import { InfoTip } from './pageKit'
import { openPlace } from './places'
import { plainClick } from './plainClick'
import { dateKey } from './sprints'
import type { Usage, UsageDay, UsageLimit, UsageSource, UsageWindow } from './types'
import { card, cn, kindBadge, segmented, segmentItem, segmentItemActive } from './ui'
import { dayOf, isToday, isTomorrow } from './when'
import { buildPath, parseLocation } from './workspace'

export type UsageApi = Pick<AgentShellApi, 'usage'>

const PERIODS = [[1, 'Bugün'], [7, '7 gün'], [30, '30 gün']] as const
const DAYS_KEY = 'agentshell.usage.days'
const REFRESH_MS = 60_000
const HOUR_MS = 3_600_000
const KINDS: Record<UsageSource['source'], string> = { chat: 'Sohbet', flow: 'Nöbetçi/Akış', check: 'Takip', other: '' }

// Model renkleri Akışlar tuvalindekilerle aynıdır (flowCanvas.toneOf).
const toneOf = (model: string) => model.includes('haiku') ? 'bg-teal' : model.includes('sonnet') ? 'bg-blue' : model.includes('opus') ? 'bg-purple' : model.includes('fable') ? 'bg-pink' : 'bg-line-strong'

const percent = (share: number) => share > 0 && share < .005 ? "%1'den az" : `%${Math.round(share * 100)}`
const largestFirst = (models: Record<string, number>) => Object.entries(models).sort((a, b) => b[1] - a[1])

const readDays = (): number => { try { const days = Number(localStorage.getItem(DAYS_KEY)); return PERIODS.some(([value]) => value === days) ? days : 7 } catch { return 7 } }

// locative saatin okunuşuna gelen bulunma ekidir: 16.00 "on altıda", 14.00 "on dörtte", 16.30 "otuzda". Son söylenen sayıya bakılır.
function locative(at: Date): string {
  const spoken = at.getMinutes() || at.getHours()
  const units = spoken % 10
  if (units) return [3, 4, 5].includes(units) ? 'te' : [6, 9].includes(units) ? 'da' : 'de'
  return spoken === 40 ? 'ta' : spoken === 20 || spoken === 50 ? 'de' : 'da'
}

// resetText sınır penceresinin ne zaman yenileneceğini söyler.
export function resetText(resetsAt: string, now: number): string {
  const at = new Date(resetsAt), key = dateKey(at)
  if (at.getTime() <= now) return 'Yenilendi, yeni ölçüm bekleniyor'
  const day = isToday(key, now) ? 'Bugün' : isTomorrow(key, now) ? 'Yarın'
    : at.toLocaleDateString('tr-TR', at.getTime() - now < 6 * 24 * HOUR_MS ? { weekday: 'long' } : { day: 'numeric', month: 'long' })
  return `${day} ${clock(resetsAt)}'${locative(at)} yenilenir`
}

// ageText yalnız bir saatten eski ölçüm için doludur.
function ageText(at: string, now: number): string {
  const hours = Math.floor((now - Date.parse(at)) / HOUR_MS)
  return hours < 1 ? '' : hours < 24 ? `Son ölçüm ${hours} saat önce` : `Son ölçüm ${Math.floor(hours / 24)} gün önce`
}

function Dot({ model }: { model: string }) {
  return <span aria-hidden="true" className={cn('inline-block size-2.5 shrink-0 rounded-full', toneOf(model))} />
}

function ShareBar({ share, tone = 'bg-accent' }: { share: number; tone?: string }) {
  return <span aria-hidden="true" className="block h-2 min-w-0 flex-1 overflow-hidden rounded-full bg-inset"><span className={cn('block h-full rounded-full', tone)} style={{ width: `${Math.min(100, share * 100)}%` }} /></span>
}

function LimitBar({ name, account, window: limit, now }: { name: string; account: string; window: UsageWindow; now: number }) {
  const over = Date.parse(limit.resets_at) <= now // pencere yenilendi: eski yüzde artık doğru değil
  const used = over ? 0 : Math.round(limit.used * 100)
  const [fill, text] = used >= 95 ? ['bg-red', 'text-red-text'] : used >= 80 ? ['bg-amber', 'text-amber-text'] : ['bg-accent', 'text-strong']
  return <div className="flex flex-col gap-1">
    <p className="m-0 flex justify-between gap-2 text-[14px] leading-5"><span className="font-semibold text-secondary">{name}</span>{!over && <strong className={text}>%{used}</strong>}</p>
    <span role="meter" aria-label={`${account}: ${name.toLocaleLowerCase('tr')} sınır`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={used} aria-valuetext={over ? 'yeni ölçüm bekleniyor' : `%${used}`} className="block h-2.5 overflow-hidden rounded-full bg-inset"><span className={cn('block h-full rounded-full', fill)} style={{ width: `${Math.min(100, used)}%` }} /></span>
    <p className="m-0 text-[14px] leading-5 text-muted">{resetText(limit.resets_at, now)}</p>
  </div>
}

function Limits({ limits, now }: { limits: UsageLimit[]; now: number }) {
  if (!limits.length) return <p className={cn(card, 'm-0 p-4 text-[14px] leading-5 text-muted')}>Henüz sınır bilgisi yok; ilk ölçümden sonra burada görünür.</p>
  return <div className="grid grid-cols-[repeat(auto-fill,minmax(min(360px,100%),1fr))] gap-4">
    {limits.map(limit => <section key={limit.account} className={cn(card, 'flex flex-col gap-3 p-4')} aria-label={`${limit.account} hesabının sınırları`} data-testid="usage-limit">
      <h2 className="m-0 flex flex-wrap items-baseline justify-between gap-x-3 text-[16px] leading-6 font-bold [overflow-wrap:anywhere]">{limit.account}<span className="text-[14px] font-normal text-muted">{ageText(limit.at, now)}</span></h2>
      {limit.five_hour && <LimitBar name="5 saatlik" account={limit.account} window={limit.five_hour} now={now} />}
      {limit.seven_day && <LimitBar name="Haftalık" account={limit.account} window={limit.seven_day} now={now} />}
    </section>)}
  </div>
}

const hourly = (day: string) => day.includes('T')
const dateOf = (day: string) => hourly(day) ? new Date(`${day}:00:00`) : dayOf(day)
const fullName = (day: string) => hourly(day) ? `Saat ${clock(dateOf(day).getTime())}` : dateOf(day).toLocaleDateString('tr-TR', { day: 'numeric', month: 'long', weekday: 'long' })

// Chart her günü (bugün için her saati) modellerine bölünmüş bir çubukla gösterir; çubuğun üstüne gelince ya da odaklanınca payları altında yazar.
function Chart({ days, nameOf }: { days: UsageDay[]; nameOf: (model: string) => string }) {
  const [active, setActive] = useState('')
  const max = Math.max(...days.map(day => day.cost)), total = days.reduce((sum, day) => sum + day.cost, 0)
  const hours = !!days[0] && hourly(days[0].day)
  const step = hours ? 6 : days.length > 10 ? 7 : 1
  const shown = days.find(day => day.day === active)
  const column = 'min-w-0 flex-1'
  const describe = (day: UsageDay) => day.cost ? largestFirst(day.models).map(([model, share]) => `${nameOf(model)} ${percent(share)}`).join(', ') : 'kullanım yok'
  return <>
    <div className="flex h-44 items-stretch gap-[3px] border-0 border-b border-solid border-line" onMouseLeave={() => setActive('')}>
      {days.map(day => <button key={day.day} type="button" data-testid="usage-bar" aria-label={`${fullName(day.day)}: ${describe(day)}`} className={cn(column, 'flex cursor-default flex-col items-center justify-end rounded-t border-0 bg-transparent p-0 focus-visible:outline-2 focus-visible:outline-blue', active === day.day && 'bg-hover')}
        onMouseEnter={() => setActive(day.day)} onFocus={() => setActive(day.day)} onBlur={() => setActive('')} onClick={() => setActive(day.day)}>
        <span className="flex w-full max-w-[72px] flex-col-reverse gap-px overflow-hidden rounded-t" style={{ height: `${max ? day.cost / max * 100 : 0}%` }}>
          {largestFirst(day.models).map(([model, share]) => <span key={model} className={cn('block w-full', toneOf(model))} style={{ height: `${share * 100}%` }} />)}
        </span>
      </button>)}
    </div>
    <div aria-hidden="true" className="flex h-6 gap-[3px]">
      {days.map((day, index) => <span key={day.day} className={cn(column, 'relative text-[14px] leading-6 text-muted')}>
        {(hours ? index % step === 0 : (days.length - 1 - index) % step === 0) && <span className={cn('absolute whitespace-nowrap', step > 1 && index < 3 ? 'left-0' : step > 1 && index >= days.length - 3 ? 'right-0' : 'left-1/2 -translate-x-1/2')}>
          {hours ? day.day.slice(11) : dateOf(day.day).toLocaleDateString('tr-TR', step === 1 ? { weekday: 'short' } : { day: 'numeric', month: 'short' })}
        </span>}
      </span>)}
    </div>
    <p className="m-0 flex min-h-10 flex-wrap content-start items-center gap-x-3 text-[14px] leading-5 text-muted" data-testid="usage-day-detail">
      {!shown ? `Model paylarını görmek için bir ${hours ? 'saatin' : 'günün'} çubuğuna gel ya da dokun.` : <>
        <strong className="text-strong">{fullName(shown.day)}</strong>
        {shown.cost ? <><span>dönem payı {percent(shown.cost / total)}</span>{largestFirst(shown.models).map(([model, share]) => <span key={model} className="inline-flex items-center gap-1.5 text-secondary"><Dot model={model} />{nameOf(model)} {percent(share)}</span>)}</> : <span>kullanım yok</span>}
      </>}
    </p>
  </>
}

function ModelChips({ models, nameOf }: { models: Record<string, number>; nameOf: (model: string) => string }) {
  const list = largestFirst(models)
  return <>{list.map(([model, share]) => <span key={model} className="inline-flex items-center gap-1.5 rounded-full border border-line bg-chip px-2.5 text-[14px] leading-6 whitespace-nowrap text-secondary"><Dot model={model} />{nameOf(model)}{list.length > 1 && ` ${percent(share)}`}</span>)}</>
}

// Geniş ekranda ad, pay ve modeller yan yana; dar ekranda alt alta durur.
const columns = 'grid grid-cols-[minmax(0,4fr)_minmax(0,3fr)_minmax(0,5fr)] items-center gap-x-4 gap-y-1.5 @max-[720px]:grid-cols-1'
const textLink = 'cursor-pointer border-0 bg-transparent p-0 text-left text-[14px] leading-5 font-semibold text-blue-text no-underline hover:underline'

function Share({ share, label }: { share: number; label: string }) {
  return <span className="flex items-center gap-2.5"><ShareBar share={share} /><strong className="w-[84px] shrink-0 text-right text-[14px]" aria-label={`${label}: pay ${percent(share)}`}>{percent(share)}</strong></span>
}

function SourceRow({ source, nameOf, onOpenChat }: { source: UsageSource; nameOf: (model: string) => string; onOpenChat: (id: string) => void }) {
  const [open, setOpen] = useState(false)
  const title = source.title || (source.source === 'other' ? 'Diğer kullanım' : source.source === 'chat' ? 'Başlıksız sohbet' : source.id)
  const slug = parseLocation(window.location.pathname).workspaceSlug
  const chatHref = buildPath(slug, 'agents', source.id), flowHref = `${buildPath(slug, 'flows')}?flow=${source.id}`
  const expandable = source.source === 'flow' && !!source.steps?.length
  const name = 'min-w-0 text-[15px] leading-6 font-bold [overflow-wrap:anywhere]'
  return <li className="border-0 border-t border-solid border-line-soft px-4 py-3" data-testid="usage-source">
    <div className={columns}>
      <div className="flex min-w-0 flex-col items-start gap-0.5">
        {expandable ? <button type="button" aria-expanded={open} className={cn(name, 'flex cursor-pointer items-start gap-1.5 border-0 bg-transparent p-0 text-left text-strong [&_svg]:mt-1 [&_svg]:size-4 [&_svg]:shrink-0')} onClick={() => setOpen(!open)}>{open ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}{title}</button>
          : source.source === 'chat' ? <a href={chatHref} className={cn(name, 'text-blue-text no-underline hover:underline')} onClick={event => plainClick(event, () => onOpenChat(source.id))}>{title}</a>
            : <span className={name}>{title}</span>}
        {KINDS[source.source] && <span className="flex flex-wrap items-center gap-x-3"><span className={kindBadge}>{KINDS[source.source]}</span>
          {source.source === 'flow' && <a href={flowHref} className={textLink} aria-label={`${title}: Akışlar sayfasında aç`} onClick={event => plainClick(event, () => openPlace(flowHref))}>Akışlar'da aç</a>}</span>}
      </div>
      <Share share={source.share} label={title} />
      <div className="flex min-w-0 flex-wrap items-center gap-1.5"><ModelChips models={source.models} nameOf={nameOf} /><span className="ml-auto text-[14px] whitespace-nowrap text-muted @max-[720px]:ml-1">{source.calls.toLocaleString('tr-TR')} çağrı</span></div>
    </div>
    {expandable && open && <ul className="mt-2 mb-0 flex list-none flex-col gap-2 rounded-lg bg-subtle p-3" aria-label={`${title} adımları`}>
      {source.steps!.map(step => <li key={`${step.id}/${step.model}`} className={columns} data-testid="usage-step">
        <span className="min-w-0 text-[14px] leading-5 text-strong [overflow-wrap:anywhere]">{step.title || step.id}</span>
        <Share share={step.share} label={step.title || step.id} />
        <span className="flex min-w-0 flex-wrap items-center gap-1.5"><ModelChips models={{ [step.model]: 1 }} nameOf={nameOf} /><span className="ml-auto text-[14px] whitespace-nowrap text-muted @max-[720px]:ml-1">{step.calls.toLocaleString('tr-TR')} çağrı</span></span>
      </li>)}
    </ul>}
  </li>
}

// UsagePage dönemi hatırlar ve görünür olduğu sürece dakikada bir yeniden okur.
export function UsagePage({ api, onOpenChat }: { api: UsageApi; onOpenChat: (id: string) => void }) {
  const [days, setDays] = useState(readDays)
  const [read, setRead] = useState<{ days: number; usage: Usage; at: number }>()
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    let current = true, asked = 0
    const load = async () => {
      if (document.hidden) return
      const turn = ++asked
      try {
        const usage = await api.usage(days)
        if (!current || turn !== asked) return
        setRead({ days, usage, at: Date.now() }); setError('')
      } catch (reason) { if (current && turn === asked) setError(reason instanceof Error ? reason.message : 'Sunucuya ulaşılamadı') }
    }
    void load()
    const timer = window.setInterval(() => void load(), REFRESH_MS)
    document.addEventListener('visibilitychange', load)
    return () => { current = false; window.clearInterval(timer); document.removeEventListener('visibilitychange', load) }
  }, [api, days, retry])
  const pick = (value: number) => { setDays(value); try { localStorage.setItem(DAYS_KEY, String(value)) } catch { /* özel kip */ } }
  // Sınırlar döneme bağlı değildir; dönem değişirken yerinde kalır.
  const period = read?.days === days ? read.usage : undefined
  const names = new Map(period?.models.map(model => [model.id, model.name]))
  const nameOf = (model: string) => names.get(model) ?? model
  const sources = [...period?.sources ?? []].sort((a, b) => Number(a.source === 'other') - Number(b.source === 'other') || b.share - a.share)
  const empty = !!period && !sources.length && period.days.every(day => !day.cost)
  const quiet = cn(card, 'm-0 p-4 text-[14px] leading-5 text-muted')
  return <div className="flex w-full max-w-[1100px] flex-col gap-4" data-testid="usage-page">
    {error && <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-red-border bg-red-soft px-4 py-2.5 text-[14px] text-red-text">Kullanım okunamadı: {error}<button type="button" className={textLink} onClick={() => setRetry(value => value + 1)}>Tekrar dene</button></div>}
    {read && <Limits limits={read.usage.limits} now={read.at} />}
    <div className={cn(segmented, 'self-start')} role="tablist" aria-label="Dönem">{PERIODS.map(([value, label]) => <button key={value} type="button" role="tab" aria-selected={days === value} className={cn(segmentItem, 'text-[14px]', days === value && segmentItemActive)} onClick={() => pick(value)}>{label}</button>)}</div>
    {period?.scanning && <p role="status" className="m-0 text-[14px] leading-5 text-muted">Eski kayıtlar hâlâ okunuyor; sayılar değişebilir.</p>}
    {!period ? !error && <p className={quiet}>Yükleniyor…</p> : empty ? <p className={quiet}>Bu dönemde kullanım yok.</p> : <>
      <section className={cn(card, 'flex flex-col gap-2 p-4')} aria-labelledby="usage-chart">
        <h2 id="usage-chart" className="m-0 text-[16px] leading-6 font-bold">{days === 1 ? 'Saat saat' : 'Gün gün'}</h2>
        <Chart days={period.days} nameOf={nameOf} />
        <ul className="m-0 flex list-none flex-wrap gap-x-4 gap-y-1 p-0" aria-label="Modeller">{period.models.map(model => <li key={model.id} className="inline-flex items-center gap-1.5 text-[14px] leading-5 text-secondary"><Dot model={model.id} />{model.name} <strong className="text-strong">{percent(model.share)}</strong></li>)}</ul>
      </section>
      <section className={card} aria-labelledby="usage-sources">
        <header className="flex min-h-12 items-center gap-1.5 px-4">
          <h2 id="usage-sources" className="m-0 text-[16px] leading-6 font-bold">Ne kullandı</h2>
          <InfoTip label="Pay nasıl hesaplanır" text="Pay, modellerin liste fiyatına göre ağırlıklandırılır: bir Opus yanıtı bir Haiku yanıtından çok daha ağır sayılır." />
        </header>
        <ul className="m-0 list-none p-0">{sources.map(source => <SourceRow key={`${source.source}/${source.id}`} source={source} nameOf={nameOf} onOpenChat={onOpenChat} />)}</ul>
      </section>
    </>}
  </div>
}
