import { useEffect, useRef, useState } from 'react'
import type { ClipboardEvent, DragEvent, ReactNode, RefObject, SyntheticEvent } from 'react'
import { createPortal } from 'react-dom'
import { FileText, LoaderCircle, Paperclip, X } from 'lucide-react'
import { cn, field, iconButtonGhost, modalScrim } from './ui'

// Attachment yazı kutusuna eklenen dosyadır. path sunucunun kaydettiği yoldur; yükleme bitene dek boştur.
export interface Attachment { key: number; name: string; path?: string }
// SentFile gönderilmiş mesajdaki dosyadır.
export interface SentFile { path: string; name: string; href: string }

const PREFIX = 'Ekli dosya: ' // internal/domain/files.go FileLinePrefix
const PATH = /^\/\S*\/files\/([a-f0-9]{8})\/([a-z0-9][a-z0-9._-]*)$/
const IMAGE = /\.(png|jpe?g|gif|webp)$/
const MAX_FILES = 10
const MAX_BYTES = 25 << 20

export const sentFile = (path: string): SentFile | null => {
  const match = PATH.exec(path)
  return match && { path, name: match[2], href: `/api/files/${match[1]}/${match[2]}` }
}

// withFiles mesajın sonuna dosyaların yolunu yazar: ajan dosyayı bu yoldan açar.
export const withFiles = (text: string, files: Attachment[]) => [text.trim(), ...files.flatMap(file => file.path ? [PREFIX + file.path] : [])].filter(Boolean).join('\n')

// splitFiles mesajı yazılan metne ve sonundaki dosyalara ayırır.
export function splitFiles(text: string): { text: string; files: SentFile[] } {
  const lines = text.split('\n'), files: SentFile[] = []
  while (lines.length) {
    const last = lines[lines.length - 1]
    const file = last.startsWith(PREFIX) ? sentFile(last.slice(PREFIX.length)) : null
    if (!file) break
    files.unshift(file)
    lines.pop()
  }
  return files.length ? { text: lines.join('\n').trim(), files } : { text, files }
}

// quoteText mesajın tek satırlık alıntısıdır: dosyanın yolu yerine adı görünür.
export const quoteText = (message: string) => { const { text, files } = splitFiles(message); return [text, ...files.map(file => file.name)].filter(Boolean).join(' · ') }

// clipboardFiles yapıştırılan dosyalardır. Excel ve Word yazının yanına bir de resmini koyar: orada istenen yazıdır.
export function clipboardFiles(data: Pick<DataTransfer, 'files' | 'getData'>): File[] {
  const files = [...data.files]
  return files.every(file => file.name === 'image.png') && data.getData('text/plain').trim() ? [] : files
}

// takesFiles yapıştırılan dosyayı mesajına alan yazı kutusuna verilir. Aynı alandaki başka bir kutu (arama, red gerekçesi) dosya almaz.
export const takesFiles = { 'data-takes-files': true }
const inOtherField = (target: Element) => !!target.closest('input, textarea') && !target.closest('[data-takes-files]')

let nextKey = 0

