import { CheckCircle2, CircleAlert, Loader2, ShieldAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { ErrorBox, PackageIcon, SourceBadge } from './marketplaceDiscover'
import { UNVERIFIED_WARNING, buildApproveBody, describeError, generateSecret, initialForm, installStatusLabel, instanceStatusLabel, missingRequired, permissionRows, requesterLabel, shortDigest, statusTone } from './marketplaceKit'
import type { ParamForm, ShownError } from './marketplaceKit'
import type { MarketplaceDetail, MarketplaceInstall, MarketplaceInstance, MarketplaceParameter, MarketplaceSheet, MarketplaceSheetConnector } from './types'
import { button, buttonDanger, buttonPrimary, card, chip, field, kindBadge, cn } from './ui'

// useInstancePolling bir kurulumun örneğini "installing" bitene kadar yoklar; hazır, hazır değil ve başarısız son durumlardır.
export function useInstancePolling(api: AgentShellApi, id: string, pollMs: number, seed?: MarketplaceInstance | null) {
  const [instance, setInstance] = useState<MarketplaceInstance | null>(seed ?? null)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!id) return
    let cancelled = false
    let timer: number | undefined
    const tick = async () => {
      try {
        const next = await api.marketplaceInstance(id)
        if (cancelled) return
        setInstance(next)
        setError('')
        if (next.status === 'installing') timer = window.setTimeout(tick, pollMs)
      } catch (e) {
        if (cancelled) return
        setError(e instanceof Error ? e.message : 'Durum alınamadı')
        timer = window.setTimeout(tick, pollMs * 3)
      }
    }
    timer = window.setTimeout(tick, seed && seed.status === 'installing' ? pollMs : 0)
    return () => { cancelled = true; window.clearTimeout(timer) }
    // seed yalnız başlangıç değeridir; yeniden yoklamayı tetiklemez.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, id, pollMs])
  return { instance, error }
}

// ParamFields parametre formudur: gizli olmayanlar önceden doldurulur; gizliler parola alanıdır ve "üret" seçeneği olanlarda kurulumda rastgele üretilir.
export function ParamFields({ parameters, form, setForm, existingSecrets = [], disabled, editing }: { editing?: boolean; parameters: MarketplaceParameter[]; form: ParamForm; setForm: (next: ParamForm) => void; existingSecrets?: string[]; disabled?: boolean }) {
  if (parameters.length === 0) return <span className="text-[13px] text-muted" data-testid="params-empty">Bu paket parametre istemiyor.</span>
  const setValue = (name: string, value: string) => setForm({ ...form, values: { ...form.values, [name]: value } })
  return <div className="flex flex-col gap-3" data-testid="param-form">
    {parameters.map(param => {
      const id = `param-input-${param.name}`
      const label = <label htmlFor={id} className="flex flex-wrap items-center gap-2 text-[13px] font-semibold text-secondary"><code className="font-mono text-strong">{param.name}</code>{param.type === 'secret' && <span className={kindBadge}>gizli</span>}{param.required && <span className="text-[12px] font-normal text-red-text">zorunlu</span>}</label>
      const help = param.description && <span className="text-[12px] text-muted">{param.description}</span>
      if (param.type === 'secret') {
        const generating = !!form.generate[param.name]
        const exists = existingSecrets.includes(param.name)
        return <div key={param.name} className="flex flex-col gap-1.5" data-testid={`param-row-${param.name}`}>
          {label}
          <div className="flex flex-wrap items-center gap-2">
            <input id={id} type="password" autoComplete="new-password" data-testid={id} className={cn(field, 'min-w-[220px] flex-1')} disabled={disabled || generating} value={form.secrets[param.name] ?? ''} placeholder={generating ? 'Kurulumda rastgele üretilir' : exists ? 'Değiştirmek için yaz' : ''} onChange={event => setForm({ ...form, secrets: { ...form.secrets, [param.name]: event.target.value } })} />
            {param.generate && !editing && <label className="inline-flex cursor-pointer items-center gap-1.5 text-[13px] text-secondary"><input type="checkbox" className="size-4 cursor-pointer accent-accent" data-testid={`param-generate-${param.name}`} disabled={disabled} checked={generating} onChange={event => setForm({ ...form, generate: { ...form.generate, [param.name]: event.target.checked }, secrets: event.target.checked ? { ...form.secrets, [param.name]: '' } : form.secrets })} />üret</label>}
            {!generating && <button type="button" className={cn(button, 'min-h-9 px-3 text-[13px]')} disabled={disabled} data-testid={`param-suggest-${param.name}`} onClick={() => setForm({ ...form, secrets: { ...form.secrets, [param.name]: generateSecret(param.length ?? 24) } })}>Rastgele değer yaz</button>}
          </div>
          {help}
        </div>
      }
      if (param.type === 'bool') {
        return <div key={param.name} className="flex flex-col gap-1.5" data-testid={`param-row-${param.name}`}><label className="inline-flex items-center gap-2 text-[13px] font-semibold text-secondary"><input id={id} type="checkbox" className="size-4 cursor-pointer accent-accent" data-testid={id} disabled={disabled} checked={form.values[param.name] === 'true'} onChange={event => setValue(param.name, String(event.target.checked))} /><code className="font-mono text-strong">{param.name}</code></label>{help}</div>
      }
      if (param.type === 'choice') {
        return <div key={param.name} className="flex flex-col gap-1.5" data-testid={`param-row-${param.name}`}>{label}<select id={id} data-testid={id} className={field} disabled={disabled} value={form.values[param.name] ?? ''} onChange={event => setValue(param.name, event.target.value)}>{(param.choices ?? []).map(choice => <option key={choice} value={choice}>{choice}</option>)}</select>{help}</div>
      }
      if (param.multiline) {
        return <div key={param.name} className="flex flex-col gap-1.5" data-testid={`param-row-${param.name}`}>{label}<textarea id={id} data-testid={id} className={cn(field, 'min-h-20 font-mono text-[13px]')} rows={3} spellCheck={false} disabled={disabled} value={form.values[param.name] ?? ''} onChange={event => setValue(param.name, event.target.value)} />{help}</div>
      }
      return <div key={param.name} className="flex flex-col gap-1.5" data-testid={`param-row-${param.name}`}>{label}<input id={id} data-testid={id} className={field} type={param.type === 'int' ? 'number' : 'text'} disabled={disabled} value={form.values[param.name] ?? ''} onChange={event => setValue(param.name, event.target.value)} />{help}</div>
    })}
  </div>
}

