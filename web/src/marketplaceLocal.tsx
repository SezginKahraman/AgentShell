import { FolderPlus } from 'lucide-react'
import { useState } from 'react'
import type { AgentShellApi } from './api/client'
import { ErrorBox } from './marketplaceDiscover'
import type { ShownError } from './marketplaceKit'
import { button, buttonDanger, buttonPrimary, buttonSmall, card, cn, field, modalCopy, modalFoot, modalScrim, modalShell, modalTitle } from './ui'

// Yerel kaynak klasörleri: kullanıcı makinesindeki klasörleri paket kaynağı olarak ekler. Eklenen klasör hem arama kaynağı olur hem de yazım araçlarının (package_init, validate, test, pack) okuyup
// yazabileceği yolları belirler; bu yüzden yalnız panelden yapılır ve ekleme açıkça uyarır. Varsayılan klasör (~/.agentshell/packages) kaldırılamaz.

const shownError = (error: unknown): ShownError => ({ message: error instanceof Error && error.message ? error.message : 'İşlem tamamlanamadı', details: [], changed: false })

function RemoveDialog({ path, busy, error, onCancel, onConfirm }: { path: string; busy: boolean; error: ShownError | null; onCancel: () => void; onConfirm: () => void }) {
  return <>
    <button type="button" className={cn(modalScrim, 'modal-scrim')} aria-label="Kapat" onClick={onCancel} />
    <div className={modalShell} role="dialog" aria-modal="true" aria-labelledby="local-remove-title" data-testid="local-remove-dialog">
      <h2 id="local-remove-title" className={modalTitle}>Yerel klasörü kaldır</h2>
      <p className={modalCopy}><span className="font-mono break-all">{path}</span> kaynak listesinden çıkarılır. Klasördeki dosyalara dokunulmaz ve bu klasörden kurulmuş paketler çalışmaya devam eder; yazım araçları artık bu klasöre erişemez.</p>
      {error && <div className="mt-3"><ErrorBox error={error} testId="local-remove-error" /></div>}
      <div className={modalFoot}><button type="button" className={button} onClick={onCancel}>Vazgeç</button><button type="button" className={cn(button, buttonDanger)} disabled={busy} data-testid="local-remove-confirm" onClick={onConfirm}>{busy ? 'Kaldırılıyor…' : 'Kaldır'}</button></div>
    </div>
  </>
}

// LocalFolders Yerel kaynak kartının içinde eklenen klasörleri listeler ve "Yerel klasör ekle" formunu verir.
export function LocalFolders({ api, added, reload }: { api: AgentShellApi; added: string[]; reload: () => Promise<void> }) {
  const [path, setPath] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<ShownError | null>(null)
  const [removing, setRemoving] = useState<string | null>(null)
  const [removeError, setRemoveError] = useState<ShownError | null>(null)
  const add = async () => {
    setBusy(true)
    setError(null)
    try { await api.marketplaceAddLocalSource(path.trim()); setPath(''); await reload() } catch (e) { setError(shownError(e)) } finally { setBusy(false) }
  }
  const remove = async () => {
    if (removing === null) return
    setBusy(true)
    setRemoveError(null)
    try { await api.marketplaceRemoveLocalSource(removing); setRemoving(null); await reload() } catch (e) { setRemoveError(shownError(e)) } finally { setBusy(false) }
  }
  return <div className="flex flex-col gap-3" data-testid="local-folders">
    {added.length > 0 && <ul className="m-0 flex list-none flex-col gap-1.5 p-0" data-testid="local-added">
      {added.map(root => <li key={root} className="flex flex-wrap items-center gap-2"><span className="font-mono text-[12px] break-all text-muted">{root}</span><button type="button" className={cn(button, buttonSmall)} data-testid="local-remove" onClick={() => { setRemoveError(null); setRemoving(root) }}>Kaldır</button></li>)}
    </ul>}
    <div className={cn(card, 'flex flex-col gap-2 bg-inset p-3')} data-testid="local-form">
      <h3 className="m-0 flex items-center gap-1.5 text-[13px] font-bold"><FolderPlus className="size-4 text-secondary" />Yerel klasör ekle</h3>
      <p className="m-0 text-[12px] text-secondary">Var olan bir klasörün mutlak yolu. Klasörün doğrudan altındaki her paket klasörü bu kaynağa girer ve ajanların yazım araçları (<code className="font-mono">package_init</code>, <code className="font-mono">package_test</code>, <code className="font-mono">package_pack</code>) oraya yazabilir. Kök dizin ve ev klasörünün kendisi eklenemez.</p>
      <div className="flex flex-wrap gap-2">
        <input className={cn(field, 'min-w-[260px] flex-1')} data-testid="local-path" aria-label="Klasör yolu" placeholder="/Users/ad/paketler" value={path} onChange={event => setPath(event.target.value)} autoComplete="off" spellCheck={false} />
        <button type="button" className={cn(button, buttonPrimary)} disabled={busy || !path.trim()} data-testid="local-add" onClick={() => void add()}>{busy ? 'Ekleniyor…' : 'Ekle'}</button>
      </div>
      {error && <ErrorBox error={error} testId="local-add-error" />}
    </div>
    {removing !== null && <RemoveDialog path={removing} busy={busy} error={removeError} onCancel={() => setRemoving(null)} onConfirm={() => void remove()} />}
  </div>
}
