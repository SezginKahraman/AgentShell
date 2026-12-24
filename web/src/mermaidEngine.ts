import engineUrl from 'mermaid/dist/mermaid.min.js?url'
import type { Mermaid } from 'mermaid'

let loading: Promise<Mermaid> | undefined

// loadMermaid çizim motorunu ilk şemada yükler. Tek dosyalık sürüm kullanılır: panelle birlikte gelir, ağdan bir şey indirmez.
export function loadMermaid(): Promise<Mermaid> {
  loading ??= new Promise<Mermaid>((resolve, reject) => {
    const script = document.createElement('script')
    const fail = () => { loading = undefined; script.remove(); reject(new Error('Çizim motoru yüklenemedi, sayfayı yenile')) }
    script.src = engineUrl
    script.onerror = fail
    script.onload = () => { const engine = (globalThis as { mermaid?: Mermaid }).mermaid; if (engine) resolve(engine); else fail() }
    document.head.append(script)
  })
  return loading
}
