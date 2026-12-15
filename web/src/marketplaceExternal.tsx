import { ShieldAlert } from 'lucide-react'
import { useState } from 'react'
import type { AgentShellApi } from './api/client'
import { ErrorBox } from './marketplaceDiscover'
import type { ShownError } from './marketplaceKit'
import type { MarketplaceExternalSource } from './types'
import { card, cn } from './ui'

// Doğrulanmamış kaynaklar (Docker Hub, MCP Registry) bölümü: iki anahtar, ikisi de varsayılan KAPALI. Kapalıyken makineden bu kaynaklara hiçbir istek çıkmaz; açıkken arama metni (yalnız dolu
// sorgu) kaynağa gönderilir. Bu kaynaklardan gelen paketler kendiliğinden onaylanmaz: bu yüzden burada kendiliğinden onay ayarı YOKTUR.
const shownError = (error: unknown): ShownError => ({ message: error instanceof Error && error.message ? error.message : 'İşlem tamamlanamadı', details: [], changed: false })

export function ExternalSources({ api, external, reload }: { api: AgentShellApi; external: MarketplaceExternalSource[]; reload: () => Promise<void> }) {
  const [busy, setBusy] = useState('')
  const [error, setError] = useState<ShownError | null>(null)
  const toggle = async (source: MarketplaceExternalSource, enabled: boolean) => {
    setBusy(source.id)
    setError(null)
    try { await api.marketplaceSetExternalSource(source.id, enabled); await reload() } catch (e) { setError(shownError(e)) } finally { setBusy('') }
  }
  if (external.length === 0) return null
  return <section className="flex flex-col gap-3" data-testid="external-sources" aria-label="Doğrulanmamış kaynaklar">
    <h2 className="m-0 mt-2 text-[13px] leading-[18px] font-bold text-muted">Doğrulanmamış kaynaklar</h2>
    <div className="flex items-start gap-2 rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text [&_svg]:mt-0.5 [&_svg]:size-4 [&_svg]:shrink-0" data-testid="external-sources-note">
      <ShieldAlert /><span>Bu kaynaklar varsayılan olarak kapalıdır. Açarsan aradığın metin ilgili servise gönderilir. Buradan gelen paketleri AgentShell ya da ekibin denetlemedi; kurulum her zaman senin onayını bekler, kendiliğinden onay yoktur.</span>
    </div>
    {external.map(source => <div key={source.id} className={cn(card, 'flex flex-col gap-2 p-4')} data-testid={`external-${source.id}`} data-enabled={source.enabled ? 'true' : 'false'}>
      <label className="flex cursor-pointer items-start gap-2 text-[13px] text-secondary">
        <input type="checkbox" className="mt-0.5 size-4 cursor-pointer accent-accent" data-testid={`external-toggle-${source.id}`} checked={source.enabled} disabled={busy !== ''} onChange={event => void toggle(source, event.target.checked)} />
        <span><strong className="text-[14px] text-strong" data-testid={`external-label-${source.id}`}>{source.toggle_label}</strong><br />{source.description}</span>
      </label>
    </div>)}
    {error && <ErrorBox error={error} testId="external-error" />}
  </section>
}
