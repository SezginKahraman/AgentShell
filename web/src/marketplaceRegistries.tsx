import { GitBranch, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { ErrorBox, SourceBadge } from './marketplaceDiscover'
import type { ShownError } from './marketplaceKit'
import { ExternalSources } from './marketplaceExternal'
import { LocalFolders } from './marketplaceLocal'
import type { MarketplaceExternalSource, MarketplaceRegistry, MarketplaceSource } from './types'
import { button, buttonDanger, buttonPrimary, buttonSmall, card, cn, field, modalCopy, modalFoot, modalScrim, modalShell, modalTitle } from './ui'

// Ekip kayıt defterleri (git) bölümü: ekle, yenile, kaldır ve kendiliğinden onay ayarı. Hepsi yalnız panelden yapılır; ajanların bu işler için aracı yoktur. Kimlik doğrulama kullanıcının kendi
// git kimlik bilgileridir (SSH ajanı, credential helper); AgentShell bir şey saklamaz, bu yüzden formda token alanı yoktur.

const statusLabel: Record<string, string> = { pending: 'Bekliyor', ok: 'Güncel', error: 'Hata' }
const statusTone: Record<string, string> = {
  pending: 'border-line bg-chip text-secondary',
  ok: 'border-green-border bg-green-soft text-green-strong',
  error: 'border-red-border bg-red-soft text-red-text',
}

// shownError sunucu iletisini olduğu gibi gösterir (pazar yeri hata kalıbı olan 409 "paket değişti" burada geçerli değildir).
const shownError = (error: unknown): ShownError => ({ message: error instanceof Error && error.message ? error.message : 'İşlem tamamlanamadı', details: [], changed: false })

const timeLabel = (iso?: string) => {
  if (!iso) return 'hiç'
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' })
}

function RemoveDialog({ registry, busy, error, onCancel, onConfirm }: { registry: MarketplaceRegistry; busy: boolean; error: ShownError | null; onCancel: () => void; onConfirm: () => void }) {
  return <>
    <button type="button" className={cn(modalScrim, 'modal-scrim')} aria-label="Kapat" onClick={onCancel} />
    <div className={modalShell} role="dialog" aria-modal="true" aria-labelledby="registry-remove-title" data-testid="registry-remove-dialog">
      <h2 id="registry-remove-title" className={modalTitle}>Kayıt defterini kaldır</h2>
      <p className={modalCopy}><strong>{registry.name || registry.url}</strong> kaldırılacak ve önbelleği silinecek. Bu kayıt defterinden kurulmuş paketler kaldırılmaz: kendi klasörlerindeki kopyayla çalışmaya devam eder ve "kaynak kaldırıldı" olarak görünür.</p>
      {error && <div className="mt-3"><ErrorBox error={error} testId="registry-remove-error" /></div>}
      <div className={modalFoot}><button type="button" className={button} onClick={onCancel}>Vazgeç</button><button type="button" className={cn(button, buttonDanger)} disabled={busy} data-testid="registry-remove-confirm" onClick={onConfirm}>{busy ? 'Kaldırılıyor…' : 'Kaldır'}</button></div>
    </div>
  </>
}

function RegistryCard({ api, registry, reload }: { api: AgentShellApi; registry: MarketplaceRegistry; reload: () => Promise<void> }) {
  const [busy, setBusy] = useState<'' | 'refresh' | 'remove' | 'auto'>('')
  const [error, setError] = useState<ShownError | null>(null)
  const [confirming, setConfirming] = useState(false)
  const run = async (kind: 'refresh' | 'remove' | 'auto', action: () => Promise<unknown>) => {
    setBusy(kind)
    setError(null)
    try { await action(); setConfirming(false); await reload() } catch (e) { setError(shownError(e)) } finally { setBusy('') }
  }
  return <div className={cn(card, 'flex flex-col gap-3 p-4')} data-testid={`registry-${registry.id}`} data-status={registry.status}>
    <div className="flex flex-wrap items-center gap-2">
      <GitBranch className="size-4 text-secondary" />
      <strong className="text-[15px]" data-testid={`registry-name-${registry.id}`}>{registry.name ? `Ekip: ${registry.name}` : 'Ad ilk başarılı çekmeden sonra belli olur'}</strong>
      <span className={cn('inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-bold', statusTone[registry.status])} data-testid={`registry-status-${registry.id}`}>{statusLabel[registry.status] ?? registry.status}</span>
      <span className="text-[13px] text-muted" data-testid={`registry-count-${registry.id}`}>{registry.package_count} paket</span>
    </div>
    <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-[13px]">
      <dt className="text-muted">Adres</dt><dd className="m-0 font-mono break-all text-secondary" data-testid={`registry-url-${registry.id}`}>{registry.url}</dd>
      <dt className="text-muted">Ref</dt><dd className="m-0 font-mono text-secondary">{registry.ref || 'uzak HEAD'}</dd>
      <dt className="text-muted">Kimlik</dt><dd className="m-0 text-secondary">Sistem: kendi git kimlik bilgilerin (SSH ajanı, credential helper)</dd>
      <dt className="text-muted">Son çekme</dt><dd className="m-0 text-secondary" data-testid={`registry-fetched-${registry.id}`}>{timeLabel(registry.last_fetch_at)}</dd>
    </dl>
    {registry.error && <div role="alert" className="rounded-lg border border-red-border bg-red-soft px-3 py-2 text-[13px] break-words text-red-text" data-testid={`registry-error-${registry.id}`}>{registry.error}{registry.name && <span className="mt-1 block text-[12px]">Son iyi önbellek kullanılıyor.</span>}</div>}
    <label className="flex cursor-pointer items-start gap-2 text-[13px] text-secondary">
      <input type="checkbox" className="mt-0.5 size-4 cursor-pointer accent-accent" data-testid={`registry-auto-${registry.id}`} checked={registry.auto_approve} disabled={busy !== '' || !registry.name} onChange={event => void run('auto', () => api.marketplaceRegistryAutoApprove(registry.id, event.target.checked))} />
      <span><strong className="text-strong">Uygun kurulumları kendiliğinden onayla</strong><br />Yalnız yerel süreç başlatmayan ve imaj çekmeyen (katalog, uzak MCP) paketler, ajan parametre vermediyse ve gizli değer gerekmiyorsa onay beklemeden kurulur. Karar kaydına <code className="font-mono">auto:{registry.id}</code> (kayıt defteri kimliği) yazılır. Varsayılan kapalı.</span>
    </label>
    {error && <ErrorBox error={error} testId={`registry-action-error-${registry.id}`} />}
    <div className="flex flex-wrap justify-end gap-2">
      <button type="button" className={cn(button, buttonSmall)} disabled={busy !== ''} data-testid={`registry-refresh-${registry.id}`} onClick={() => void run('refresh', () => api.marketplaceRegistryRefresh(registry.id))}><RefreshCw className={busy === 'refresh' ? 'animate-spin' : ''} />{busy === 'refresh' ? 'Çekiliyor…' : 'Yenile'}</button>
      <button type="button" className={cn(button, buttonSmall, buttonDanger)} disabled={busy !== ''} data-testid={`registry-remove-${registry.id}`} onClick={() => { setError(null); setConfirming(true) }}>Kaldır</button>
    </div>
    {confirming && <RemoveDialog registry={registry} busy={busy === 'remove'} error={error} onCancel={() => setConfirming(false)} onConfirm={() => void run('remove', () => api.marketplaceRegistryRemove(registry.id))} />}
  </div>
}

function AddForm({ api, reload }: { api: AgentShellApi; reload: () => Promise<void> }) {
  const [url, setUrl] = useState('')
  const [ref, setRef] = useState('')
  const [command, setCommand] = useState('')
  const [previewError, setPreviewError] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<ShownError | null>(null)
  // Komut önizlemesi sunucudan gelir (gerçekte çalışacak komut; gizli değer yoktur) ve adres geçersizse nedenini söyler.
  useEffect(() => {
    if (!url.trim()) { setCommand(''); setPreviewError(''); return }
    let cancelled = false
    const timer = window.setTimeout(() => {
      api.marketplaceRegistryPreview({ url, ref }).then(result => { if (!cancelled) { setCommand(result.command); setPreviewError('') } })
        .catch(e => { if (!cancelled) { setCommand(''); setPreviewError(shownError(e).message) } })
    }, 300)
    return () => { cancelled = true; window.clearTimeout(timer) }
  }, [api, url, ref])
  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      await api.marketplaceRegistryAdd({ url, ref, auth: 'system' })
      setUrl('')
      setRef('')
      await reload()
    } catch (e) { setError(shownError(e)) } finally { setBusy(false) }
  }
  return <div className={cn(card, 'flex flex-col gap-3 p-4')} data-testid="registry-form">
    <h3 className="m-0 text-[14px] font-bold">Ekip kayıt defteri ekle</h3>
    <p className="m-0 text-[13px] text-secondary">Kök dizininde <code className="font-mono">index.yaml</code> olan bir git deposu. Yalnız <code className="font-mono">https://</code>, <code className="font-mono">ssh://</code> ve <code className="font-mono">git@ana-makine:yol</code> adresleri kabul edilir; AgentShell depoya hiçbir zaman yazmaz. Git yapılandırmandan yalnız <code className="font-mono">credential.helper</code> aktarılır; <code className="font-mono">http.sslCAInfo</code>, proxy, <code className="font-mono">insteadOf</code> gibi genel ayarlar bu çağrıda geçerli olmaz.</p>
    <label className="flex flex-col gap-1.5 text-[13px] font-semibold text-secondary">Git adresi
      <input className={field} data-testid="registry-url" placeholder="https://git.sirket.example/ekip/kayit-defteri.git" value={url} onChange={event => setUrl(event.target.value)} autoComplete="off" spellCheck={false} />
    </label>
    <div className="grid grid-cols-1 gap-3 min-[640px]:grid-cols-2">
      <label className="flex flex-col gap-1.5 text-[13px] font-semibold text-secondary">Dal ya da etiket (isteğe bağlı)
        <input className={field} data-testid="registry-ref" placeholder="boşsa uzak HEAD" value={ref} onChange={event => setRef(event.target.value)} autoComplete="off" spellCheck={false} />
      </label>
      <label className="flex flex-col gap-1.5 text-[13px] font-semibold text-secondary">Kimlik doğrulama
        <select className={field} data-testid="registry-auth" value="system" disabled onChange={() => undefined}>
          <option value="system">Sistem: kendi git kimlik bilgilerin</option>
        </select>
      </label>
    </div>
    <div className="flex flex-col gap-1.5" data-testid="registry-preview">
      <span className="text-[12px] font-bold text-muted">Çalışacak git komutu</span>
      {previewError
        ? <span className="text-[13px] text-red-text" role="alert" data-testid="registry-preview-error">{previewError}</span>
        : <code className="rounded-lg bg-inset px-3 py-2 font-mono text-[12px] break-all text-secondary" data-testid="registry-command">{command || 'Adres yazınca burada görünür.'}</code>}
    </div>
    {error && <ErrorBox error={error} testId="registry-add-error" />}
    <div className="flex justify-end"><button type="button" className={cn(button, buttonPrimary)} disabled={busy || !url.trim() || previewError !== ''} data-testid="registry-add" onClick={() => void submit()}>{busy ? 'Çekiliyor…' : 'Ekle'}</button></div>
  </div>
}

