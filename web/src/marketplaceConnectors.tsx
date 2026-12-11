import { Check, ShieldAlert, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { EVENT_DEBOUNCE_MS, callStatusText, callTone, connectorStatusLabel, connectorStatusTone, countdownLabel, createDebounced, exposureLabel, mergeCalls, parseCallSummary, requesterLabel, secondsLeft } from './marketplaceKit'
import type { Connector, ConnectorApproval, ConnectorCall, ConnectorTool } from './types'
import { button, buttonDanger, buttonPrimary, buttonSmall, card, chip, cn, field, fieldSmall, tableWrap } from './ui'

// Kurulu bir mcp paketinin sayfa bölümleri: bağlayıcı başlığı, araçlar, ayarlar, çağrı kaydı ve yazma onayı kartları. Sonuç içeriği hiçbir yerde istenmez ya da çizilmez; çağrı kaydı yalnız
// gizlenmiş argüman özetini ve sayaçlarını taşır.

const REFRESH_MS = 15000
const CALLS_PAGE = 20
// APPROVE_LOCK_MS 409 sonrası Onayla'nın kapalı kaldığı süredir.
const APPROVE_LOCK_MS = 2000

const timeLabel = (iso: string) => {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'medium' })
}
// Çağrı satırlarında bugünün saati yalnız saat olarak yazılır (tablo dar kalmasın); başka gün tarihiyle birlikte.
const callTime = (iso: string) => {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toDateString() === new Date().toDateString() ? date.toLocaleTimeString('tr-TR') : timeLabel(iso)
}

// useNow her saniye güncellenen zamandır (geri sayım için; ağ isteği yapmaz).
function useNow(intervalMs = 1000) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), intervalMs)
    return () => window.clearInterval(timer)
  }, [intervalMs])
  return now
}

const errorText = (error: unknown, fallback: string) => (error instanceof Error && error.message ? error.message : fallback)

// ConnectorSections örneğin bağlayıcılarını okur (olaylarla tazelenir) ve her biri için bölümleri çizer; bağlayıcısı olmayan örnekte hiçbir şey çizmez.
export function ConnectorSections({ api, instanceID, focusApproval }: { api: AgentShellApi; instanceID: string; focusApproval?: string }) {
  const [connectors, setConnectors] = useState<Connector[]>([])
  const load = useCallback(async () => {
    try { setConnectors((await api.connectors()).filter(item => item.instance_id === instanceID)) } catch { /* liste alınamazsa eskisi kalır */ }
  }, [api, instanceID])
  useEffect(() => {
    void load()
    return api.subscribe(event => { if (event === 'connectors_changed' || event === 'marketplace' || event === 'reconnect' || event === undefined) void load() })
  }, [api, load])
  if (connectors.length === 0) return null
  return <>{connectors.map(connector => <ConnectorPanel key={connector.alias} api={api} connector={connector} focusApproval={focusApproval} reload={load} />)}</>
}

function ConnectorPanel({ api, connector, focusApproval, reload }: { api: AgentShellApi; connector: Connector; focusApproval?: string; reload: () => Promise<void> }) {
  const [enabling, setEnabling] = useState(false)
  const [enableError, setEnableError] = useState('')
  const enable = async () => {
    setEnabling(true)
    setEnableError('')
    try { await api.connectorEnable(connector.alias); await reload() } catch (e) { setEnableError(errorText(e, 'Etkinleştirilemedi')) } finally { setEnabling(false) }
  }
  const ready = connector.status === 'ready'
  return <div className="flex flex-col gap-4" data-testid={`connector-${connector.alias}`} data-status={connector.status}>
    <section className={cn(card, 'flex flex-wrap items-center gap-3 p-4')} data-testid="connector-header">
      <div className="flex min-w-0 flex-[1_1_300px] flex-col gap-1">
        <h3 className="m-0 text-[14px] font-bold">MCP bağlayıcısı</h3>
        <span className="font-mono text-[12px] text-muted"><span data-testid="connector-package">{connector.package ?? connector.capability_id}</span> · <span data-testid="connector-alias">{connector.alias}</span> · <span data-testid="connector-transport">{connector.transport}</span></span>
        <span className="flex flex-wrap items-center gap-2">
          <span className={cn('inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-bold', connectorStatusTone(connector.status))} data-testid="connector-status">{connectorStatusLabel[connector.status] ?? connector.status}</span>
          {!ready && connector.reason && <span className="text-[13px] text-secondary" data-testid="connector-reason">{connector.reason}</span>}
        </span>
      </div>
      {connector.status === 'disabled' && <button type="button" className={cn(button, buttonPrimary)} disabled={enabling} data-testid="connector-enable" onClick={() => void enable()}>{enabling ? 'Etkinleştiriliyor…' : 'Yeniden etkinleştir'}</button>}
      {enableError && <span className="basis-full text-[13px] text-red-text" role="alert" data-testid="connector-enable-error">{enableError}</span>}
    </section>
    <ApprovalsSection api={api} connector={connector} focusApproval={focusApproval} />
    <ToolsSection api={api} connector={connector} />
    <SettingsSection api={api} connector={connector} reload={reload} />
    <CallsSection api={api} connector={connector} />
  </div>
}

