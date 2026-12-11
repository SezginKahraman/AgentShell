import { cn } from './ui'
import { instanceStatusLabel } from './marketplaceKit'
import type { MarketplaceInstance } from './types'

// PackageEnvPicker bir HTTP isteğinin package_env listesini seçtirir: kurulu pazar yeri örneklerinden hazır olanlar seçilebilir; seçilenlerin bağlantı çıktı adları
// {{AD}} değişkeni olarak bilinir. Yalnız örnek kimlikleri saklanır; değerler tarayıcıya gelmez, gönderimde sunucu çözer.
export function PackageEnvPicker({ instances, selected, onChange }: { instances: MarketplaceInstance[]; selected: string[]; onChange: (ids: string[]) => void }) {
  const known = new Set(instances.map(item => item.id))
  const orphans = selected.filter(id => !known.has(id))
  const toggle = (id: string, on: boolean) => onChange(on ? [...selected, id] : selected.filter(item => item !== id))
  const usable = instances.filter(item => item.status === 'ready' || selected.includes(item.id))
  return <div className="flex flex-col gap-2 border-t border-line-soft p-3" data-testid="http-package-env">
    <div className="flex flex-col gap-0.5"><strong className="text-[13px] text-strong">Paket ortamı</strong><span className="text-[12px] text-muted">Seçilen kurulu paketlerin bağlantı çıktıları gönderimde <code className="font-mono">{'{{AD}}'}</code> değişkeni olur. Değerler kaydedilmez; istekte yalnız örnek kimliği durur.</span></div>
    {usable.length === 0 && orphans.length === 0 && <span className="text-[12px] text-muted" data-testid="http-package-env-empty">Hazır kurulu paket yok. Pazar yeri sayfasından kurabilirsin.</span>}
    {usable.map(instance => <label key={instance.id} className={cn('flex cursor-pointer items-start gap-2 rounded-lg border border-line-soft px-3 py-2 text-[13px]', selected.includes(instance.id) && 'border-green-border bg-green-soft')} data-testid={`http-package-env-${instance.id}`}>
      <input type="checkbox" className="mt-0.5 size-4 cursor-pointer accent-accent" checked={selected.includes(instance.id)} onChange={event => toggle(instance.id, event.target.checked)} />
      <span className="flex min-w-0 flex-col"><span><strong>{instance.name}</strong> <span className="font-mono text-muted">{instance.short_id}</span>{instance.status !== 'ready' && <span className="ml-2 text-amber-text">{instanceStatusLabel[instance.status]}</span>}</span>
        <span className="font-mono text-[12px] break-all text-muted">{instance.connection.map(output => `{{${output.name}}}`).join('  ')}</span></span>
    </label>)}
    {orphans.map(id => <label key={id} className="flex items-center gap-2 rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[13px] text-amber-text" data-testid={`http-package-env-missing-${id}`}>
      <input type="checkbox" className="size-4 cursor-pointer accent-accent" checked onChange={() => toggle(id, false)} /><span>Kurulu paket bulunamadı: <span className="font-mono">{id}</span> (kaldırmak için işareti çek)</span>
    </label>)}
  </div>
}