// Registries Kaynaklar sayfasının ekip kayıt defteri bölümüdür.
export function Registries({ api, registries, reload }: { api: AgentShellApi; registries: MarketplaceRegistry[]; reload: () => Promise<void> }) {
  return <section className="flex flex-col gap-3" data-testid="registries" aria-label="Ekip kayıt defterleri">
    <h2 className="m-0 mt-2 text-[13px] leading-[18px] font-bold text-muted">Ekip kayıt defterleri · {registries.length}</h2>
    {registries.length === 0 && <div className={cn(card, 'p-4 text-[13px] text-muted')} data-testid="registries-empty">Henüz ekip kayıt defteri yok. Takımının paketlerini yayınladığı bir git deposu ekleyebilirsin.</div>}
    {registries.map(registry => <RegistryCard key={registry.id} api={api} registry={registry} reload={reload} />)}
    <AddForm api={api} reload={reload} />
  </section>
}


// Sources Kaynaklar sayfasıdır: yerleşik, yerel ve ekip kaynakları, uyarılar ve ekip kayıt defterlerinin yönetimi.
export function Sources({ api }: { api: AgentShellApi }) {
  const [sources, setSources] = useState<MarketplaceSource[] | null>(null)
  const [registries, setRegistries] = useState<MarketplaceRegistry[]>([])
  const [external, setExternal] = useState<MarketplaceExternalSource[]>([])
  const [warnings, setWarnings] = useState<string[]>([])
  const [error, setError] = useState('')
  const load = useCallback(async () => {
    try {
      // Uyarılar yalnız kaynaklar yanıtından gelir (panel için ayrıntılı); arama uyarıları ajanlara açık, sabit metinlidir.
      const result = await api.marketplaceSources()
      setSources(result.sources)
      setRegistries(result.registries)
      setExternal(result.external ?? [])
      setWarnings([...new Set(result.warnings)])
    } catch (e) { setError(e instanceof Error ? e.message : 'Kaynaklar alınamadı') }
  }, [api])
  useEffect(() => { void load() }, [load])
  return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4 pb-6" data-testid="marketplace-sources">
    {error && <ErrorBox error={{ message: error, details: [] }} />}
    {warnings.map(warning => <div key={warning} className="rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text" data-testid="source-warning">{warning}</div>)}
    {(sources ?? []).map(source => <div key={source.id} className={cn(card, 'flex flex-col gap-2 p-4')} data-testid={`source-${source.id}`}>
      <div className="flex flex-wrap items-center gap-2"><strong className="text-[15px]">{source.label}</strong><SourceBadge item={{ source_label: source.label, verified: source.verified }} /><span className="text-[13px] text-muted">{source.package_count} paket</span></div>
      <span className="text-[13px] text-secondary">{source.description}</span>
      {source.roots.some(root => !(source.added_roots ?? []).includes(root)) && <ul className="m-0 flex list-none flex-col gap-1 p-0" data-testid={`source-roots-${source.id}`}>{source.roots.filter(root => !(source.added_roots ?? []).includes(root)).map(root => <li key={root} className="font-mono text-[12px] break-all text-muted">{root}</li>)}</ul>}
      {source.id === 'local' && <LocalFolders api={api} added={source.added_roots ?? []} reload={load} />}
    </div>)}
    {sources === null && !error && <div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div>}
    {sources !== null && <Registries api={api} registries={registries} reload={load} />}
    {sources !== null && <ExternalSources api={api} external={external} reload={load} />}
  </section>
}
