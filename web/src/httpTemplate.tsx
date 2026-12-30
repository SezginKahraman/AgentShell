import { useEffect, useRef, useState, type CSSProperties, type MouseEvent, type RefObject } from 'react'
import { envTone, type EnvTone } from './environments'
import { isPackageMarker, splitTemplate } from './httpInterpolate'
import { button, buttonPrimary, buttonSmall, cn, field, fieldSmall } from './ui'

const btnSmall = cn(button, buttonSmall)
const btnSmallPrimary = cn(btnSmall, buttonPrimary)

// Üç ölçü: bare = URL çubuğunun içi (14/22), multiline = gövde ve script alanları (13/22), varsayılan = tek satırlık alan (13).
// Üstteki katman (pre) ile girdi aynı ölçüyü paylaşmalı; yoksa renkli değişken çipleri metinden kayar.
const metrics = {
  bare: 'px-3.5 py-3 text-[14px] leading-[22px]',
  multiline: 'px-3.5 py-3 text-[13px] leading-[22px]',
  single: 'px-3 py-[7px] text-[13px] leading-[20px]',
}

const badgeTone: Record<EnvTone, string> = {
  local: 'border-green-border bg-green-soft text-green-strong',
  prod: 'border-red-border bg-red-soft text-red-text',
  stage: 'border-blue-border bg-blue-soft text-blue-text',
  test: 'border-purple-border bg-purple-soft text-purple-text',
  custom: 'border-amber-border bg-amber-soft text-amber-text',
}

const editorBorder: Record<EnvTone, string> = {
  local: '!border-l-green',
  prod: '!border-l-red',
  stage: '!border-l-blue',
  test: '!border-l-purple',
  custom: '!border-l-amber',
}

type VarHit = { key: string; missing: boolean; value: string; label: string; x: number; y: number; packageOutput?: boolean }

export function TemplateText({ text, vars }: { text: string; vars: Record<string, string> }) {
  const parts = splitTemplate(text, vars)
  return <>{parts.map((part, index) => {
    if (part.kind === 'text') return <span key={index}>{part.value}</span>
    const missing = part.resolved === undefined
    return <span key={index} className={cn('http-var rounded bg-purple-soft text-purple-text shadow-[inset_0_0_0_1px_var(--purple-border)] [box-decoration-break:clone] [-webkit-box-decoration-break:clone]', missing && '!bg-amber-soft !text-amber-text !shadow-[inset_0_0_0_1px_var(--amber-border)]')} data-var={part.key} data-missing={missing ? '1' : '0'} data-value={part.resolved ?? ''}>{part.raw}</span>
  })}</>
}

