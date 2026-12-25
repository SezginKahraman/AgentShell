import { BellRing } from 'lucide-react'
import { useState } from 'react'
import type { AgentShellApi } from './api/client'
import type { BoardItem, HolderSide, JiraGap, LoungeSnapshot, WorkBoard } from './types'
import { asksOf } from './waiting'
import { button, buttonSmall, card, cn } from './ui'

const DAY = 24 * 3600_000
// Bu kadar gün bekleyende hatırlatma düğmesi çıkar; LATE_DAYS'ten sonra gün sayısı kırmızıdır.
const NUDGE_DAYS = 2
const LATE_DAYS = 7
const SIDE_ORDER: HolderSide[] = ['user', 'review', 'test', 'product', 'release', 'team', 'agent']
const HIDDEN_KEY = 'agentshell.jira-gaps.hidden'
const HIDDEN_MAX = 200

interface Held { item: BoardItem; side: HolderSide; who: string; why?: string; days?: number }
interface Group { who: string; side: HolderSide; items: Held[] }

const openItems = (board: WorkBoard) => board.groups.filter(group => group.id !== 'done').flatMap(group => group.items)

// holdersOf açık maddeleri sırası kimdeyse onun altında toplar; en uzun bekleyen üstte. Kullanıcıya sorulmuş açık bir şey varsa madde, kayıtta ne yazarsa yazsın kullanıcıdadır.
export function holdersOf(board: WorkBoard, lounge: LoungeSnapshot | null, now: number): Group[] {
  const asks = new Map(asksOf(lounge, now).filter(ask => ask.key).reverse().map(ask => [ask.key!, ask]))
  const days = (since?: string) => since ? Math.max(0, Math.floor((now - Date.parse(since)) / DAY)) : undefined
  const groups = new Map<string, Group>()
  for (const item of openItems(board)) {
    const ask = asks.get(item.key), holder = item.holder
    if (!ask && !holder) continue
    const held: Held = ask ? { item, side: 'user', who: 'Sende', why: ask.text, days: days(ask.at) } : { item, side: holder!.side, who: holder!.who, why: holder!.why, days: days(holder!.since) }
    const group = groups.get(held.who) ?? { who: held.who, side: held.side, items: [] }
    group.items.push(held)
    groups.set(held.who, group)
  }
  return [...groups.values()].map(group => ({ ...group, items: group.items.sort((a, b) => (b.days ?? -1) - (a.days ?? -1)) }))
    .sort((a, b) => SIDE_ORDER.indexOf(a.side) - SIDE_ORDER.indexOf(b.side) || b.items.length - a.items.length)
}

const readHidden = (): string[] => { try { return JSON.parse(localStorage.getItem(HIDDEN_KEY) ?? '[]') as string[] } catch { return [] } }
const gapID = (gap: JiraGap) => `${gap.key} ${gap.reason}`

interface WhoViewProps { api: Pick<AgentShellApi, 'postLounge'>; board: WorkBoard; lounge: LoungeSnapshot | null; now?: number; onOpenItem: (key: string) => void }

