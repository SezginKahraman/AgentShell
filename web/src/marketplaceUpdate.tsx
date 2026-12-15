import { ArrowUpCircle, CheckCircle2, CircleAlert, Loader2, ShieldAlert } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { ErrorBox, SourceBadge } from './marketplaceDiscover'
import { Block, ParamFields, SheetRequirements, SheetRuns, useInstancePolling } from './marketplaceInstall'
import { buildApproveBody, describeError, diffKindLabel, diffKindMark, initialForm, missingRequired, shortDigest } from './marketplaceKit'
import type { ParamForm } from './marketplaceKit'
import type { MarketplaceDiffChange, MarketplaceInstance, MarketplaceUpdatePlan } from './types'
import { button, buttonPrimary, card, chip, cn } from './ui'

// Güncelleme sayfası (/marketplace/installed/<kimlik>/update): kullanıcı güncellemeyi uygulamadan önce neyin değiştiğini görür. Sıra: yetki artışları (en üstte), yapısal fark, metin farkı (katlanır), dosya
// değişimi, parametreler (yeni zorunlu olanlar burada doldurulur), yeni sürümün kurulum özeti. "Güncellemeyi uygula" gördüğün hedef özete bağlıdır: kaynak bu arada değiştiyse sunucu 409 döner ve
// fark yeniden okunur. Gizli değerler yalnız bu formun belleğindedir ve yalnız uygulama isteğine gider.

const markTone: Record<string, string> = { added: 'text-green-strong', removed: 'text-red-text', changed: 'text-amber-text' }

function ChangeRow({ change, testId }: { change: MarketplaceDiffChange; testId: string }) {
  return <li className="flex flex-col gap-0.5 rounded-lg bg-inset px-3 py-2 text-[13px]" data-testid={testId} data-kind={change.kind} data-escalation={change.escalation ? 'true' : 'false'}>
    <span className="flex flex-wrap items-center gap-2">
      <span className={cn('w-4 shrink-0 text-center font-mono font-bold', markTone[change.kind])} aria-label={diffKindLabel[change.kind]}>{diffKindMark[change.kind]}</span>
      <strong className="text-strong">{change.label}</strong>
      {change.escalation && <span className="inline-flex items-center rounded-full border border-red-border bg-red-soft px-2 py-0.5 text-[11px] font-bold text-red-text">{change.why || 'yetki artışı'}</span>}
    </span>
    {(change.old || change.new) && <span className="flex flex-wrap items-center gap-2 pl-6 font-mono text-[12px] break-all text-secondary">
      {change.old && <span className="text-red-text">{change.old}</span>}
      {change.old && change.new && <span className="text-muted">→</span>}
      {change.new && <span className="text-green-strong">{change.new}</span>}
    </span>}
  </li>
}

function DiffText({ text, testId }: { text: string; testId: string }) {
  return <pre className="m-0 max-h-96 overflow-auto rounded-lg border border-line bg-inset p-3 font-mono text-[12px] leading-5 whitespace-pre-wrap break-words" data-testid={testId}>{text.split('\n').map((line, i) => <span key={i} className={cn('block', line.startsWith('+') && !line.startsWith('+++') && 'text-green-strong', line.startsWith('-') && !line.startsWith('---') && 'text-red-text', line.startsWith('@@') && 'text-blue-text')}>{line || ' '}</span>)}</pre>
}

function FileList({ title, names, testId }: { title: string; names: string[]; testId: string }) {
  if (names.length === 0) return null
  return <div className="flex flex-col gap-1" data-testid={testId}><span className="text-[12px] font-bold text-muted">{title} · {names.length}</span><ul className="m-0 flex list-none flex-wrap gap-1.5 p-0">{names.map(name => <li key={name} className={cn(chip, 'font-mono')}>{name}</li>)}</ul></div>
}

