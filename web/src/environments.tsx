import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Braces, Check, ChevronDown, Download, Eye, EyeOff, Plus, Trash2, Upload, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { downloadEnvironmentLibrary, downloadPostmanEnvironment, environmentLibraryJSON, isPostmanEnvironment, parseEnvironmentLibraryImport } from './environmentTransfer'
import type { EnvironmentLibrary, Stack } from './types'
import { button, buttonPrimary, buttonSmall, cn, field, iconButtonGhost, modalCopy, modalFoot, modalScrim, modalShell, modalTitle } from './ui'

export type EnvTone = 'local' | 'prod' | 'stage' | 'test' | 'custom'

const seededNames = new Set(['local', 'prod', 'stage', 'test'])

const toneBar: Record<EnvTone, string> = {
  local: 'bg-accent',
  prod: 'bg-red',
  stage: 'bg-blue',
  test: 'bg-purple',
  custom: 'bg-amber',
}

const toneBadge: Record<EnvTone, string> = {
  local: 'border-green-border bg-green-soft text-green-strong',
  prod: 'border-red-border bg-red-soft text-red-text',
  stage: 'border-blue-border bg-blue-soft text-blue-text',
  test: 'border-purple-border bg-purple-soft text-purple-text',
  custom: 'border-amber-border bg-amber-soft text-amber-text',
}

const smallButton = cn(button, buttonSmall)
const primaryButton = cn(button, buttonPrimary)
const dangerIcon = cn(iconButtonGhost, 'text-red-text hover:bg-red-soft hover:text-red-text')
const pickerLabel = 'text-[13px] leading-none text-muted'
const keyInput = cn(field, 'w-full font-mono')
const keyRow = 'col-span-full grid min-h-[52px] grid-cols-subgrid items-center gap-3 px-6 py-2 *:self-center'

export const emptyEnvironmentLibrary = (): EnvironmentLibrary => ({ names: ['local', 'prod', 'stage', 'test'], keys: [], secret_keys: [], values: {} })

export function toggleSecretKey(library: EnvironmentLibrary, key: string): EnvironmentLibrary {
  const secret_keys = library.secret_keys ?? []
  return { ...library, secret_keys: secret_keys.includes(key) ? secret_keys.filter(item => item !== key) : [...secret_keys, key] }
}

export function dropLibraryKey(library: EnvironmentLibrary, key: string): EnvironmentLibrary {
  const values = { ...(library.values ?? {}) }
  delete values[key]
  return { ...library, keys: library.keys.filter(item => item !== key), secret_keys: (library.secret_keys ?? []).filter(item => item !== key), values }
}

export function setLibraryValue(library: EnvironmentLibrary, key: string, envName: string, value: string): EnvironmentLibrary {
  const trimmedKey = key.trim()
  const name = envName.trim().toLowerCase()
  if (!trimmedKey || !name) return library
  const keys = library.keys.includes(trimmedKey) ? library.keys : [...library.keys, trimmedKey]
  const values = { ...(library.values ?? {}) }
  const row = { ...(values[trimmedKey] ?? {}) }
  if (value === '') delete row[name]
  else row[name] = value
  if (Object.keys(row).length) values[trimmedKey] = row
  else delete values[trimmedKey]
  return { ...library, keys, values }
}

export function envTone(name: string): EnvTone {
  const n = (name || 'local').trim().toLowerCase()
  if (n === 'prod' || n === 'production') return 'prod'
  if (n === 'stage' || n === 'staging') return 'stage'
  if (n === 'test' || n === 'testing' || n === 'qa') return 'test'
  if (n === 'local' || n === 'dev' || n === 'development') return 'local'
  return 'custom'
}

export function stackEnvironmentLabel(stack: Pick<Stack, 'environment' | 'resolved_environment'>): string {
  return stack.resolved_environment || stack.environment || 'local'
}

export function EnvBadge({ stack }: { stack: Pick<Stack, 'environment' | 'resolved_environment'> }) {
  const label = stackEnvironmentLabel(stack)
  return <em className={cn('ml-2 inline-block rounded-full border px-2 py-1 align-middle font-mono text-[11px] leading-none font-normal tracking-[.06em] whitespace-nowrap uppercase not-italic', toneBadge[envTone(label)])} lang="en" data-testid="stack-env-badge">{label}</em>
}

