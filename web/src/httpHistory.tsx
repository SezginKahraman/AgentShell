import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { GitCompare, History as HistoryIcon } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import type { HTTPHistoryEntry, HTTPResult } from './types'
import { button, buttonPrimary, buttonSmall, cn, field } from './ui'

const pill = 'rounded-full border px-2 py-1 font-mono text-[11px] leading-none'

// Yanıt bölmesi her iki temada koyu kalır; başlığındaki düğmeler koyu zemine göre boyanır.
export const paneButton = 'inline-flex h-[30px] cursor-pointer items-center justify-center gap-1.5 rounded-md border border-terminal-muted/50 bg-transparent px-2.5 text-[12px] leading-none font-semibold whitespace-nowrap text-white hover:bg-white/10 disabled:cursor-not-allowed disabled:opacity-50 [&_svg]:size-3.5 [&_svg]:shrink-0'
export const paneIconButton = `${paneButton} w-[30px] px-0`

export const formatHistoryTime = (iso?: string) => iso ? new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(new Date(iso)) : ''

// historyResult saklanan girişi yanıt bölmesinin gösterdiği HTTPResult biçimine çevirir.
export const historyResult = (entry: HTTPHistoryEntry): HTTPResult => ({
  status: entry.status, url: entry.url, method: entry.method, headers: entry.headers, body: entry.body, truncated: entry.truncated,
  duration_ms: entry.duration_ms, error: entry.error, environment: entry.environment, sent_at: entry.created_at,
})

const statusTone = (entry: HTTPHistoryEntry) =>
  entry.error || !entry.status || entry.status >= 400 ? 'border-red-border bg-red-soft text-red-text'
  : entry.status >= 300 ? 'border-amber-border bg-amber-soft text-amber-text'
  : 'border-green-border bg-green-soft text-green-strong'

// HistoryViewing yanıt bölmesinin başlığında geçmişten bir girişin gösterildiğini işaretler.
export function HistoryViewing({ entry, onBack }: { entry: HTTPHistoryEntry; onBack: () => void }) {
  return <>
    <span className={cn(pill, 'border-blue-border bg-blue-soft text-blue-text')} data-testid="history-viewing" title="This is a stored response, not the latest send">Past response · {formatHistoryTime(entry.created_at)}</span>
    <button type="button" className={paneButton} data-testid="history-back-to-latest" onClick={onBack}>Latest</button>
  </>
}

type ControlProps = {
  requestID: string
  api: AgentShellApi
  // Her gönderimde değişir; açık liste bu değerle tazelenir.
  refreshKey?: string
  onView: (entry: HTTPHistoryEntry) => void
  onCompare: (leftID: string, rightID: string) => void
}

// HTTPHistoryControl yanıt bölmesindeki History düğmesidir: girişleri listeler, birini bölmede gösterir ya da
// iki girişi karşılaştırma görünümüne gönderir.
export function HTTPHistoryControl({ requestID, api, refreshKey, onView, onCompare }: ControlProps) {
  const [open, setOpen] = useState(false)
  const [entries, setEntries] = useState<HTTPHistoryEntry[] | null>(null)
  const [error, setError] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [position, setPosition] = useState<{ top?: number; bottom?: number; right: number }>({ top: 0, right: 8 })
  const anchor = useRef<HTMLButtonElement>(null)
  const load = useCallback(() => {
    api.listHTTPHistory(requestID).then(list => { setEntries(list); setError('') }).catch(reason => setError(reason instanceof Error ? reason.message : 'Unable to load history'))
  }, [api, requestID])
  useEffect(() => { setOpen(false); setEntries(null); setPicked([]) }, [requestID])
  useEffect(() => { if (open) load() }, [open, load, refreshKey])
  useLayoutEffect(() => {
    if (!open || !anchor.current) return
    const place = () => {
      const rect = anchor.current!.getBoundingClientRect()
      const right = Math.max(8, window.innerWidth - rect.right)
      // Yanıt bölmesi sayfanın altında durur: aşağıda yer yoksa liste düğmenin üstüne açılır.
      const below = window.innerHeight - rect.bottom - 14
      const above = rect.top - 14
      setPosition(below >= 300 || below >= above ? { top: rect.bottom + 6, right } : { bottom: window.innerHeight - rect.top + 6, right })
    }
    place()
    window.addEventListener('resize', place)
    return () => window.removeEventListener('resize', place)
  }, [open])
  const toggle = (id: string) => setPicked(current => current.includes(id) ? current.filter(item => item !== id) : [...current.slice(-1), id])
  const view = (entry: HTTPHistoryEntry) => {
    api.getHTTPHistoryEntry(requestID, entry.id).then(full => { setOpen(false); onView(full) }).catch(reason => setError(reason instanceof Error ? reason.message : 'Unable to load the response'))
  }
  const compare = () => {
    if (!entries || picked.length !== 2) return
    // Liste yeniden eskiye sıralı: daha büyük indeks daha eski girişi gösterir ve sol taraf olur.
    const [older, newer] = [...picked].sort((a, b) => entries.findIndex(item => item.id === b) - entries.findIndex(item => item.id === a))
    setOpen(false)
    onCompare(older, newer)
  }
  return <>
    <button ref={anchor} type="button" className={paneButton} data-testid="http-history" aria-haspopup="dialog" aria-expanded={open} title="Stored responses of this request" onClick={() => setOpen(value => !value)}><HistoryIcon /> History</button>
    {open && createPortal(<>
      <button type="button" className="modal-scrim fixed inset-0 z-[49] cursor-default border-0 bg-transparent" aria-label="Close history" onClick={() => setOpen(false)} />
      <section className="fixed z-50 flex max-h-[min(70vh,520px)] w-[min(440px,calc(100vw-16px))] flex-col overflow-hidden rounded-xl border border-line bg-surface shadow-float" style={{ top: position.top, bottom: position.bottom, right: position.right }} role="dialog" aria-label="Response history" data-testid="http-history-panel">
        <header className="grid gap-0.5 border-b border-line-soft px-4 py-3"><strong className="text-[15px] leading-[22px]">Response history</strong><small className="text-[11px] text-faint">Newest first. Tick two entries to compare them; the limit is set in Settings.</small></header>
        <div className="min-h-0 flex-1 overflow-auto">
          {error ? <p className="m-0 px-4 py-3 text-[13px] text-red-text" role="alert">{error}</p> : entries === null ? <p className="m-0 px-4 py-3 text-[13px] text-muted">Loading…</p> : !entries.length ? <p className="m-0 px-4 py-4 text-[13px] leading-[1.5] text-muted" data-testid="http-history-empty">No responses yet. Every send is stored here.</p> : <ul className="m-0 list-none p-0" data-testid="http-history-list">
            {entries.map(entry => <li className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-2 border-b border-line-soft px-4 py-1.5 last:border-b-0 hover:bg-hover" key={entry.id}>
              <input type="checkbox" aria-label={`Select the ${formatHistoryTime(entry.created_at)} response for comparison`} data-testid={`history-pick-${entry.id}`} checked={picked.includes(entry.id)} onChange={() => toggle(entry.id)} />
              <button type="button" className="flex min-w-0 cursor-pointer flex-wrap items-center gap-x-2 gap-y-1 border-0 bg-transparent p-0 py-1 text-left text-inherit" data-testid={`history-entry-${entry.id}`} onClick={() => view(entry)}>
                <span className="text-[12px] text-strong">{formatHistoryTime(entry.created_at)}</span>
                {entry.environment ? <span className={cn(pill, 'border-line bg-inset text-muted')}>{entry.environment}</span> : null}
                <span className={cn(pill, statusTone(entry))}>{entry.status || 'error'}</span>
                {entry.duration_ms ? <span className="font-mono text-[11px] text-faint">{entry.duration_ms} ms</span> : null}
              </button>
            </li>)}
          </ul>}
        </div>
        <footer className="flex items-center justify-between gap-2 border-t border-line-soft bg-surface px-4 py-2.5">
          <small className="text-[11px] text-faint">{picked.length}/2 selected</small>
          <button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid="history-compare" disabled={picked.length !== 2} onClick={compare}><GitCompare /> Compare</button>
        </footer>
      </section>
    </>, document.body)}
  </>
}