// ConnectorLines bir MCP bağlayıcısının çalıştıracağı şeyi gösterir: stdio için komut ve argümanlar, http için adres; başlık ve ortam yalnız adlarıyla (değerler asla), araç süzgeci ve yazma araçları.
function ConnectorLines({ connector }: { connector: MarketplaceSheetConnector }) {
  const line = 'text-muted'
  return <div className="flex flex-col gap-0.5 rounded-lg bg-inset px-3 py-2 text-[13px]" data-testid="install-connector">
    <span className="flex flex-wrap items-center gap-2"><strong>MCP bağlayıcı · {connector.capability}</strong><span className="font-mono text-secondary" data-testid="install-connector-transport">{connector.transport}</span></span>
    {connector.transport === 'stdio'
      ? <span className={line}>Çalıştırılacak komut: <code className="font-mono text-secondary" data-testid="install-connector-command">{[connector.command, ...(connector.args ?? [])].filter(Boolean).join(' ')}</code></span>
      : <span className={line}>Bağlanılacak adres: <code className="font-mono text-secondary" data-testid="install-connector-url">{connector.url}</code></span>}
    {(connector.header_names?.length ?? 0) > 0 && <span className={line}>Gönderilecek başlıklar (yalnız adlar): <span className="font-mono">{connector.header_names!.join(', ')}</span></span>}
    {(connector.env_names?.length ?? 0) > 0 && <span className={line}>Sürece verilecek ortam değişkenleri (yalnız adlar): <span className="font-mono">{connector.env_names!.join(', ')}</span></span>}
    <span className={line}>Araç süzgeci: <span className="font-mono">{(connector.allow?.length ?? 0) > 0 ? connector.allow!.join(', ') : 'hepsi'}</span> · Gösterim: <span className="font-mono">{connector.expose}</span></span>
    {(connector.writes?.length ?? 0) > 0 && <span className={line}>Yazan araçlar: <span className="font-mono">{connector.writes!.join(', ')}</span></span>}
  </div>
}

