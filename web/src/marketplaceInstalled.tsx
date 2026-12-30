import { Copy, Eye, EyeOff, Package } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { PendingAuthoringStrip } from './marketplaceAuthoring'
import { ConnectorSections } from './marketplaceConnectors'
import { ErrorBox } from './marketplaceDiscover'
import { ParamFields, useInstancePolling } from './marketplaceInstall'
import { buildApproveBody, describeError, initialForm, instanceStatusLabel, isExternalSource, missingRequired, outputValue, shortDigest, statusTone, updateLabel, updatePath } from './marketplaceKit'
import type { ParamForm, ShownError } from './marketplaceKit'
import type { MarketplaceDetail, MarketplaceInstance, MarketplaceObject } from './types'
import { button, buttonDanger, buttonPrimary, buttonSmall, card, chip, cn, field, iconButtonGhost, modalCopy, modalFoot, modalScrim, modalShell, modalTitle, tableWrap } from './ui'

const timeLabel = (iso: string) => {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' })
}

export function StatusPill({ status }: { status: MarketplaceInstance['status'] }) {
  return <span className={cn('inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-bold', statusTone[status])} data-testid="instance-status" data-status={status}>{instanceStatusLabel[status]}</span>
}

export function Installed({ api, go }: { api: AgentShellApi; go: (rest: string) => void }) {
  const [instances, setInstances] = useState<MarketplaceInstance[] | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    let timer: number | undefined
    const load = async () => {
      try {
        const next = await api.marketplaceInstances()
        if (cancelled) return
        setInstances(next)
        if (next.some(item => item.status === 'installing')) timer = window.setTimeout(load, 1500)
      } catch (e) { if (!cancelled) setError(e instanceof Error ? e.message : 'Kurulu paketler alınamadı') }
    }
    void load()
    return () => { cancelled = true; window.clearTimeout(timer) }
  }, [api])
  return <section className="mx-auto flex w-full max-w-[1120px] flex-col gap-4 pb-6" data-testid="marketplace-installed">
    <PendingAuthoringStrip api={api} go={go} />
    {error && <ErrorBox error={{ message: error, details: [] }} />}
    {instances === null && !error && <div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div>}
    {instances !== null && instances.length === 0 && <div className={cn(card, 'flex min-h-40 flex-col items-center justify-center gap-1.5 text-faint [&_svg]:size-5')} data-testid="installed-empty"><Package /><strong className="text-[13px] text-ink">Kurulu paket yok</strong><button type="button" className={cn(button, buttonSmall)} onClick={() => go('')}>Keşfet</button></div>}
    {instances !== null && instances.length > 0 && <div className={cn(card, 'overflow-hidden')}><div className={tableWrap}><table data-testid="installed-table"><thead><tr><th>Paket</th><th>Kimlik</th><th>Durum</th><th>Neden</th><th>Oluşturulma</th></tr></thead><tbody>
      {instances.map(item => <tr key={item.id} className="cursor-pointer" data-testid={`installed-row-${item.id}`} onClick={() => go(`installed/${encodeURIComponent(item.id)}`)}>
        <td><strong>{item.name}</strong> <span className="text-muted">v{item.version}</span>{item.source_removed && <span className={cn(chip, 'ml-2')} data-testid={`source-removed-${item.id}`}>kaynak kaldırıldı</span>}{item.update_available && <span className="ml-2 inline-flex items-center rounded-full border border-blue-border bg-blue-soft px-2 py-0.5 text-[11px] font-bold text-blue-text" data-testid={`update-badge-${item.id}`} title={updateLabel(item.version, item.update_available)}>Güncelleme var</span>}{item.source_gone && !item.source_removed && <span className={cn(chip, 'ml-2')} data-testid={`source-gone-${item.id}`}>Kaynakta artık yok</span>}</td>
        <td className="font-mono">{item.short_id}</td>
        <td><StatusPill status={item.status} /></td>
        <td className="max-w-[320px] truncate">{item.status_reason || 'yok'}</td>
        <td>{timeLabel(item.created_at)}</td>
      </tr>)}
    </tbody></table></div></div>}
  </section>
}

