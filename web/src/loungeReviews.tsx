import { useState } from 'react'
import { Check, ExternalLink } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { shortDuration } from './agents'
import { useSettled } from './readDelay'
import type { Review } from './types'
import { button, buttonSmall, cn } from './ui'

// STALE_MS hot-review takibinin durduğunu düşündüren süredir: normalde listeyi iki dakikada bir yazar.
const STALE_MS = 60 * 60_000

// ReviewInbox onayını bekleyen MR'lardır. Onaylanan ve birleşen kendiliğinden düşer; "Baktım" denen, yeni commit gelene kadar görünmez.
export function ReviewInbox({ items, now, api, onDone }: { items: Review[]; now: number; api: Pick<AgentShellApi, 'seeReview'>; onDone?: () => void }) {
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  // Satır düşünce ya da sıra değişince alttakinin düğmesi imlecin altına gelir: çift tık onu da gizlemesin.
  const settled = useSettled(items.map(item => item.url).join())
  const seen = async (item: Review) => {
    if (!settled()) return
    setBusy(item.url); setError('')
    try { await api.seeReview(item.url, item.sha) } catch (cause) { setError(cause instanceof Error ? cause.message : 'Kaydedilemedi') }
    setBusy(''); onDone?.()
  }
  const age = items.length ? now - Date.parse(items[0].checked_at) : 0
  return <ul className="m-0 min-h-0 flex-1 list-none overflow-y-auto p-0 max-[1000px]:flex-none" data-testid="review-inbox">
    {age > STALE_MS && <li className="px-4 py-2 text-[14px] leading-5 text-amber-text">Liste {shortDuration(age, true)} önce yazıldı, hot-review takibi durmuş olabilir.</li>}
    {error && <li role="alert" className="px-4 py-2 text-[14px] leading-5 text-red-text">{error}</li>}
    {items.map(item => <li key={item.url} className="border-0 border-b border-solid border-line-soft px-4 py-3 last:border-b-0" data-testid={`review-${item.ref}`}>
      <div className="flex items-baseline gap-2 text-[14px] leading-5"><strong className="min-w-0 truncate text-[15px] text-strong">{item.ref}</strong><span className="min-w-0 flex-1 truncate text-muted">{item.author}</span><time dateTime={item.at} className="shrink-0 text-[13px] text-muted tabular-nums">{shortDuration(now - Date.parse(item.at), true)}</time></div>
      <p className="m-0 line-clamp-2 text-[15px] leading-6 text-strong [overflow-wrap:anywhere]" title={item.title}>{item.title}</p>
      <p className="m-0 flex flex-wrap gap-x-3 text-[14px] leading-5 text-secondary">{item.score && <span>{item.score}</span>}<span className="text-muted">{new URL(item.url).host}</span><span>{item.approvals} onay var</span>{item.conflict && <span className="text-red-text">çakışma var</span>}</p>
      {item.note && <p className="mt-1 mb-0 line-clamp-3 text-[14px] leading-5 text-secondary [overflow-wrap:anywhere]" title={item.note}>{item.note}</p>}
      <div className="mt-2 flex gap-2">
        <a href={item.url} target="_blank" rel="noreferrer" className={cn(button, buttonSmall, 'text-[15px]')}><ExternalLink />MR'ı aç</a>
        <button type="button" className={cn(button, buttonSmall, 'text-[15px]')} title="Yeni commit gelene kadar gösterme" disabled={busy === item.url} onClick={() => void seen(item)}><Check />Baktım</button>
      </div>
    </li>)}
  </ul>
}
