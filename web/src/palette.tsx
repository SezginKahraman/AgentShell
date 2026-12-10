import { Diamond, FileSearch, FileText, FlaskConical, GitMerge, Hammer, Link2, Pencil, Server, Users } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from './ui'

// Madde sayfasının tek renk paleti: grafik düğümleri, Linkler simgeleri, Yolculuk şeritleri ve Aktivite satırları aynı türü aynı renkle çizer.
// Renkler Wingie belirteçlerindendir (index.css); turuncu, indigo ve lacivert bu iş için eklendi.

export type NodeType = 'item' | 'jira' | 'git' | 'chat' | 'build' | 'doc' | 'analysis' | 'test' | 'external' | 'neutral'

export interface NodeStyle {
  label: string
  // box düğüm kartının sınıfları (zemin, kenar, metin); soft/text küçük simge kutusu ve çiplerdir; bar sol çubuk rengi.
  box: string
  // ring simge kutusunun ince kenarıdır (Aktivite satırlarında türü gösterir).
  ring: string
  soft: string
  text: string
  bar: string
}

export const NODE_STYLES: Record<NodeType, NodeStyle> = {
  item: { label: 'Madde', box: 'border-navy bg-navy text-white', ring: 'ring-navy', soft: 'bg-navy text-white', text: 'text-white', bar: 'bg-navy' },
  jira: { label: 'Jira', box: 'border-blue-border bg-blue-soft text-strong', ring: 'ring-blue-border', soft: 'bg-blue-soft text-blue-text', text: 'text-blue-text', bar: 'bg-blue' },
  git: { label: 'Git · GitLab', box: 'border-green-border bg-green-soft text-strong', ring: 'ring-green-border', soft: 'bg-green-soft text-green-strong', text: 'text-green-strong', bar: 'bg-accent' },
  chat: { label: 'Chat · Claude Code', box: 'border-orange-border bg-orange-soft text-strong', ring: 'ring-orange-border', soft: 'bg-orange-soft text-orange-text', text: 'text-orange-text', bar: 'bg-orange' },
  build: { label: 'Build · Jenkins', box: 'border-indigo-border bg-indigo-soft text-strong', ring: 'ring-indigo-border', soft: 'bg-indigo-soft text-indigo-text', text: 'text-indigo-text', bar: 'bg-indigo' },
  doc: { label: 'Doküman · kaynak', box: 'border-line bg-raised text-strong', ring: 'ring-line', soft: 'bg-chip text-secondary', text: 'text-secondary', bar: 'bg-line-strong' },
  analysis: { label: 'Analiz', box: 'border-purple-border bg-purple-soft text-strong', ring: 'ring-purple-border', soft: 'bg-purple-soft text-purple-text', text: 'text-purple-text', bar: 'bg-purple' },
  test: { label: 'Test', box: 'border-teal-border bg-teal-soft text-strong', ring: 'ring-teal-border', soft: 'bg-teal-soft text-teal-text', text: 'text-teal-text', bar: 'bg-teal' },
  external: { label: 'Dış · bloklayan', box: 'border-red bg-red-soft text-strong border-2', ring: 'ring-red-border', soft: 'bg-red-soft text-red-text', text: 'text-red-text', bar: 'bg-red' },
  neutral: { label: 'Diğer', box: 'border-line bg-surface text-strong', ring: 'ring-line', soft: 'bg-chip text-muted', text: 'text-muted', bar: 'bg-line-strong' },
}

// boxClass düğüm kartının sınıflarıdır; blocked açıksa türün zemini kalır, kenar kırmızı ve kalın olur (bloklayan her türde kırmızı çerçeve taşır).
export function boxClass(type: NodeType, blocked = false): string {
  const box = NODE_STYLES[type].box
  return blocked ? `${box.split(' ').filter(token => !token.startsWith('border-')).join(' ')} border-2 border-red` : box
}

// typeOfRef bir linkin türünü palete eşler: Jira mavi, MR yeşil, build ve ortam indigo, analiz mor, dış kırmızı, doküman/snippet/diğer gri.
export function typeOfRef(kind: string): NodeType {
  switch (kind) {
    case 'jira': return 'jira'
    case 'mr': return 'git'
    case 'build': case 'env': return 'build'
    case 'analysis': return 'analysis'
    case 'external': return 'external'
    default: return 'doc'
  }
}

// typeOfEvent bir etkinlik olayının türünü palete eşler (Aktivite satırı simgesi ve rengi).
export function typeOfEvent(kind: string): NodeType {
  switch (kind) {
    case 'commit': case 'push': case 'mr': case 'pipeline': case 'tag': return 'git'
    case 'deploy': return 'build'
    case 'jira_transition': return 'jira'
    case 'item_update': return 'chat'
    case 'test_run': case 'browser_test': return 'test'
    default: return 'neutral'
  }
}

// ClaudeMark Claude'un kıvılcım (yıldız ışını) işaretinin sade bir çizimidir: merkezden uzayan, uzunlukları değişen sekiz yuvarlak uçlu ışın.
export function ClaudeMark({ className }: { className?: string }) {
  const rays = [[0, 11], [45, 8], [90, 11], [135, 8], [180, 11], [225, 8], [270, 11], [315, 8]]
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" className={className} aria-hidden="true" data-testid="claude-mark">
    {rays.map(([angle, length]) => {
      const rad = (angle * Math.PI) / 180
      return <line key={angle} x1={12 + Math.cos(rad) * 2.5} y1={12 + Math.sin(rad) * 2.5} x2={12 + Math.cos(rad) * length} y2={12 + Math.sin(rad) * length} />
    })}
  </svg>
}

const ICONS: Record<NodeType, ReactNode> = {
  item: <Diamond />, jira: <Diamond />, git: <GitMerge />, chat: <ClaudeMark />, build: <Hammer />, doc: <FileText />, analysis: <FileSearch />, test: <FlaskConical />, external: <Users />, neutral: <Server />,
}

// TypeIcon türün simgesidir; boyutu çağıran verir (size-4 vb.).
export function typeIcon(type: NodeType): ReactNode { return ICONS[type] }

// eventIcon Aktivite satırı simgesi: olay türüne göre; test ve sınıfsız olaylar için deney şişesi ya da sunucu.
export function eventIcon(kind: string): ReactNode {
  switch (kind) {
    case 'test_run': case 'browser_test': return <FlaskConical />
    case 'item_update': return <Pencil />
    case 'activity': return <Link2 />
    default: return ICONS[typeOfEvent(kind)]
  }
}

// PaletteLegend tür renklerinin çip sırasıdır (grafiğin göstergesi).
export function PaletteLegend({ types = ['jira', 'git', 'chat', 'build', 'doc', 'analysis', 'external'] as NodeType[] }: { types?: NodeType[] }) {
  return <ul className="m-0 flex list-none flex-wrap items-center gap-1.5 p-0" aria-label="Düğüm renkleri" data-testid="palette-legend">
    {types.map(type => <li key={type} data-testid={`palette-${type}`} className={cn('inline-flex h-6 items-center gap-1.5 rounded-full px-2 text-[11px] font-semibold [&_svg]:size-3', NODE_STYLES[type].soft)}>{ICONS[type]}{NODE_STYLES[type].label}</li>)}
  </ul>
}
