import { CheckCircle2, ShieldAlert } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { ErrorBox } from './marketplaceDiscover'
import { Block } from './marketplaceInstall'
import { authoringPath, describeError, requesterLabel, shortDigest } from './marketplaceKit'
import type { ShownError } from './marketplaceKit'
import type { AuthoringApproval } from './types'
import { button, buttonDanger, buttonPrimary, card, chip, field, kindBadge, cn } from './ui'

// Yazım kiti onay sayfaları (M4a): /marketplace/authoring/<kimlik>. İki tür vardır. Deneme çalıştırması bir süreç başlatır ya da bir adrese bağlanır; deneme kurulumu geçici bir örnek kurar ve
// bitince kaldırır. İkisi de aynı özet için 7 gün geçerli olmak üzere burada, panelde onaylanır (ajan onaylayamaz). Gizli parametreler yalnız bu formun belleğindedir ve yalnız onay uca gider.

// TEST_NOTICE ve DRY_RUN_NOTICE sayfanın belirgin sabit uyarılarıdır.
export const TEST_NOTICE = 'Deneme kurulumu: bitince kaldırılır'
export const DRY_RUN_NOTICE = 'Deneme çalıştırması: bir süreç başlatılır ya da bir adrese bağlanılır; bitince durdurulur'

const kindLabel: Record<string, string> = { dry_run: 'Deneme çalıştırması', test_install: 'Deneme kurulumu' }
const statusLabel: Record<string, string> = { pending: 'Onay bekliyor', approved: 'Onaylandı', rejected: 'Reddedildi', expired: 'Süresi doldu' }