export function EnvPicker({ names, value, onChange, label, testId, ariaLabel, emptyLabel, compact, removable, onRemove }: {
  names: string[]
  value: string
  onChange: (name: string) => void
  label?: string
  testId: string
  ariaLabel?: string
  emptyLabel?: string
  compact?: boolean
  removable?: (name: string) => boolean
  onRemove?: (name: string) => void
}) {
  const [open, setOpen] = useState(false)
  const [menuPos, setMenuPos] = useState({ top: 0, left: 0, width: 180 })
  const buttonRef = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const options = emptyLabel != null ? ['', ...names] : names
  const display = value || emptyLabel || 'local'
  const tone = envTone(value || 'local')

  useLayoutEffect(() => {
    if (!open || !buttonRef.current) return
    const place = () => {
      const rect = buttonRef.current!.getBoundingClientRect()
      const width = Math.min(Math.max(188, rect.width), window.innerWidth - 16)
      let left = rect.right - width
      if (left < 8) left = 8
      if (left + width > window.innerWidth - 8) left = Math.max(8, window.innerWidth - width - 8)
      setMenuPos({ top: rect.bottom + 6, left, width })
    }
    place()
    window.addEventListener('resize', place)
    window.addEventListener('scroll', place, true)
    return () => {
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', place, true)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    const onPointer = (event: PointerEvent) => {
      const target = event.target
      if (!(target instanceof Node)) return
      if (buttonRef.current?.contains(target) || menu.current?.contains(target)) return
      setOpen(false)
    }
    // Yakalama evresinde: Escape önce açık listeyi kapatsın, arkadaki çekmece ya da pencere açık kalsın.
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') { event.preventDefault(); setOpen(false) } }
    window.addEventListener('pointerdown', onPointer)
    window.addEventListener('keydown', onKey, true)
    return () => {
      window.removeEventListener('pointerdown', onPointer)
      window.removeEventListener('keydown', onKey, true)
    }
  }, [open])

  const choose = (name: string) => {
    if (name !== value) onChange(name)
    setOpen(false)
  }

  return <div className={cn('env-picker relative min-w-40', compact ? 'flex w-full items-center gap-3' : 'grid gap-1.5', '[.stack-env-bar_&]:ml-0 [.stack-env-bar_&]:min-w-0 [.stack-env-bar_&]:flex-1', '[.orchestration-member>&]:mt-3', '[.http-bind_&]:w-auto [.http-bind_&]:gap-1.5')}>
    {label ? <span className={pickerLabel}>{label}</span> : null}
    <button ref={buttonRef} type="button" className={cn('env-picker-button flex min-h-9 min-w-40 cursor-pointer items-center gap-2 rounded-lg border border-line bg-surface pr-2 pl-3 text-left text-strong hover:border-line-strong hover:bg-hover', tone === 'prod' && 'border-red-border bg-red-soft text-red-text hover:border-red-border hover:bg-red-soft', open && 'border-line-strong bg-hover!', compact && 'ml-auto', compact && '[.http-bind_&]:ml-0')} data-testid={`${testId}-toggle`} aria-haspopup="listbox" aria-expanded={open} aria-label={ariaLabel ?? label ?? 'Ortam'} onClick={() => setOpen(current => !current)}>
      <i className={cn('size-2 shrink-0 rounded-full', toneBar[tone])} />
      <strong className="min-w-0 flex-1 truncate text-[13px] leading-none font-semibold">{display}</strong>
      <ChevronDown className="size-3.5 shrink-0 text-muted" />
    </button>
    {open && createPortal(<div ref={menu} className="fixed z-[90] grid max-h-[min(320px,calc(100vh-24px))] gap-0.5 overflow-auto rounded-xl border border-line bg-surface p-1.5 shadow-float" role="listbox" aria-label={ariaLabel ?? label ?? 'Ortam'} style={{ top: menuPos.top, left: menuPos.left, width: menuPos.width }}>
      {options.map(name => {
        const selected = value === name
        const canRemove = !!name && removable?.(name)
        const optionTone = name ? envTone(name) : 'local'
        return <div key={name || '__empty'} className="flex items-center gap-0.5">
          <button type="button" role="option" aria-selected={selected} className={cn('flex min-h-9 min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-lg border-0 bg-transparent px-2.5 text-left text-inherit hover:bg-hover', selected && 'bg-hover!')} data-testid={`${testId}-option-${name || 'inherit'}`} onClick={() => choose(name)}>
            <i className={cn('size-2 shrink-0 rounded-full', toneBar[optionTone])} />
            <span className="min-w-0 flex-1 truncate text-[13px] leading-none font-semibold">{name || emptyLabel}</span>
            {selected ? <Check className="size-[14px] shrink-0 text-green" /> : null}
          </button>
          {canRemove ? <button type="button" className={cn(dangerIcon, 'size-6 [&_svg]:size-3')} data-testid={`env-remove-name-${name}`} aria-label={`Profili kaldır: ${name}`} title={`Kaldır: ${name}`} onClick={event => { event.stopPropagation(); onRemove?.(name) }}><Trash2 /></button> : null}
        </div>
      })}
    </div>, document.body)}
    <select className="pointer-events-none absolute top-0 left-0 h-px w-px opacity-0" data-testid={testId} aria-hidden="true" tabIndex={-1} value={value} onChange={event => onChange(event.target.value)}>
      {emptyLabel != null ? <option value="">{emptyLabel}</option> : null}
      {names.map(name => <option key={name} value={name}>{name}</option>)}
    </select>
  </div>
}

