import { AppWindow, BarChart3, Cloud, CircleDot, Database, GitBranch, Mail, MessageSquare, Package, Search, Server, ShieldAlert, ShieldCheck, Terminal, Zap } from 'lucide-react'
import type { ReactNode } from 'react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { parameterTypeName } from './labels'
import { describeError, filterPackages, packagePath, permissionRows, shortDigest, trustLabel, typeLabel } from './marketplaceKit'
import type { TrustFilter, TypeFilter } from './marketplaceKit'
import type { MarketplaceDetail, MarketplaceExternalSource, MarketplacePackage, MarketplaceUnverifiedError } from './types'
import { button, buttonPrimary, card, chip, field, kindBadge, segmentItem, segmentItemActive, segmented, cn } from './ui'

// Sabit simge kümesi panelin kendi çizimidir; pakete ait .svg yalnız <img src> ile (sunucu uçtan zararsız SVG verir) gösterilir, hiçbir zaman satır içi çizilmez.
const fixedIcons: Record<string, ReactNode> = {
  app: <AppWindow />, cache: <Zap />, chart: <BarChart3 />, chat: <MessageSquare />, cloud: <Cloud />, database: <Database />, git: <GitBranch />, issues: <CircleDot />,
  mail: <Mail />, package: <Package />, search: <Search />, server: <Server />, terminal: <Terminal />,
}

export function PackageIcon({ item, size = 'md' }: { item: Pick<MarketplacePackage, 'icon' | 'source' | 'name' | 'version'>; size?: 'md' | 'lg' }) {
  const box = cn('flex shrink-0 items-center justify-center rounded-[10px] bg-chip text-secondary [&_svg]:size-5', size === 'lg' ? 'size-14 [&_svg]:size-7' : 'size-11')
  const icon = item.icon ?? ''
  if (icon.toLowerCase().endsWith('.svg')) {
    const src = `/api/marketplace/${packagePath(item.source, item.name)}/icon${item.version ? `?version=${encodeURIComponent(item.version)}` : ''}`
    return <span className={box} data-testid="package-icon"><img src={src} alt="" className="size-3/5 object-contain" /></span>
  }
  return <span className={box} data-testid="package-icon">{Object.hasOwn(fixedIcons, icon) ? fixedIcons[icon] : <Package />}</span>
}

export function SourceBadge({ item }: { item: Pick<MarketplacePackage, 'source_label' | 'verified'> }) {
  return <span className={cn('inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold [&_svg]:size-3', item.verified ? 'border-green-border bg-green-soft text-green-strong' : 'border-amber-border bg-amber-soft text-amber-text')} data-testid="source-badge" title={trustLabel(item.verified)}>
    {item.verified ? <ShieldCheck /> : <ShieldAlert />}{item.source_label}{!item.source_label.includes('(doğrulanmamış)') && <span className="font-normal">· {trustLabel(item.verified)}</span>}
  </span>
}

export function ErrorBox({ error, testId = 'marketplace-error' }: { error: { message: string; details: string[] }; testId?: string }) {
  return <div role="alert" className="rounded-lg border border-red-border bg-red-soft px-3 py-2.5 text-[13px] text-red-text" data-testid={testId}>
    <strong className="block">{error.message}</strong>
    {error.details.length > 0 && <ul className="m-0 mt-1.5 list-disc pl-5" data-testid={`${testId}-details`}>{error.details.map(detail => <li key={detail}>{detail}</li>)}</ul>}
  </div>
}

const shortText = (text: string | undefined, max = 120) => {
  const clean = (text ?? '').replace(/\s+/g, ' ').trim()
  return clean.length > max ? `${clean.slice(0, max - 1).trimEnd()}…` : clean
}

function PackageCard({ item, open }: { item: MarketplacePackage; open: () => void }) {
  const problems = item.problems?.length ?? 0
  return <button type="button" className={cn(card, 'flex min-w-0 cursor-pointer flex-col gap-3 p-4 text-left text-inherit hover:border-line-strong', !item.valid && 'border-red-border')} data-testid={`package-card-${item.name}`} onClick={open}>
    <span className="flex items-start gap-3">
      <PackageIcon item={item} />
      <span className="flex min-w-0 flex-1 flex-col">
        <strong className="truncate text-[15px] leading-5 text-strong">{item.title || item.name}</strong>
        <span className="truncate font-mono text-[12px] text-muted">{item.name}{item.version && <> · v{item.version}</>}</span>
      </span>
    </span>
    <span className="line-clamp-2 min-h-[38px] text-[13px] leading-[19px] text-secondary">{item.valid ? shortText(item.description) || 'Açıklama yok.' : 'Bu paket geçersiz, kurulamaz.'}</span>
    <span className="flex flex-wrap items-center gap-1.5">
      <SourceBadge item={item} />
      {(item.types ?? []).map(type => <span key={type} className={kindBadge}>{typeLabel[type] ?? type}</span>)}
      {!item.valid && <span className="inline-flex items-center rounded-full border border-red-border bg-red-soft px-2 py-0.5 text-[11px] font-bold text-red-text" data-testid="package-problems">{problems} sorun</span>}
    </span>
  </button>
}

