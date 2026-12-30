import { Bug, Clock, Database, Diamond, FileSearch, FileText, FlaskConical, Flag, GitMerge, Hammer, Link2, Lock, Pencil, Rocket, Server, ShieldCheck, Users } from 'lucide-react'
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
  chat: { label: 'Sohbet · Claude Code', box: 'border-orange-border bg-orange-soft text-strong', ring: 'ring-orange-border', soft: 'bg-orange-soft text-orange-text', text: 'text-orange-text', bar: 'bg-orange' },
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
    case 'item_update': case 'permission_mode': return 'chat'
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
    case 'permission_mode': return <ShieldCheck />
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


// ---- Link rengi, simgesi ve türü (ref.color / ref.icon / ref.type) ----
// Renk ve simge KAPALI adlardır (hex yok); sunucu da aynı listeyi doğrular (domain.RefColors, RefIcons). Boşsa türe göre varsayılan, o da yoksa kind'ın rengi.

export const REF_COLORS = ['blue', 'green', 'orange', 'purple', 'red', 'grey', 'teal', 'amber', 'pink', 'indigo'] as const
export type RefColor = (typeof REF_COLORS)[number]
export const REF_ICONS = ['db', 'rocket', 'test', 'bug', 'doc', 'link', 'flag', 'lock', 'clock'] as const
export type RefIcon = (typeof REF_ICONS)[number]

export const REF_COLOR_LABEL: Record<RefColor, string> = { blue: 'Mavi', green: 'Yeşil', orange: 'Turuncu', purple: 'Mor', red: 'Kırmızı', grey: 'Gri', teal: 'Turkuaz', amber: 'Sarı', pink: 'Pembe', indigo: 'İndigo' }
export const REF_ICON_LABEL: Record<RefIcon, string> = { db: 'Veritabanı', rocket: 'Roket', test: 'Test', bug: 'Hata', doc: 'Doküman', link: 'Link', flag: 'Bayrak', lock: 'Kilit', clock: 'Saat' }

// edge kartın sol kenar rengidir (dolu renk: açık zeminler birbirine yakın, tür uzaktan bununla ayrılır).
export interface ColorStyle { box: string; soft: string; edge: string }
export const COLOR_STYLES: Record<RefColor, ColorStyle> = {
  blue: { box: 'border-blue-border bg-blue-soft text-strong', soft: 'bg-blue-soft text-blue-text', edge: 'border-l-blue' },
  green: { box: 'border-green-border bg-green-soft text-strong', soft: 'bg-green-soft text-green-strong', edge: 'border-l-accent' },
  orange: { box: 'border-orange-border bg-orange-soft text-strong', soft: 'bg-orange-soft text-orange-text', edge: 'border-l-orange' },
  purple: { box: 'border-purple-border bg-purple-soft text-strong', soft: 'bg-purple-soft text-purple-text', edge: 'border-l-purple' },
  red: { box: 'border-red-border bg-red-soft text-strong', soft: 'bg-red-soft text-red-text', edge: 'border-l-red' },
  grey: { box: 'border-line bg-raised text-strong', soft: 'bg-chip text-secondary', edge: 'border-l-line-strong' },
  teal: { box: 'border-teal-border bg-teal-soft text-strong', soft: 'bg-teal-soft text-teal-text', edge: 'border-l-teal' },
  amber: { box: 'border-amber-border bg-amber-soft text-strong', soft: 'bg-amber-soft text-amber-text', edge: 'border-l-amber' },
  pink: { box: 'border-pink-border bg-pink-soft text-strong', soft: 'bg-pink-soft text-pink-text', edge: 'border-l-pink' },
  indigo: { box: 'border-indigo-border bg-indigo-soft text-strong', soft: 'bg-indigo-soft text-indigo-text', edge: 'border-l-indigo' },
}

const REF_ICON_NODES: Record<RefIcon, ReactNode> = {
  db: <Database />, rocket: <Rocket />, test: <FlaskConical />, bug: <Bug />, doc: <FileText />, link: <Link2 />, flag: <Flag />, lock: <Lock />, clock: <Clock />,
}

// TYPE_RULES tür adında geçen kelimeye göre varsayılan renk ve simgedir; ilk uyan kazanır. Jira'nın kendi adları ("BE Technical Task", "Sub Test Execution")
// ve ajanların yazdıkları ("SQL Request", "Deployment") aynı kurallardan geçer, ajan renk ya da simge vermek zorunda kalmaz.
const TYPE_RULES: [RegExp, { color: RefColor; icon?: RefIcon }][] = [
  [/\b(security|güvenlik)/, { color: 'pink', icon: 'lock' }],
  [/\bepic\b|\bepik\b/, { color: 'purple', icon: 'flag' }],
  [/\bsql\b/, { color: 'amber', icon: 'db' }],
  [/\btest\b/, { color: 'teal', icon: 'test' }],
  [/\b(bug|problem|hata)\b/, { color: 'red', icon: 'bug' }],
  [/\bdeployment\b/, { color: 'indigo', icon: 'rocket' }],
  [/\b(devops|system)\b/, { color: 'indigo' }],
  [/\bstory\b/, { color: 'green', icon: 'doc' }],
  [/\btask\b/, { color: 'blue' }],
]
const typeRule = (type?: string) => { const name = (type ?? '').trim().toLowerCase(); return name ? TYPE_RULES.find(([pattern]) => pattern.test(name))?.[1] : undefined }

export interface RefLook { kind: string; url?: string; type?: string; color?: string; icon?: string; issue_type?: string }
// isJiraComment link bir işin kendisi değil altındaki bir yorumsa doğrudur: işin türünü taşımaz, yoksa epiğin yorumu da epik görünür.
const isJiraComment = (ref: RefLook) => ref.kind === 'jira' && /[?&]focusedCommentId=/.test(ref.url ?? '')
// refTypeName linkin rozetinde yazan türdür: elle yazılan, yorum, Jira'daki tür; bilinmiyorsa undefined.
export const refTypeName = (ref: RefLook): string | undefined => ref.type?.trim() || (isJiraComment(ref) ? 'Yorum' : ref.issue_type) || undefined
const typeDefault = (ref: RefLook): { color: RefColor; icon?: RefIcon } | undefined => typeRule(ref.type) ?? (isJiraComment(ref) ? { color: 'grey', icon: 'doc' } : typeRule(ref.issue_type))
const isColor = (value?: string): value is RefColor => !!value && (REF_COLORS as readonly string[]).includes(value)
const isIcon = (value?: string): value is RefIcon => !!value && (REF_ICONS as readonly string[]).includes(value)

// refAppearance bir linkin düğüm sınıfını, simge kutusu sınıfını, sol kenar rengini ve simgesini söyler: açık renk/simge önce, sonra türün varsayılanı, sonra kind'ın paleti.
export function refAppearance(ref: RefLook, blocked = false): { className: string; soft: string; edge?: string; icon: ReactNode } {
  const base = typeOfRef(ref.kind)
  const byType = typeDefault(ref)
  const color = isColor(ref.color) ? ref.color : byType?.color
  const iconName = isIcon(ref.icon) ? ref.icon : byType?.icon
  const className = color ? (blocked ? `${COLOR_STYLES[color].box.split(' ').filter(token => !token.startsWith('border-')).join(' ')} border-2 border-red` : `${COLOR_STYLES[color].box}`) : boxClass(base, blocked)
  return { className, soft: color ? COLOR_STYLES[color].soft : NODE_STYLES[base].soft, edge: color && COLOR_STYLES[color].edge, icon: iconName ? REF_ICON_NODES[iconName] : ICONS[base] }
}