// useAttachments yazı kutusunun dosyalarını tutar: eklenen dosya hemen yüklenir. kept verilirse yüklenenler sayfadan çıkınca da kalır.
export function useAttachments(upload: (file: File) => Promise<string>, { kept, disabled = false }: { kept?: RefObject<{ files?: Attachment[] }>; disabled?: boolean } = {}) {
  const [files, setFiles] = useState<Attachment[]>(() => kept?.current.files ?? [])
  const [error, setError] = useState('')
  const [over, setOver] = useState(false)
  useEffect(() => { if (kept) kept.current.files = files.filter(file => file.path) }, [kept, files])
  const add = (picked: File[]) => {
    if (disabled || !picked.length) return
    const small = picked.filter(file => file.size <= MAX_BYTES), taken = small.slice(0, Math.max(0, MAX_FILES - files.length))
    setError(small.length < picked.length ? 'Dosya 25 MB\'tan büyük olamaz.' : taken.length < small.length ? `Bir mesaja en çok ${MAX_FILES} dosya eklenir.` : '')
    for (const file of taken) {
      const key = ++nextKey
      setFiles(current => [...current, { key, name: file.name }])
      upload(file).then(path => setFiles(current => current.map(item => item.key === key ? { ...item, path } : item)), cause => {
        setFiles(current => current.filter(item => item.key !== key))
        setError(`${file.name} eklenemedi: ${cause instanceof Error ? cause.message : 'yüklenemedi'}`)
      })
    }
  }
  const leave = () => setOver(false)
  // mine olay bu kutunun mu: içteki bir kutu almışsa ya da üstte açılan bir pencereden geliyorsa (React onu da buraya taşır) değildir.
  const mine = (event: SyntheticEvent) => !event.defaultPrevented && event.currentTarget.contains(event.target as Node)
  return {
    files, error, over, disabled, add,
    uploading: files.some(file => !file.path),
    remove: (key: number) => setFiles(current => current.filter(file => file.key !== key)),
    // Gönderim sürerken sayfadan çıkılırsa etki çalışmaz; giden dosya kutuya geri gelmesin diye saklanan da burada boşalır.
    clear: () => { setFiles([]); setError(''); if (kept) kept.current.files = [] },
    // zone yapıştırmayı ve sürükleyip bırakmayı alan kutuya verilir. İç içe kutularda dosya en içtekine gider.
    zone: {
      onPaste: (event: ClipboardEvent) => { if (!mine(event) || inOtherField(event.target as Element)) return; const pasted = clipboardFiles(event.clipboardData); if (pasted.length) { event.preventDefault(); add(pasted) } },
      onDragOver: (event: DragEvent) => { if (!mine(event)) { leave(); return } if (event.dataTransfer.types.includes('Files')) { event.preventDefault(); if (!disabled) setOver(true) } },
      onDragLeave: (event: DragEvent) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) leave() },
      onDrop: (event: DragEvent) => { leave(); if (mine(event) && event.dataTransfer.files.length) { event.preventDefault(); add([...event.dataTransfer.files]) } },
    },
  }
}

export type Attachments = ReturnType<typeof useAttachments>

export function AttachButton({ attachments, className }: { attachments: Attachments; className?: string }) {
  const input = useRef<HTMLInputElement>(null)
  return <>
    <input ref={input} type="file" multiple hidden data-testid="attach-input" onChange={event => { attachments.add([...event.target.files ?? []]); event.target.value = '' }} />
    <button type="button" aria-label="Dosya ekle" title="Dosya ekle (görseli yapıştırabilir ya da sürükleyebilirsin)" disabled={attachments.disabled} className={cn(iconButtonGhost, className)} onClick={() => input.current?.click()}><Paperclip /></button>
  </>
}

// DropHint sürüklenen dosya bırakılabileceği yerin üstündeyken görünür; zone verilen kutunun (relative) içine konur, sayfayı kaydırmaz.
export function DropHint({ attachments }: { attachments: Attachments }) {
  return attachments.over && <div className="pointer-events-none absolute inset-2 z-10 flex items-center justify-center rounded-xl border-2 border-dashed border-blue bg-blue-soft/90 text-[16px] font-semibold text-blue-text">Bırakınca mesaja eklenir</div>
}

// AnswerBox karttaki küçük yazı kutusudur (soru cevabı, düzeltme isteği): dosya alır, yazdıkça büyür, Enter gönderir. children kutunun yanındaki düğmedir.
export function AnswerBox({ label, placeholder, value, onChange, attachments, onSend, onCancel, children }: { label: string; placeholder: string; value: string; onChange: (value: string) => void; attachments: Attachments; onSend: () => void; onCancel: () => void; children?: ReactNode }) {
  return <div {...attachments.zone} className="relative flex flex-col gap-2">
    <DropHint attachments={attachments} />
    <AttachmentTray attachments={attachments} />
    <div className="flex items-end gap-2">
      <AttachButton attachments={attachments} className="size-9 shrink-0" />
      <textarea {...takesFiles} autoFocus rows={1} aria-label={label} value={value} placeholder={placeholder} className={cn(field, 'h-auto max-h-[30vh] min-h-9 min-w-0 flex-1 resize-none px-2.5 py-1.5 text-[15px] leading-[22px] [field-sizing:content]')} onChange={event => onChange(event.target.value)} onKeyDown={event => {
        if (event.key === 'Escape') { event.stopPropagation(); onCancel() }
        if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); onSend() }
      }} />
      {children}
    </div>
  </div>
}