// UnverifiedWarnings doğrulanmamış bir kaynağın (Docker Hub, MCP Registry) kurulum sayfasındaki BELİRGİN uyarısıdır: sabit uyarı metni ve sunucunun verdiği öteki uyarılar (latest etiketi, geçersiz parametre).
export function UnverifiedWarnings({ sheet }: { sheet: MarketplaceSheet }) {
  const extra = (sheet.warnings ?? []).filter(warning => warning !== UNVERIFIED_WARNING)
  return <div role="alert" className="flex flex-col gap-1.5 rounded-lg border-2 border-red-border bg-red-soft px-4 py-3 text-[14px] text-red-text" data-testid="install-unverified-warning">
    <strong className="flex items-center gap-2 [&_svg]:size-4"><ShieldAlert />{UNVERIFIED_WARNING}</strong>
    {extra.map(warning => <span key={warning} className="text-[13px]" data-testid="install-warning">{warning}</span>)}
  </div>
}

export function Block({ title, children, testId }: { title: string; children: ReactNode; testId?: string }) {
  return <section className="flex flex-col gap-2 border-t border-line-soft pt-4 first:border-t-0 first:pt-0" data-testid={testId}><h3 className="m-0 text-[13px] font-bold tracking-[.02em] text-muted uppercase">{title}</h3>{children}</section>
}

function ResultLine({ instance, error, open }: { instance: MarketplaceInstance | null; error: string; open: (id: string) => void }) {
  if (!instance) return <div className="flex items-center gap-2 text-[13px] text-muted" data-testid="install-result"><Loader2 className="size-4 animate-spin" />Kurulum başlatılıyor…</div>
  const done = instance.status !== 'installing'
  return <div className={cn('flex flex-col gap-2 rounded-lg border px-3 py-3 text-[13px]', statusTone[instance.status])} role="status" data-testid="install-result" data-status={instance.status}>
    <span className="flex items-center gap-2 font-bold [&_svg]:size-4">{instance.status === 'installing' && <Loader2 className="animate-spin" />}{instance.status === 'ready' && <CheckCircle2 />}{(instance.status === 'failed' || instance.status === 'not_ready') && <CircleAlert />}{instanceStatusLabel[instance.status]}</span>
    {instance.status_reason && <span data-testid="install-result-reason">{instance.status_reason}</span>}
    {error && <span className="text-red-text">{error}</span>}
    {done && <div><button type="button" className={cn(button, instance.status === 'ready' && buttonPrimary)} data-testid="install-open-instance" onClick={() => open(instance.id)}>Kurulu sayfasını aç</button></div>}
  </div>
}

// SheetRuns kurulum özetinin "Ne çalışacak" bloğudur (servisler, komutlar, MCP bağlayıcıları); kurulum ve güncelleme sayfaları aynı bloğu kullanır.
export function SheetRuns({ sheet }: { sheet: MarketplaceSheet }) {
  return (
  <Block title="Ne çalışacak" testId="install-runs">
    {sheet.services.length === 0 && sheet.commands.length === 0 && !(sheet.connectors?.length) && <span className="text-[13px] text-muted">Servis ya da komut çalıştırmaz.</span>}
    {(sheet.connectors ?? []).map(connector => <ConnectorLines key={connector.capability} connector={connector} />)}
    {sheet.services.map(service => <div key={`${service.capability}-${service.name}`} className="flex flex-col gap-0.5 rounded-lg bg-inset px-3 py-2 text-[13px]" data-testid="install-service">
      <span className="flex flex-wrap items-center gap-2"><strong>{service.name}</strong><span className="font-mono text-secondary" data-testid="install-image">{service.image}</span>{sheet.unverified && sheet.version && service.image?.includes('@') && <span className={chip} data-testid="install-image-tag">etiket: {sheet.version}</span>}</span>
      {(service.ports ?? []).map(port => <span key={port} className="text-muted" data-testid="install-port">Port: {port}</span>)}
      {(service.volumes ?? []).map(volume => <span key={volume} className="text-muted" data-testid="install-volume">{volume}</span>)}
    </div>)}
    {sheet.commands.map(command => <div key={`${command.capability}-${command.name}`} className="flex flex-col gap-0.5 rounded-lg bg-inset px-3 py-2 text-[13px]" data-testid="install-command"><strong>{command.name}</strong><code className="font-mono text-secondary">{command.command}</code></div>)}
  </Block>
  )
}

// SheetRequirements kurulum özetinin "Gereksinimler" bloğudur.
export function SheetRequirements({ sheet }: { sheet: MarketplaceSheet }) {
  return (
  <Block title="Gereksinimler" testId="install-requirements">
    {sheet.requirements.length === 0 ? <span className="text-[13px] text-muted">Gereksinim yok.</span> : <ul className="m-0 flex list-none flex-col gap-1 p-0">{sheet.requirements.map(item => <li key={item.label} className="flex flex-wrap items-center gap-2 text-[13px]" data-met={item.met ? 'true' : 'false'}><span className={item.met ? 'text-green-strong' : 'text-red-text'}>{item.met ? '✓' : '✗'}</span><span>{item.label}</span>{item.detail && <span className="text-muted">{item.detail}</span>}</li>)}</ul>}
  </Block>
  )
}