export function AuthoringApprovalSheet({ api, approvalID, go }: { api: AgentShellApi; approvalID: string; go: (rest: string) => void }) {
  const [approval, setApproval] = useState<AuthoringApproval | null>(null)
  const [loadError, setLoadError] = useState<ShownError | null>(null)
  const [actionError, setActionError] = useState<ShownError | null>(null)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let cancelled = false
    setLoadError(null)
    setApproval(null)
    api.marketplaceAuthoringApproval(approvalID).then(loaded => { if (!cancelled) setApproval(loaded) }).catch(e => { if (!cancelled) setLoadError(describeError(e)) })
    return () => { cancelled = true }
  }, [api, approvalID])

  const secretNames = approval?.secret_names ?? []
  const missing = secretNames.filter(name => !(secrets[name] ?? '').trim())

  const decide = useCallback(async (approve: boolean) => {
    if (!approval) return
    setBusy(true)
    setActionError(null)
    try {
      const next = approve ? await api.marketplaceAuthoringApprove(approval.id, secrets) : await api.marketplaceAuthoringReject(approval.id)
      // Gizli değerler formdan hemen silinir; sayfa artık yalnız durumu gösterir.
      setSecrets({})
      setApproval(next)
    } catch (e) { setActionError(describeError(e)) } finally { setBusy(false) }
  }, [api, approval, secrets])

  if (loadError) return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4" data-testid="authoring-sheet"><ErrorBox error={loadError} /><div><button type="button" className={button} onClick={() => go('')}>Keşfet</button></div></section>
  if (!approval) return <section className="mx-auto w-full max-w-[860px]" data-testid="authoring-sheet"><div className={cn(card, 'p-6 text-center text-[13px] text-muted')}>Yükleniyor…</div></section>

  const pending = approval.status === 'pending'
  const isTest = approval.kind === 'test_install'
  const params = Object.entries(approval.params ?? {})
  return <section className="mx-auto flex w-full max-w-[860px] flex-col gap-4 pb-6" data-testid="authoring-sheet" data-kind={approval.kind} data-status={approval.status}>
    <div className={cn(card, 'flex flex-col gap-5 p-5')}>
      <div className="flex min-w-0 flex-col gap-1">
        <h2 className="m-0 text-[22px] leading-7 font-bold" data-testid="authoring-title">{kindLabel[approval.kind] ?? approval.kind}</h2>
        <span className="font-mono text-[12px] text-muted" data-testid="authoring-digest">{approval.name} · v{approval.version} · {shortDigest(approval.digest)}</span>
        <span className="flex flex-wrap items-center gap-1.5"><span className={kindBadge}>yerel paket</span><span className={chip} data-testid="authoring-requester">İsteyen: {requesterLabel(approval.requested_by)}</span><span className={chip} data-testid="authoring-status">{statusLabel[approval.status] ?? approval.status}</span></span>
      </div>
      <div role="alert" className="flex flex-col gap-1.5 rounded-lg border-2 border-amber-border bg-amber-soft px-4 py-3 text-[14px] text-amber-text" data-testid="authoring-notice">
        <strong className="flex items-center gap-2 [&_svg]:size-4"><ShieldAlert />{isTest ? TEST_NOTICE : DRY_RUN_NOTICE}</strong>
        <span className="text-[13px]">Bu paket bir yapay zekânın yazdığı koddur ve bu makinede çalışır. Aşağıdaki listeyi kontrol et; onay yalnız bu paket özeti için 7 gün geçerlidir, paket değişirse yeniden istenir.</span>
      </div>
      <Block title="Ne çalışacak" testId="authoring-summary">
        {(approval.summary ?? []).length === 0 ? <span className="text-[13px] text-muted">Çalıştırılacak bir şey bildirilmedi.</span> : <ul className="m-0 flex list-none flex-col gap-1 p-0">{(approval.summary ?? []).map(line => <li key={line} className="rounded-lg bg-inset px-3 py-2 font-mono text-[13px] text-secondary" data-testid="authoring-summary-line">{line}</li>)}</ul>}
      </Block>
      {isTest && <Block title="Parametreler" testId="authoring-params">
        {params.length === 0 ? <span className="text-[13px] text-muted">Ajan parametre vermedi; varsayılanlar kullanılır.</span> : <dl className="m-0 flex flex-col gap-1 text-[13px]">{params.map(([name, value]) => <div key={name} className="flex gap-2"><dt className="font-mono text-strong">{name}</dt><dd className="m-0 font-mono text-muted" data-testid={`authoring-param-${name}`}>{value}</dd></div>)}</dl>}
      </Block>}
      {isTest && pending && secretNames.length > 0 && <Block title="Gizli parametreler" testId="authoring-secrets">
        <div className="flex flex-col gap-3">
          {secretNames.map(name => <div key={name} className="flex flex-col gap-1.5" data-testid={`authoring-secret-row-${name}`}>
            <label htmlFor={`authoring-secret-${name}`} className="flex items-center gap-2 text-[13px] font-semibold text-secondary"><code className="font-mono text-strong">{name}</code><span className={kindBadge}>gizli</span><span className="text-[12px] font-normal text-red-text">zorunlu</span></label>
            <input id={`authoring-secret-${name}`} type="password" autoComplete="new-password" data-testid={`authoring-secret-${name}`} className={cn(field, 'min-w-[220px]')} disabled={!pending || busy} value={secrets[name] ?? ''} onChange={event => setSecrets({ ...secrets, [name]: event.target.value })} />
          </div>)}
          <span className="text-[12px] text-muted">Değerler yalnız bu deneme örneğinin .env dosyasına yazılır ve örnekle birlikte silinir; ajana hiç dönmez.</span>
        </div>
      </Block>}
      {actionError && <ErrorBox error={actionError} testId="authoring-error" />}
      {approval.status === 'approved' && <div role="status" className="flex items-center gap-2 rounded-lg border border-green-border bg-green-soft px-3 py-2 text-[13px] text-green-strong [&_svg]:size-4" data-testid="authoring-approved"><CheckCircle2 />Onaylandı. Ajan aynı aracı yeniden çağırınca {isTest ? 'deneme kurulumu çalışır' : 'deneme çalıştırması başlar'}.</div>}
      {approval.status === 'expired' && <div className="rounded-lg border border-line bg-inset px-3 py-2 text-[13px] text-secondary" data-testid="authoring-expired">Bu isteğin süresi doldu (1 saat); hiçbir şey çalıştırılmadı. Ajan yeniden isteyebilir.</div>}
      {approval.status === 'rejected' && <div className="rounded-lg border border-line bg-inset px-3 py-2 text-[13px] text-secondary" data-testid="authoring-rejected">Bu istek reddedildi; hiçbir şey çalıştırılmadı.</div>}
      {pending ? <div className="flex flex-wrap items-center justify-end gap-2 border-t border-line-soft pt-4">
        {missing.length > 0 && <span className="mr-auto text-[12px] text-muted" data-testid="authoring-missing">Doldurulmamış: {missing.join(', ')}</span>}
        <button type="button" className={cn(button, buttonDanger)} disabled={busy} data-testid="authoring-reject" onClick={() => void decide(false)}>Reddet</button>
        <button type="button" className={cn(button, buttonPrimary)} disabled={busy || missing.length > 0} data-testid="authoring-approve" onClick={() => void decide(true)}>{busy ? 'Onaylanıyor…' : 'Onayla'}</button>
      </div> : <div><button type="button" className={button} onClick={() => go('installed')}>Kurulu</button></div>}
    </div>
  </section>
}

