import { useEffect, useMemo, useState } from 'react'
import { createPortal } from 'react-dom'
import { GitCompare, Loader2, Play, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { defaultCompareEnvironments, diffCounts, hostOfURL, isReadOnlyMethod, visibleDiffEntries, type DiffKindFilter } from './compareDiff'
import { httpCollectionVars, interpolateTemplate } from './httpInterpolate'
import { formatHistoryTime } from './httpHistory'
import { diffNote } from './labels'
import { bodyLines, sideBySideRows, sortedPrettyJSON } from './lineDiff'
import type { EnvironmentLibrary, HTTPCollection, HTTPCompareResult, HTTPCompareSide, HTTPRequest, Stack } from './types'
import { button, buttonPrimary, buttonSmall, cn, field, fieldSmall, iconButtonGhost, modalScrim } from './ui'

// "Yoksay" seçimi yalnız oturum boyunca (sayfa yenilenene kadar) ve istek başına tutulur; kalıcı değildir.
const sessionIgnored = new Map<string, Set<string>>()

const select = cn(field, fieldSmall, 'min-w-0 font-semibold')
const pill = 'rounded-full border px-2 py-1 font-mono text-[11px] leading-none'
const kindClass: Record<'added' | 'removed' | 'changed', string> = {
  added: 'border-green-border bg-green-soft text-green-strong',
  removed: 'border-red-border bg-red-soft text-red-text',
  changed: 'border-amber-border bg-amber-soft text-amber-text',
}
const kindText: Record<'added' | 'removed' | 'changed', string> = { added: 'eklendi', removed: 'silindi', changed: 'değişti' }
const rowClass: Record<'same' | 'added' | 'removed' | 'changed', string> = {
  same: '',
  added: 'bg-green-soft',
  removed: 'bg-red-soft',
  changed: 'bg-amber-soft',
}

function sideTone(side: HTTPCompareSide) {
  if (side.error || !side.status || side.status >= 400) return 'border-red-border bg-red-soft text-red-text'
  if (side.status >= 300) return 'border-amber-border bg-amber-soft text-amber-text'
  return 'border-green-border bg-green-soft text-green-strong'
}

function SideHeader({ side, testId }: { side: HTTPCompareSide; testId: string }) {
  const host = side.host || hostOfURL(side.url ?? '')
  return <div className="flex min-w-0 flex-col gap-1.5 rounded-xl border border-line bg-surface px-4 py-3" data-testid={testId}>
    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
      <strong className="text-[13px]" data-testid={`${testId}-env`}>{side.environment}</strong>
      <span className={cn(pill, sideTone(side))} data-testid={`${testId}-status`}>{side.status || 'hata'}</span>
      {side.duration_ms ? <span className={cn(pill, 'border-line bg-inset text-muted')} data-testid={`${testId}-duration`}>{side.duration_ms} ms</span> : null}
      {side.truncated ? <span className={cn(pill, 'border-amber-border bg-amber-soft text-amber-text')}>kısaltıldı</span> : null}
    </div>
    {side.sent_at ? <small className="text-[11px] text-muted" data-testid={`${testId}-time`}>{formatHistoryTime(side.sent_at)}</small> : null}
    <small className="truncate font-mono text-[11px] text-faint" title={side.url} data-testid={`${testId}-host`}>{host || '—'}</small>
    {side.error ? <p className="m-0 font-mono text-[12px] leading-[1.45] wrap-anywhere text-red-text">{side.error}</p> : null}
  </div>
}

function FieldsTab({ result, ignored, setIgnored }: { result: HTTPCompareResult; ignored: Set<string>; setIgnored: (next: Set<string>) => void }) {
  const [kind, setKind] = useState<DiffKindFilter>('all')
  const entries = result.diff?.entries ?? []
  const counts = diffCounts(entries, ignored)
  const visible = visibleDiffEntries(entries, kind, ignored)
  const toggle = (path: string) => { const next = new Set(ignored); if (next.has(path)) next.delete(path); else next.add(path); setIgnored(next) }
  if (!result.diff) return <p className="m-0 text-[13px] leading-[1.5] text-muted" data-testid="compare-no-diff">Alan karşılaştırması yok: {diffNote(result.diff_note) || 'yanıt JSON değil'}. Ham sekmesi gövdeleri geldiği gibi gösterir.</p>
  const kinds: [DiffKindFilter, string, number][] = [['all', 'Tümü', counts.all], ['changed', 'Değişen', counts.changed], ['added', 'Eklenen', counts.added], ['removed', 'Silinen', counts.removed]]
  return <div className="flex min-h-0 flex-col gap-2.5">
    <div className="flex flex-wrap items-center gap-1.5" role="tablist" aria-label="Fark türü">
      {kinds.map(([id, label, count]) => <button key={id} type="button" role="tab" aria-selected={kind === id} data-testid={`compare-kind-${id}`} className={cn('cursor-pointer rounded-full border border-line bg-surface px-3 py-1 text-[12px] leading-[1.35] font-semibold whitespace-nowrap text-muted', kind === id && 'border-green-border bg-green-soft text-green-strong')} onClick={() => setKind(id)}>{label} <span className="text-faint">{count}</span></button>)}
      {ignored.size > 0 && <span className="ml-2 flex flex-wrap items-center gap-1.5 text-[11px] text-faint" data-testid="compare-ignored">Yoksayılan:
        {[...ignored].map(path => <button key={path} type="button" className="cursor-pointer rounded-full border border-line bg-chip px-2 py-0.5 font-mono text-[11px] text-muted hover:border-blue-border hover:text-strong" data-testid="compare-unignore" title="Bu alanı yeniden göster" onClick={() => toggle(path)}>{path} ×</button>)}
        <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[11px] text-blue-text" data-testid="compare-ignore-reset" onClick={() => setIgnored(new Set())}>Sıfırla</button>
      </span>}
    </div>
    {result.diff.truncated && <p className="m-0 text-[12px] text-amber-text">İlk {entries.length} fark gösteriliyor.</p>}
    {!entries.length ? <p className="m-0 text-[13px] text-green-strong" data-testid="compare-identical">İki yanıtın alanları ve değerleri aynı.</p> : !visible.length ? <p className="m-0 text-[13px] text-muted" data-testid="compare-empty-filter">Seçili süzgece uyan fark yok.</p> : <ul className="m-0 grid min-h-0 list-none gap-1 overflow-auto p-0" data-testid="compare-fields">
      {visible.map(entry => <li key={entry.path} className="grid grid-cols-[minmax(150px,1.1fr)_auto_minmax(0,1fr)_minmax(0,1fr)_auto] items-start gap-2.5 rounded-lg border border-line bg-surface px-3 py-2 font-mono text-[12px] leading-[1.45] max-[880px]:grid-cols-[minmax(0,1fr)_auto]" data-testid="compare-field-row" data-path={entry.path} data-kind={entry.kind}>
        <code className="wrap-anywhere text-strong" data-testid="compare-field-path">{entry.path}</code>
        <span className={cn(pill, kindClass[entry.kind])}>{kindText[entry.kind]}</span>
        <span className="min-w-0 wrap-anywhere text-red-text max-[880px]:col-span-2" data-testid="compare-field-left">{entry.left ?? '—'}</span>
        <span className="min-w-0 wrap-anywhere text-green-strong max-[880px]:col-span-2" data-testid="compare-field-right">{entry.right ?? '—'}</span>
        <button type="button" className={cn(button, buttonSmall, 'max-[880px]:col-span-2 max-[880px]:justify-self-start')} data-testid="compare-ignore-path" aria-label={`Yoksay: ${entry.path}`} title="Bu alanı gizle (yalnız bu oturumda)" onClick={() => toggle(entry.path)}>Yoksay</button>
      </li>)}
    </ul>}
  </div>
}

function RawTab({ result }: { result: HTTPCompareResult }) {
  const rows = useMemo(() => {
    // JSON gövdeler anahtarları sıralı ve girintili gösterilir; JSON olmayanlar geldiği gibi.
    const text = (side: HTTPCompareSide) => sortedPrettyJSON(side.body ?? '') ?? side.body ?? ''
    return sideBySideRows(bodyLines(text(result.left)), bodyLines(text(result.right)))
  }, [result])
  if (!rows.length) return <p className="m-0 text-[13px] text-muted">İki gövde de boş.</p>
  const cell = 'px-2 py-px align-top font-mono text-[12px] leading-[1.55] whitespace-pre-wrap [overflow-wrap:anywhere]'
  const gutter = 'w-10 select-none px-1.5 py-px text-right align-top font-mono text-[11px] leading-[1.7] text-faint'
  return <div className="min-h-0 overflow-auto rounded-lg border border-line bg-terminal" data-testid="compare-raw">
    <table className="w-full table-fixed border-collapse text-terminal-text">
      <colgroup><col className="w-10" /><col /><col className="w-10" /><col /></colgroup>
      <thead><tr className="sticky top-0 bg-surface text-left text-[11px] text-muted"><th className="px-2 py-1" colSpan={2}>{result.left.environment}{result.left.sent_at ? ` · ${formatHistoryTime(result.left.sent_at)}` : ''}</th><th className="px-2 py-1" colSpan={2}>{result.right.environment}{result.right.sent_at ? ` · ${formatHistoryTime(result.right.sent_at)}` : ''}</th></tr></thead>
      <tbody>{rows.map((row, index) => <tr key={index} data-testid="compare-raw-row" data-kind={row.kind}>
        <td className={cn(gutter, rowClass[row.kind === 'added' ? 'same' : row.kind])}>{row.left?.no ?? ''}</td>
        <td className={cn(cell, rowClass[row.kind === 'added' ? 'same' : row.kind], row.kind === 'removed' && 'text-red-text')}>{row.left?.text ?? ''}</td>
        <td className={cn(gutter, rowClass[row.kind === 'removed' ? 'same' : row.kind])}>{row.right?.no ?? ''}</td>
        <td className={cn(cell, rowClass[row.kind === 'removed' ? 'same' : row.kind], row.kind === 'added' && 'text-green-strong')}>{row.right?.text ?? ''}</td>
      </tr>)}</tbody>
    </table>
  </div>
}

export function HTTPCompareView({ request, collection, stack, library, dirty, api, close, history }: {
  request: HTTPRequest
  collection?: HTTPCollection
  stack?: Stack
  library: EnvironmentLibrary
  dirty: boolean
  api: AgentShellApi
  close: () => void
  // Geçmiş kipi: iki saklanan girişi karşılaştırır. Ortam seçici ve çalıştır düğmesi yoktur; hiçbir istek gönderilmez.
  history?: { leftID: string; rightID: string }
}) {
  const names = library.names?.length ? library.names : ['local']
  const [initial] = useState(() => defaultCompareEnvironments(names))
  const [left, setLeft] = useState(initial[0])
  const [right, setRight] = useState(initial[1])
  const [result, setResult] = useState<HTTPCompareResult | null>(null)
  const [running, setRunning] = useState(!!history)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!history) return
    let cancelled = false
    setRunning(true)
    api.compareHTTPHistory(request.id, history.leftID, history.rightID)
      .then(next => { if (!cancelled) { setResult(next); setError('') } })
      .catch(reason => { if (!cancelled) setError(reason instanceof Error ? reason.message : 'Karşılaştırılamadı') })
      .finally(() => { if (!cancelled) setRunning(false) })
    return () => { cancelled = true }
  }, [api, request.id, history?.leftID, history?.rightID])
  const [confirming, setConfirming] = useState(false)
  const [tab, setTab] = useState<'fields' | 'raw'>('fields')
  const [ignored, setIgnoredState] = useState<Set<string>>(() => new Set(sessionIgnored.get(request.id)))
  const setIgnored = (next: Set<string>) => { sessionIgnored.set(request.id, next); setIgnoredState(next) }
  const method = request.method ?? 'GET'
  const unsafe = !isReadOnlyMethod(method)
  // Onay penceresinde gösterilen host: istemci, sunucudaki profil geçersiz kılma kuralıyla aynı çözümü önizler.
  const hostFor = (env: string) => {
    try {
      const { vars } = httpCollectionVars(library, { ...collection, environment: env }, stack ? { ...stack, environment: env } : undefined)
      return hostOfURL(interpolateTemplate(request.url, vars)) || '(çözülemeyen sunucu)'
    } catch { return '(çözülemeyen sunucu)' }
  }
  const run = async (confirmedUnsafe: boolean) => {
    setConfirming(false)
    setRunning(true)
    setError('')
    try { setResult(await api.compareHTTPRequest(request.id, [left, right], confirmedUnsafe)) }
    catch (reason) { setError(reason instanceof Error ? reason.message : 'Karşılaştırılamadı'); setResult(null) }
    finally { setRunning(false) }
  }
  const start = () => {
    if (!left || !right || left === right) { setError('İki farklı ortam seç.'); return }
    setError('')
    if (unsafe) setConfirming(true)
    else void run(false)
  }
  return createPortal(<>
    <button type="button" className={modalScrim} aria-label="Karşılaştırmayı kapat" onClick={close} />
    <section className="fixed inset-4 z-50 flex min-w-0 flex-col overflow-hidden rounded-xl border border-line bg-surface shadow-float" role="dialog" aria-modal="true" aria-labelledby="http-compare-title" data-testid="http-compare">
      <header className="flex flex-wrap items-center gap-2.5 border-b border-line-soft px-5 py-3">
        <GitCompare className="size-[18px] text-green" aria-hidden="true" />
        <div className="grid min-w-0 flex-1 gap-0.5"><strong id="http-compare-title" className="text-[18px] leading-[26px] font-bold">{history ? 'Yanıtları karşılaştır' : 'Ortamları karşılaştır'}</strong><small className="truncate font-mono text-[11px] text-faint">{method} {request.name}</small></div>
        {!history && <><label className="flex items-center gap-1.5 text-[12px] text-muted">Sol<select className={select} data-testid="compare-left-env" value={left} onChange={event => setLeft(event.target.value)}>{names.map(name => <option key={name} value={name}>{name}</option>)}</select></label>
        <label className="flex items-center gap-1.5 text-[12px] text-muted">Sağ<select className={select} data-testid="compare-right-env" value={right} onChange={event => setRight(event.target.value)}>{names.map(name => <option key={name} value={name}>{name}</option>)}</select></label>
        <button type="button" className={cn(button, buttonPrimary)} data-testid="compare-run" onClick={start} disabled={running}>{running ? <Loader2 className="animate-[spin_0.8s_linear_infinite] motion-reduce:animate-none" /> : <Play />} {running ? 'Karşılaştırılıyor…' : result ? 'Yeniden çalıştır' : 'Karşılaştır'}</button></>}
        <button type="button" className={iconButtonGhost} data-testid="compare-close" aria-label="Karşılaştırmayı kapat" title="Kapat (Esc)" onClick={close}><X /></button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-auto bg-subtle px-5 py-4">
        {dirty && !history && <p className="m-0 rounded-md border border-amber-border bg-amber-soft px-2.5 py-1.5 text-[12px] leading-[1.5] text-amber-text" data-testid="compare-dirty">Bu istekte kaydedilmemiş değişiklik var. Karşılaştırma son kaydedilen hâli kullanır.</p>}
        {confirming && <div className="grid gap-2 rounded-lg border border-amber-border bg-amber-soft px-3 py-2.5 text-[13px] leading-[1.5] text-amber-text" role="alert" data-testid="compare-confirm">
          <strong>{method} veriyi değiştirir ve iki ortama da gönderilecek.</strong>
          <span>Gideceği adresler: <code className="font-mono" data-testid="compare-confirm-left">{hostFor(left)}</code> ({left}) ve <code className="font-mono" data-testid="compare-confirm-right">{hostFor(right)}</code> ({right}). Canlı veri değişebilir.</span>
          <div className="flex gap-2"><button type="button" className={button} data-testid="compare-confirm-cancel" onClick={() => setConfirming(false)}>Vazgeç</button><button type="button" className={cn(button, buttonPrimary)} data-testid="compare-confirm-send" onClick={() => { void run(true) }}>İkisine de gönder</button></div>
        </div>}
        {error && <p className="m-0 text-[13px] text-red-text" role="alert" data-testid="compare-error">{error}</p>}
        {history && running && <p className="m-0 text-[13px] text-muted" data-testid="compare-history-loading">Kayıtlı yanıtlar yükleniyor…</p>}
        {!history && !result && !running && !error && !confirming && <p className="m-0 text-[13px] leading-[1.5] text-muted">İki ortam profili seç ve karşılaştır. Her taraf {'{{KEY}}'} değerini kendi profilinden alır; kayıtlı istek gövdesi kullanılır, yanıt sonrası betikleri çalışmaz. İsteğe hiçbir şey yazılmaz.</p>}
        {result && <>
          <div className="grid grid-cols-2 gap-3 max-[880px]:grid-cols-1">
            <SideHeader side={result.left} testId="compare-side-left" />
            <SideHeader side={result.right} testId="compare-side-right" />
          </div>
          <div className="flex items-center gap-1 border-b border-line-soft" role="tablist" aria-label="Karşılaştırma görünümü">
            {([['fields', 'Alanlar'], ['raw', 'Ham']] as const).map(([id, label]) => <button key={id} type="button" role="tab" aria-selected={tab === id} data-testid={`compare-tab-${id}`} className={cn('-mb-px h-[42px] cursor-pointer border-0 border-b-2 border-solid bg-transparent px-3 text-[13px] leading-none font-semibold text-muted hover:text-strong', tab === id ? 'border-b-accent font-bold text-strong' : 'border-b-transparent')} onClick={() => setTab(id)}>{label}</button>)}
          </div>
          {tab === 'fields' ? <FieldsTab result={result} ignored={ignored} setIgnored={setIgnored} /> : <RawTab result={result} />}
        </>}
      </div>
    </section>
  </>, document.body)
}
