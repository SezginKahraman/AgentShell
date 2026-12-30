import { useState } from 'react'
import { Check, Plus, TestTube2, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { assertionNeedsValue, ASSERTION_OPS, buildAssertions, defaultExpectedStatus, MAX_ASSERTIONS, suggestAssertionPaths } from './checkAssertions'
import type { CheckTrigger, CheckAssertion, CheckAssertionOp, HTTPCollection, HTTPRequest, Stack } from './types'
import { button, buttonPrimary, cn, iconButtonGhost, modalControl, modalLabel } from './ui'

const control = 'h-8 min-w-0 rounded-md border border-line-strong bg-subtle px-2 text-[12px] text-strong outline-none focus:border-blue'

// Beklenti satırları: [yol][işlem][değer][sil]. Hem "Save as test" penceresinde hem check düzenleyicisinde kullanılır.
export function AssertionRowsEditor({ rows, onChange, suggestions = [], testId }: { rows: CheckAssertion[]; onChange: (rows: CheckAssertion[]) => void; suggestions?: string[]; testId: string }) {
  const update = (index: number, patch: Partial<CheckAssertion>) => onChange(rows.map((row, position) => position === index ? { ...row, ...patch } : row))
  const unused = suggestions.filter(path => !rows.some(row => row.path === path))
  const full = rows.length >= MAX_ASSERTIONS
  return <div className="flex flex-col gap-2" data-testid={testId}>
    {rows.map((row, index) => <div key={index} className="flex min-w-0 items-center gap-1.5" data-testid={`${testId}-row`}>
      <input className={cn(control, 'min-w-[120px] flex-[1.4] font-mono')} aria-label={`${index + 1}. beklenti yolu`} data-testid={`${testId}-path`} placeholder="hotels[0].final_rate" spellCheck={false} value={row.path} onChange={event => update(index, { path: event.target.value })} />
      <select className={cn(control, 'w-[112px] shrink-0')} aria-label={`${index + 1}. beklenti işlemi`} data-testid={`${testId}-op`} value={row.op} onChange={event => update(index, { op: event.target.value as CheckAssertionOp })}>{ASSERTION_OPS.map(op => <option key={op.id} value={op.id}>{op.label}</option>)}</select>
      {assertionNeedsValue(row.op) && <input className={cn(control, 'min-w-[80px] flex-1')} aria-label={`${index + 1}. beklenti değeri`} data-testid={`${testId}-value`} placeholder="değer" spellCheck={false} value={row.value ?? ''} onChange={event => update(index, { value: event.target.value })} />}
      <button type="button" className={cn(iconButtonGhost, 'shrink-0')} aria-label={`${index + 1}. beklentiyi kaldır`} title="Beklentiyi kaldır" data-testid={`${testId}-remove`} onClick={() => onChange(rows.filter((_, position) => position !== index))}><X /></button>
    </div>)}
    <div className="flex flex-wrap items-center gap-1.5">
      <button type="button" className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent px-0 py-0.5 text-[12px] text-blue-text disabled:cursor-default disabled:text-faint [&_svg]:size-[11px]" data-testid={`${testId}-add`} disabled={full} onClick={() => onChange([...rows, { path: '', op: 'not_empty' }])}><Plus /> Beklenti ekle</button>
      {unused.length > 0 && <span className="ml-1 text-[11px] text-faint">Son yanıttan:</span>}
      {unused.map(path => <button key={path} type="button" className="cursor-pointer rounded-full border border-line bg-chip px-2.5 py-0.5 font-mono text-[12px] text-muted hover:border-green-border hover:bg-green-soft hover:text-green-strong disabled:cursor-default disabled:opacity-50" data-testid={`${testId}-suggest-${path}`} disabled={full} onClick={() => onChange([...rows, { path, op: 'not_empty' }])}>＋ {path}</button>)}
    </div>
  </div>
}

export function SaveAsTestDialog({ request, collection, stacks, dirty, api, refresh, close, openTests }: {
  request: HTTPRequest
  collection?: HTTPCollection
  stacks: Stack[]
  dirty: boolean
  api: AgentShellApi
  refresh: () => Promise<void>
  close: () => void
  openTests: () => void
}) {
  const [name, setName] = useState(request.name)
  const [stackID, setStackID] = useState(() => stacks.find(stack => stack.id === collection?.stack_id)?.id ?? stacks[0]?.id ?? '')
  const [trigger, setTrigger] = useState<CheckTrigger>('manual')
  const [expectedStatus, setExpectedStatus] = useState(() => String(defaultExpectedStatus(request.last_result?.status)))
  const [rows, setRows] = useState<CheckAssertion[]>([])
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [savedName, setSavedName] = useState('')
  const suggestions = suggestAssertionPaths(request.last_result?.body)
  const save = async () => {
    setError('')
    const status = Number(expectedStatus)
    if (!Number.isInteger(status) || status < 100 || status > 599) { setError('Beklenen durum 100-599 arası bir HTTP durum kodu olmalı.'); return }
    setSaving(true)
    try {
      const assertions = buildAssertions(rows)
      const saved = await api.createCheck({ owner_type: 'stack', owner_id: stackID, name: name.trim(), kind: 'http', http_request_id: request.id, expected_status: [status], assertions, timeout_ms: request.timeout_ms ?? 10000, trigger, created_by: 'User' })
      await refresh()
      setSavedName(saved.name)
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Test kaydedilemedi') }
    finally { setSaving(false) }
  }
  return <>
    <button type="button" className="modal-scrim fixed inset-0 z-[49] border-0 bg-overlay-strong" aria-label="Test olarak kaydetmeyi iptal et" onClick={close} />
    <form className="fixed top-1/2 left-1/2 z-50 max-h-[86vh] w-[min(600px,calc(100vw-28px))] -translate-x-1/2 -translate-y-1/2 overflow-auto rounded-[10px] border border-line-strong bg-raised p-[25px] shadow-[0_24px_80px_var(--shadow-color-strong)]" role="dialog" aria-modal="true" aria-labelledby="save-test-title" data-testid="save-as-test-dialog" onSubmit={event => { event.preventDefault(); if (!savedName) void save() }}>
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Pencereyi kapat" title="Kapat" onClick={close}><X /></button>
      <span className="flex size-[42px] items-center justify-center rounded-lg border border-green-border bg-green-soft text-green [&_svg]:h-5"><TestTube2 /></span>
      <h2 id="save-test-title" className="mt-[18px] mb-2 text-[18px]">Test olarak kaydet</h2>
      {savedName ? <>
        <p className="m-0 flex items-center gap-1.5 text-[13px] text-green-strong" data-testid="save-as-test-done"><Check className="size-4" /> “{savedName}” kaydedildi. Artık Testler sayfasında görünür ve elle çalıştırılabilir{trigger === 'after_ready' ? ', yığın hazır olunca da kendiliğinden çalışır' : trigger === 'before_start' ? ', yığın başlamadan önce de çalışır' : ''}.</p>
        <footer className="mt-[22px] flex justify-end gap-2">
          <button type="button" className={button} onClick={close}>Kapat</button>
          <button type="button" className={cn(button, buttonPrimary)} data-testid="save-as-test-open-tests" onClick={() => { close(); openTests() }}>Testleri aç</button>
        </footer>
      </> : <>
        <p className="m-0 text-[11px] leading-[1.6] text-muted">Bu kayıtlı isteği test olarak çalıştırır: {request.method ?? 'GET'} {request.url}. Değişkenler çalışırken çözülür; istek öncesi ve yanıt sonrası betikleri çalışmaz.</p>
        {dirty && <p className="mt-2 mb-0 rounded-md border border-amber-border bg-amber-soft px-2.5 py-1.5 text-[12px] leading-[1.5] text-amber-text" data-testid="save-as-test-dirty">Bu istekte kaydedilmemiş değişiklik var. Test son kaydedilen hâli kullanır.</p>}
        <label className={modalLabel}>Ad<input className={modalControl} autoFocus data-testid="save-as-test-name" value={name} onChange={event => setName(event.target.value)} required /></label>
        <div className="grid grid-cols-2 gap-3 max-[520px]:grid-cols-1">
          <label className={modalLabel}>Sahip yığın<select className={modalControl} data-testid="save-as-test-stack" value={stackID} onChange={event => setStackID(event.target.value)} required>{stacks.map(stack => <option key={stack.id} value={stack.id}>{stack.name}</option>)}</select></label>
          <label className={modalLabel}>Tetikleyici<select className={modalControl} data-testid="save-as-test-trigger" value={trigger} onChange={event => setTrigger(event.target.value as typeof trigger)}><option value="manual">Elle</option><option value="before_start">Yığın başlamadan önce</option><option value="after_ready">Yığın hazır olunca</option></select></label>
        </div>
        {!stacks.length && <p className="mt-2 mb-0 text-[12px] text-amber-text" role="alert">Test bir yığına bağlıdır. Önce bir yığın oluştur.</p>}
        <label className={modalLabel}>Beklenen durum<input className={cn(modalControl, 'w-28')} inputMode="numeric" data-testid="save-as-test-status" value={expectedStatus} onChange={event => setExpectedStatus(event.target.value)} required /></label>
        <div className={modalLabel}><span>JSON yanıtındaki alan beklentileri</span><AssertionRowsEditor testId="save-as-test-assertions" rows={rows} onChange={setRows} suggestions={suggestions} /></div>
        {error && <p className="mt-3 mb-0 text-[12px] text-red-text" role="alert" data-testid="save-as-test-error">{error}</p>}
        <footer className="mt-[22px] flex justify-end gap-2">
          <button type="button" className={button} onClick={close}>Vazgeç</button>
          <button type="submit" className={cn(button, buttonPrimary)} data-testid="save-as-test-submit" disabled={saving || !name.trim() || !stackID}>{saving ? 'Kaydediliyor…' : 'Testi kaydet'}</button>
        </footer>
      </>}
    </form>
  </>
}
