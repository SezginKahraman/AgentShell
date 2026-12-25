import { AlarmClock, Check, Play, X } from 'lucide-react'
import { useState } from 'react'
import type { FormEvent } from 'react'
import { agoText, clock } from './agents'
import type { AgentShellApi } from './api/client'
import { dateKey } from './sprints'
import type { FollowUp } from './types'
import { tomorrowMorning } from './when'
import { button, buttonPrimary, card, cn, field } from './ui'

export type FollowUpApi = Pick<AgentShellApi, 'addFollowUp' | 'actFollowUp'>

// whenText sıradaki bakışın zamanıdır: bugün ve yarın adıyla, sonrası günüyle.
export function whenText(iso: string, now: Date): string {
  const at = new Date(iso)
  const time = clock(iso)
  const days = Math.round((new Date(at.getFullYear(), at.getMonth(), at.getDate()).getTime() - new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()) / 86_400_000)
  if (at.getTime() <= now.getTime()) return 'zamanı geldi'
  if (days === 0) return `bugün ${time}`
  if (days === 1) return `yarın ${time}`
  return `${at.toLocaleDateString('tr-TR', { day: 'numeric', month: 'long' })} ${time}`
}

// needsLook sonucu kullanıcıya kalan takiplerdir.
export const needsLook = (items: FollowUp[]) => items.filter(item => item.status === 'needs_user')

export const isOpenFollowUp = (item: FollowUp) => item.status === 'waiting' || item.status === 'running' || item.status === 'needs_user'

// stateText takibin şu an ne beklediğini söyler.
export function followUpState(item: FollowUp, now: Date): string {
  switch (item.status) {
    case 'running': return 'şu an bakılıyor'
    case 'needs_user': return 'seni bekliyor'
    case 'done': return 'bakıldı'
    case 'cancelled': return 'vazgeçildi'
    default: return item.condition && !item.met ? `koşul bekliyor · sonraki yoklama ${whenText(item.next_at, now)}` : whenText(item.next_at, now)
  }
}

const TONE: Record<FollowUp['status'], string> = { waiting: 'bg-blue-soft text-blue-text', running: 'bg-orange-soft text-orange-text', needs_user: 'bg-amber-soft text-amber-text', done: 'bg-green-soft text-green-strong', cancelled: 'bg-chip text-muted' }
const small = cn(button, 'min-h-8 px-2.5 text-[13px] [&_svg]:size-3.5')

// FollowUpRow tek takiptir: neye bakılacak, ne zaman, son sonuç ve işlemler.
export function FollowUpRow({ item, api, now, onOpenChat, onChanged }: { item: FollowUp; api: Pick<AgentShellApi, 'actFollowUp'>; now: Date; onOpenChat?: (id: string) => void; onChanged?: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [open, setOpen] = useState(false)
  const act = async (action: 'run' | 'done' | 'cancel') => {
    setBusy(true); setError('')
    try { await api.actFollowUp(item.id, action); onChanged?.() } catch (reason) { setError(reason instanceof Error ? reason.message : 'İşlem yapılamadı') } finally { setBusy(false) }
  }
  return <li className="flex flex-col gap-1.5 border-t border-line-soft py-3 first:border-t-0" data-testid={`follow-up-${item.id}`} data-status={item.status}>
    <span className={cn('self-start rounded-full px-2 text-[12px] leading-5 font-semibold', TONE[item.status])}>{followUpState(item, now)}</span>
    <div className="text-[14px] leading-5 text-strong [overflow-wrap:anywhere]">{item.question}</div>
    {item.condition && <div className="text-[13px] leading-[19px] text-secondary">Koşul: {item.condition}{item.met && ' (gerçekleşti)'}</div>}
    {item.result && <div className="rounded-md bg-inset px-2.5 py-1.5 text-[13px] leading-[19px] text-secondary [overflow-wrap:anywhere]">
      <strong className="font-semibold text-strong">{item.checked_at ? `${agoText(item.checked_at, now)}: ` : ''}</strong>{item.result}
      {(item.evidence || item.replaced) && <> <button type="button" aria-expanded={open} className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => setOpen(value => !value)}>{open ? 'Neye baktığını gizle' : 'Neye baktı?'}</button>{open && <div className="mt-1 whitespace-pre-wrap">{item.evidence}{item.replaced && <div className="mt-1.5"><strong className="font-semibold text-strong">Sıradaki değişti. Önceki metin:</strong> {item.replaced}</div>}</div>}</>}
    </div>}
    <div className="flex flex-wrap gap-1.5">
      {item.status === 'needs_user' && <button type="button" className={small} disabled={busy} onClick={() => void act('done')}><Check />Gördüm, kapat</button>}
      {(item.status === 'waiting' || item.status === 'needs_user') && <button type="button" className={small} disabled={busy} onClick={() => void act('run')}><Play />Şimdi bak</button>}
      {item.status === 'waiting' && <button type="button" className={small} disabled={busy} onClick={() => void act('cancel')}><X />Vazgeç</button>}
      {item.run_session && onOpenChat && <button type="button" className={small} onClick={() => onOpenChat(item.run_session!)}>Kontrolü oku</button>}
    </div>
    {error && <p role="alert" className="m-0 text-[13px] text-red-text">{error}</p>}
  </li>
}

