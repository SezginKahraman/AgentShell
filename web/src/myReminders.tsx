import { useState } from 'react'
import { Plus } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { button, buttonPrimary, buttonSmall, cn, field } from './ui'
import { parseWhen, tomorrowMorning, whenLabel } from './when'

export type MyReminderApi = Pick<AgentShellApi, 'addReminder' | 'closeReminder' | 'snoozeReminder'>

const reasonOf = (cause: unknown) => cause instanceof Error ? cause.message : 'Kaydedilemedi'
const later = (now: number, minutes: number) => new Date(now + minutes * 60_000)
// Saat yazılmadıysa ve ertelerken önerilen zamanlar.
const CHOICES: [string, (now: number) => Date][] = [['30 dk', now => later(now, 30)], ['1 saat', now => later(now, 60)], ['Yarın 09:30', now => tomorrowMorning(new Date(now))]]

// ReminderForm kullanıcının kendi hatırlatmasını tek satırdan kurar: saat cümleden okunur, okunan zaman kurmadan önce gösterilir.
export function ReminderForm({ api, now, muted, className, onAdded }: { api: MyReminderApi; now: number; muted?: boolean; className?: string; onAdded?: () => void }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const parsed = parseWhen(text, new Date(now)), past = !!parsed && parsed.at.getTime() <= now
  const add = async (what: string, at: Date) => {
    setBusy(true); setError('')
    try { await api.addReminder(what, at); setText(''); onAdded?.() } catch (cause) { setError(reasonOf(cause)) } finally { setBusy(false) }
  }
  const ready = !!parsed?.text && !past && !busy
  return <form className={cn('flex flex-col gap-1.5', className)} data-testid="reminder-form" onSubmit={event => { event.preventDefault(); if (ready) void add(parsed.text, parsed.at) }}>
    <div className="flex gap-2">
      <input aria-label="Bana hatırlat" maxLength={300} value={text} placeholder="Bana hatırlat: 15:00 ekibe dön" className={cn(field, 'h-10 min-w-0 flex-1 px-3 text-[15px]')} onChange={event => { setText(event.target.value); setError('') }} />
      <button type="submit" aria-label="Hatırlatmayı kur" title="Hatırlatmayı kur" className={cn(button, buttonPrimary, 'size-10 min-h-10 shrink-0 p-0')} disabled={!ready}><Plus /></button>
    </div>
    {text.trim() && (parsed
      ? <p className={cn('m-0 text-[14px] leading-5', past ? 'text-red-text' : 'text-secondary')} role="status">{past ? 'Bu saat geçti.' : <><strong className="text-blue-text">{whenLabel(parsed.at.toISOString(), now)}</strong> {parsed.text || 'Ne hatırlatayım?'}</>}</p>
      : <Choices label="Ne zaman?" now={now} disabled={busy} onPick={at => void add(text.trim(), at)} />)}
    {text.trim() && muted && <p className="m-0 text-[13px] leading-5 text-amber-text">Bildirimler kapalı: çalınca yalnız listede görünür.</p>}
    {error && <p role="alert" className="m-0 text-[14px] text-red-text">{error}</p>}
  </form>
}

function Choices({ label, now, disabled, onPick }: { label: string; now: number; disabled: boolean; onPick: (at: Date) => void }) {
  return <div className="flex flex-wrap items-center gap-1.5 text-[14px] text-secondary">{label}{CHOICES.map(([name, at]) => <button key={name} type="button" className={cn(button, buttonSmall, 'min-h-8 px-2.5')} disabled={disabled} onClick={() => onPick(at(now))}>{name}</button>)}</div>
}

// ReminderActions çalan ya da bekleyen hatırlatmanın düğmeleridir: kapat ya da ertele.
export function ReminderActions({ id, due, api, now, onChanged }: { id: number; due: boolean; api: MyReminderApi; now: number; onChanged?: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const run = async (call: Promise<void>) => { setBusy(true); setError(''); try { await call; onChanged?.() } catch (cause) { setError(reasonOf(cause)) } finally { setBusy(false) } }
  return <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-2" data-testid={`reminder-actions-${id}`}>
    <button type="button" className={cn(button, buttonSmall, 'min-h-8 px-2.5', due && buttonPrimary)} disabled={busy} onClick={() => void run(api.closeReminder(id))}>{due ? 'Tamam' : 'Vazgeç'}</button>
    <Choices label={due ? 'Ertele:' : 'Değiştir:'} now={now} disabled={busy} onPick={at => void run(api.snoozeReminder(id, at))} />
    {error && <p role="alert" className="m-0 w-full text-[14px] text-red-text">{error}</p>}
  </div>
}