type ObjectTarget = (object: MarketplaceObject) => void

const kindLabel: Record<string, string> = { launcher: 'Kayıtlı komut', stack: 'Yığın', collection: 'Koleksiyon', command: 'Komut' }

function UninstallDialog({ instance, busy, error, onCancel, onConfirm }: { instance: MarketplaceInstance; busy: boolean; error: ShownError | null; onCancel: () => void; onConfirm: (removeVolumes: boolean) => void }) {
  const [removeVolumes, setRemoveVolumes] = useState(false)
  return <>
    <button type="button" className={cn(modalScrim, 'modal-scrim')} aria-label="Kapat" onClick={onCancel} />
    <div className={modalShell} role="dialog" aria-modal="true" aria-labelledby="uninstall-title" data-testid="uninstall-dialog">
      <h2 id="uninstall-title" className={modalTitle}>Paketi kaldır</h2>
      <p className={modalCopy}><strong>{instance.name}</strong> ({instance.short_id}) kaldırılacak: oluşturduğu kayıtlı komutlar ve yığınlar silinir, konteynerler durdurulur.</p>
      <label className="mt-4 flex cursor-pointer items-start gap-2 text-[13px] text-secondary"><input type="checkbox" className="mt-0.5 size-4 cursor-pointer accent-accent" data-testid="uninstall-volumes" checked={removeVolumes} onChange={event => setRemoveVolumes(event.target.checked)} /><span><strong className="text-strong">Verileri de sil</strong><br />Kapalıysa veri birimleri diskte kalır ve sonuçta listelenir.</span></label>
      <p className="mt-2 mb-0 text-[12px] text-muted" data-testid="uninstall-dir-note">Örneğin klasörü her durumda silinir. Bir bağlayıcı verisini bu klasöre yazıyorsa (örneğin Notlar bağlayıcısının notes.json dosyası) o veri de gider; saklamak istediğini önce başka yere kopyala.</p>
      {error && <div className="mt-3"><ErrorBox error={error} testId="uninstall-error" /></div>}
      <div className={modalFoot}><button type="button" className={button} onClick={onCancel}>Vazgeç</button><button type="button" className={cn(button, buttonDanger)} disabled={busy} data-testid="uninstall-confirm" onClick={() => onConfirm(removeVolumes)}>{busy ? 'Kaldırılıyor…' : 'Kaldır'}</button></div>
    </div>
  </>
}

