import { flushSync } from 'react-dom'
import { createRoot } from 'react-dom/client'
import type { AgentShellApi } from './api/client'
import { sentFile } from './attachments'
import { draw } from './diagram'
import { Markdown, renderMarkdown } from './markdown'
import type { LoungePage } from './types'

// Kâğıt düzeni: başlık kendi metninden, satır ve şema ortasından ayrılmaz; şema tek sayfaya sığar.
// Tablo bir piksel dardır: kâğıdın kenarına gelen sağ çizgisi yarım basılırdı.
const PRINT = `@page { size: A4; margin: 16mm 14mm }
html, body { background: #fff !important; min-width: 0; min-height: 0 }
[role="heading"], header { break-after: avoid }
tr, figure, blockquote { break-inside: avoid }
pre { white-space: pre-wrap !important }
figure { margin: 12px 0 }
table { width: calc(100% - 1px) }
figure img { margin: 0 auto; max-width: 100%; max-height: 235mm; width: auto; height: auto }`

const panelStyles = () => [...document.styleSheets].map(sheet => { try { return [...sheet.cssRules].map(rule => rule.cssText).join('\n') } catch { return '' } }).join('\n')

// pageDocument sayfanın tek başına açılabilen, açık renkli HTML belgesidir: betik çalışmaz, dışarıdan bir şey yüklenmez.
async function pageDocument(page: LoungePage): Promise<string> {
  const text = page.content ?? '', sources = new Set<string>()
  renderMarkdown(text, { diagram: source => { sources.add(source); return null } })
  const drawings = new Map(await Promise.all([...sources].map(async source => [source, await draw(source, false)] as const)))
  const box = document.createElement('div'), root = createRoot(box)
  const facts = [page.author || 'Anonim', new Date(page.at).toLocaleString('tr-TR', { day: 'numeric', month: 'long', year: 'numeric', hour: '2-digit', minute: '2-digit' }), page.work_item, page.latest > 1 && `Sürüm ${page.version}`].filter(Boolean).join(' · ')
  flushSync(() => root.render(<>
    <header className="border-0 border-b border-solid border-line pb-3"><h1 className="m-0 text-[24px] leading-8 font-bold text-strong">{page.title}</h1><p className="mt-1 mb-0 text-[14px] text-secondary">{facts}</p></header>
    <Markdown page text={text} className="mt-3 text-[15px] leading-6" diagram={(source, key) => {
      const drawing = drawings.get(source)
      return drawing && drawing.error === undefined ? <figure key={key}><img src={drawing.src} alt="Şema" width={drawing.width} height={drawing.height} /></figure> : <pre key={key} className="rounded-md border border-line bg-inset p-3 font-mono text-[13px] leading-5">{source}</pre>
    }} />
  </>))
  const body = box.innerHTML
  root.unmount()
  const head = document.createElement('title')
  head.textContent = page.title
  return `<!doctype html><html lang="tr" data-theme="light"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:">${head.outerHTML}<style>${panelStyles().replace(/<\//g, '<\\/')}\n${PRINT}</style></head><body>${body}</body></html>`
}

// downloadPagePDF ekrandaki sürümü PDF olarak indirir.
export async function downloadPagePDF(page: LoungePage, api: Pick<AgentShellApi, 'loungePagePDF'>) {
  const file = sentFile(await api.loungePagePDF(page.id, await pageDocument(page)))
  if (!file) throw new Error('PDF hazırlanamadı')
  Object.assign(document.createElement('a'), { href: file.href, download: file.name }).click()
}
