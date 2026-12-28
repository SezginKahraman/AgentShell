import type { ReactNode } from 'react'
import { cn } from './ui'

// Küçük ve güvenli bir Markdown çizicisi: HTML dizesi üretmez, yalnız React öğeleri kurar (ham HTML etiketleri düz metin olarak görünür).
// Desteklenenler: başlıklar, paragraflar (satır sonları korunur), iç içe madde ve numaralı listeler, kod çiti, tablolar, alıntı, yatay çizgi,
// **kalın**, *italik*, `kod` ve [metin](adres) bağlantıları. Yalnız http ve https adresleri bağlantı olur; başka şema ya da yol düz metin kalır.

// safeHref yalnız http ve https adreslerini döner; diğer her şey (javascript:, data:, dosya yolu, göreli adres) null'dır.
export function safeHref(raw: string): string | null {
  const value = raw.trim()
  if (!/^https?:\/\//i.test(value)) return null
  try {
    const url = new URL(value)
    return url.protocol === 'http:' || url.protocol === 'https:' ? value : null
  } catch { return null }
}

const INLINE = /(`[^`]+`)|(\*\*.+?\*\*)|(\[[^\]]*\]\((?:[^()\s]|\([^()\s]*\))+\))|(\[\[[^\]]+\]\])|(\*[^*\s](?:[^*]*[^*\s])?\*)/g

// renderInline satır içi biçimleri çizer; eşleşmeyen metin olduğu gibi (React kaçışlı) kalır.
function renderInline(text: string, prefix: string): ReactNode[] {
  const out: ReactNode[] = []
  let last = 0
  let index = 0
  for (const match of text.matchAll(INLINE)) {
    const at = match.index ?? 0
    if (at > last) out.push(text.slice(last, at))
    const token = match[0]
    const key = `${prefix}-${index++}`
    if (match[1]) out.push(<code key={key} className="rounded bg-inset px-1 py-0.5 font-mono text-[0.92em]">{token.slice(1, -1)}</code>)
    else if (match[2]) out.push(<strong key={key} className="font-semibold text-strong">{renderInline(token.slice(2, -2), key)}</strong>)
    else if (match[3]) {
      const link = /^\[([^\]]*)\]\(((?:[^()\s]|\([^()\s]*\))+)\)$/.exec(token)
      const href = link ? safeHref(link[2]) : null
      if (link && href) out.push(<a key={key} href={href} target="_blank" rel="noopener noreferrer" className="text-blue-text underline">{renderInline(link[1] || href, key)}</a>)
      else out.push(link?.[1] || token)
    } else if (match[4]) out.push(token.slice(2, -2))
    else out.push(<em key={key}>{renderInline(token.slice(1, -1), key)}</em>)
    last = at + token.length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

interface ListLine { depth: number; ordered: boolean; text: string }

const LIST_LINE = /^(\s*)([-*+]|\d+\.)\s+(.*)$/
const TABLE_ROW = /^\s*\|.*\|?\s*$/
const isSeparator = (line: string) => /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/.test(line) && line.includes('-')

const cells = (line: string) => line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map(cell => cell.trim())

// renderList düz satır dizisini iç içe listeye çevirir (girinti basamağı iki boşluk).
function renderList(lines: ListLine[], start: number, depth: number, prefix: string): [ReactNode, number] {
  const ordered = lines[start].ordered
  const items: ReactNode[] = []
  let i = start
  while (i < lines.length && lines[i].depth >= depth) {
    if (lines[i].depth > depth) {
      const [nested, next] = renderList(lines, i, lines[i].depth, `${prefix}-n${i}`)
      items.push(<li key={`${prefix}-${i}`} className="list-none">{nested}</li>)
      i = next
      continue
    }
    const task = /^\[([ xX])\]\s+(.*)$/.exec(lines[i].text), done = task?.[1].toLowerCase() === 'x'
    items.push(<li key={`${prefix}-${i}`} className={task ? 'relative list-none' : undefined}>{task && <span role="img" aria-label={done ? 'Yapıldı' : 'Yapılacak'} className={cn('absolute top-[.35em] -left-5 flex size-[1em] items-center justify-center rounded-[3px] border border-line-strong text-[.95em] leading-none', done && 'border-green-strong font-bold text-green-strong')}>{done && '✓'}</span>}{renderInline(task ? task[2] : lines[i].text, `${prefix}-${i}`)}</li>)
    i++
  }
  const Tag = ordered ? 'ol' : 'ul'
  return [<Tag key={prefix} className={cn('my-1 pl-5', ordered ? 'list-decimal' : 'list-disc')}>{items}</Tag>, i]
}

// MarkdownOptions: page yazıyı okuma boyutuna çıkarır (Meydan sayfaları); diagram verilirse mermaid çitleri onunla çizilir, yoksa kod olarak kalır.
export interface MarkdownOptions { page?: boolean; diagram?: (source: string, key: string) => ReactNode }

const PAGE_HEADING = ['text-[22px] leading-8 mt-6', 'text-[19px] leading-7 mt-5', 'text-[17px] leading-6 mt-4']

// renderMarkdown metni blok öğelere çevirir.
export function renderMarkdown(source: string, options: MarkdownOptions = {}): ReactNode[] {
  const { page, diagram } = options
  const lines = source.replace(/\r\n/g, '\n').split('\n')
  const out: ReactNode[] = []
  let i = 0
  let block = 0
  while (i < lines.length) {
    const line = lines[i]
    const key = `b${block++}`
    if (line.trim() === '') { i++; continue }
    if (line.trim().startsWith('```')) {
      const code: string[] = []
      const language = line.trim().replace(/^`+/, '').trim().toLowerCase()
      i++
      while (i < lines.length && !lines[i].trim().startsWith('```')) code.push(lines[i++])
      i++
      if (diagram && language === 'mermaid') { out.push(diagram(code.join('\n'), key)); continue }
      out.push(<pre key={key} className={cn('my-1.5 overflow-auto rounded-md border border-line bg-inset p-2.5 font-mono text-[12px] leading-[1.55] whitespace-pre', page && 'my-3 p-3.5 text-[14px]')}>{code.join('\n')}</pre>)
      continue
    }
    const heading = /^(#{1,6})\s+(.*)$/.exec(line)
    if (heading) {
      out.push(<div key={key} className={cn('mt-2.5 mb-1 font-semibold text-strong', heading[1].length <= 2 ? 'text-[14px]' : 'text-[13px]', page && 'mb-1.5 first:mt-0', page && PAGE_HEADING[Math.min(heading[1].length, 3) - 1])} role="heading" aria-level={Math.min(6, heading[1].length + 2)}>{renderInline(heading[2], key)}</div>)
      i++
      continue
    }
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) { out.push(<hr key={key} className="my-2 border-line" />); i++; continue }
    if (TABLE_ROW.test(line) && i + 1 < lines.length && isSeparator(lines[i + 1])) {
      const head = cells(line)
      const rows: string[][] = []
      i += 2
      while (i < lines.length && lines[i].trim() !== '' && TABLE_ROW.test(lines[i])) rows.push(cells(lines[i++]))
      out.push(<div key={key} className={cn('my-1.5 overflow-auto print:overflow-visible', page && 'my-3')}><table className={cn('w-full border-collapse text-[12px]', page && 'text-[15px] leading-[22px] [&_td]:px-3 [&_td]:py-2 [&_th]:px-3 [&_th]:py-2')}><thead><tr>{head.map((cell, c) => <th key={c} className="border border-line bg-table px-2 py-1 text-left font-semibold">{renderInline(cell, `${key}h${c}`)}</th>)}</tr></thead><tbody>{rows.map((row, r) => <tr key={r}>{row.map((cell, c) => <td key={c} className="border border-line px-2 py-1 align-top">{renderInline(cell, `${key}r${r}c${c}`)}</td>)}</tr>)}</tbody></table></div>)
      continue
    }
    if (LIST_LINE.test(line)) {
      const items: ListLine[] = []
      while (i < lines.length) {
        const m = LIST_LINE.exec(lines[i])
        if (m) { items.push({ depth: Math.floor(m[1].replace(/\t/g, '  ').length / 2), ordered: /\d/.test(m[2]), text: m[3] }); i++ }
        else if (lines[i].trim() !== '' && /^\s+\S/.test(lines[i]) && items.length) { items[items.length - 1].text += ` ${lines[i].trim()}`; i++ }
        else break
      }
      const base = Math.min(...items.map(item => item.depth))
      out.push(renderList(items.map(item => ({ ...item, depth: item.depth - base })), 0, 0, key)[0])
      continue
    }
    if (line.startsWith('>')) {
      const quote: string[] = []
      while (i < lines.length && lines[i].startsWith('>')) quote.push(lines[i++].replace(/^>\s?/, ''))
      out.push(<blockquote key={key} className="my-1.5 border-l-[3px] border-line-strong pl-3 text-muted">{renderMarkdown(quote.join('\n'), options)}</blockquote>)
      continue
    }
    const paragraph: string[] = []
    while (i < lines.length && lines[i].trim() !== '' && !lines[i].trim().startsWith('```') && !LIST_LINE.test(lines[i]) && !/^#{1,6}\s/.test(lines[i]) && !lines[i].startsWith('>') && !(TABLE_ROW.test(lines[i]) && i + 1 < lines.length && isSeparator(lines[i + 1]))) paragraph.push(lines[i++])
    out.push(<p key={key} className={page ? 'my-2.5' : 'my-1'}>{paragraph.map((text, n) => <span key={n}>{n > 0 && <br />}{renderInline(text, `${key}-${n}`)}</span>)}</p>)
  }
  return out
}

// Markdown madde kaydı, not ve konuşma metinlerini güvenle çizer (dangerouslySetInnerHTML kullanılmaz).
export function Markdown({ text, className, ...options }: { text: string; className?: string } & MarkdownOptions) {
  return <div className={cn('text-[12px] leading-[1.6] [overflow-wrap:anywhere]', className)} data-testid="markdown">{renderMarkdown(text, options)}</div>
}