function ToolsSection({ api, connector }: { api: AgentShellApi; connector: Connector }) {
  const [query, setQuery] = useState('')
  const [tools, setTools] = useState<ConnectorTool[] | null>(null)
  const [truncated, setTruncated] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    const timer = window.setTimeout(() => {
      api.connectorTools(connector.alias, query).then(result => { if (!cancelled) { setTools(result.tools); setTruncated(result.truncated); setError('') } }).catch(e => { if (!cancelled) setError(errorText(e, 'Araçlar alınamadı')) })
    }, query ? 250 : 0)
    return () => { cancelled = true; window.clearTimeout(timer) }
  }, [api, connector.alias, connector.status, connector.tool_count, query])
  // Hazırken reason, araç listesinin kayıt notudur (atlanan ya da kısaltılan araçlar).
  const note = connector.status === 'ready' ? connector.reason : ''
  return <section className={cn(card, 'flex flex-col gap-3 p-4')} data-testid="connector-tools">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h3 className="m-0 text-[14px] font-bold">Araçlar · {connector.tool_count}</h3>
      <input type="search" className={cn(field, fieldSmall, 'w-full min-[560px]:w-64')} placeholder="Araç ara" aria-label="Araç ara" data-testid="connector-tools-search" value={query} onChange={event => setQuery(event.target.value)} />
    </div>
    {note && <div className="rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text" data-testid="connector-note">{note}</div>}
    {error && <span className="text-[13px] text-red-text" role="alert">{error}</span>}
    {tools === null && !error && <span className="text-[13px] text-muted">Yükleniyor…</span>}
    {tools !== null && tools.length === 0 && <span className="text-[13px] text-muted" data-testid="connector-tools-empty">{query ? 'Aramaya uyan araç yok.' : 'Önbellekte araç yok.'}</span>}
    {tools !== null && tools.length > 0 && <ul className="m-0 flex list-none flex-col gap-1.5 p-0">{tools.map(tool => <li key={tool.name} className="flex flex-col gap-1 rounded-lg bg-inset px-3 py-2 text-[13px]" data-testid={`tool-${tool.name}`} data-writes={tool.writes ? 'true' : 'false'}>
      <span className="flex flex-wrap items-center gap-2">
        <code className="font-mono font-bold text-strong">{tool.name}</code>
        {tool.writes && <span className="rounded-full border border-amber-border bg-amber-soft px-2 py-0.5 text-[11px] font-bold text-amber-text" data-testid={`tool-writes-${tool.name}`}>Yazar</span>}
        <span className={chip}>{exposureLabel[tool.exposure] ?? tool.exposure}</span>
      </span>
      {tool.description && <span className="text-secondary">{tool.description}</span>}
    </li>)}</ul>}
    {truncated && <span className="text-[12px] text-muted" data-testid="connector-tools-truncated">İlk 200 araç gösteriliyor; listeyi daraltmak için ara.</span>}
  </section>
}