// WhoView "kimde bekliyor" görünümüdür. Hatırlatma ve Jira düzeltmesi maddenin kendi ajanına sorulur: taslak kart olarak gelir, Slack'e ve Jira'ya kullanıcı onaylamadan bir şey gitmez.
export function WhoView({ api, board, lounge, now = Date.now(), onOpenItem }: WhoViewProps) {
  const [hidden, setHidden] = useState(readHidden)
  const groups = holdersOf(board, lounge, now)
  const gaps = (board.jira_gaps ?? []).filter(gap => !hidden.includes(gapID(gap)))
  const nameOf = (id: string) => [...lounge?.members ?? [], ...lounge?.closed ?? []].find(member => member.session_id === id)?.nickname
  // askTo maddenin ajanına sorar. Adı bilinmeyen sohbette düğme yoktur: adsız mesaj bütün ajanlara giderdi. Metne kayıttaki yazılar konmaz, onları ajan yazmıştır; ajan kaydı kendisi okur.
  const askTo = (session: string | undefined, text: string) => { const name = session && nameOf(session); return name ? () => api.postLounge(`@${name} ${text}`, [session]) : undefined }
  const hide = (gap: JiraGap) => { const next = [...hidden, gapID(gap)].slice(-HIDDEN_MAX); setHidden(next); try { localStorage.setItem(HIDDEN_KEY, JSON.stringify(next)) } catch { /* depolama kapalı olabilir */ } }
  return <div className="flex flex-col gap-5" data-testid="who-view">
    {gaps.length > 0 && <Block title="Jira ile uyuşmayanlar" count={gaps.length} testId="jira-gaps">
      {gaps.map(gap => <Row key={gapID(gap)} id={gap.key} title={gap.title} note={gap.reason} onOpen={() => onOpenItem(gap.key)}>
        <AskButton label="Ajana sor" done="Soruldu, cevabı Meydan'a gelir" onAsk={askTo(gap.session_id, `${gap.key} maddesinin Jira durumu gerçeğe uymuyor görünüyor. AgentShell kaydını ve Jira'yı oku; hangi duruma geçmesi gerektiğini ve kanıtını yazıp bana sor. Ben evet demeden Jira'yı değiştirme.`)} />
        {gap.url && <a href={gap.url} target="_blank" rel="noreferrer" className={cn(button, buttonSmall, 'no-underline')}>Jira'da aç</a>}
        <button type="button" className={cn(button, buttonSmall)} title="Bu fark bilerek böyle; değişene kadar gösterme" onClick={() => hide(gap)}>Böyle kalsın</button>
      </Row>)}
    </Block>}
    {!groups.length && <p className={cn(card, 'm-0 p-6 text-center text-[15px] text-muted')}>Açık madde yok.</p>}
    <div className="grid items-start gap-5 @[900px]:grid-cols-2">
      {groups.map(group => <Block key={group.who} title={group.who} count={group.items.length} testId={`who-${group.side}`}>
        {group.items.map(({ item, why, days }) => {
          const late = days ?? 0
          return <Row key={item.key} id={item.key} title={item.title} note={why} onOpen={() => onOpenItem(item.key)}
            days={days == null ? undefined : <span className={cn('text-[14px] tabular-nums', group.side === 'agent' || late < NUDGE_DAYS ? 'text-muted' : late >= LATE_DAYS ? 'font-bold text-red-text' : 'font-bold text-amber-text')}>{days ? `${days} gün` : 'bugün'}</span>}>
            {late >= NUDGE_DAYS && group.side !== 'user' && group.side !== 'agent' && <AskButton label="Hatırlatma hazırla" done="İstendi, taslak Slack kartı olarak gelir" onAsk={askTo(item.conversations[0]?.id, `${item.key} ${late} gündür başkasını bekliyor. Kimde beklediğini AgentShell kaydından oku, Slack'te bu işin konuşmasını bul, kısa ve kibar bir hatırlatma taslağı yaz ve onayıma cevap kartı olarak sun. Ben onaylamadan gönderme; konuşmayı bulamazsan nereye yazılacağını bana sor.`)} />}
          </Row>
        })}
      </Block>)}
    </div>
  </div>
}

function Block({ title, count, testId, children }: { title: string; count: number; testId: string; children: React.ReactNode }) {
  return <section className={cn(card, 'overflow-hidden')} aria-label={title} data-testid={testId}>
    <h3 className="m-0 flex items-baseline gap-2 px-5 pt-4 pb-2 text-[17px] leading-6 font-bold">{title}<span className="text-[15px] font-semibold text-muted tabular-nums">{count}</span></h3>
    <ul className="m-0 list-none p-0">{children}</ul>
  </section>
}

function Row({ id, title, note, days, onOpen, children }: { id: string; title: string; note?: string; days?: React.ReactNode; onOpen: () => void; children?: React.ReactNode }) {
  return <li className="border-0 border-t border-solid border-line-soft px-5 py-3 first:border-t-0" data-testid={`who-row-${id}`}>
    <div className="flex items-baseline gap-3"><button type="button" className="min-w-0 flex-1 cursor-pointer truncate border-0 bg-transparent p-0 text-left text-[15px] leading-6 text-strong hover:underline" title={title} onClick={onOpen}><strong>{id}</strong> {title}</button>{days}</div>
    {note && <p className="m-0 line-clamp-2 text-[14px] leading-5 text-muted [overflow-wrap:anywhere]" title={note}>{note}</p>}
    <div className="mt-2 flex flex-wrap gap-2 empty:hidden">{children}</div>
  </li>
}

function AskButton({ label, done, onAsk }: { label: string; done: string; onAsk?: () => Promise<void> }) {
  const [state, setState] = useState<'' | 'busy' | 'done'>('')
  const [error, setError] = useState('')
  if (!onAsk) return null
  if (state === 'done') return <span role="status" className="text-[14px] leading-8 font-semibold text-green-strong">{done}</span>
  return <><button type="button" className={cn(button, buttonSmall)} disabled={state === 'busy'} onClick={() => { setState('busy'); setError(''); onAsk().then(() => setState('done'), cause => { setState(''); setError(cause instanceof Error ? cause.message : 'Gönderilemedi') }) }}><BellRing />{label}</button>
    {error && <span role="alert" className="text-[14px] leading-8 text-red-text">{error}</span>}</>
}