// AttachmentTray gönderilmeyi bekleyen dosyalardır.
export function AttachmentTray({ attachments, className }: { attachments: Attachments; className?: string }) {
  const { files, error } = attachments
  if (!files.length && !error) return null
  return <div className={cn('flex flex-col gap-1.5', className)}>
    {error && <p role="alert" className="m-0 text-[14px] text-red-text">{error}</p>}
    {files.length > 0 && <ul className="m-0 flex list-none flex-wrap gap-2 p-0" aria-label="Eklenecek dosyalar" data-unsaved>{files.map(file => <li key={file.key} className="flex h-12 max-w-[260px] items-center gap-2 overflow-hidden rounded-lg border border-line bg-inset pl-1.5 text-[14px] text-secondary" data-testid="attachment">
      <Thumb path={file.path} />
      <span className="min-w-0 flex-1 truncate" title={file.name}>{file.name}</span>
      <button type="button" aria-label={`${file.name} dosyasını çıkar`} title="Çıkar" className={cn(iconButtonGhost, 'shrink-0')} onClick={() => attachments.remove(file.key)}><X /></button>
    </li>)}</ul>}
  </div>
}

function Thumb({ path }: { path?: string }) {
  const [broken, setBroken] = useState(false)
  const file = path ? sentFile(path) : null
  if (file && IMAGE.test(file.name) && !broken) return <ZoomImage file={file} className="shrink-0 rounded"><img src={file.href} alt="" className="block size-9 object-cover" onError={() => setBroken(true)} /></ZoomImage>
  return <span className="flex size-9 shrink-0 items-center justify-center text-muted [&_svg]:size-5">{!path ? <LoaderCircle className="animate-spin" aria-label="Yükleniyor" /> : <FileText />}</span>
}

// MessageFiles gönderilmiş mesajın dosyalarıdır: görsel küçük durur, tıklayınca büyür; diğer dosyalar iner. Görselin yeri baştan ayrılır ki yüklenince akış kaymasın.
export function MessageFiles({ files }: { files: SentFile[] }) {
  if (!files.length) return null
  return <div className="my-1.5 flex flex-wrap items-start gap-2 whitespace-normal">{files.map(file => <MessageFile key={file.path} file={file} />)}</div>
}

function MessageFile({ file }: { file: SentFile }): ReactNode {
  const [broken, setBroken] = useState(false)
  if (!IMAGE.test(file.name) || broken) return <a href={file.href} download={file.name} title={file.path} className="flex max-w-full items-center gap-2 rounded-lg border border-line bg-surface px-2.5 py-1.5 text-[14px] leading-5 text-blue-text hover:bg-hover [&_svg]:size-4 [&_svg]:shrink-0"><FileText /><span className="truncate">{file.name}</span></a>
  return <ZoomImage file={file} className="rounded-lg border border-line bg-surface"><img src={file.href} alt={file.name} loading="lazy" decoding="async" className="block h-40 w-56 max-w-full object-contain" onError={() => setBroken(true)} /></ZoomImage>
}

// ZoomImage küçük görseldir; tıklayınca tam ekran açılır, yeniden tıklayınca ya da Esc ile kapanır.
function ZoomImage({ file, className, children }: { file: SentFile; className: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  return <>
    <button type="button" aria-label={`${file.name} görselini büyüt`} title="Büyüt" className={cn('cursor-zoom-in overflow-hidden border-0 bg-transparent p-0', className)} onClick={() => setOpen(true)}>{children}</button>
    {open && createPortal(<>
      <button type="button" className={modalScrim} aria-label="Görseli kapat" onClick={() => setOpen(false)} />
      <div role="dialog" aria-modal="true" aria-label={file.name} className="pointer-events-none fixed inset-0 z-50 flex items-center justify-center p-8 max-[620px]:p-3"><img src={file.href} alt={file.name} className="pointer-events-auto max-h-full max-w-full cursor-zoom-out rounded-lg bg-surface object-contain" onClick={() => setOpen(false)} /></div>
    </>, document.body)}
  </>
}
