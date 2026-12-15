import { Component } from 'react'
import type { ErrorInfo, ReactNode } from 'react'
import type { AgentShellApi } from './api/client'
import { Discover, PackageDetail } from './marketplaceDiscover'
import { Sources } from './marketplaceRegistries'
import { InstanceView, Installed } from './marketplaceInstalled'
import { InstallSheet } from './marketplaceInstall'
import { UpdateSheet } from './marketplaceUpdate'
import { AuthoringApprovalSheet } from './marketplaceAuthoring'
import { parseMarketplaceRest } from './marketplaceKit'
import type { MarketplaceObject } from './types'

// MarketplaceBoundary pazar yeri görünümlerindeki bir çizim hatasını (ör. bozuk paket verisi) beyaz sayfa yerine Türkçe bir hata kartına çevirir; "Yeniden dene" görünümü sıfırlar.
export class MarketplaceBoundary extends Component<{ children: ReactNode; resetKey?: string }, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() { return { failed: true } }
  componentDidCatch(error: Error, info: ErrorInfo) { console.error('marketplace view failed', error, info.componentStack) }
  componentDidUpdate(previous: { resetKey?: string }) { if (this.state.failed && previous.resetKey !== this.props.resetKey) this.setState({ failed: false }) }
  render() {
    if (!this.state.failed) return this.props.children
    return <section className="mx-auto w-full max-w-[860px]" data-testid="marketplace-crash"><div role="alert" className="flex flex-col items-start gap-3 rounded-xl border border-red-border bg-red-soft px-5 py-4 text-[13px] text-red-text">
      <strong className="text-[15px]">Pazar yeri sayfası gösterilemedi</strong>
      <span>Bu görünüm beklenmeyen bir veriyle karşılaştı. Başka bir sayfaya geçebilir ya da yeniden deneyebilirsin.</span>
      <button type="button" className="inline-flex h-9 cursor-pointer items-center rounded-lg border border-red-border bg-surface px-3 text-[13px] font-semibold text-strong" data-testid="marketplace-crash-retry" onClick={() => this.setState({ failed: false })}>Yeniden dene</button>
    </div></section>
  }
}

// MarketplacePage /marketplace altındaki görünümleri yönlendirir: Keşfet, paket ayrıntısı, kurulum sayfası, Kurulu (liste ve örnek) ve Kaynaklar.
function MarketplaceView({ api, rest, go, onOpenObject, onOpenLogs }: { api: AgentShellApi; rest: string; go: (rest: string) => void; onOpenObject?: (object: MarketplaceObject) => void; onOpenLogs?: (object: MarketplaceObject) => void }) {
  const view = parseMarketplaceRest(rest)
  switch (view.view) {
    case 'package': return <PackageDetail key={`${view.source}/${view.name}`} api={api} source={view.source} name={view.name} go={go} />
    case 'install': return <InstallSheet key={view.id} api={api} installID={view.id} go={go} />
    case 'installed': return <Installed api={api} go={go} />
    case 'instance': return <InstanceView key={view.id} api={api} id={view.id} go={go} onOpenObject={onOpenObject} onOpenLogs={onOpenLogs} focusApproval={view.approval} />
    case 'authoring': return <AuthoringApprovalSheet key={view.id} api={api} approvalID={view.id} go={go} />
    case 'update': return <UpdateSheet key={view.id} api={api} instanceID={view.id} go={go} />
    case 'sources': return <Sources api={api} />
    default: return <Discover api={api} go={go} />
  }
}

export function MarketplacePage(props: Parameters<typeof MarketplaceView>[0]) {
  return <MarketplaceBoundary resetKey={props.rest}><MarketplaceView {...props} /></MarketplaceBoundary>
}