const input = cn(field, 'w-24 text-center font-bold')

// HTTPHistorySetting Settings sayfasındaki yanıt geçmişi sınırı alanıdır (1..50).
export function HTTPHistorySetting({ api }: { api: AgentShellApi }) {
  const [saved, setSaved] = useState<number | null>(null)
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ tone: 'ok' | 'error'; text: string } | null>(null)
  useEffect(() => {
    let cancelled = false
    api.getSettings().then(settings => { if (!cancelled) { setSaved(settings.http_history_limit); setValue(String(settings.http_history_limit)) } }).catch(reason => { if (!cancelled) setMessage({ tone: 'error', text: reason instanceof Error ? reason.message : 'Unable to load settings' }) })
    return () => { cancelled = true }
  }, [api])
  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    const limit = Number(value)
    if (!Number.isInteger(limit) || limit < 1 || limit > 50) { setMessage({ tone: 'error', text: 'Enter a whole number from 1 to 50.' }); return }
    setBusy(true)
    try {
      const next = await api.updateSettings({ http_history_limit: limit })
      setSaved(next.http_history_limit)
      setMessage({ tone: 'ok', text: 'Saved. A lower limit prunes each request on its next send.' })
    } catch (reason) { setMessage({ tone: 'error', text: reason instanceof Error ? reason.message : 'Unable to save' }) }
    finally { setBusy(false) }
  }
  // noValidate: tarayıcının kendi min/max uyarısı yerine aynı kuralı satır içi mesajla gösteririz.
  return <form className="flex flex-wrap items-center gap-x-6 gap-y-4 px-6 py-5" noValidate onSubmit={event => void submit(event)} data-testid="http-history-setting">
    <div className="flex min-w-0 flex-[1_1_360px] flex-col gap-1">
      <label htmlFor="http-history-limit" className="text-[14px] leading-5 font-semibold">Responses kept per request</label>
      <small className="text-[13px] leading-[19px] text-muted">Every send is stored with its response so two of them can be compared. Between 1 and 50; the default is 5.</small>
      {message && <span className={cn('text-[13px] leading-[19px]', message.tone === 'ok' ? 'text-green-strong' : 'text-red-text')} role={message.tone === 'error' ? 'alert' : 'status'} data-testid="http-history-limit-message">{message.text}</span>}
    </div>
    <div className="flex items-center gap-2.5">
      <input id="http-history-limit" className={input} type="number" min={1} max={50} inputMode="numeric" aria-label="Responses kept per request" data-testid="http-history-limit" value={value} onChange={event => { setValue(event.target.value); setMessage(null) }} />
      <button type="submit" className={cn(button, buttonPrimary)} data-testid="http-history-limit-save" disabled={busy || saved === null || value === String(saved)}>{busy ? 'Saving…' : 'Save'}</button>
    </div>
  </form>
}
