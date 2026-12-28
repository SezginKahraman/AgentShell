import { useEffect, useState, useSyncExternalStore } from 'react'
import { loadMermaid } from './mermaidEngine'
import { button, buttonSmall, cn } from './ui'

interface Drawing { src: string; width: number; height: number; error?: undefined }
interface Failure { error: string }

const drawings = new Map<string, Promise<Drawing | Failure>>()
const MAX_DRAWINGS = 100

// draw şemayı resme çevirir. Sonuç <img> içinde gösterilir: içindeki hiçbir şey çalışmaz, dışarıdan bir şey yüklenmez.
export function draw(source: string, dark: boolean): Promise<Drawing | Failure> {
  const key = `${dark ? 'd' : 'l'}${source}`
  const known = drawings.get(key)
  if (known) return known
  const made = loadMermaid().then(
    engine => engine.render('diagram', source, { config: { securityLevel: 'strict', theme: dark ? 'dark' : 'default' } }).then(({ svg, width, height }) => {
      // Kökteki width="100%" resmin doğal boyutunu yok eder.
      const sized = svg.replace(/^<svg([^>]*?) width="100%"/, `<svg$1 width="${width}" height="${height}"`)
      return { src: `data:image/svg+xml;charset=utf-8,${encodeURIComponent(sized)}`, width, height }
    }, (cause: unknown) => ({ error: cause instanceof Error ? cause.message : String(cause) })),
    (cause: Error) => { drawings.delete(key); return { error: cause.message } },
  )
  if (drawings.size >= MAX_DRAWINGS) drawings.clear()
  drawings.set(key, made)
  return made
}

const watchTheme = (changed: () => void) => {
  const observer = new MutationObserver(changed)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  return () => observer.disconnect()
}

function useDrawing(source: string): Drawing | Failure | null {
  const dark = useSyncExternalStore(watchTheme, () => document.documentElement.dataset.theme === 'dark')
  const [result, setResult] = useState<Drawing | Failure | null>(null)
  useEffect(() => {
    let current = true
    void draw(source, dark).then(next => { if (current) setResult(next) })
    return () => { current = false }
  }, [source, dark])
  return result
}

// Diagram sayfadaki tek şemadır. onProblem verilirse çizilemeyen şema için yazarına bildirme düğmesi çıkar.
export function Diagram({ source, onProblem }: { source: string; onProblem?: (reason: string) => void }) {
  const drawing = useDrawing(source)
  const [large, setLarge] = useState(false)
  if (!drawing) return <div className="my-3 rounded-lg border border-line p-4 text-[15px] text-muted">Şema çiziliyor…</div>
  if (drawing.error !== undefined) return <div className="my-3 rounded-lg border border-amber-border bg-amber-soft p-4" data-testid="diagram-error">
    <div className="flex flex-wrap items-center gap-3"><strong className="min-w-0 flex-1 text-[15px] text-strong">Bu şema çizilemedi</strong>{onProblem && <button type="button" className={cn(button, buttonSmall)} onClick={() => onProblem(drawing.error)}>Yazarına bildir</button>}</div>
    <pre className="mt-2 mb-0 overflow-auto font-mono text-[13px] leading-5 whitespace-pre-wrap text-secondary">{drawing.error}</pre>
    <pre className="mt-3 mb-0 overflow-auto rounded-md border border-line bg-inset p-3 font-mono text-[13px] leading-5 whitespace-pre">{source}</pre>
  </div>
  return <figure className="group/diagram relative m-0 my-3 rounded-lg border border-line bg-surface" data-testid="diagram">
    <div className="overflow-auto p-4"><img src={drawing.src} alt="Şema" width={drawing.width} height={drawing.height} className={cn('mx-auto block h-auto', large ? 'max-w-none' : 'max-w-full')} style={large ? { width: drawing.width * 1.6 } : undefined} /></div>
    <button type="button" className={cn(button, buttonSmall, 'absolute top-2 right-2 opacity-0 group-hover/diagram:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100')} onClick={() => setLarge(value => !value)}>{large ? 'Sığdır' : 'Büyüt'}</button>
  </figure>
}

// DiagramThumb sohbetteki kartın küçük resmidir; çizilemeyen şemada boş kalır.
export function DiagramThumb({ source }: { source: string }) {
  const drawing = useDrawing(source)
  return drawing && drawing.error === undefined ? <img src={drawing.src} alt="" className="max-h-full max-w-full object-contain" /> : null
}