function SettingsSection({ api, connector, reload }: { api: AgentShellApi; connector: Connector; reload: () => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const toggle = async (next: boolean) => {
    setBusy(true)
    setError('')
    try { await api.connectorSettings(connector.alias, { write_approval: next }); await reload() } catch (e) { setError(errorText(e, 'Ayar kaydedilemedi')) } finally { setBusy(false) }
  }
  return <section className={cn(card, 'flex flex-col gap-3 p-4')} data-testid="connector-settings">
    <h3 className="m-0 text-[14px] font-bold">Ayarlar</h3>
    <div className="flex flex-wrap items-center gap-2 text-[13px]"><span className="w-28 shrink-0 font-semibold text-strong">Gösterim</span><span className={chip} data-testid="connector-exposure">{exposureLabel[connector.exposure] ?? connector.exposure}</span><span className="text-muted">Pakette tanımlıdır, panelden değişmez.</span></div>
    {connector.has_writes
      ? <label className="flex cursor-pointer items-start gap-2 text-[13px] text-secondary"><input type="checkbox" className="mt-0.5 size-4 cursor-pointer accent-accent" data-testid="connector-write-approval" checked={connector.write_approval} disabled={busy} onChange={event => void toggle(event.target.checked)} /><span><strong className="text-strong">Yazan araçlar onay ister</strong><br />Açıkken yazan bir araç çağrıldığında çağrı, sen panelde onaylayana kadar bekler (en çok 120 sn).</span></label>
      : <span className="text-[13px] text-muted" data-testid="connector-no-writes">Bu bağlayıcıda yazan araç tanımlı değil; onay ayarı yok.</span>}
    {!connector.write_approval && connector.has_writes && <span className="text-[12px] text-amber-text" data-testid="connector-write-approval-off">Onay kapalı: yazan araçlar sormadan çalışır.</span>}
    {error && <span className="text-[13px] text-red-text" role="alert" data-testid="connector-settings-error">{error}</span>}
  </section>
}

function CallsSection({ api, connector }: { api: AgentShellApi; connector: Connector }) {
  const alias = connector.alias
  const [calls, setCalls] = useState<ConnectorCall[] | null>(null)
  const [next, setNext] = useState(0)
  const [loadingMore, setLoadingMore] = useState(false)
  const [error, setError] = useState('')
  const inFlight = useRef(false)
  const again = useRef(false)
  const olderLoaded = useRef(false)
  const refresh = useCallback(async () => {
    if (inFlight.current) { again.current = true; return }
    inFlight.current = true
    try {
      const page = await api.connectorCalls(alias, undefined, CALLS_PAGE)
      setCalls(current => (current === null ? page.calls : mergeCalls(current, page.calls)))
      // Daha eski sayfalar açıldıysa imleç onlarındır; yalnız ilk sayfa yüklüyse ilk sayfanınkidir.
      if (!olderLoaded.current) setNext(page.next_before)
      setError('')
    } catch (e) { setError(errorText(e, 'Çağrı kaydı alınamadı')) } finally {
      inFlight.current = false
      if (again.current) { again.current = false; void refresh() }
    }
  }, [api, alias])
  useEffect(() => {
    void refresh()
    // Olaylar ~300 ms toplanır (art arda çağrılar tek okuma); okuma yine tek uçuşlu.
    const soon = createDebounced(() => void refresh(), EVENT_DEBOUNCE_MS)
    const off = api.subscribe(event => { if (event === 'connector_call' || event === 'connector_approval' || event === 'reconnect' || event === undefined) soon.call() })
    return () => { soon.cancel(); off() }
  }, [api, refresh])
  const loadMore = async () => {
    setLoadingMore(true)
    try {
      const page = await api.connectorCalls(alias, next, CALLS_PAGE)
      olderLoaded.current = true
      setCalls(current => mergeCalls(current ?? [], page.calls))
      setNext(page.next_before)
    } catch (e) { setError(errorText(e, 'Çağrı kaydı alınamadı')) } finally { setLoadingMore(false) }
  }
  return <section className={cn(card, 'flex flex-col gap-3 p-4')} data-testid="connector-calls">
    <h3 className="m-0 text-[14px] font-bold">Çağrılar</h3>
    <p className="m-0 text-[12px] text-muted">Yalnız gizlenmiş argüman özeti saklanır; sonuç içeriği kaydedilmez ve gösterilmez.</p>
    {error && <span className="text-[13px] text-red-text" role="alert" data-testid="connector-calls-error">{error}</span>}
    {calls === null && !error && <span className="text-[13px] text-muted">Yükleniyor…</span>}
    {calls !== null && calls.length === 0 && <span className="text-[13px] text-muted" data-testid="connector-calls-empty">Henüz çağrı yok.</span>}
    {calls !== null && calls.length > 0 && <div className={tableWrap}><table data-testid="connector-calls-table"><thead><tr><th>Zaman</th><th>Çağıran</th><th>Araç</th><th>Durum</th><th>Süre</th><th>Argüman özeti</th></tr></thead><tbody>
      {calls.map(call => <CallRow key={call.id} call={call} />)}
    </tbody></table></div>}
    {next > 0 && <div><button type="button" className={cn(button, buttonSmall)} disabled={loadingMore} data-testid="connector-calls-more" onClick={() => void loadMore()}>{loadingMore ? 'Yükleniyor…' : 'Daha eski çağrılar'}</button></div>}
  </section>
}

function CallRow({ call }: { call: ConnectorCall }) {
  const summary = useMemo(() => parseCallSummary(call.args), [call.args])
  return <tr data-testid={`call-row-${call.id}`} data-status={call.status}>
    <td className="whitespace-nowrap" title={timeLabel(call.at)}>{callTime(call.at)}</td>
    <td className="whitespace-nowrap">{requesterLabel(call.caller)}</td>
    <td className="font-mono">{call.tool}</td>
    <td><span className={cn('inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-bold whitespace-nowrap', callTone(call))}>{callStatusText(call)}</span></td>
    <td className="whitespace-nowrap">{call.duration_ms} ms</td>
    <td className="min-w-[240px]">
      <span className="flex flex-col items-start gap-1">
        <code className="line-clamp-2 max-w-[300px] font-mono text-[12px] break-all text-secondary" title={summary.text} data-testid={`call-summary-${call.id}`}>{summary.text || 'argümansız'}</code>
        <span className="flex flex-wrap items-center gap-1.5">
          {summary.hidden > 0 && <span className={chip} data-testid={`call-hidden-${call.id}`}>{summary.hidden} alan gizli</span>}
          {summary.truncatedStrings > 0 && <span className={chip} data-testid={`call-truncated-${call.id}`}>{summary.truncatedStrings} metin kısaltıldı</span>}
          {summary.clipped && <span className={chip} data-testid={`call-clipped-${call.id}`}>Özet kısaltıldı</span>}
        </span>
      </span>
    </td>
  </tr>
}

// ApprovalsSection bağlayıcının bekleyen yazma onaylarını kart olarak gösterir. Sunucu süresi dolan ya da çağıranı ayrılan onayı listeden düşürür; kullanıcı görmeden kaybolmasın diye
// böyle bir kart, kapatılana kadar "Süre doldu" ya da "Artık beklemiyor (çağıran ayrıldı)" notuyla kalır.
type Ghost = 'expired' | 'cancelled'

function ApprovalsSection({ api, connector, focusApproval }: { api: AgentShellApi; connector: Connector; focusApproval?: string }) {
  const alias = connector.alias
  const [pending, setPending] = useState<ConnectorApproval[]>([])
  const [ghosts, setGhosts] = useState<{ approval: ConnectorApproval; kind: Ghost }[]>([])
  const [notice, setNotice] = useState('')
  const known = useRef<ConnectorApproval[]>([])
  const decided = useRef(new Set<string>())
  const refresh = useCallback(async () => {
    try {
      const list = (await api.connectorApprovals()).filter(item => item.alias === alias && item.status === 'pending')
      const ids = new Set(list.map(item => item.id))
      // Listeden düşen ve bizim karara bağlamadığımız onay: süresi dolduysa "süre doldu", değilse çağıran ayrıldı (ya da başka yerden karara bağlandı).
      const gone = known.current.filter(item => !ids.has(item.id) && !decided.current.has(item.id))
      known.current = list
      setPending(list)
      if (gone.length) setGhosts(current => [...current, ...gone.filter(item => !current.some(old => old.approval.id === item.id)).map(item => ({ approval: item, kind: (secondsLeft(item.expires_at, Date.now()) === 0 ? 'expired' : 'cancelled') as Ghost }))])
    } catch { /* liste alınamazsa eskisi kalır */ }
  }, [api, alias])
  useEffect(() => {
    void refresh()
    const timer = window.setInterval(() => void refresh(), REFRESH_MS)
    const soon = createDebounced(() => void refresh(), EVENT_DEBOUNCE_MS)
    const off = api.subscribe(event => { if (event === 'connector_approval' || event === 'reconnect' || event === undefined) soon.call() })
    return () => { window.clearInterval(timer); soon.cancel(); off() }
  }, [api, refresh])
  const done = (approval: ConnectorApproval, verdict: 'approved' | 'denied') => {
    decided.current.add(approval.id)
    setNotice(verdict === 'approved' ? `Onaylandı: ${approval.tool}` : `Reddedildi: ${approval.tool}`)
    void refresh()
  }
  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 6000)
    return () => window.clearTimeout(timer)
  }, [notice])
  if (pending.length === 0 && ghosts.length === 0) return notice ? <span className="text-[13px] text-green-strong" role="status" data-testid="connector-approvals-notice">{notice}</span> : null
  return <section className={cn(card, 'flex flex-col gap-3 border-amber-border p-4')} data-testid="connector-approvals" aria-label="Onay bekleyen çağrılar">
    <h3 className="m-0 flex items-center gap-2 text-[14px] font-bold"><ShieldAlert className="size-4 text-amber-text" />Onay bekleyen çağrılar · {pending.length}</h3>
    {notice && <span className="text-[13px] text-green-strong" role="status" data-testid="connector-approvals-notice">{notice}</span>}
    {pending.map(approval => <ApprovalCard key={approval.id} api={api} approval={approval} focused={focusApproval === approval.id} onDecided={done} onGone={() => void refresh()} />)}
    {ghosts.map(({ approval, kind }) => <ApprovalCard key={approval.id} api={api} approval={approval} ghost={kind} onDismiss={() => setGhosts(current => current.filter(item => item.approval.id !== approval.id))} />)}
  </section>
}