// PendingAuthoringStrip Kurulu sayfasının üstünde bekleyen yazım onaylarını (deneme çalıştırması ve deneme kurulumu) listeler: her satırın incele bağlantısı ve Reddet düğmesi vardır. Bekleyen yoksa hiçbir şey çizilmez.
export function PendingAuthoringStrip({ api, go }: { api: AgentShellApi; go: (rest: string) => void }) {
  const [items, setItems] = useState<AuthoringApproval[]>([])
  const [busy, setBusy] = useState('')
  const [error, setError] = useState<ShownError | null>(null)
  useEffect(() => {
    let cancelled = false
    api.marketplaceAuthoringApprovals('pending').then(list => { if (!cancelled) setItems(list) }).catch(() => { /* şerit yardımcıdır: alınamazsa sessizce boş kalır */ })
    return () => { cancelled = true }
  }, [api])
  const reject = async (id: string) => {
    setBusy(id)
    setError(null)
    try { await api.marketplaceAuthoringReject(id); setItems(current => current.filter(item => item.id !== id)) } catch (e) { setError(describeError(e)) } finally { setBusy('') }
  }
  if (items.length === 0 && !error) return null
  return <section className={cn(card, 'flex flex-col gap-2 border-amber-border p-4')} data-testid="authoring-pending-strip">
    <h3 className="m-0 text-[13px] font-bold tracking-[.02em] text-muted uppercase">Bekleyen yazım onayları</h3>
    {error && <ErrorBox error={error} testId="authoring-strip-error" />}
    <ul className="m-0 flex list-none flex-col gap-1.5 p-0">{items.map(item => <li key={item.id} className="flex flex-wrap items-center gap-2 text-[13px]" data-testid={`authoring-pending-${item.id}`}>
      <span className={chip}>{kindLabel[item.kind] ?? item.kind}</span>
      <strong className="font-mono">{item.name}</strong>
      <span className="text-muted">{requesterLabel(item.requested_by)}</span>
      <span className="ml-auto flex items-center gap-2">
        <button type="button" className={button} data-testid={`authoring-strip-open-${item.id}`} onClick={() => go(authoringPath(item.id))}>İncele</button>
        <button type="button" className={cn(button, buttonDanger)} disabled={busy === item.id} data-testid={`authoring-strip-reject-${item.id}`} onClick={() => void reject(item.id)}>Reddet</button>
      </span>
    </li>)}</ul>
  </section>
}