export function TemplateField({
  value,
  vars,
  envName = 'local',
  onChange,
  onFocus,
  onBlur,
  onDefineVar,
  testId,
  ariaLabel,
  placeholder,
  multiline = false,
  bare = false,
  flush = false,
  fill = false,
  minHeight,
}: {
  value: string
  vars: Record<string, string>
  envName?: string
  onChange: (value: string) => void
  onFocus?: () => void
  onBlur?: () => void
  onDefineVar?: (key: string, value: string) => Promise<void>
  testId?: string
  ariaLabel: string
  placeholder?: string
  multiline?: boolean
  // Kenarlıksız tek satır: dış kap (ör. URL çubuğu) çerçeveyi çizer.
  bare?: boolean
  // Kenarlıksız çok satır: dış kap (ör. istek kartı) çerçeveyi çizer, alan kartın kenarına kadar uzanır.
  flush?: boolean
  // Çok satırlı alan kapsayıcısının kalan yüksekliğini doldurur (kapsayıcı flex sütunu olmalı); minHeight alt sınır olarak kalır, kayma alanın içindedir.
  fill?: boolean
  minHeight?: number
}) {
  const overlayRef = useRef<HTMLPreElement>(null)
  const inputRef = useRef<HTMLTextAreaElement | HTMLInputElement>(null)
  const editorInputRef = useRef<HTMLInputElement>(null)
  const [tip, setTip] = useState<VarHit | null>(null)
  const [editor, setEditor] = useState<{ key: string; x: number; y: number; value: string; error: string; busy: boolean } | null>(null)
  const tone = envTone(envName)

  const syncScroll = () => {
    const input = inputRef.current
    const overlay = overlayRef.current
    if (!input || !overlay) return
    overlay.scrollTop = input.scrollTop
    overlay.scrollLeft = input.scrollLeft
  }

  const locateVar = (clientX: number, clientY: number, wrap: DOMRect): VarHit | null => {
    const overlay = overlayRef.current
    const input = inputRef.current
    if (!overlay) return null
    if (input) input.style.pointerEvents = 'none'
    overlay.style.pointerEvents = 'auto'
    const hit = document.elementFromPoint(clientX, clientY)
    overlay.style.pointerEvents = 'none'
    if (input) input.style.pointerEvents = ''
    const chip = hit instanceof Element ? hit.closest('.http-var') : null
    if (!(chip instanceof HTMLElement)) return null
    const key = chip.dataset.var ?? ''
    const missing = chip.dataset.missing === '1'
    const resolved = chip.dataset.value || ''
    const chipRect = chip.getBoundingClientRect()
    const packageOutput = isPackageMarker(key, resolved)
    return {
      key,
      missing,
      value: resolved,
      packageOutput,
      label: packageOutput ? `${key} · paket çıktısı, gönderimde çözülür` : missing ? `${key} = çözülmedi · belirlemek için tıkla` : `${key} = ${resolved || '""'} · düzenlemek için tıkla`,
      x: Math.min(Math.max(8, chipRect.left - wrap.left), Math.max(8, wrap.width - 268)),
      y: chipRect.bottom - wrap.top + 8,
    }
  }

  const openEditor = (hit: VarHit) => {
    if (!onDefineVar || !hit.key || hit.packageOutput) return
    setTip(null)
    setEditor({ key: hit.key, x: hit.x, y: hit.y, value: hit.missing ? '' : hit.value, error: '', busy: false })
  }

  const onMove = (event: MouseEvent<HTMLDivElement>) => {
    if (editor) return
    const found = locateVar(event.clientX, event.clientY, event.currentTarget.getBoundingClientRect())
    setTip(found)
  }

  const onDown = (event: MouseEvent<HTMLDivElement>) => {
    if (event.target instanceof Element && event.target.closest('.http-var-editor')) return
    const found = locateVar(event.clientX, event.clientY, event.currentTarget.getBoundingClientRect())
    if (!found || !onDefineVar) return
    event.preventDefault()
    event.stopPropagation()
    openEditor(found)
  }

  useEffect(() => {
    if (!editor) return
    editorInputRef.current?.focus()
    editorInputRef.current?.select()
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setEditor(null) }
    const onPointer = (event: PointerEvent) => {
      if (event.target instanceof Element && event.target.closest('.http-var-editor')) return
      setEditor(null)
    }
    window.addEventListener('keydown', onKey)
    window.addEventListener('pointerdown', onPointer)
    return () => {
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('pointerdown', onPointer)
    }
  }, [editor?.key])

  const saveEditor = async () => {
    if (!editor || !onDefineVar || editor.busy) return
    const next = editor.value.trim()
    if (!next) return
    setEditor({ ...editor, busy: true, error: '' })
    try {
      await onDefineVar(editor.key, next)
      setEditor(null)
    } catch (err) {
      setEditor(current => current ? { ...current, busy: false, error: err instanceof Error ? err.message : 'Kaydedilemedi' } : null)
    }
  }

  const style = minHeight ? { minHeight } : undefined
  const shared: CSSProperties = style ?? {}
  const hit = !!(tip && onDefineVar)
  const size = bare && !multiline ? metrics.bare : multiline ? metrics.multiline : metrics.single
  const inputClass = cn(
    'relative z-[1] m-0 w-full border-0 bg-transparent font-mono text-transparent caret-strong outline-none [-webkit-text-fill-color:transparent] placeholder:text-faint placeholder:[-webkit-text-fill-color:var(--text-faint)]',
    size,
    multiline && !fill && 'resize-y',
    fill && 'h-full resize-none',
    hit && 'cursor-pointer',
  )
  const control = multiline ? <textarea
    ref={inputRef as RefObject<HTMLTextAreaElement>}
    aria-label={ariaLabel}
    data-testid={testId}
    className={inputClass}
    style={shared}
    value={value}
    placeholder={placeholder}
    spellCheck={false}
    onChange={event => onChange(event.target.value)}
    onScroll={syncScroll}
    onFocus={onFocus}
    onBlur={onBlur}
  /> : <input
    ref={inputRef as RefObject<HTMLInputElement>}
    aria-label={ariaLabel}
    data-testid={testId}
    className={inputClass}
    value={value}
    placeholder={placeholder}
    spellCheck={false}
    onChange={event => onChange(event.target.value)}
    onScroll={syncScroll}
    onFocus={onFocus}
    onBlur={onBlur}
  />

  return <div className={cn('relative min-w-0 has-[.http-var-editor]:z-[6]', fill && 'min-h-0 flex-1', !bare && !flush && 'rounded-lg border border-line bg-subtle focus-within:border-blue', flush && 'bg-subtle', bare && 'flex-1', hit && 'cursor-pointer')} onMouseMove={onMove} onMouseLeave={() => { if (!editor) setTip(null) }} onMouseDown={onDown}>
    <pre ref={overlayRef} className={cn('pointer-events-none absolute inset-0 m-0 w-full font-mono text-strong [word-break:break-word]', size, multiline ? 'overflow-auto whitespace-pre-wrap' : 'overflow-hidden whitespace-pre')} style={shared} aria-hidden>{value ? <TemplateText text={value} vars={vars} /> : <span>{placeholder}</span>}</pre>
    {control}
    {tip && !editor && <span className={cn('pointer-events-none absolute z-[3] max-w-[min(420px,70vw)] wrap-anywhere rounded-md bg-[var(--text-strong)] px-2 py-1.5 font-mono text-[11px] leading-[1.35] text-[var(--surface)]', onDefineVar && 'pointer-events-auto cursor-pointer')} role="tooltip" style={{ left: tip.x, top: tip.y }} onMouseDown={event => {
      if (!onDefineVar) return
      event.preventDefault()
      event.stopPropagation()
      openEditor(tip)
    }}>{tip.label}</span>}
    {editor && onDefineVar ? <form className={cn('http-var-editor absolute z-[5] grid min-w-[min(280px,calc(100%-16px))] gap-2 rounded-xl border border-line !border-l-[3px] bg-surface p-3 shadow-float', editorBorder[tone])} data-testid="http-var-editor" style={{ left: editor.x, top: editor.y }} onMouseDown={event => event.stopPropagation()} onSubmit={event => { event.preventDefault(); void saveEditor() }}>
      <header className="flex min-h-0 items-center justify-between gap-2 p-0">
        <code className="font-mono text-[11px] leading-none text-strong">{editor.key}</code>
        <em className={cn('m-0 inline-block align-middle rounded-full border px-2 py-1 font-mono text-[11px] leading-none tracking-[.06em] whitespace-nowrap uppercase not-italic', badgeTone[tone])} lang="en">{envName}</em>
      </header>
      <p className="m-0 text-[12px] leading-[1.45] text-muted">Çalışma alanı kitaplığında bu profile kaydedilir. Sohbete gitmemesi için anahtarı Ayarlar'da gizli işaretle.</p>
      <input ref={editorInputRef} className={cn(field, fieldSmall, 'w-full font-mono')} data-testid="http-var-editor-value" value={editor.value} placeholder="http://127.0.0.1:8091" onChange={event => setEditor(current => current ? { ...current, value: event.target.value } : null)} disabled={editor.busy} />
      {editor.error ? <span className="text-[12px] text-red-text">{editor.error}</span> : null}
      <div className="flex justify-end gap-1.5">
        <button type="button" className={btnSmall} onClick={() => setEditor(null)} disabled={editor.busy}>Vazgeç</button>
        <button type="submit" className={btnSmallPrimary} data-testid="http-var-editor-save" disabled={editor.busy || !editor.value.trim()}>{editor.busy ? 'Kaydediliyor…' : 'Kaydet'}</button>
      </div>
    </form> : null}
  </div>
}