// InstallSheet /marketplace/installs/<kimlik> sayfasıdır: ne çalışacağını, izinleri, gereksinim durumunu ve parametre formunu gösterir; Onayla yalnız burada, panelde verilir.
// Gizli değerler yalnız bu formun belleğindedir ve yalnız onay uca gider; onaydan sonra form temizlenir.
export function InstallSheet({ api, installID, go, pollMs = 1000 }: { api: AgentShellApi; installID: string; go: (rest: string) => void; pollMs?: number }) {
  const [install, setInstall] = useState<MarketplaceInstall | null>(null)
  const [detail, setDetail] = useState<MarketplaceDetail | null>(null)
  const [sheet, setSheet] = useState<MarketplaceSheet | null>(null)
  const [form, setForm] = useState<ParamForm>({ values: {}, secrets: {}, generate: {} })
  const [loadError, setLoadError] = useState<ShownError | null>(null)
  const [actionError, setActionError] = useState<ShownError | null>(null)
  const [busy, setBusy] = useState(false)
  const [started, setStarted] = useState<MarketplaceInstance | null>(null)
  const [rejected, setRejected] = useState(false)
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    let cancelled = false
    setLoadError(null)
    setActionError(null)
    setDetail(null)
    setSheet(null)
    ;(async () => {
      try {
        const loaded = await api.marketplaceInstall(installID)
        if (cancelled) return
        setInstall(loaded)
        const [described, summary] = await Promise.all([api.marketplaceDescribe(loaded.source, loaded.name, loaded.version), api.marketplaceSheet(loaded.source, loaded.name, loaded.version, loaded.params)])
        if (cancelled) return
        setDetail(described)
        setSheet(summary)
        // Form yalnız ilk yüklemede (ya da "yeniden incele"de) kurulur; yoklama sırasında kullanıcının yazdığını ezmez.
        const initial = initialForm(described.manifest?.parameters, loaded.params)
        sheetKey.current = JSON.stringify(initial.values)
        setForm(initial)
      } catch (e) { if (!cancelled) setLoadError(describeError(e)) }
    })()
    return () => { cancelled = true }
  }, [api, installID, reloadKey])

  // Komut ve adres, formdaki gizli olmayan değerlerle onayda neye çözüleceğini gösterir: değer değişince özet kısa gecikmeyle yenilenir (gizli değerler hiç gönderilmez).
  const sheetKey = useRef('')
  useEffect(() => {
    if (!install || !detail) return
    const key = JSON.stringify(form.values)
    if (key === sheetKey.current) return
    const timer = window.setTimeout(() => {
      sheetKey.current = key
      api.marketplaceSheet(install.source, install.name, install.version, form.values).then(setSheet).catch(() => { /* özet yenilenemezse eskisi kalır */ })
    }, 300)
    return () => window.clearTimeout(timer)
  }, [api, install, detail, form.values])

  const parameters = detail?.manifest?.parameters
  const missing = useMemo(() => missingRequired(parameters, form), [parameters, form])
  const instanceID = started?.id ?? (install?.status === 'approved' ? install.instance_id ?? '' : '')
  const { instance, error: pollError } = useInstancePolling(api, instanceID, pollMs, started)

  const approve = useCallback(async () => {
    if (!install) return
    setBusy(true)
    setActionError(null)
    try {
      const body = buildApproveBody(parameters, form)
      const created = await api.marketplaceApprove(install.id, body)
      // Gizli değerler formdan hemen silinir; sayfa artık yalnız durumu gösterir.
      setForm(current => ({ ...current, secrets: Object.fromEntries(Object.keys(current.secrets).map(key => [key, ''])) }))
      setStarted(created)
      setInstall({ ...install, status: 'approved', instance_id: created.id })
    } catch (e) { setActionError(describeError(e)) } finally { setBusy(false) }
  }, [api, install, parameters, form])

  const reject = useCallback(async () => {
    if (!install) return
    setBusy(true)
    setActionError(null)
    try { await api.marketplaceReject(install.id); setRejected(true) } catch (e) { setActionError(describeError(e)) } finally { setBusy(false) }
  }, [api, install])

  if (loadError) return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4" data-testid="install-sheet"><ErrorBox error={loadError} /><div><button type="button" className={button} onClick={() => go('')}>Keşfet</button></div></section>
  if (!install || !detail || !sheet) return <section className="mx-auto w-full max-w-[860px]" data-testid="install-sheet"><div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div></section>

  const pending = install.status === 'pending' && !rejected && !started
  const permissions = permissionRows(detail.manifest)
  return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4 pb-6" data-testid="install-sheet" data-unsaved={pending || undefined} data-install-status={rejected ? 'rejected' : install.status}>
    <div className={cn(card, 'flex flex-col gap-5 p-5')}>
      <div className="flex flex-wrap items-center gap-4">
        <PackageIcon item={detail} size="lg" />
        <div className="flex min-w-0 flex-[1_1_320px] flex-col gap-1">
          <h2 className="m-0 text-[22px] leading-7 font-bold" data-testid="install-title">{detail.title || detail.name}</h2>
          <span className="font-mono text-[12px] text-muted" data-testid="install-digest">{detail.name} · v{install.version} · {shortDigest(install.digest)}</span>
          <span className="flex flex-wrap items-center gap-1.5"><SourceBadge item={detail} /><span className={chip} data-testid="install-requester">İsteyen: {requesterLabel(install.requested_by)}</span><span className={chip} data-testid="install-status">{rejected ? installStatusLabel.rejected : installStatusLabel[install.status]}</span></span>
        </div>
      </div>
      {!detail.verified && <UnverifiedWarnings sheet={sheet} />}
      <SheetRuns sheet={sheet} />
      <Block title="İzinler" testId="install-permissions"><dl className="m-0 flex flex-col gap-1 text-[13px]">{permissions.map(row => <div key={row.label} className="flex flex-wrap gap-2"><dt className="w-36 shrink-0 font-semibold text-secondary">{row.label}</dt><dd className="m-0 min-w-0 text-muted">{row.items.length ? row.items.join(', ') : 'Yok'}</dd></div>)}</dl></Block>
      <SheetRequirements sheet={sheet} />
      <Block title="Parametreler" testId="install-parameters"><ParamFields parameters={parameters ?? []} form={form} setForm={setForm} disabled={!pending || busy} /></Block>
      {actionError && <div className="flex flex-col gap-2"><ErrorBox error={actionError} testId="install-error" />{actionError.changed && <div><button type="button" className={button} data-testid="install-reload" onClick={() => { setActionError(null); setReloadKey(key => key + 1) }}>Yeniden incele</button></div>}</div>}
      {pending && install.reason && <div className="rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text" role="status" data-testid="install-pending-reason">{install.reason}</div>}
      {rejected && <div className="rounded-lg border border-line bg-inset px-3 py-2 text-[13px] text-secondary" data-testid="install-rejected">Kurulum isteği reddedildi.</div>}
      {install.status === 'rejected' && !rejected && <div className="rounded-lg border border-line bg-inset px-3 py-2 text-[13px] text-secondary" data-testid="install-rejected">Kurulum isteği reddedilmiş{install.reason ? `: ${install.reason}` : '.'}</div>}
      {install.status === 'failed' && <div className="rounded-lg border border-red-border bg-red-soft px-3 py-2 text-[13px] text-red-text">Kurulum başarısız{install.reason ? `: ${install.reason}` : '.'}</div>}
      {(started || (install.status === 'approved' && install.instance_id)) && <ResultLine instance={instance ?? started} error={pollError} open={id => go(`installed/${encodeURIComponent(id)}`)} />}
      {pending && <div className="flex flex-wrap items-center justify-end gap-2 border-t border-line-soft pt-4">
        {missing.length > 0 && <span className="mr-auto text-[12px] text-muted" data-testid="install-missing">Doldurulmamış: {missing.join(', ')}</span>}
        <button type="button" className={cn(button, buttonDanger)} disabled={busy} data-testid="install-reject" onClick={() => void reject()}>Reddet</button>
        <button type="button" className={cn(button, buttonPrimary)} disabled={busy || missing.length > 0 || !detail.installable} data-testid="install-approve" onClick={() => void approve()}>{busy ? 'Onaylanıyor…' : 'Onayla'}</button>
      </div>}
      {!pending && !started && <div><button type="button" className={button} onClick={() => go('')}>Keşfet</button></div>}
    </div>
  </section>
}