const tomorrow = (now: Date) => { const at = tomorrowMorning(now); return `${dateKey(at)}T${clock(at.getTime())}` }

// FollowUpSection madde sayfasındaki "Takip saati" kutusudur: açık takipler, son kapananlar ve yeni takip formu.
export function FollowUpSection({ itemKey, items, api, now, chats, onOpenChat, onChanged }: { chats: string[]; itemKey: string; items: FollowUp[]; api: FollowUpApi; now: Date; onOpenChat?: (id: string) => void; onChanged: () => void }) {
  const [adding, setAdding] = useState(false)
  const [question, setQuestion] = useState('')
  const [mode, setMode] = useState<'time' | 'condition'>('time')
  const [due, setDue] = useState('')
  const [condition, setCondition] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [closed, setClosed] = useState(false)
  const live = items.filter(isOpenFollowUp), past = items.filter(item => !isOpenFollowUp(item))
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true); setError('')
    try {
      await api.addFollowUp({ key: itemKey, question: question.trim(), ...(mode === 'time' ? { due_at: due } : { condition: condition.trim() }) })
      setAdding(false); setQuestion(''); setCondition(''); onChanged()
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Takip kurulamadı') } finally { setBusy(false) }
  }
  const row = (item: FollowUp) => <FollowUpRow key={item.id} item={item} api={api} now={now} onOpenChat={item.run_session && chats.includes(item.run_session) ? onOpenChat : undefined} onChanged={onChanged} />
  return <section className={cn(card, 'flex flex-col px-5 py-4')} data-testid="follow-ups" aria-label="Takip saati">
    <div className="flex items-center gap-2"><AlarmClock className="size-[18px] text-muted" aria-hidden="true" /><h3 className="m-0 min-w-0 flex-1 text-[16px] leading-6 font-bold">Takip saati</h3>{!adding && <button type="button" className={small} onClick={() => { setDue(tomorrow(now)); setAdding(true) }}>Ekle</button>}</div>
    {!live.length && !adding && <p className="mt-1 mb-0 text-[13px] leading-[19px] text-muted">Sonraya kalan bir kontrolü buraya kur. Zamanı gelince bir ajan bakar, hiçbir şeyi değiştirmez, sonucu buraya yazar.</p>}
    {live.length > 0 && <ul className="m-0 list-none p-0">{live.map(row)}</ul>}
    {adding && <form className="mt-2 flex flex-col gap-2 rounded-lg bg-inset p-3" onSubmit={event => void submit(event)}>
      <textarea autoFocus required rows={3} maxLength={1000} aria-label="Neye bakılacak" placeholder="Neye bakılacak? Ör. prod logunda 00:00'dan sonra Trivago'ya gönderim var mı" className={cn(field, 'h-28 w-full resize-y py-2 text-[14px] leading-5')} value={question} onChange={event => setQuestion(event.target.value)} />
      <div className="flex flex-wrap gap-4 text-[13px]" role="radiogroup" aria-label="Ne zaman bakılsın">{([['time', 'Bir saatte'], ['condition', 'Bir şey olunca']] as const).map(([id, label]) => <label key={id} className="flex cursor-pointer items-center gap-1.5"><input type="radio" name="follow-up-mode" checked={mode === id} onChange={() => setMode(id)} className="accent-[var(--accent)]" />{label}</label>)}</div>
      {mode === 'time'
        ? <input type="datetime-local" required aria-label="Bakılacak saat" className={cn(field, 'h-10 w-full text-[14px]')} value={due} onChange={event => setDue(event.target.value)} />
        : <><input required maxLength={300} aria-label="Beklenen koşul" placeholder="Ör. DOES-8535 bitince" className={cn(field, 'h-10 w-full text-[14px]')} value={condition} onChange={event => setCondition(event.target.value)} /><p className="m-0 text-[12px] leading-4 text-muted">Günde üç kez yoklanır: 09:30, 13:30 ve 17:30.</p></>}
      {error && <p role="alert" className="m-0 text-[13px] text-red-text">{error}</p>}
      <div className="flex gap-2"><button type="submit" className={cn(small, buttonPrimary)} disabled={busy || !question.trim()}>Kur</button><button type="button" className={small} onClick={() => { setAdding(false); setError('') }}>Vazgeç</button></div>
    </form>}
    {past.length > 0 && <button type="button" className="mt-2 cursor-pointer self-start border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" onClick={() => setClosed(value => !value)}>{closed ? 'Kapananları gizle' : `Son bir haftada kapananlar (${past.length})`}</button>}
    {closed && <ul className="m-0 list-none p-0">{past.map(row)}</ul>}
  </section>
}