// ApprovalCard tek bir bekleyen onaydır: bağlayıcı, araç, çağıran, kalan süre ve TAM argümanlar (yalnız panele açık uçtan). Onayla, bu uçtan gelen args_digest'i AYNEN geri yollar; tarayıcı özet hesaplamaz.
// Tam argümanlar yüklenmeden Onayla açılmaz: kullanıcı görmediği şeyi onaylayamaz.
export function ApprovalCard({ api, approval, focused, ghost, onDecided, onGone, onDismiss }: { api: AgentShellApi; approval: ConnectorApproval; focused?: boolean; ghost?: Ghost; onDecided?: (approval: ConnectorApproval, verdict: 'approved' | 'denied') => void; onGone?: () => void; onDismiss?: () => void }) {
  const now = useNow()
  const left = secondsLeft(approval.expires_at, now)
  const expiredOnly = ghost !== undefined
  const lapsed = ghost === 'expired' || (ghost === undefined && left === 0)
  const cancelled = ghost === 'cancelled'
  const [full, setFull] = useState<unknown>(undefined)
  const [digest, setDigest] = useState('')
  const [loadError, setLoadError] = useState('')
  const [busy, setBusy] = useState<'approve' | 'deny' | ''>('')
  const [error, setError] = useState('')
  // 409'dan sonra Onayla 2 sn kapalı kalır: kullanıcı güncel argümanları okumadan körlemesine tıklamasın.
  const [locked, setLocked] = useState(false)
  const lockTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(lockTimer.current), [])
  const cardRef = useRef<HTMLDivElement>(null)
  const loadFull = useCallback(async () => {
    try {
      const view = await api.connectorApproval(approval.id)
      setFull(view.full_args)
      setDigest(view.approval.args_digest)
      setLoadError('')
    } catch (e) {
      const status = (e as { status?: number } | undefined)?.status
      setLoadError(status === 404 ? 'Bu onay artık beklemiyor: süresi doldu ya da başka yerden karara bağlandı.' : errorText(e, 'Tam argümanlar alınamadı'))
    }
  }, [api, approval.id])
  useEffect(() => { if (!expiredOnly) void loadFull() }, [expiredOnly, loadFull])
  // Süre dolunca sunucudaki listeyi hemen yokla (15 sn'lik yenilemeyi beklemeden).
  const timedOut = left === 0
  useEffect(() => { if (timedOut && !expiredOnly) onGone?.() }, [timedOut, expiredOnly]) // onGone her çizimde yeni olabilir; yalnız geçişte çalışmalı
  useEffect(() => { if (focused) cardRef.current?.scrollIntoView?.({ block: 'center' }) }, [focused])
  const decide = async (verdict: 'approve' | 'deny') => {
    setBusy(verdict)
    setError('')
    try {
      if (verdict === 'approve') await api.connectorApprove(approval.id, digest)
      else await api.connectorDeny(approval.id)
      onDecided?.(approval, verdict === 'approve' ? 'approved' : 'denied')
    } catch (e) {
      const status = (e as { status?: number } | undefined)?.status
      if (status === 409) {
        setError('Argümanlar değişti, yeniden incele. Onay gösterilen argümanlara bağlıdır ve eşleşmedi; güncel argümanlar yüklendi.')
        setLocked(true)
        window.clearTimeout(lockTimer.current)
        lockTimer.current = window.setTimeout(() => setLocked(false), APPROVE_LOCK_MS)
        void loadFull()
      } else if (status === 404) {
        setError('Bu onay artık beklemiyor: süresi doldu ya da başka yerden karara bağlandı.')
        onGone?.()
      } else setError(errorText(e, 'İşlem tamamlanamadı'))
    } finally { setBusy('') }
  }
  const text = full === undefined ? '' : JSON.stringify(full, null, 2)
  return <div ref={cardRef} className={cn('flex flex-col gap-3 rounded-xl border bg-amber-soft p-4', focused ? 'border-amber ring-2 ring-amber-border' : 'border-amber-border')} data-testid={`approval-${approval.id}`} data-state={cancelled ? 'cancelled' : lapsed ? 'expired' : 'pending'}>
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[13px]">
      <strong className="font-mono text-strong" data-testid={`approval-tool-${approval.id}`}>{approval.tool}</strong>
      <span className="text-secondary">Bağlayıcı: <code className="font-mono">{approval.alias}</code></span>
      <span className="text-secondary">Çağıran: {requesterLabel(approval.caller)}</span>
      <span className="text-secondary">{timeLabel(approval.created_at)}</span>
      <span className={cn('ml-auto rounded-full border px-2 py-0.5 text-[11px] font-bold', cancelled ? 'border-line bg-chip text-secondary' : lapsed ? 'border-red-border bg-red-soft text-red-text' : 'border-amber-border bg-surface text-amber-text')} data-testid={`approval-countdown-${approval.id}`}>{cancelled ? 'Artık beklemiyor' : lapsed ? 'Süre doldu' : `Kalan süre ${countdownLabel(left)}`}</span>
    </div>
    {cancelled
      ? <p className="m-0 text-[13px] text-secondary" role="status" data-testid={`approval-cancelled-${approval.id}`}>Artık beklemiyor (çağıran ayrıldı): çağıran bağlantıyı kapattı ya da onay başka yerden karara bağlandı; bu kartla işlem yapılamaz.</p>
      : lapsed
      ? <p className="m-0 text-[13px] text-red-text" role="status" data-testid={`approval-expired-${approval.id}`}>Süre doldu: çağrı onaylanmadan zaman aşımıyla reddedildi, araç çalışmadı.</p>
      : <>
        <div className="flex flex-col gap-1"><span className="text-[12px] font-bold text-muted">Tam argümanlar</span>
          {loadError ? <span className="text-[13px] text-red-text" role="alert" data-testid={`approval-load-error-${approval.id}`}>{loadError}</span>
            : full === undefined ? <span className="text-[13px] text-muted">Yükleniyor…</span>
              : <pre className="m-0 max-h-64 overflow-auto rounded-lg border border-line bg-surface p-3 font-mono text-[12px] leading-5 whitespace-pre-wrap break-words text-strong" data-testid={`approval-args-${approval.id}`}>{text}</pre>}
        </div>
      </>}
    {error && <span className="text-[13px] text-red-text" role="alert" data-testid={`approval-error-${approval.id}`}>{error}</span>}
    <div className="flex flex-wrap justify-end gap-2">
      {expiredOnly
        ? <button type="button" className={cn(button, buttonSmall)} data-testid={`approval-dismiss-${approval.id}`} onClick={onDismiss}>Kapat</button>
        : <>
          <button type="button" className={cn(button, buttonSmall, buttonDanger)} disabled={lapsed || busy !== ''} data-testid={`approval-deny-${approval.id}`} onClick={() => void decide('deny')}><X />Reddet</button>
          <button type="button" className={cn(button, buttonSmall, buttonPrimary)} disabled={lapsed || locked || busy !== '' || !digest || full === undefined} data-testid={`approval-approve-${approval.id}`} onClick={() => void decide('approve')}><Check />Onayla</button>
        </>}
    </div>
  </div>
}