export function Discover({ api, go }: { api: AgentShellApi; go: (rest: string) => void }) {
  const [packages, setPackages] = useState<MarketplacePackage[] | null>(null)
  const [warnings, setWarnings] = useState<string[]>([])
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const [type, setType] = useState<TypeFilter>('')
  const [trust, setTrust] = useState<TrustFilter>('')
  // Doğrulanmamış kaynaklar (Docker Hub, MCP Registry): varsayılan kapalı. Anahtarlar Kaynaklar'dadır; açıksa ve sorgu doluysa sunucu o kaynakları da arar (sonuçlar doğrulanmış olanların ardından gelir).
  const [external, setExternal] = useState<MarketplaceExternalSource[] | null>(null)
  const [unverified, setUnverified] = useState<MarketplacePackage[]>([])
  const [unverifiedErrors, setUnverifiedErrors] = useState<MarketplaceUnverifiedError[]>([])
  useEffect(() => {
    let cancelled = false
    api.marketplaceSearch().then(result => { if (!cancelled) { setPackages(result.packages); setWarnings(result.warnings) } }).catch(e => { if (!cancelled) setError(e instanceof Error ? e.message : 'Paketler alınamadı') })
    api.marketplaceSources().then(result => { if (!cancelled) setExternal(result.external ?? []) }).catch(() => { if (!cancelled) setExternal([]) })
    return () => { cancelled = true }
  }, [api])
  const anyExternalOn = (external ?? []).some(source => source.enabled)
  const text = query.trim()
  useEffect(() => {
    if (!text || !anyExternalOn) { setUnverified([]); setUnverifiedErrors([]); return }
    let cancelled = false
    const timer = window.setTimeout(() => {
      api.marketplaceSearch(text).then(result => { if (!cancelled) { setUnverified(result.packages.filter(item => !item.verified)); setUnverifiedErrors(result.unverified_errors ?? []) } })
        .catch(() => { if (!cancelled) { setUnverified([]); setUnverifiedErrors([]) } })
    }, 400)
    return () => { cancelled = true; window.clearTimeout(timer) }
  }, [api, text, anyExternalOn])
  const verified = useMemo(() => filterPackages(packages ?? [], query, type, trust), [packages, query, type, trust])
  const shown = useMemo(() => [...verified, ...filterPackages(unverified, '', type, trust)], [verified, unverified, type, trust])
  // Az doğrulanmış sonuç çıktıysa ve doğrulanmamış kaynaklardan biri kapalıysa tek satırlık ipucu Kaynaklar'a bağlanır.
  const offSources = (external ?? []).filter(source => !source.enabled)
  const showHint = !!text && verified.filter(item => item.verified).length < 3 && offSources.length > 0
  const types: [TypeFilter, string][] = [['', 'Tümü'], ['app', 'Uygulama'], ['mcp', 'MCP'], ['catalog', 'Katalog']]
  const trusts: [TrustFilter, string][] = [['', 'Hepsi'], ['verified', 'Doğrulanmış'], ['unverified', 'Doğrulanmamış']]
  return <section className="mx-auto flex w-full max-w-[1120px] flex-col gap-5 pb-6" data-testid="marketplace-discover">
    <div className="flex flex-wrap items-center gap-3">
      <input className={cn(field, 'min-w-[240px] flex-[1_1_280px]')} type="search" placeholder="Paket ara: ad, başlık, etiket" aria-label="Paket ara" data-testid="marketplace-search" value={query} onChange={event => setQuery(event.target.value)} />
      <div className={segmented} role="group" aria-label="Tür" data-testid="marketplace-type-filter">
        {types.map(([id, label]) => <button key={id || 'all'} type="button" aria-pressed={type === id} data-testid={`type-filter-${id || 'all'}`} className={cn(segmentItem, type === id && segmentItemActive)} onClick={() => setType(id)}>{label}</button>)}
      </div>
      <div className={segmented} role="group" aria-label="Güven" data-testid="marketplace-trust-filter">
        {trusts.map(([id, label]) => <button key={id || 'all'} type="button" aria-pressed={trust === id} data-testid={`trust-filter-${id || 'all'}`} className={cn(segmentItem, trust === id && segmentItemActive)} onClick={() => setTrust(id)}>{label}</button>)}
      </div>
    </div>
    {warnings.map(warning => <div key={warning} className="rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text" data-testid="marketplace-warning">{warning}</div>)}
    {unverifiedErrors.map(item => <div key={item.source} className="rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text" data-testid="marketplace-unverified-error" data-source={item.source}>{item.message}</div>)}
    {showHint && <div className="flex flex-wrap items-center gap-1.5 text-[13px] text-secondary" data-testid="marketplace-external-hint">Az sonuç çıktı: {offSources.map(source => source.toggle_label).join(' ve ')} için <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" data-testid="marketplace-external-hint-link" onClick={() => go('sources')}>Kaynaklar'dan aç</button>.</div>}
    {error && <ErrorBox error={{ message: error, details: [] }} />}
    {packages === null && !error
      ? <div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div>
      : shown.length === 0
        ? <div className={cn(card, 'flex min-h-40 flex-col items-center justify-center gap-1.5 text-faint [&_svg]:size-5')} data-testid="marketplace-empty"><Package /><strong className="text-[13px] text-ink">Paket bulunamadı</strong><span className="text-[13px]">Aramayı ya da süzgeçleri değiştir.</span></div>
        : <div className="grid grid-cols-1 gap-4 min-[700px]:grid-cols-2 min-[1100px]:grid-cols-3" data-testid="marketplace-grid">{shown.map(item => <PackageCard key={`${item.source}/${item.name}/${item.version}`} item={item} open={() => go(packagePath(item.source, item.name))} />)}</div>}
  </section>
}

function Section({ title, children, testId }: { title: string; children: ReactNode; testId?: string }) {
  return <section className={cn(card, 'flex flex-col gap-2.5 p-4')} data-testid={testId}><h2 className="m-0 text-[14px] leading-5 font-bold text-strong">{title}</h2>{children}</section>
}

export function PackageDetail({ api, source, name, go }: { api: AgentShellApi; source: string; name: string; go: (rest: string) => void }) {
  const [detail, setDetail] = useState<MarketplaceDetail | null>(null)
  const [error, setError] = useState<{ message: string; details: string[] } | null>(null)
  const [busy, setBusy] = useState(false)
  // Docker Hub ham imajlarında kullanıcı etiketi (sürümü) burada seçer; varsayılan, latest olmayan en yeni etikettir.
  const [chosenVersion, setChosenVersion] = useState('')
  useEffect(() => {
    let cancelled = false
    setDetail(null)
    setError(null)
    api.marketplaceDescribe(source, name, chosenVersion || undefined).then(result => { if (!cancelled) setDetail(result) }).catch(e => { if (!cancelled) setError(describeError(e)) })
    return () => { cancelled = true }
  }, [api, source, name, chosenVersion])
  const install = useCallback(async () => {
    if (!detail) return
    setBusy(true)
    setError(null)
    try {
      const created = await api.marketplaceRequestInstall({ name: detail.name, source: detail.source, version: detail.version })
      go(`installs/${encodeURIComponent(created.id)}`)
    } catch (e) { setError(describeError(e)); setBusy(false) }
  }, [api, detail, go])
  if (!detail) return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4" data-testid="marketplace-package">{error ? <ErrorBox error={error} /> : <div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div>}<div><button type="button" className={button} onClick={() => go('')}>Keşfet</button></div></section>
  const manifest = detail.manifest
  const parameters = manifest?.parameters ?? []
  const requires = manifest?.requires
  const requirementLines = [requires?.docker && 'Docker', requires?.agentshell && `AgentShell ${requires.agentshell}`, ...(requires?.binaries ?? []).map(binary => `${binary} komutu`), ...(requires?.packages ?? []).map(item => `Paket: ${item.name}${item.version ? ` ${item.version}` : ''}`)].filter(Boolean) as string[]
  return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4 pb-6" data-testid="marketplace-package">
    <button type="button" className="w-fit cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" onClick={() => go('')}>← Keşfet</button>
    <div className={cn(card, 'flex flex-wrap items-center gap-4 p-5')}>
      <PackageIcon item={detail} size="lg" />
      <div className="flex min-w-0 flex-[1_1_320px] flex-col gap-1">
        <h2 className="m-0 text-[22px] leading-7 font-bold" data-testid="package-title">{detail.title || detail.name}</h2>
        <span className="font-mono text-[12px] text-muted">{detail.name}{detail.version && ` · v${detail.version}`}{detail.digest && ` · ${shortDigest(detail.digest)}`}</span>
        <span className="flex flex-wrap items-center gap-1.5"><SourceBadge item={detail} />{(detail.types ?? []).map(type => <span key={type} className={kindBadge}>{typeLabel[type] ?? type}</span>)}{(detail.tags ?? []).map(tag => <span key={tag} className={chip}>{tag}</span>)}</span>
      </div>
      <button type="button" className={cn(button, buttonPrimary)} disabled={!detail.installable || busy} data-testid="package-install" onClick={() => void install()}>{busy ? 'Hazırlanıyor…' : 'Kur'}</button>
    </div>
    {error && <ErrorBox error={error} />}
    {(detail.warnings ?? []).length > 0 && <div role="alert" className="flex flex-col gap-1 rounded-lg border-2 border-red-border bg-red-soft px-4 py-3 text-[13px] text-red-text" data-testid="package-warnings">{detail.warnings!.map(warning => <span key={warning}>{warning}</span>)}</div>}
    {detail.valid && !detail.installable && <div className="rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text" data-testid="package-not-installable">Bu paket kurulamaz: {(detail.capabilities ?? []).filter(item => !item.installable).map(item => item.note || 'desteklenmiyor').join('; ') || 'kurulabilir yetenek yok'}.</div>}
    {(detail.versions ?? []).length > 0 && <Section title="Sürüm (imaj etiketi)" testId="package-versions"><select className={cn(field, 'w-fit min-w-48')} aria-label="İmaj etiketi" data-testid="package-version" value={detail.version} onChange={event => setChosenVersion(event.target.value)}>{detail.versions!.map(version => <option key={version} value={version}>{version}</option>)}</select><span className="text-[12px] text-muted">İmaj, seçilen etiketin özetine sabitlenir. Kurulum sayfasında ne çalışacağını görürsün.</span></Section>}
    {!detail.valid && <ErrorBox testId="package-problems-box" error={{ message: 'Bu paket geçersiz, kurulamaz.', details: (detail.problems ?? []).map(problem => problem.path ? `${problem.path}: ${problem.message}` : problem.message) }} />}
    {detail.description && <Section title="Açıklama"><p className="m-0 text-[14px] leading-[22px] text-secondary">{detail.description}</p></Section>}
    {(manifest?.provides ?? []).length > 0 && <Section title="Sağladıkları" testId="package-provides"><ul className="m-0 flex list-none flex-col gap-1.5 p-0">{manifest!.provides.map(item => <li key={`${item.type}-${item.id}`} className="flex items-center gap-2 text-[13px]"><span className={kindBadge}>{typeLabel[item.type] ?? item.type}</span><span className="font-mono text-secondary">{item.id}</span>{item.services && item.services.length > 0 && <span className="text-muted">servis: {item.services.join(', ')}</span>}</li>)}</ul></Section>}
    <Section title="Parametreler" testId="package-parameters">
      {parameters.length === 0 ? <span className="text-[13px] text-muted">Parametre yok.</span> : <ul className="m-0 flex list-none flex-col gap-2 p-0">{parameters.map(param => <li key={param.name} className="flex flex-col gap-0.5 text-[13px]" data-testid={`param-${param.name}`}>
        <span className="flex flex-wrap items-center gap-2"><code className="font-mono font-bold text-strong">{param.name}</code><span className={kindBadge}>{parameterTypeName(param.type)}</span>{param.required && <span className="text-[12px] text-red-text">zorunlu</span>}{param.default !== undefined && param.type !== 'secret' && <span className="text-muted">varsayılan: {String(param.default)}</span>}{param.generate && <span className="text-muted">kurulumda üretilebilir</span>}</span>
        {param.description && <span className="text-muted">{param.description}</span>}
      </li>)}</ul>}
    </Section>
    <Section title="Gereksinimler" testId="package-requirements">{requirementLines.length === 0 ? <span className="text-[13px] text-muted">Gereksinim yok.</span> : <ul className="m-0 list-disc pl-5 text-[13px] text-secondary">{requirementLines.map(line => <li key={line}>{line}</li>)}</ul>}</Section>
    <Section title="İzinler" testId="package-permissions"><dl className="m-0 flex flex-col gap-1.5 text-[13px]">{permissionRows(manifest).map(row => <div key={row.label} className="flex flex-wrap gap-2"><dt className="w-36 shrink-0 font-semibold text-secondary">{row.label}</dt><dd className="m-0 min-w-0 text-muted">{row.items.length ? row.items.join(', ') : 'Yok'}</dd></div>)}</dl></Section>
  </section>
}