export function UpdateSheet({ api, instanceID, go, pollMs = 1000 }: { api: AgentShellApi; instanceID: string; go: (rest: string) => void; pollMs?: number }) {
  const [plan, setPlan] = useState<MarketplaceUpdatePlan | null>(null)
  const [instance, setInstance] = useState<MarketplaceInstance | null>(null)
  const [form, setForm] = useState<ParamForm>({ values: {}, secrets: {}, generate: {} })
  const [loadError, setLoadError] = useState('')
  const [noUpdate, setNoUpdate] = useState(false)
  const [actionError, setActionError] = useState<{ message: string; details: string[]; stale: boolean } | null>(null)
  const [busy, setBusy] = useState(false)
  const [started, setStarted] = useState<MarketplaceInstance | null>(null)
  const [showDiff, setShowDiff] = useState(false)
  const [reloadKey, setReloadKey] = useState(0)
  const [ack, setAck] = useState(false)
  const [openDiffs, setOpenDiffs] = useState<Record<string, boolean>>({})

  useEffect(() => {
    let cancelled = false
    setLoadError('')
    setNoUpdate(false)
    setAck(false)
    ;(async () => {
      try {
        const current = await api.marketplaceInstance(instanceID)
        if (cancelled) return
        setInstance(current)
        const loaded = await api.marketplaceUpdatePlan(instanceID)
        if (cancelled) return
        setPlan(loaded)
        setForm(initialForm(loaded.inputs, undefined))
      } catch (e) {
        if (cancelled) return
        const status = (e as { status?: number }).status
        if (status === 404) setNoUpdate(true)
        else setLoadError(e instanceof Error ? e.message : 'Güncelleme bilgisi alınamadı')
      }
    })()
    return () => { cancelled = true }
  }, [api, instanceID, reloadKey])

  const missing = useMemo(() => missingRequired(plan?.inputs, form), [plan, form])
  const { instance: polled, error: pollError } = useInstancePolling(api, started?.id ?? '', pollMs, started)

  const apply = useCallback(async () => {
    if (!plan) return
    setBusy(true)
    setActionError(null)
    try {
      const body = buildApproveBody(plan.inputs, form)
      const created = await api.marketplaceUpdateApply(instanceID, { target_digest: plan.target.digest, params: body.params, secrets: body.secrets })
      // Gizli değerler formdan hemen silinir.
      setForm(current => ({ ...current, secrets: Object.fromEntries(Object.keys(current.secrets).map(key => [key, ''])) }))
      setStarted(created)
    } catch (e) {
      const status = (e as { status?: number }).status
      if (status === 409) setActionError({ message: e instanceof Error && e.message ? e.message : 'Kaynak değişti: gördüğün fark güncel değil, farkı yeniden incele.', details: [], stale: true })
      else { const shown = describeError(e); setActionError({ message: shown.message, details: shown.details, stale: false }) }
    } finally { setBusy(false) }
  }, [api, plan, form, instanceID])

  if (loadError) return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4" data-testid="update-sheet"><ErrorBox error={{ message: loadError, details: [] }} /><div><button type="button" className={button} onClick={() => go(`installed/${encodeURIComponent(instanceID)}`)}>Kurulu sayfasına dön</button></div></section>
  if (noUpdate) return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4" data-testid="update-sheet"><div className={cn(card, 'flex flex-col gap-3 p-5')} data-testid="update-none"><strong className="text-[15px]">Bu paket için güncelleme yok</strong><span className="text-[13px] text-secondary">Kaynakta daha yeni bir sürüm bulunmuyor ya da güncelleme zaten uygulandı.</span><div><button type="button" className={button} onClick={() => go(`installed/${encodeURIComponent(instanceID)}`)}>Kurulu sayfasına dön</button></div></div></section>
  if (!plan || !instance) return <section className="mx-auto w-full max-w-[860px]" data-testid="update-sheet"><div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div></section>

  const result = polled ?? started
  const finished = !!result && result.status !== 'installing'
  const updated = finished && result.version === plan.target.version && result.digest === plan.target.digest && !result.update_error
  const failed = finished && !updated
  const open = () => go(`installed/${encodeURIComponent(instanceID)}`)
  const files = plan.files
  const fileDiffs = (plan.file_diffs ?? []).filter(diff => diff.changed)
  const hasFiles = files.added.length + files.removed.length + files.changed.length > 0
  return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4 pb-6" data-testid="update-sheet" data-state={updated ? 'updated' : failed ? 'failed' : started ? 'applying' : 'review'}>
    <button type="button" className="w-fit cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" onClick={open}>← Kurulu sayfası</button>
    <div className={cn(card, 'flex flex-col gap-5 p-5')}>
      <div className="flex flex-col gap-1">
        <h2 className="m-0 flex items-center gap-2 text-[22px] leading-7 font-bold" data-testid="update-title"><ArrowUpCircle className="size-6 text-blue-text" />{instance.name} güncellemesi</h2>
        <span className="font-mono text-[12px] text-muted" data-testid="update-versions">v{plan.current.version} ({shortDigest(plan.current.digest)}) → v{plan.target.version} ({shortDigest(plan.target.digest)})</span>
        <span className="flex flex-wrap items-center gap-1.5">
          {plan.target.source_label && <SourceBadge item={{ source_label: plan.target.source_label, verified: true }} />}
          {plan.same_version && <span className={chip} data-testid="update-same-version">Aynı sürüm, içerik değişmiş</span>}
        </span>
      </div>

      <Block title="Yetki artışı" testId="update-escalations">
        {plan.permissions.escalations.length === 0
          ? <span className="flex items-center gap-2 text-[13px] text-green-strong [&_svg]:size-4" data-testid="update-no-escalation"><CheckCircle2 />Yetki artışı yok: yeni izin, yazan araç, zorunlu parametre, imaj ya da komut eklenmiyor.</span>
          : <>
            <span className="flex items-center gap-2 text-[13px] font-semibold text-red-text [&_svg]:size-4"><ShieldAlert />Bu güncelleme yetkiyi artırıyor. Uygulamadan önce aşağıdakileri oku.</span>
            <ul className="m-0 flex list-none flex-col gap-1.5 p-0">{plan.permissions.escalations.map((change, i) => <ChangeRow key={`${change.area}-${change.label}-${i}`} change={change} testId="update-escalation" />)}</ul>
            <label className="flex cursor-pointer items-center gap-2 text-[13px] font-semibold text-strong"><input type="checkbox" className="size-4 cursor-pointer accent-accent" checked={ack} disabled={busy || !!started} onChange={event => setAck(event.target.checked)} data-testid="update-ack" />Yetki artışlarını okudum</label>
          </>}
      </Block>

      <Block title="İzin ve yapı farkı" testId="update-changes">
        {plan.permissions.changes.length === 0
          ? <span className="text-[13px] text-muted">Yapısal bir fark yok (yalnız metin ya da dosya içeriği değişmiş olabilir).</span>
          : <ul className="m-0 flex list-none flex-col gap-1.5 p-0">{plan.permissions.changes.map((change, i) => <ChangeRow key={`${change.area}-${change.label}-${i}`} change={change} testId="update-change" />)}</ul>}
      </Block>

      <Block title="Manifest farkı" testId="update-text-diff">
        {!plan.manifest_diff.changed
          ? <span className="text-[13px] text-muted">Manifest metni aynı.</span>
          : <>
            <div><button type="button" className={cn(button, 'min-h-9 px-3 text-[13px]')} aria-expanded={showDiff} data-testid="update-diff-toggle" onClick={() => setShowDiff(value => !value)}>{showDiff ? 'Farkı gizle' : 'Farkı göster'}</button></div>
            {showDiff && <DiffText text={plan.manifest_diff.text} testId="update-diff-text" />}
            {plan.manifest_diff.truncated && <span className="text-[12px] text-amber-text" data-testid="update-diff-truncated">Manifest çok büyük: fark her taraf için ilk 64 KiB üzerinden gösteriliyor.</span>}
          </>}
      </Block>

      <Block title="Dosya değişimi" testId="update-files">
        {!hasFiles ? <span className="text-[13px] text-muted">Dosya değişmiyor.</span> : <div className="flex flex-col gap-2">
          <FileList title="Eklenen" names={files.added} testId="update-files-added" />
          <FileList title="Kaldırılan" names={files.removed} testId="update-files-removed" />
          <FileList title="Değişen" names={files.changed} testId="update-files-changed" />
          {fileDiffs.map(diff => <div key={diff.path} className="flex flex-col gap-1.5" data-testid="update-file-diff" data-path={diff.path}>
            <div><button type="button" className={cn(button, 'min-h-9 px-3 text-[13px]')} aria-expanded={!!openDiffs[diff.path]} data-testid="update-file-diff-toggle" onClick={() => setOpenDiffs(current => ({ ...current, [diff.path]: !current[diff.path] }))}>{openDiffs[diff.path] ? `${diff.path} farkını gizle` : `${diff.path} farkını göster`}</button></div>
            {openDiffs[diff.path] && <DiffText text={diff.text} testId="update-file-diff-text" />}
            {openDiffs[diff.path] && diff.truncated && <span className="text-[12px] text-amber-text" data-testid="update-file-diff-truncated">Dosya çok büyük: fark her taraf için ilk 64 KiB üzerinden gösteriliyor.</span>}
          </div>)}
        </div>}
      </Block>

      <Block title="Parametreler" testId="update-parameters">
        {plan.parameters.length === 0 && <span className="text-[13px] text-muted">Parametre yok.</span>}
        <ul className="m-0 flex list-none flex-col gap-1.5 p-0">{plan.parameters.map(param => <li key={param.name} className="flex flex-wrap items-center gap-2 text-[13px]" data-testid={`update-param-${param.name}`} data-state={param.state}>
          <code className="w-44 shrink-0 font-mono font-bold text-strong">{param.name}</code>
          <span className={cn(param.state === 'new_required' ? 'font-semibold text-amber-text' : param.state === 'removed' ? 'text-red-text' : 'text-secondary')}>{param.note}</span>
        </li>)}</ul>
        {plan.inputs.length > 0 && <div className="mt-2 flex flex-col gap-2" data-testid="update-inputs">
          <span className="text-[12px] font-bold text-muted">Doldurman gerekenler</span>
          <ParamFields parameters={plan.inputs} form={form} setForm={setForm} disabled={busy || !!started} />
        </div>}
      </Block>

      <SheetRuns sheet={plan.sheet} />
      <SheetRequirements sheet={plan.sheet} />

      {actionError && <div className="flex flex-col gap-2"><ErrorBox error={{ message: actionError.message, details: actionError.details }} testId="update-error" />{actionError.stale && <div><button type="button" className={button} data-testid="update-reload" onClick={() => { setActionError(null); setReloadKey(key => key + 1) }}>Farkı yeniden oku</button></div>}</div>}

      {started && !finished && <div className="flex items-center gap-2 rounded-lg border border-blue-border bg-blue-soft px-3 py-3 text-[13px] text-blue-text" role="status" data-testid="update-progress"><Loader2 className="size-4 animate-spin" />Güncelleniyor: yeni sürüm başlatılıyor ve doğrulanıyor. Başarısız olursa önceki sürüm geri yüklenir.</div>}
      {pollError && <span className="text-[13px] text-red-text">{pollError}</span>}
      {updated && result && <div className="flex flex-col gap-2 rounded-lg border border-green-border bg-green-soft px-3 py-3 text-[13px] text-green-strong" role="status" data-testid="update-success"><span className="flex items-center gap-2 font-bold [&_svg]:size-4"><CheckCircle2 />Güncellendi: v{result.version}</span><div><button type="button" className={cn(button, buttonPrimary)} data-testid="update-open-instance" onClick={open}>Kurulu sayfasını aç</button></div></div>}
      {failed && result && <div className="flex flex-col gap-2 rounded-lg border border-red-border bg-red-soft px-3 py-3 text-[13px] text-red-text" role="alert" data-testid="update-failure"><span className="flex items-center gap-2 font-bold [&_svg]:size-4"><CircleAlert />Güncelleme başarısız: hâlâ v{result.version} sürümündesin.</span>{result.update_error && <span data-testid="update-failure-reason">{result.update_error}</span>}<div><button type="button" className={button} data-testid="update-open-instance" onClick={open}>Kurulu sayfasını aç</button></div></div>}

      {!started && <div className="flex flex-wrap items-center justify-end gap-2 border-t border-line-soft pt-4">
        {missing.length > 0 && <span className="mr-auto text-[12px] text-muted" data-testid="update-missing">Doldurulmamış: {missing.join(', ')}</span>}
        {missing.length === 0 && plan.permissions.escalations.length > 0 && !ack && <span className="mr-auto text-[12px] text-muted" data-testid="update-ack-missing">Uygulamak için yetki artışlarını okuduğunu işaretle.</span>}
        <button type="button" className={button} onClick={open}>Vazgeç</button>
        <button type="button" className={cn(button, buttonPrimary)} disabled={busy || missing.length > 0 || (plan.permissions.escalations.length > 0 && !ack)} data-testid="update-apply" onClick={() => void apply()}>{busy ? 'Uygulanıyor…' : 'Güncellemeyi uygula'}</button>
      </div>}
    </div>
  </section>
}