// InstanceView bir kurulu örneğin sayfasıdır: durum, (mcp paketinde) bağlayıcı bölümleri, bağlantı çıktıları (gizliler maskeli; "göster" sunucudan açar), oluşturulan nesneler, parametre düzenleme ve kaldırma.
export function InstanceView({ api, id, go, onOpenObject, onOpenLogs, pollMs = 1000, focusApproval }: { api: AgentShellApi; id: string; go: (rest: string) => void; onOpenObject?: ObjectTarget; onOpenLogs?: ObjectTarget; pollMs?: number; focusApproval?: string }) {
  const { instance: polled, error: pollError } = useInstancePolling(api, id, pollMs)
  const [instance, setInstance] = useState<MarketplaceInstance | null>(null)
  const [detail, setDetail] = useState<MarketplaceDetail | null>(null)
  const [objects, setObjects] = useState<MarketplaceObject[]>([])
  const [revealed, setRevealed] = useState<Record<string, string> | null>(null)
  const [copied, setCopied] = useState('')
  const [form, setForm] = useState<ParamForm>({ values: {}, secrets: {}, generate: {} })
  const [formReady, setFormReady] = useState(false)
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState<ShownError | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [uninstallError, setUninstallError] = useState<ShownError | null>(null)
  const [kept, setKept] = useState<string[] | null>(null)
  const [removeWarning, setRemoveWarning] = useState('')
  const [pollAfterSave, setPollAfterSave] = useState(0)
  // "Tarife çevir": hazır bir Docker Hub ham imaj örneğini yerel bir tarife çevirir (yalnız yerel pakete yazar; hiçbir şey kurulmaz).
  const [recipeOpen, setRecipeOpen] = useState(false)
  const [recipeName, setRecipeName] = useState('')
  const [recipeBusy, setRecipeBusy] = useState(false)
  const [recipeError, setRecipeError] = useState('')
  const [recipeResult, setRecipeResult] = useState('')

  useEffect(() => { if (polled) setInstance(polled) }, [polled])
  // Değiştirme sonrası yoklama: kaydedilen örnek "installing"e döner; hazır olana kadar yenile.
  useEffect(() => {
    if (!pollAfterSave) return
    let cancelled = false
    let timer: number | undefined
    const tick = async () => {
      try {
        const next = await api.marketplaceInstance(id)
        if (cancelled) return
        setInstance(next)
        if (next.status === 'installing') timer = window.setTimeout(tick, pollMs)
      } catch { /* sonraki yoklamada yeniden denenir */ }
    }
    timer = window.setTimeout(tick, pollMs)
    return () => { cancelled = true; window.clearTimeout(timer) }
  }, [api, id, pollMs, pollAfterSave])
  useEffect(() => {
    let cancelled = false
    api.marketplaceObjects(id).then(list => { if (!cancelled) setObjects(list) }).catch(() => { /* nesne listesi yoksa boş kalır */ })
    return () => { cancelled = true }
  }, [api, id, instance?.status])
  useEffect(() => {
    if (!instance || detail) return
    let cancelled = false
    // Doğrulanmamış dış kaynaklarda (Docker Hub, MCP Registry) form örneğin KENDİ saklı bildiriminden kurulur: üçüncü tarafa istek atılmaz ve kaynak kapalıyken de çalışır.
    const loaded = isExternalSource(instance.source)
      ? api.marketplaceInstanceManifest(instance.id).then(manifest => ({ title: manifest.title, manifest }) as unknown as MarketplaceDetail)
      : api.marketplaceDescribe(instance.source, instance.name, instance.version)
    loaded.then(result => {
      if (cancelled) return
      setDetail(result)
      if (!formReady) { setForm({ ...initialForm(result.manifest?.parameters, instance.params), generate: {} }); setFormReady(true) }
    }).catch(() => { /* paket artık bulunamayabilir: parametre düzenleme gizlenir */ })
    return () => { cancelled = true }
  }, [api, instance, detail, formReady])

  const fetchOutputs = useCallback(async () => {
    try {
      const list = await api.marketplaceReveal(id)
      return Object.fromEntries(list.map(item => [item.name, item.value])) as Record<string, string>
    } catch (e) { setError(describeError(e)); return null }
  }, [api, id])
  // "Göster": açılan değerler ekranda görünür. Kopyalama bundan ayrıdır: değeri kendi çağrısıyla alır, panoya yazar ve görünümü değiştirmez.
  const reveal = useCallback(async () => {
    const map = await fetchOutputs()
    if (map) setRevealed(map)
  }, [fetchOutputs])
  const copy = useCallback(async (name: string, value: string, secret?: boolean) => {
    let text = value
    if (secret) {
      const map = revealed ?? await fetchOutputs()
      if (!map) return
      text = map[name] ?? value
    }
    try { await navigator.clipboard.writeText(text) } catch { /* pano yoksa sessiz */ }
    setCopied(name)
    window.setTimeout(() => setCopied(current => (current === name ? '' : current)), 1500)
  }, [revealed, fetchOutputs])

  const convertToRecipe = async () => {
    setRecipeBusy(true)
    setRecipeError('')
    setRecipeResult('')
    try {
      const result = await api.marketplaceRecipe(id, recipeName.trim())
      setRecipeResult(`${result.message} (${result.name})`)
      setRecipeOpen(false)
    } catch (e) { setRecipeError(e instanceof Error && e.message ? e.message : 'Tarif yazılamadı') } finally { setRecipeBusy(false) }
  }
  const saveParameters = async () => {
    if (!instance) return
    setSaving(true)
    setError(null)
    setNotice('')
    try {
      const body = buildApproveBody(detail?.manifest?.parameters, form)
      const next = await api.marketplaceSetParameters(instance.id, body)
      setInstance(next)
      setRevealed(null)
      setForm(current => ({ ...current, secrets: Object.fromEntries(Object.keys(current.secrets).map(key => [key, ''])) }))
      setNotice('Parametreler kaydedildi.')
      setPollAfterSave(count => count + 1)
    } catch (e) { setError(describeError(e)) } finally { setSaving(false) }
  }
  const uninstall = async (removeVolumes: boolean) => {
    setRemoving(true)
    setUninstallError(null)
    try {
      const result = await api.marketplaceUninstall(id, removeVolumes)
      setConfirming(false)
      setRemoveWarning(result.warning ?? '')
      setKept(result.kept_volumes ?? [])
    } catch (e) { setUninstallError(describeError(e)) } finally { setRemoving(false) }
  }

  if (kept) return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4" data-testid="instance-removed">
    <div className={cn(card, 'flex flex-col gap-3 p-5')}>
      <h2 className="m-0 text-[20px] font-bold">Paket kaldırıldı</h2>
      {removeWarning && <div role="alert" className="rounded-lg border border-amber-border bg-amber-soft px-3 py-2.5 text-[13px] text-amber-text" data-testid="removed-warning">{removeWarning}</div>}
      {kept.length > 0
        ? <div data-testid="kept-volumes"><p className="m-0 mb-2 text-[13px] text-secondary">Şu veri birimleri diskte bırakıldı:</p><ul className="m-0 list-disc pl-5 font-mono text-[13px]">{kept.map(volume => <li key={volume}>{volume}</li>)}</ul></div>
        : <p className="m-0 text-[13px] text-secondary" data-testid="kept-volumes-none">Veri birimi kalmadı.</p>}
      <div><button type="button" className={cn(button, buttonPrimary)} data-testid="removed-back" onClick={() => go('installed')}>Kurulu paketlere dön</button></div>
    </div>
  </section>
  if (!instance) return <section className="mx-auto w-full max-w-[860px]" data-testid="marketplace-instance">{pollError ? <ErrorBox error={{ message: pollError, details: [] }} /> : <div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div>}<div className="mt-3"><button type="button" className={button} onClick={() => go('installed')}>Kurulu</button></div></section>

  const parameters = detail?.manifest?.parameters ?? []
  const missing = missingRequired(parameters, form, instance.secret_names)
  return <section className="mx-auto flex w-full max-w-[960px] flex-col gap-4 pb-6" data-testid="marketplace-instance" data-status={instance.status}>
    <button type="button" className="w-fit cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" onClick={() => go('installed')}>← Kurulu</button>
    <div className={cn(card, 'flex flex-wrap items-center gap-4 p-5')}>
      <div className="flex min-w-0 flex-[1_1_320px] flex-col gap-1">
        <h2 className="m-0 text-[22px] leading-7 font-bold" data-testid="instance-title">{detail?.title ?? instance.name}</h2>
        <span className="font-mono text-[12px] text-muted">{instance.name} · v{instance.version} · {instance.short_id} · {shortDigest(instance.digest)}</span>
        <span className="flex flex-wrap items-center gap-2"><StatusPill status={instance.status} />{instance.source_removed && <span className={chip} data-testid="instance-source-removed" title="Bu paketin geldiği ekip kayıt defteri kaldırıldı; örnek kendi klasöründeki kopyayla çalışmaya devam eder.">kaynak kaldırıldı</span>}{instance.status_reason && <span className="text-[13px] text-secondary" data-testid="instance-reason">{instance.status_reason}</span>}</span>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {instance.update_available && <button type="button" className={cn(button, buttonPrimary)} data-testid="update-open" title={updateLabel(instance.version, instance.update_available)} disabled={instance.status === 'installing'} onClick={() => go(updatePath(instance.id))}>Güncelle<span className="ml-1 font-normal opacity-80">{updateLabel(instance.version, instance.update_available)}</span></button>}
        {instance.source === 'dockerhub' && instance.status === 'ready' && <button type="button" className={button} data-testid="recipe-open" onClick={() => { setRecipeError(''); setRecipeResult(''); setRecipeOpen(open => !open) }}>Tarife çevir</button>}
        <button type="button" className={cn(button, buttonDanger)} data-testid="uninstall-open" onClick={() => { setUninstallError(null); setConfirming(true) }}>Kaldır</button>
      </div>
    </div>
    {recipeOpen && <section className={cn(card, 'flex flex-col gap-2 p-4')} data-testid="recipe-form">
      <h3 className="m-0 text-[14px] font-bold">Ham imajı tarife çevir</h3>
      <span className="text-[13px] text-secondary">Bu örneğin imaj özetini, portlarını, ortam değişkenlerini ve birimini yerel bir tarife yazar. Gizli görünen anahtarların (parola, token...) değerleri tarife yazılmaz; gizli parametre olur. Hiçbir şey kurulmaz ya da yayınlanmaz.</span>
      <label className="flex flex-col gap-1.5 text-[13px] font-semibold text-secondary">Tarif adı (<code className="font-mono">yayıncı/ad</code>)<input className={field} data-testid="recipe-name" placeholder="acme/redis-dev" value={recipeName} onChange={event => setRecipeName(event.target.value)} autoComplete="off" spellCheck={false} /></label>
      {recipeError && <span className="text-[13px] text-red-text" role="alert" data-testid="recipe-error">{recipeError}</span>}
      <div className="flex justify-end gap-2"><button type="button" className={button} onClick={() => setRecipeOpen(false)}>Vazgeç</button><button type="button" className={cn(button, buttonPrimary)} disabled={recipeBusy || !recipeName.trim()} data-testid="recipe-confirm" onClick={() => void convertToRecipe()}>{recipeBusy ? 'Yazılıyor…' : 'Tarife çevir'}</button></div>
    </section>}
    {recipeResult && <div className="rounded-lg border border-green-border bg-green-soft px-3 py-2 text-[13px] text-green-strong" role="status" data-testid="recipe-result">{recipeResult}</div>}
    {error && <ErrorBox error={error} />}
    {instance.source_gone && !instance.source_removed && <div className="rounded-lg border border-line bg-inset px-3 py-2 text-[13px] text-secondary" data-testid="instance-source-gone">Kaynakta artık yok: bu paket ya da kaynağı artık listelenmiyor. Kurulu sürüm çalışmaya devam eder; güncelleme sunulamaz.</div>}
    {instance.update_error && <div role="alert" className="rounded-lg border border-red-border bg-red-soft px-3 py-2.5 text-[13px] text-red-text" data-testid="instance-update-error"><strong className="block">Son güncelleme başarısız: hâlâ v{instance.version} sürümündesin.</strong>{instance.update_error}</div>}
    <ConnectorSections api={api} instanceID={instance.id} focusApproval={focusApproval} />
    <section className={cn(card, 'flex flex-col gap-3 p-4')} data-testid="instance-connection">
      <div className="flex items-center justify-between gap-3"><h3 className="m-0 text-[14px] font-bold">Bağlantı bilgileri</h3>
        {instance.connection.some(item => item.secret) && (revealed
          ? <button type="button" className={cn(button, buttonSmall)} data-testid="connection-hide" onClick={() => setRevealed(null)}><EyeOff />Gizle</button>
          : <button type="button" className={cn(button, buttonSmall)} data-testid="connection-reveal" onClick={() => void reveal()}><Eye />Göster</button>)}
      </div>
      {instance.connection.length === 0 ? <span className="text-[13px] text-muted">Bu paketin bağlantı çıktısı yok.</span> : <ul className="m-0 flex list-none flex-col gap-1.5 p-0">{instance.connection.map(item => <li key={item.name} className="flex items-center gap-2 rounded-lg bg-inset px-3 py-1.5 text-[13px]" data-testid={`output-${item.name}`}>
        <code className="w-44 shrink-0 font-mono font-bold text-strong">{item.name}</code>
        <code className="min-w-0 flex-1 font-mono break-all text-secondary" data-testid={`output-value-${item.name}`}>{outputValue(item, revealed)}</code>
        <button type="button" className={iconButtonGhost} aria-label={`${item.name} değerini kopyala`} data-testid={`output-copy-${item.name}`} onClick={() => void copy(item.name, item.value, item.secret)}>{copied === item.name ? <span className="text-[11px] font-bold text-green-strong">✓</span> : <Copy />}</button>
      </li>)}</ul>}
    </section>
    <section className={cn(card, 'flex flex-col gap-3 p-4')} data-testid="instance-objects">
      <h3 className="m-0 text-[14px] font-bold">Oluşturulan nesneler</h3>
      {objects.length === 0 ? <span className="text-[13px] text-muted">Nesne yok.</span> : <ul className="m-0 flex list-none flex-col gap-1.5 p-0">{objects.map(object => <li key={`${object.kind}-${object.id}`} className="flex flex-wrap items-center gap-2 text-[13px]" data-testid={`object-${object.kind}`}>
        <span className={chip}>{kindLabel[object.kind] ?? object.kind}</span>
        <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" data-testid={`object-open-${object.id}`} onClick={() => onOpenObject?.(object)}>{object.name || object.id}</button>
        {object.kind === 'launcher' && onOpenLogs && <button type="button" className={cn(button, buttonSmall, 'min-h-7 px-2')} data-testid={`object-logs-${object.id}`} onClick={() => onOpenLogs(object)}>Günlükler</button>}
      </li>)}</ul>}
    </section>
    {(instance.history?.length ?? 0) > 0 && <section className={cn(card, 'flex flex-col gap-2 p-4')} data-testid="instance-history"><h3 className="m-0 text-[14px] font-bold">Geçmiş</h3><ul className="m-0 flex list-none flex-col gap-1 p-0">{[...(instance.history ?? [])].reverse().map((event, i) => <li key={`${event.at}-${i}`} className="flex flex-wrap gap-2 text-[13px]" data-testid="history-line"><span className="text-muted">{timeLabel(event.at)}</span><span className="text-secondary">{event.text}</span></li>)}</ul></section>}
    {instance.source === 'dockerhub' && <section className={cn(card, 'flex flex-col gap-2 p-4')} data-testid="instance-parameters-fixed"><h3 className="m-0 text-[14px] font-bold">Parametreler</h3><span className="text-[13px] text-secondary">Ham imajın portları, ortam değişkenleri ve birimi compose dosyasına yazıldığı için kurulumdan sonra değiştirilemez. Değiştirmek için paketi kaldırıp yeniden kur ya da "Tarife çevir" ile yerel bir tarife dönüştür.</span>{Object.entries(instance.params ?? {}).map(([key, value]) => <div key={key} className="flex flex-col gap-0.5 text-[13px]"><code className="font-mono font-bold text-strong">{key}</code><pre className="m-0 whitespace-pre-wrap break-words font-mono text-secondary" data-testid={`fixed-param-${key}`}>{value || '(boş)'}</pre></div>)}</section>}
    {parameters.length > 0 && instance.source !== 'dockerhub' && <section className={cn(card, 'flex flex-col gap-3 p-4')} data-testid="instance-parameters">
      <h3 className="m-0 text-[14px] font-bold">Parametreler</h3>
      <ParamFields editing parameters={parameters} form={form} setForm={setForm} existingSecrets={instance.secret_names ?? []} disabled={saving || instance.status === 'installing'} />
      {notice && <span className="text-[13px] text-green-strong" role="status" data-testid="parameters-notice">{notice}</span>}
      <div className="flex justify-end gap-2">{missing.length > 0 && <span className="mr-auto text-[12px] text-muted">Doldurulmamış: {missing.join(', ')}</span>}<button type="button" className={cn(button, buttonPrimary)} disabled={saving || missing.length > 0 || instance.status === 'installing'} data-testid="parameters-save" onClick={() => void saveParameters()}>{saving ? 'Kaydediliyor…' : 'Kaydet'}</button></div>
    </section>}
    {confirming && <UninstallDialog instance={instance} busy={removing} error={uninstallError} onCancel={() => setConfirming(false)} onConfirm={removeVolumes => void uninstall(removeVolumes)} />}
  </section>
}