export function EnvironmentsPanel({ api }: { api: AgentShellApi }) {
  const [library, setLibrary] = useState<EnvironmentLibrary>(emptyEnvironmentLibrary)
  const [selectedName, setSelectedName] = useState('local')
  const [nameDraft, setNameDraft] = useState('')
  const [keyDraft, setKeyDraft] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [revealed, setRevealed] = useState<Record<string, boolean>>({})
  const [jsonView, setJsonView] = useState(false)
  const [exportOpen, setExportOpen] = useState(false)
  const importRef = useRef<HTMLInputElement>(null)

  const load = () => api.getEnvironments().then(next => {
    setLibrary(next)
    setSelectedName(current => next.names.includes(current) ? current : next.names.includes('local') ? 'local' : next.names[0] ?? 'local')
  }).catch(err => setError(err instanceof Error ? err.message : 'Ortamlar yüklenemedi'))

  useEffect(() => { load() }, [api])

  const persist = async (next: EnvironmentLibrary) => {
    setBusy(true)
    setError('')
    try {
      setLibrary(await api.updateEnvironments(next))
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Ortamlar kaydedilemedi')
    } finally {
      setBusy(false)
    }
  }

  const addName = () => {
    const name = nameDraft.trim().toLowerCase()
    if (!name || library.names.includes(name)) return
    setNameDraft('')
    setSelectedName(name)
    persist({ ...library, names: [...library.names, name] })
  }

  const addKey = () => {
    const key = keyDraft.trim()
    if (!key || library.keys.includes(key)) return
    setKeyDraft('')
    persist({ ...library, keys: [...library.keys, key] })
  }

  const removeKey = (key: string) => persist(dropLibraryKey(library, key))

  const setSecret = (key: string, next: boolean) => {
    const marked = (library.secret_keys ?? []).includes(key)
    if (marked === next) return
    persist(toggleSecretKey(library, key))
  }

  const removeName = (name: string) => {
    if (seededNames.has(name) || !library.names.includes(name)) return
    const values = { ...(library.values ?? {}) }
    for (const key of Object.keys(values)) {
      const row = { ...values[key] }
      delete row[name]
      if (Object.keys(row).length) values[key] = row
      else delete values[key]
    }
    const names = library.names.filter(item => item !== name)
    if (selectedName === name) setSelectedName(names.includes('local') ? 'local' : names[0] ?? 'local')
    persist({ ...library, names, values })
  }

  const setCell = (key: string, name: string, value: string) => {
    const values = { ...(library.values ?? {}) }
    const row = { ...(values[key] ?? {}) }
    if (value === '') delete row[name]
    else row[name] = value
    if (Object.keys(row).length) values[key] = row
    else delete values[key]
    persist({ ...library, values })
  }

  const setCount = library.keys.filter(key => (library.values?.[key]?.[selectedName] ?? '') !== '').length

  const exportLibrary = (revealSecrets: boolean) => {
    downloadEnvironmentLibrary(library, revealSecrets)
    setExportOpen(false)
  }

  // Postman'e tek profil gider: seçili kolon, secret'lar "secret" tipinde.
  const exportPostman = async (revealSecrets: boolean) => {
    setError('')
    try {
      downloadPostmanEnvironment(await api.exportPostmanEnvironment(selectedName, revealSecrets))
      setExportOpen(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Postman ortamı dışa aktarılamadı')
    }
  }

  const importLibrary = async (file?: File) => {
    if (!file) return
    setError('')
    try {
      const raw = JSON.parse(await file.text()) as unknown
      if (isPostmanEnvironment(raw)) {
        // Postman environment'ı kütüphanenin üstüne yazmaz; adındaki kolona birleşir.
        const next = await api.importPostmanEnvironment(raw)
        setLibrary(next)
        setSelectedName(String((raw as { name: string }).name).trim().toLowerCase())
        if (next.warnings?.length) setError(next.warnings.join(' '))
        return
      }
      const next = parseEnvironmentLibraryImport(raw)
      if (!window.confirm('Ortam kitaplığı bu dosyayla değiştirilsin mi? *** yazılı hücreler şimdiki gizli değerini korur.')) return
      await persist(next)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Ortamlar içe aktarılamadı')
    } finally {
      if (importRef.current) importRef.current.value = ''
    }
  }

  return <section className="col-span-full" data-testid="environments-panel">
    <header className="flex flex-wrap items-start justify-between gap-4 px-6 py-5">
      <div className="flex min-w-0 flex-[1_1_360px] flex-col gap-1">
        <h2 className="m-0 text-[18px] leading-[26px] font-bold">Ortamlar</h2>
        <p className="m-0 max-w-[64ch] text-[13px] leading-[19px] text-muted">Seçili profilin çalışma alanı anahtarları. Bir anahtarı gizli işaretlersen değeri sohbete ve MCP'ye gitmez; Gönder yine yerelde yerine koyar.</p>
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        <button type="button" className={cn(smallButton, jsonView && 'border-blue-border bg-blue-soft text-blue-text')} data-testid="env-json-toggle" aria-pressed={jsonView} onClick={() => setJsonView(current => !current)}><Braces /> JSON</button>
        <button type="button" className={smallButton} data-testid="env-export" onClick={() => setExportOpen(true)}><Download /> Dışa aktar</button>
        <input ref={importRef} type="file" accept="application/json,.json" hidden data-testid="env-import-file" onChange={event => { void importLibrary(event.target.files?.[0]) }} />
        <button type="button" className={smallButton} data-testid="env-import" onClick={() => importRef.current?.click()} disabled={busy}><Upload /> İçe aktar</button>
      </div>
    </header>
    <div className="flex flex-wrap items-center gap-x-5 gap-y-3 border-y border-line-soft bg-table px-6 py-3.5">
      <div className="[&_.env-picker]:w-auto [&_.env-picker-button]:ml-0">
        <EnvPicker compact label="Profil" names={library.names} value={selectedName} testId="environments-profile" ariaLabel="Ortam profili" onChange={setSelectedName} removable={name => !seededNames.has(name)} onRemove={removeName} />
      </div>
      <div className="ml-auto flex items-center gap-2">
        <input className={cn(field, 'w-[140px] font-mono')} data-testid="env-add-name" aria-label="Yeni profil adı" value={nameDraft} onChange={event => setNameDraft(event.target.value)} placeholder="preview" onKeyDown={event => event.key === 'Enter' && (event.preventDefault(), addName())} />
        <button className={button} data-testid="env-add-name-save" onClick={addName} disabled={busy || !nameDraft.trim()}><Plus /> Ekle</button>
      </div>
    </div>
    {error && <p className="m-0 px-6 pt-3 text-[13px] text-red-text">{error}</p>}
    {exportOpen && <><button type="button" className={modalScrim} aria-label="Dışa aktarmayı iptal et" onClick={() => setExportOpen(false)} /><section className={modalShell} role="dialog" aria-modal="true" aria-labelledby="env-export-title" data-testid="env-export-dialog"><button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Pencereyi kapat" title="Kapat (Esc)" onClick={() => setExportOpen(false)}><X /></button><h2 id="env-export-title" className={cn(modalTitle, 'mt-0')}>Ortamları dışa aktar</h2><p className={modalCopy}>Dosyada bütün profiller olur. Gizlileri maskele, gizli hücrelere <code>***</code> yazar. Gizlileri dahil et, kayıtlı değerleri yazar.</p><footer className={cn(modalFoot, 'flex-wrap')}><button type="button" className={button} onClick={() => setExportOpen(false)}>Vazgeç</button><button type="button" className={button} data-testid="env-export-hide" onClick={() => exportLibrary(false)}>Gizlileri maskele</button><button type="button" className={primaryButton} data-testid="env-export-show" onClick={() => exportLibrary(true)}>Gizlileri dahil et</button></footer><h3 className="mt-6 mb-2 text-[15px] leading-[22px] font-bold">Postman ortamı · {selectedName}</h3><p className={modalCopy}>Yalnız <strong>{selectedName}</strong> profili, Postman'in içe aktardığı bir dosya olarak. Gizli anahtarların türü <code>secret</code> olur; Gizlileri maskele onların değerini boş bırakır.</p><footer className={cn(modalFoot, 'mt-4 flex-wrap')}><button type="button" className={button} data-testid="env-export-postman-hide" onClick={() => { void exportPostman(false) }}>Postman · gizlileri maskele</button><button type="button" className={primaryButton} data-testid="env-export-postman-show" onClick={() => { void exportPostman(true) }}>Postman · gizlileri dahil et</button></footer></section></>}
    <div className="grid gap-0" data-testid="environments-table">
      {jsonView ? <textarea className="m-6 min-h-[280px] rounded-lg border border-line bg-subtle p-3 font-mono text-[13px] leading-[22px] text-strong" data-testid="env-json-view" aria-label="Ortam kitaplığı JSON'u" readOnly spellCheck={false} value={environmentLibraryJSON(library)} /> : null}
      {!jsonView && <>
      <div className="grid grid-cols-[max-content_minmax(0,1fr)_auto] bg-surface">
        <div className="col-span-full grid grid-cols-subgrid items-baseline gap-3 px-6 py-3">
          <span className="text-[12px] font-bold tracking-[.08em] text-muted uppercase">Anahtarlar</span>
          <small className="col-start-2 justify-self-end font-mono text-[12px] leading-none text-faint">{library.keys.length ? `${selectedName}: ${setCount}/${library.keys.length} dolu` : `Düzenlenen: ${selectedName}`}</small>
        </div>
        {library.keys.length ? library.keys.map(key => {
          const value = library.values?.[key]?.[selectedName] ?? ''
          const isSecret = (library.secret_keys ?? []).includes(key)
          const isRevealed = !!revealed[key]
          return <article className={cn(keyRow, 'border-t border-line-soft')} key={key}>
            <code className="truncate font-mono text-[13px] leading-9 font-bold text-strong">{key}</code>
            <div className="relative min-w-0">
              <input className={cn(keyInput, 'bg-table pr-9')} type={isSecret && !isRevealed ? 'password' : 'text'} aria-label={`${key} ${selectedName}`} title={isSecret && !isRevealed ? `${selectedName} gizli` : (value || `${selectedName} boş`)} placeholder="boş" value={value} autoComplete="off" spellCheck={false} onBlur={event => setCell(key, selectedName, event.target.value)} onChange={event => {
                const values = { ...(library.values ?? {}) }
                values[key] = { ...(values[key] ?? {}), [selectedName]: event.target.value }
                setLibrary({ ...library, values })
              }} />
              {isSecret ? <button type="button" className="absolute top-1 right-1 inline-flex size-7 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-muted hover:text-strong [&_svg]:size-3.5" data-testid={`env-reveal-${key}`} aria-label={isRevealed ? `Gizle: ${key}` : `Göster: ${key}`} onClick={() => setRevealed(current => ({ ...current, [key]: !current[key] }))}>{isRevealed ? <EyeOff /> : <Eye />}</button> : null}
            </div>
            <div className="flex items-center justify-self-end gap-1">
              <button type="button" className={cn(smallButton, isSecret && 'border-amber-border bg-amber-soft text-amber-text')} data-testid={`env-secret-${key}`} aria-pressed={isSecret} disabled={busy} onClick={() => setSecret(key, !isSecret)}>{isSecret ? 'Gizli' : 'Gizli işaretle'}</button>
              <button type="button" className={dangerIcon} aria-label={`Kaldır: ${key}`} disabled={busy} onClick={() => removeKey(key)}><Trash2 /></button>
            </div>
          </article>
        }) : <p className="col-span-full m-0 border-t border-line-soft px-6 py-[18px] text-[13px] text-muted">Henüz anahtar yok. <code className="font-mono text-[12px] leading-none">API_URL</code> gibi bir anahtar ekle; her profil kendi değerini tutar.</p>}
        <div className={cn(keyRow, 'border-t border-dashed border-line bg-subtle')}>
          <span aria-hidden="true" />
          <input className={keyInput} data-testid="env-add-key" aria-label="Yeni anahtar adı" value={keyDraft} onChange={event => setKeyDraft(event.target.value)} placeholder="API_URL" onKeyDown={event => event.key === 'Enter' && (event.preventDefault(), addKey())} />
          <button className={primaryButton} data-testid="env-add-key-save" onClick={addKey} disabled={busy || !keyDraft.trim()}><Plus /> Anahtar ekle</button>
        </div>
      </div></>}
    </div>
  </section>
}
