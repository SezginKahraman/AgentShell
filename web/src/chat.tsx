import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Check, ChevronLeft, ChevronRight, Copy, MessageSquarePlus, Monitor, Moon, Send, ShieldQuestion, Square, SquareArrowOutUpRight, Sun, X } from 'lucide-react'
import { agentTitle, clientLabel, stateText } from './agents'
import { inApp, openInApp, openLabel } from './chatApp'
import type { AgentShellApi } from './api/client'
import { whileVisible } from './api/eventStream'
import { AttachButton, AttachmentTray, DropHint, MessageFiles, splitFiles, takesFiles, useAttachments, withFiles } from './attachments'
import type { Attachments } from './attachments'
import { pickFolder } from './agentRequest'
import type { AgentRequest } from './agentRequest'
import { isChatMode, ModeMenu } from './chatMode'
import { SessionPanel } from './chatPanel'
import { AgentRail, PANEL_KEY, RAIL_KEY, railBadge, readFlag, useMediaQuery, writeFlag } from './chatRail'
import { Markdown } from './markdown'
import { ModalClose } from './modalClose'
import type { UntrackFn } from './untrack'
import type { AgentSession, ChatApproval, ChatCapabilities, ChatDecision, ChatEvent, ChatFolders, ChatMessage, ChatMode, ChatState, ChatToolCall, ChatToolResult } from './types'
import { StarButton } from './favorites'
import { button, buttonDanger, buttonPrimary, buttonSmall, card, cn, field, fieldSmall, modalControl, modalCopy, modalFoot, modalIcon, modalIconSafe, modalLabel, modalScrim, modalShell, modalTitle, rowDivider } from './ui'

// ---- Saf yardımcılar (testler bunları doğrudan çağırır) ----

export const EMPTY_CHAT_STATE: ChatState = { running: false, turn: false, pending_approvals: [] }

// resumeCommand terminalde aynı konuşmayı açmak için yazılacak komuttur.
export const resumeCommand = (agent: Pick<AgentSession, 'id'>) => `claude --resume ${agent.id}`


// activeElsewhere konuşmanın AgentShell dışında (VS Code, Claude Desktop, terminal) sürdüğünü söyler (tek yazıcı kuralı). Yazma alanı AgentShell konuşmayı çalıştırıyorsa (bizim süreç açık)
// ya da konuşma bittiyse / uykuya daldıysa açıktır. Panelden başlatılmış (web_run) konuşmada, süreci AgentShell'in kapattığı (boşta) hâl de yazılabilirdir: yalnız
// çalışıyor ya da onay bekliyor görünen konuşma başka yerde sayılır. Panelden başlatılmamış konuşmada kendi penceresinde bekleyen (sırada sende) hâl de "başka yerde açık"tır.
// stateKnown false iken (sunucudan henüz durum gelmedi) uyarı gösterilmez.
export function activeElsewhere(agent: Pick<AgentSession, 'effective_state' | 'web_run'>, state: ChatState | null, stateKnown = true): boolean {
  if (!stateKnown || state?.running) return false
  if (agent.effective_state === 'ended' || agent.effective_state === 'dormant') return false
  if (agent.web_run) return agent.effective_state === 'working' || agent.effective_state === 'needs_approval'
  return true
}

// LiveItem sayfa açıkken akıştan gelen satırdır; konuşma dosyasına yazılana dek geçici olarak gösterilir.
export type LiveItem =
  | { key: string; at: string; kind: 'user'; text: string }
  | { key: string; at: string; kind: 'assistant'; text: string; sidechain?: boolean }
  | { key: string; at: string; kind: 'tool'; tool: ChatToolCall; sidechain?: boolean }
  | { key: string; at: string; kind: 'result'; isError: boolean; reason?: string }
  | { key: string; at: string; kind: 'note'; text: string; error?: boolean }

export interface LiveModel {
  items: LiveItem[]
  state: ChatState
  // tool_use_id -> sonuç: akıştan gelen sonuçlar kendi çağrılarının satırına bu eşlemeyle bağlanır.
  results: Record<string, ChatToolResult>
}

export const emptyLive = (): LiveModel => ({ items: [], state: EMPTY_CHAT_STATE, results: {} })

let liveCounter = 0
const liveKey = () => `live-${++liveCounter}`

// applyChatEvent akıştan gelen bir olayı canlı modele uygular (saf: yeni model döner).
export function applyChatEvent(model: LiveModel, event: ChatEvent): LiveModel {
  const at = event.at
  switch (event.type) {
    case 'state':
      return event.state ? { ...model, state: event.state } : model
    case 'assistant':
      return event.text ? { ...model, items: [...model.items, { key: liveKey(), at, kind: 'assistant', text: event.text, sidechain: event.sidechain }] } : model
    case 'tool_use':
      return event.tool ? { ...model, items: [...model.items, { key: liveKey(), at, kind: 'tool', tool: event.tool, sidechain: event.sidechain }] } : model
    case 'tool_result':
      return event.result ? { ...model, results: { ...model.results, [event.result.tool_use_id]: event.result } } : model
    case 'approval': {
      if (!event.approval) return model
      const pending = model.state.pending_approvals.filter(item => item.request_id !== event.approval?.request_id)
      return { ...model, state: { ...model.state, running: true, turn: true, pending_approvals: [...pending, event.approval] } }
    }
    case 'approval_done':
      return { ...model, state: { ...model.state, pending_approvals: model.state.pending_approvals.filter(item => item.request_id !== event.request_id) } }
    case 'result':
      return {
        ...model,
        items: [...model.items, { key: liveKey(), at, kind: 'result', isError: !!event.is_error, reason: event.terminal_reason }],
        state: { ...model.state, turn: false },
      }
    case 'exit':
      return {
        ...model,
        items: event.error ? [...model.items, { key: liveKey(), at, kind: 'note', text: `Süreç çıktı: ${event.error}`, error: true }] : model.items,
        state: event.state ?? { ...model.state, running: false, turn: false, pending_approvals: [] },
      }
    case 'interrupted':
      return { ...model, items: [...model.items, { key: liveKey(), at, kind: 'note', text: 'Tur durduruldu' }] }
    default:
      return model
  }
}

// ChatRow ekranda gösterilen tek bir satırdır: geçmişteki mesaj, canlı satır ya da katlanmış alt ajan çalışması.
export type ChatRow =
  | { key: string; type: 'user' | 'assistant'; text: string; at: string }
  | { key: string; type: 'tool'; tool: ChatToolCall; result?: ChatToolResult; at: string }
  | { key: string; type: 'divider'; text: string }
  | { key: string; type: 'subagent'; steps: ChatRow[] }
  | { key: string; type: 'result'; isError: boolean; reason?: string; at: string }
  | { key: string; type: 'note'; text: string; error?: boolean; at: string }

const messageRow = (message: ChatMessage, results: Record<string, ChatToolResult>): ChatRow | null => {
  switch (message.role) {
    case 'user': case 'assistant': return { key: message.uuid, type: message.role, text: message.text ?? '', at: message.at }
    case 'tool': return message.tool ? { key: message.uuid, type: 'tool', tool: message.tool, result: message.result ?? results[message.tool.id], at: message.at } : null
    case 'divider': return { key: message.uuid, type: 'divider', text: message.text || 'Konuşma sıkıştırıldı' }
    default: return null
  }
}

const liveRow = (item: LiveItem, results: Record<string, ChatToolResult>): ChatRow => {
  switch (item.kind) {
    case 'tool': return { key: item.key, type: 'tool', tool: item.tool, result: results[item.tool.id], at: item.at }
    case 'result': return { key: item.key, type: 'result', isError: item.isError, reason: item.reason, at: item.at }
    case 'note': return { key: item.key, type: 'note', text: item.text, error: item.error, at: item.at }
    default: return { key: item.key, type: item.kind, text: item.text, at: item.at }
  }
}

// buildRows geçmişi ve canlı satırları tek listeye çevirir; ardışık alt ajan (sidechain) satırları tek katlanmış satırda toplanır.
export function buildRows(history: ChatMessage[], live: LiveModel): ChatRow[] {
  const flat: { row: ChatRow; sidechain: boolean }[] = []
  for (const message of history) {
    const row = messageRow(message, live.results)
    if (row) flat.push({ row, sidechain: !!message.sidechain })
  }
  for (const item of live.items) flat.push({ row: liveRow(item, live.results), sidechain: item.kind === 'assistant' || item.kind === 'tool' ? !!item.sidechain : false })
  const rows: ChatRow[] = []
  for (const { row, sidechain } of flat) {
    if (!sidechain) { rows.push(row); continue }
    const last = rows[rows.length - 1]
    if (last?.type === 'subagent') last.steps.push(row)
    else rows.push({ key: `sub-${row.key}`, type: 'subagent', steps: [row] })
  }
  return rows
}

// ---- Araç özeti ----

const APP_NAMES: Record<string, string> = { agentshell: 'AgentShell', jira: 'Jira', playwright: 'Playwright', jenkins: 'Jenkins', graylog: 'Graylog', sonarqube: 'SonarQube', notediscovery: 'NoteDiscovery', paperclip: 'Paperclip' }
const APP_NOISE = new Set(['weg', 'plugin', 'claude', 'ai'])

// toolApp aracın hangi uygulamaya ait olduğunu söyler: yerleşik araçlar adıyla (Bash, Edit), MCP araçları sunucu adıyla (mcp__weg-jira__x -> Jira).
export function toolApp(name: string): string {
  const mcp = /^mcp__(.+?)__/.exec(name)
  if (!mcp) return name
  const words = mcp[1].split(/[-_]/).filter(Boolean).filter((word, index, all) => word.toLowerCase() !== all[index - 1]?.toLowerCase()).filter(word => !APP_NOISE.has(word.toLowerCase()))
  const joined = words.join(' ')
  return APP_NAMES[joined.toLowerCase()] ?? (joined.charAt(0).toUpperCase() + joined.slice(1) || name)
}

// toolWhat satırdaki kısa kod metnidir: MCP araçlarında işlev adı ve özet, diğerlerinde girdi özeti.
export function toolWhat(tool: ChatToolCall): string {
  const fn = /^mcp__.+?__(.+)$/.exec(tool.name)?.[1]
  return [fn, tool.input_summary].filter(Boolean).join(' ')
}

export interface ToolEntry { tool: ChatToolCall; result?: ChatToolResult }
export type DisplayRow = ChatRow | { key: string; type: 'tools'; tools: ToolEntry[] }

// groupTools ardışık araç satırlarını tek özet satırında toplar ("4 araç kullandı · Bash, Jira"); anahtar grubun ilk aracından gelir, grup büyürken açık/kapalı durumu korunur.
export function groupTools(rows: ChatRow[]): DisplayRow[] {
  const out: DisplayRow[] = []
  for (const row of rows) {
    if (row.type !== 'tool') { out.push(row); continue }
    const last = out[out.length - 1]
    const entry = { tool: row.tool, result: row.result }
    if (last?.type === 'tools') last.tools.push(entry)
    else out.push({ key: `tools-${row.key}`, type: 'tools', tools: [entry] })
  }
  return out
}

export const toolSummaryText = (tools: ToolEntry[]) => {
  const apps = [...new Set(tools.map(entry => toolApp(entry.tool.name)))]
  return `${tools.length} araç kullandı · ${apps.slice(0, 4).join(', ')}${apps.length > 4 ? ` +${apps.length - 4}` : ''}`
}

// ---- Parçalar ----

const clock = (iso: string) => new Date(iso).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })

const toText = (value: unknown) => typeof value === 'string' ? value : JSON.stringify(value, null, 2)

// ToolDetail tek aracın satırıdır: uygulama, kısa kod, durum; açılınca girdi ve sonuç.
function ToolDetail({ tool, result }: ToolEntry) {
  return <details className="group text-[13px] leading-5 text-secondary" data-testid={`chat-tool-${tool.id}`}>
    <summary className="flex cursor-pointer list-none items-center gap-2 py-0.5 [&::-webkit-details-marker]:hidden">
      <strong className="shrink-0 font-bold text-strong">{toolApp(tool.name)}</strong>
      <code className="min-w-0 flex-1 truncate font-mono text-[12px]">{toolWhat(tool)}</code>
      {result
        ? <span className={cn('shrink-0 font-bold', result.is_error ? 'text-red-text' : 'text-green-strong')} aria-label={result.is_error ? 'hata' : 'tamam'} data-testid="chat-tool-mark">{result.is_error ? '✗' : '✓'}</span>
        : <span className="shrink-0 text-[12px] text-muted" data-testid="chat-tool-mark">çalışıyor</span>}
    </summary>
    <div className="mt-1 mb-1.5">
      {tool.input !== undefined && <pre className="m-0 max-h-48 overflow-auto rounded-lg bg-inset p-2.5 font-mono text-[12px] whitespace-pre-wrap [overflow-wrap:anywhere]">{toText(tool.input)}</pre>}
      {result && <pre className={cn('m-0 mt-2 max-h-48 overflow-auto rounded-lg bg-inset p-2.5 font-mono text-[12px] whitespace-pre-wrap [overflow-wrap:anywhere]', result.is_error && 'text-red-text')} data-testid="chat-tool-result">{result.preview}{result.truncated ? '\n…' : ''}</pre>}
    </div>
  </details>
}

// ToolSummary ardışık araç çağrılarının kapalı özetidir; açılınca her aracın satırı ✓/✗ ile listelenir.
function ToolSummary({ tools }: { tools: ToolEntry[] }) {
  const [open, setOpen] = useState(false)
  return <div className="flex flex-col gap-2" data-testid="chat-tools">
    <button type="button" aria-expanded={open} className="flex cursor-pointer items-center gap-2 self-start rounded-lg border-0 bg-transparent py-1.5 pr-2.5 pl-1.5 text-[13px] text-muted hover:bg-hover" data-testid="chat-tools-toggle" onClick={() => setOpen(value => !value)}>
      <ChevronRight className={cn('size-3.5 transition-transform', open && 'rotate-90')} aria-hidden="true" />{toolSummaryText(tools)}
    </button>
    {open && <ol className="m-0 -mt-1 ml-3 flex list-none flex-col gap-1 border-l-2 border-line-soft py-0 pl-7" data-testid="chat-tools-list">
      {tools.map(entry => <li key={entry.tool.id}><ToolDetail {...entry} /></li>)}
    </ol>}
  </div>
}

// Asistan metni makale tipografisidir (16/28): başlıklar, listeler ve kod aynı ölçekte.
const ARTICLE = 'text-[16px] leading-7 text-strong [&_[role=heading]]:mt-2 [&_[role=heading]]:mb-0 [&_[role=heading]]:text-[16px] [&_[role=heading]]:leading-[26px] [&_[role=heading]]:font-bold [&_p]:my-0 [&_table]:text-[14px] [&_pre]:text-[13px] [&_pre]:leading-6 [&>*+*]:mt-3.5 [&_ul]:flex [&_ul]:flex-col [&_ul]:gap-1.5 [&_ol]:flex [&_ol]:flex-col [&_ol]:gap-2 [&_ul]:pl-[22px] [&_ol]:pl-[22px]'

function RowView({ row }: { row: DisplayRow }) {
  switch (row.type) {
    case 'user': {
      const { text, files } = splitFiles(row.text)
      return <div className="flex" data-testid="chat-user"><div className="max-w-[86%] rounded-r-xl border-l-[3px] border-blue bg-blue-soft px-4 py-2.5">{text && <Markdown text={text} className="text-[15px] leading-6 text-strong" />}<MessageFiles files={files} /><span className="mt-1 block text-[11px] text-muted">{clock(row.at)}</span></div></div>
    }
    case 'assistant':
      return <article data-testid="chat-assistant"><Markdown text={row.text} className={ARTICLE} /></article>
    case 'tool':
      return <ToolSummary tools={[{ tool: row.tool, result: row.result }]} />
    case 'tools':
      return <ToolSummary tools={row.tools} />
    case 'divider':
      return <div className="flex items-center gap-3 py-1 text-[12px] text-muted" data-testid="chat-divider"><span className={cn('h-px flex-1 bg-line-soft')} />{row.text}<span className="h-px flex-1 bg-line-soft" /></div>
    case 'subagent':
      return <details className="rounded-[10px] border border-dashed border-line px-3.5 py-2 text-[13px] text-muted" data-testid="chat-subagent"><summary className="cursor-pointer">alt ajan çalışması · {row.steps.length} adım</summary><div className="mt-2 grid gap-2">{groupTools(row.steps).map(step => <RowView key={step.key} row={step} />)}</div></details>
    case 'result':
      return <div className={cn('flex items-center gap-2 text-[12px]', row.isError ? 'text-red-text' : 'text-muted')} data-testid="chat-result"><span className="h-px flex-1 bg-line-soft" /><span>{row.isError ? `Tur hatayla bitti${row.reason ? ` (${row.reason})` : ''}` : 'Tur bitti'}</span><span className="h-px flex-1 bg-line-soft" /></div>
    default:
      return <div className={cn('text-center text-[12px]', row.error ? 'text-red-text' : 'text-muted')} data-testid="chat-note">{row.text}</div>
  }
}

// ApprovalCard bekleyen bir izin isteğidir: İzin ver / Reddet (isteğe bağlı gerekçe) ya da AskUserQuestion seçenekleri.
export function ApprovalCard({ approval, onDecide }: { approval: ChatApproval; onDecide: (decision: ChatDecision) => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [reason, setReason] = useState('')
  const [answers, setAnswers] = useState<Record<string, string[]>>({})
  const questions = approval.questions ?? []
  const decide = async (decision: ChatDecision) => {
    setBusy(true); setError('')
    try { await onDecide(decision) } catch (e) { setError(e instanceof Error ? e.message : 'Karar gönderilemedi'); setBusy(false) }
  }
  const pick = (question: string, label: string, multi: boolean) => setAnswers(current => {
    const chosen = current[question] ?? []
    if (!multi) return { ...current, [question]: [label] }
    return { ...current, [question]: chosen.includes(label) ? chosen.filter(item => item !== label) : [...chosen, label] }
  })
  const answered = questions.length > 0 && questions.every(question => (answers[question.question] ?? []).length > 0)
  const submitAnswers = () => decide({ behavior: 'allow', answers: Object.fromEntries(questions.map(question => [question.question, (answers[question.question] ?? []).join(', ')])) })
  return <div className="rounded-xl border border-amber-border bg-amber-soft p-3.5" role="group" aria-label="İzin isteği" data-testid={`chat-approval-${approval.request_id}`}>
    <div className="flex items-center gap-2 text-[12px] font-semibold text-amber-text"><ShieldQuestion className="size-4" aria-hidden="true" />{questions.length ? 'Claude soruyor' : `İzin isteniyor · ${approval.tool_name}`}</div>
    {!questions.length && <>
      <div className="mt-1.5 font-mono text-[12px] text-strong [overflow-wrap:anywhere]" data-testid="chat-approval-summary">{approval.input_summary}</div>
      {approval.description && approval.description !== approval.input_summary && <div className="mt-1 text-[11px] text-muted">{approval.description}</div>}
      {approval.input !== undefined && <details className="mt-1.5 text-[11px] text-muted"><summary className="cursor-pointer">Ayrıntı</summary><pre className="m-0 mt-1 max-h-40 overflow-auto rounded bg-inset p-2 font-mono text-[11px] whitespace-pre-wrap [overflow-wrap:anywhere]">{toText(approval.input)}</pre></details>}
    </>}
    {questions.map(question => <fieldset key={question.question} className="m-0 mt-2 border-0 p-0" data-testid="chat-question">
      <legend className="p-0 text-[12px] font-semibold text-strong">{question.header && <span className="mr-1.5 rounded bg-inset px-1.5 py-px text-[11px] font-normal text-muted">{question.header}</span>}{question.question}</legend>
      <div className="mt-1.5 flex flex-wrap gap-1.5">{question.options.map(option => {
        const selected = (answers[question.question] ?? []).includes(option.label)
        return <button key={option.label} type="button" aria-pressed={selected} data-unsaved={selected || undefined} title={option.description} data-testid={`chat-option-${option.label}`} className={cn(button, buttonSmall, selected && buttonPrimary)} disabled={busy} onClick={() => pick(question.question, option.label, !!question.multi_select)}>{selected && <Check />}{option.label}</button>
      })}</div>
    </fieldset>)}
    <div className="mt-2.5 flex flex-wrap items-center gap-2">
      {questions.length
        ? <button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid="chat-answer" disabled={busy || !answered} onClick={() => void submitAnswers()}><Check /> Yanıtla</button>
        : <button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid="chat-allow" disabled={busy} onClick={() => void decide({ behavior: 'allow' })}><Check /> İzin ver</button>}
      <button type="button" className={cn(button, buttonSmall, buttonDanger)} data-testid="chat-deny" disabled={busy} onClick={() => void decide({ behavior: 'deny', ...(reason.trim() ? { message: reason.trim() } : {}) })}><X /> Reddet</button>
      <input className={cn(field, fieldSmall, 'min-w-40 flex-1')} placeholder="Red gerekçesi (isteğe bağlı)" aria-label="Red gerekçesi" data-testid="chat-deny-reason" value={reason} disabled={busy} onChange={event => setReason(event.target.value)} />
    </div>
    {error && <div className="mt-2 text-[12px] text-red-text" role="alert" data-testid="chat-approval-error">{error}</div>}
  </div>
}

// setChatMode, chatCapabilities ve openAgentFolder isteğe bağlıdır: yoksa izin kipi seçicisi ve klasör düğmeleri gösterilmez.
type ChatApi = Pick<AgentShellApi, 'agentMessages' | 'subscribeChat' | 'sendChat' | 'interruptChat' | 'decideChat' | 'uploadFile'> & Partial<Pick<AgentShellApi, 'setChatMode' | 'chatCapabilities' | 'openAgentFolder'>>

const HISTORY_PAGE = 40

// ChatPage bir konuşmanın sayfasıdır: geçmiş konuşma dosyasından (yukarı kaydırınca eski sayfalar), canlı olaylar akıştan gelir.
// Onaylar satır içi çözülür, Durdur turu keser; konuşma başka yerde açık görünüyorsa yazma alanı kapalıdır (tek yazıcı kuralı).
export interface ChatPageProps {
  api: ChatApi
  agent: AgentSession
  backLabel?: string
  onBack: () => void
  onDetails?: () => void
  onOpenItem?: () => void
  // Sol sütun: takipteki konuşmalar (yoksa yalnız bu konuşma), yerinde geçiş ve "Yeni sohbet".
  agents?: AgentSession[]
  onSwitch?: (id: string) => void
  onNewChat?: () => void
  // onUntrack sol listedeki hızlı "Takipten çıkar" içindir (yoksa × ve Delete yok).
  onUntrack?: UntrackFn
  // itemStatus bağlı maddenin Jira durumudur; leading dar ekranda gezinme düğmesini taşır.
  itemStatus?: string
  leading?: ReactNode
  // theme ve onToggleTheme kabuk başlığındaki tema düğmesinin aynısını sohbet üst çubuğuna koyar (aynı davranış ve saklama).
  theme?: 'light' | 'dark'
  onToggleTheme?: () => void
  now?: Date
}

// ChatView bir konuşmanın görünümüdür (geçmiş, akış, composer, üst çubuk ve panel). ChatPage onu oturum kimliğiyle anahtarlar: konuşma değişince mesajlar, sayfalama imleci,
// canlı akış aboneliği, taslak ve devam eden istekler birlikte sıfırlanır; bir önceki konuşmanın hiçbir durumu yenisine sızmaz.
function ChatView({ api, agent, backLabel = 'Ajanlar', onBack, onDetails, onOpenItem, itemStatus, leading, theme, onToggleTheme, now = new Date() }: Omit<ChatPageProps, 'agents' | 'onSwitch' | 'onNewChat' | 'onUntrack'>) {
  const [history, setHistory] = useState<ChatMessage[]>([])
  const [next, setNext] = useState('')
  const [historyError, setHistoryError] = useState('')
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [live, setLive] = useState<LiveModel>(emptyLive)
  // İlk durum olayı gelene kadar yazma alanı "başka yerde açık" diye kapatılmaz (yanlış alarm).
  const [stateKnown, setStateKnown] = useState(false)
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const [sendError, setSendError] = useState('')
  const [forced, setForced] = useState(false)
  const [modeError, setModeError] = useState('')
  const [modeBusy, setModeBusy] = useState(false)
  const [capabilities, setCapabilities] = useState<ChatCapabilities | undefined>()
  const [copied, setCopied] = useState(false)
  const scroller = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const known = useRef(new Set<string>())
  // alive görünüm kaldırıldıktan (konuşma değişti) sonra gelen yanıtların ve zamanlayıcıların hiçbir şey yazmaması içindir.
  const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => { alive.current = false } }, [])
  const id = agent.id

  const loadNewest = useCallback(async () => {
    try {
      const page = await api.agentMessages(id, undefined, HISTORY_PAGE)
      if (!alive.current) return false
      let grew = false
      for (const message of page.messages) if (!known.current.has(message.uuid)) { known.current.add(message.uuid); grew = true }
      setHistory(current => {
        const olderKept = current.filter(message => !page.messages.some(item => item.uuid === message.uuid) && page.messages.length > 0 && message.at < page.messages[0].at)
        return [...olderKept, ...page.messages]
      })
      setNext(current => current || page.next_cursor)
      setHistoryError('')
      return grew
    } catch (e) {
      if (alive.current) setHistoryError(e instanceof Error ? e.message : 'Konuşma okunamadı')
      return false
    }
  }, [api, id])

  useEffect(() => { void loadNewest() }, [loadNewest])

  // Tur bitince konuşma dosyasından yeniden okunur; yeni mesajlar geldiyse canlı satırlar çıkarılır (dosya geç yazılırsa bir kez daha denenir).
  const reconcile = useCallback((attempt = 0) => {
    window.setTimeout(() => {
      if (!alive.current) return
      void loadNewest().then(grew => {
        if (!alive.current) return
        if (grew) setLive(current => ({ ...current, items: current.items.filter(item => item.kind === 'result'), results: {} }))
        else if (attempt < 2) reconcile(attempt + 1)
      })
    }, attempt === 0 ? 600 : 1500)
  }, [loadNewest])

  useEffect(() => whileVisible(() => api.subscribeChat(id, event => {
    if (event.type === 'state') setStateKnown(true)
    setLive(current => applyChatEvent(current, event))
    if (event.type === 'result') reconcile()
  }), reconcile), [api, id, reconcile])

  const rows = useMemo(() => buildRows(history, live), [history, live])

  useEffect(() => {
    const element = scroller.current
    if (element && stick.current) element.scrollTop = element.scrollHeight
  }, [rows.length, live.state.pending_approvals.length])

  const loadOlder = useCallback(async () => {
    if (!next || loadingOlder) return
    const element = scroller.current
    const before = element?.scrollHeight ?? 0
    setLoadingOlder(true)
    try {
      const page = await api.agentMessages(id, next, HISTORY_PAGE)
      if (!alive.current) return
      page.messages.forEach(message => known.current.add(message.uuid))
      setHistory(current => [...page.messages, ...current])
      setNext(page.next_cursor)
      window.requestAnimationFrame(() => { if (element) element.scrollTop += element.scrollHeight - before })
    } catch (e) {
      // Bayat ya da geçersiz imleç: imleç bırakılır ve geçmiş sondan yeniden okunur (hata bandı gösterilmez).
      if (/imleç/i.test(e instanceof Error ? e.message : '')) { setNext(''); setHistoryError(''); void loadNewest() } else setHistoryError(e instanceof Error ? e.message : 'Eski mesajlar okunamadı')
    } finally { setLoadingOlder(false) }
  }, [api, id, next, loadingOlder, loadNewest])

  const onScroll = () => {
    const element = scroller.current
    if (!element) return
    stick.current = element.scrollHeight - element.scrollTop - element.clientHeight < 80
    if (element.scrollTop < 40) void loadOlder()
  }

  const state = live.state
  const elsewhere = activeElsewhere(agent, state, stateKnown) && !forced
  const attachments = useAttachments(file => api.uploadFile(file), { disabled: elsewhere })
  useEffect(() => { const element = scroller.current; if (element && stick.current) element.scrollTop = element.scrollHeight }, [attachments.files.length])
  const message = withFiles(text, attachments.files)
  const send = async () => {
    if (!message || attachments.uploading || sending) return
    setSending(true); setSendError('')
    try {
      await api.sendChat(id, message)
      stick.current = true
      setLive(current => ({ ...current, items: [...current.items, { key: liveKey(), at: new Date().toISOString(), kind: 'user', text: message }], state: { ...current.state, running: true, turn: true } }))
      setText(''); attachments.clear()
    } catch (e) { setSendError(e instanceof Error ? e.message : 'Mesaj gönderilemedi') } finally { setSending(false) }
  }
  const decide = (approval: ChatApproval) => async (decision: ChatDecision) => {
    await api.decideChat(id, approval.request_id, decision)
    setLive(current => ({ ...current, state: { ...current.state, pending_approvals: current.state.pending_approvals.filter(item => item.request_id !== approval.request_id) } }))
  }
  const copyResume = async () => {
    try { await navigator.clipboard.writeText(resumeCommand(agent)) } catch { /* pano kullanılamıyorsa komut yine de gösterilir */ }
    setCopied(true)
  }
  const place = inApp(agent.app)
  const cwd = agent.cwd || agent.repo_root || agent.repos?.[0]?.repo_root || ''
  // İzin kipi: akıştan gelen durum (canlı) önce, yoksa oturumda saklı kip; seçim sunucuya gider (açık süreçte CLI'ye bildirilir) ve dönen kip yazılır.
  const mode: ChatMode = isChatMode(state.mode) ? state.mode : isChatMode(agent.permission_mode) ? agent.permission_mode : 'default'
  const changeMode = async (next: ChatMode) => {
    if (!api.setChatMode || next === mode) return
    setModeBusy(true); setModeError('')
    try {
      const applied = await api.setChatMode(id, next)
      setLive(current => ({ ...current, state: { ...current.state, mode: applied } }))
    } catch (e) { setModeError(e instanceof Error ? e.message : 'İzin kipi değiştirilemedi') } finally { setModeBusy(false) }
  }
  useEffect(() => { let cancelled = false; void api.chatCapabilities?.().then(value => { if (!cancelled) setCapabilities(value) }).catch(() => undefined); return () => { cancelled = true } }, [api])

  // Sağ panel "Ayrıntılar" ile açılıp kapanır (tercih saklanır; 1200 px altında satır içi değil, üstte açılan bir katmandır ve her açılışta kapalı başlar).
  const overlay = useMediaQuery('(max-width: 1199px)')
  const [panelWide, setPanelWide] = useState(() => readFlag(PANEL_KEY, true))
  const [panelOverlay, setPanelOverlay] = useState(false)
  const panelOpen = overlay ? panelOverlay : panelWide
  const togglePanel = () => { if (overlay) setPanelOverlay(open => !open); else { setPanelWide(open => !open); writeFlag(PANEL_KEY, !panelWide) } }

  const displayRows = useMemo(() => groupTools(rows), [rows])
  const pillState = state.pending_approvals.length ? 'needs_approval' : state.turn ? 'working' : agent.effective_state
  const stateLabel = state.pending_approvals.length ? 'onay bekliyor' : state.turn ? 'çalışıyor' : stateText(agent, now)
  const badge = railBadge(pillState)
  const toneText = badge.pill.split(' ').filter(token => token.startsWith('text-')).join(' ')
  const headerButton = 'inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border-0 bg-transparent px-2.5 text-[13px] font-semibold text-secondary hover:bg-hover hover:text-strong [&_svg]:size-4'

  return <div className="relative flex min-h-0 min-w-0 flex-1" data-testid="chat-view" data-session={id}>
    <div className="flex min-w-0 flex-1 flex-col">
      <header className="flex min-h-14 flex-wrap items-center gap-x-3 gap-y-1 border-b border-line-soft px-5 py-2 max-[620px]:px-3">
        {leading}
        <button type="button" className={cn(headerButton, '-ml-2 shrink-0')} data-testid="chat-back" title={`Geri dön: ${backLabel}`} onClick={onBack}><ChevronLeft />{backLabel}</button>
        <h2 className="m-0 min-w-0 flex-[0_1_auto] truncate text-[18px] leading-7 font-bold" data-testid="chat-title" title={agentTitle(agent)}>{agentTitle(agent)}</h2>
        <StarButton kind="chat" id={id} title={agentTitle(agent)} className="-ml-2" />
        <span className={cn('inline-flex shrink-0 items-center gap-1.5 text-[13px] leading-5 font-semibold', toneText)}><span className={cn('size-[7px] rounded-full', badge.dot, badge.pulse && 'animate-pulse')} aria-hidden="true" /><span data-testid="chat-state">{stateLabel}</span></span>
        <span className="shrink-0 text-[13px] leading-5 text-muted" data-testid="chat-client">{clientLabel(agent.client)}{agent.model ? ` · ${agent.model}` : ''}</span>
        <div className="ml-auto flex items-center gap-1">
          {state.turn && <button type="button" className={cn(headerButton, 'text-red-text hover:bg-red-soft hover:text-red-text')} data-testid="chat-stop" onClick={() => void api.interruptChat(id).catch(() => undefined)}><Square /> Durdur</button>}
          {onToggleTheme && <button type="button" className={cn(headerButton, 'w-8 justify-center px-0')} aria-label={theme === 'dark' ? 'Açık temaya geç' : 'Koyu temaya geç'} title={theme === 'dark' ? 'Açık tema' : 'Koyu tema'} aria-pressed={theme === 'dark'} data-testid="chat-theme-toggle" onClick={onToggleTheme}>{theme === 'dark' ? <Sun /> : <Moon />}</button>}
          <button type="button" className={headerButton} data-testid="chat-open-vscode" onClick={() => place ? openInApp(id, agent.app) : void copyResume()} title={place ? undefined : 'Komutu panoya kopyalar'}>{place ? <SquareArrowOutUpRight /> : <Copy />} {openLabel(agent.app)}</button>
          <button type="button" className={cn(headerButton, panelOpen && 'bg-hover text-strong')} aria-pressed={panelOpen} data-testid="chat-details" onClick={togglePanel}>Ayrıntılar</button>
        </div>
      </header>
      {copied && <div className="mx-5 mt-3 rounded-lg border border-green-border bg-green-soft px-3 py-2 text-[13px] text-green-strong" role="status" data-testid="chat-resume-note">Panoya kopyalandı: <code className="font-mono">{resumeCommand(agent)}</code>{cwd && <> · klasör <code className="font-mono">{cwd}</code></>}</div>}
      <div className="flex min-h-0 flex-1">
        <main {...attachments.zone} className="relative flex min-w-0 flex-1 flex-col">
          <DropHint attachments={attachments} />
          <div ref={scroller} onScroll={onScroll} className="min-h-0 flex-1 overflow-y-auto px-8 pt-8 pb-6 max-[620px]:px-3.5 max-[620px]:pt-5" data-testid="chat-messages">
            <div className="mx-auto flex w-full max-w-[760px] flex-col gap-5">
              {next && <button type="button" className={cn(button, buttonSmall, 'self-center')} data-testid="chat-older" disabled={loadingOlder} onClick={() => void loadOlder()}>{loadingOlder ? 'Yükleniyor…' : 'Daha eski mesajlar'}</button>}
              {historyError && <div className="rounded-lg border border-amber-border bg-amber-soft p-2.5 text-[13px] text-amber-text" role="status" data-testid="chat-history-error">{historyError}</div>}
              {!rows.length && !historyError && <div className="py-10 text-center text-[13px] text-faint" data-testid="chat-empty">Henüz mesaj yok.</div>}
              {displayRows.map(row => <RowView key={row.key} row={row} />)}
              {state.pending_approvals.map(approval => <ApprovalCard key={approval.request_id} approval={approval} onDecide={decide(approval)} />)}
              {state.last_error && !state.running && <div className="text-center text-[12px] text-red-text" data-testid="chat-last-error">{state.last_error}</div>}
            </div>
          </div>
          <footer className="px-8 pb-6 max-[620px]:px-3.5 max-[620px]:pb-4">
            <div className="mx-auto flex w-full max-w-[760px] flex-col gap-2">
              {elsewhere && <div className="flex items-center gap-2 text-[12px] leading-[18px] text-muted" role="status" data-testid="chat-elsewhere">
                <Monitor className="size-4 shrink-0 text-amber-text" aria-hidden="true" />
                <span className="flex-1">Bu sohbet {place || 'başka bir pencerede'} açık görünüyor. İki yerden yazmak çakışma yaratabilir.</span>
                <button type="button" className="h-7 shrink-0 cursor-pointer rounded-md border-0 bg-transparent px-2.5 text-[12px] font-bold text-blue-text hover:bg-hover" data-testid="chat-write-anyway" onClick={() => setForced(true)}>Yine de buradan yaz</button>
              </div>}
              <div className={cn('flex flex-col gap-2 rounded-2xl px-4 py-3', elsewhere ? 'border border-line-soft bg-inset' : 'border border-line bg-surface shadow-[0_1px_2px_rgba(0,0,0,.04)] focus-within:border-blue focus-within:shadow-[0_0_0_3px_var(--blue-soft)]')}>
                <AttachmentTray attachments={attachments} />
                <textarea {...takesFiles} className="resize-none border-0 bg-transparent text-[15px] leading-[22px] text-strong outline-none placeholder:text-faint disabled:cursor-not-allowed" rows={2} placeholder={elsewhere ? 'Başka yerde açık olduğu için kapalı' : 'Mesaj yaz (Enter gönderir, Shift+Enter satır ekler)'} aria-label="Mesaj" data-testid="chat-input" value={text} disabled={elsewhere} onChange={event => setText(event.target.value)} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void send() } }} />
                <div className="flex items-center justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-3">
                    <AttachButton attachments={attachments} className="-ml-2" />
                    {api.setChatMode && <ModeMenu mode={mode} busy={modeBusy} onChange={next => void changeMode(next)} />}
                    <span className="truncate text-[11px] leading-4 text-faint max-[620px]:hidden">Enter gönderir · Shift+Enter yeni satır</span>
                  </span>
                  <button type="button" aria-label="Gönder" className="flex size-9 shrink-0 cursor-pointer items-center justify-center rounded-[10px] border-0 bg-blue text-white hover:brightness-110 disabled:cursor-not-allowed disabled:bg-line-strong disabled:opacity-60 [&_svg]:size-4" data-testid="chat-send" disabled={elsewhere || sending || attachments.uploading || !message} onClick={() => void send()}><Send /></button>
                </div>
              </div>
              {sendError && <div className="text-[13px] text-red-text" role="alert" data-testid="chat-send-error">{sendError}</div>}
              {modeError && <div className="text-[13px] text-red-text" role="alert" data-testid="chat-mode-error">{modeError}</div>}
            </div>
          </footer>
        </main>
        {panelOpen && !overlay && <SessionPanel agent={agent} stateLabel={stateLabel} itemStatus={itemStatus} onOpenItem={onOpenItem} resume={resumeCommand(agent)} resumeCopied={copied} onCopyResume={() => void copyResume()} onDetails={onDetails} mode={mode} capabilities={capabilities} onOpenFolder={api.openAgentFolder ? (which, withApp) => api.openAgentFolder?.(id, which, withApp) as Promise<void> : undefined} />}
      </div>
    </div>
    {panelOpen && overlay && <>
      <button type="button" className="absolute inset-0 z-10 cursor-default border-0 bg-overlay-strong/40" aria-label="Paneli kapat" data-testid="chat-panel-scrim" onClick={() => setPanelOverlay(false)} />
      <SessionPanel agent={agent} stateLabel={stateLabel} itemStatus={itemStatus} onOpenItem={onOpenItem} resume={resumeCommand(agent)} resumeCopied={copied} onCopyResume={() => void copyResume()} onDetails={onDetails} onClose={() => setPanelOverlay(false)} overlay mode={mode} capabilities={capabilities} onOpenFolder={api.openAgentFolder ? (which, withApp) => api.openAgentFolder?.(id, which, withApp) as Promise<void> : undefined} />
    </>}
  </div>
}

// ChatPage bir konuşmanın sayfasıdır: üç sütun (sol konuşma listesi, orta sohbet, sağ "Oturum" paneli). Geçmiş konuşma dosyasından (yukarı kaydırınca eski sayfalar),
// canlı olaylar akıştan gelir. Onaylar satır içi çözülür, Durdur turu keser; konuşma başka yerde açık görünüyorsa yazma alanı kapalıdır (tek yazıcı kuralı).
// Sol liste sayfada kalır (kaydırması ve araması korunur); konuşma görünümü oturum kimliğiyle anahtarlanır ve her geçişte baştan kurulur.
export function ChatPage({ agents, onSwitch, onNewChat, onUntrack, ...view }: ChatPageProps) {
  const { agent, now = new Date() } = view
  const [railCollapsed, setRailCollapsedState] = useState(() => !readFlag(RAIL_KEY, true))
  const setRailCollapsed = useCallback((collapsed: boolean) => { setRailCollapsedState(collapsed); writeFlag(RAIL_KEY, !collapsed) }, [])
  return <section className="relative flex h-full min-h-0 w-full flex-1 bg-surface" data-testid="chat-page" data-session={agent.id}>
    <AgentRail agents={agents ?? [agent]} currentID={agent.id} collapsed={railCollapsed} onCollapsed={setRailCollapsed} onSwitch={next => { if (next !== agent.id) onSwitch?.(next) }} onNewChat={onNewChat} onUntrack={onUntrack} now={now} />
    <ChatView key={agent.id} {...view} now={now} />
  </section>
}

// ---- Yeni sohbet ----

export const CHAT_MODELS: [string, string][] = [['', 'Varsayılan'], ['opus', 'Opus'], ['sonnet', 'Sonnet'], ['haiku', 'Haiku']]
export const CHAT_MODES: [string, string][] = [['', 'Varsayılan (her işlem için sorar)'], ['acceptEdits', 'Düzenlemeleri kabul et'], ['plan', 'Plan'], ['auto', 'Otomatik (güvenli görülen adımları kendisi onaylar)'], ['dontAsk', 'Yalnız izinliler (sormaz; izin listendekini çalıştırır, gerisini reddeder)']]
const CUSTOM_FOLDER = '__custom'

// NewChatDialog "Yeni sohbet" penceresidir: klasör, model, izin kipi ve ilk mesaj. workItemKey doluysa anahtar mesaja yazılır ve work_item olarak gönderilir.
// request doluysa pencere Meydan'daki istekten doldurulur ve oradaki dosyaları (attachments) kullanır; onMessage aynı metni ajan açmadan mesaj olarak gönderir.
export function NewChatDialog({ api, workItemKey: givenKey, request, attachments: shared, onMessage, onClose, onStarted }: { api: Pick<AgentShellApi, 'chatFolders' | 'startChat' | 'uploadFile'>; workItemKey?: string; request?: AgentRequest; attachments?: Attachments; onMessage?: () => void; onClose: () => void; onStarted: (id: string) => void | Promise<void> }) {
  const workItemKey = request?.workItem ?? givenKey
  const [folders, setFolders] = useState<ChatFolders>({ recent: [], projects: [] })
  const [folder, setFolder] = useState('')
  const [custom, setCustom] = useState('')
  const [model, setModel] = useState(request?.model ?? '')
  const [mode, setMode] = useState('')
  const [prompt, setPrompt] = useState(request?.prompt ?? (workItemKey ? `${workItemKey} ` : ''))
  const own = useAttachments(file => api.uploadFile(file)), attachments = shared ?? own
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    api.chatFolders().then(value => {
      if (cancelled) return
      setFolders(value)
      setFolder(current => current || (request && !request.unfinished && pickFolder(value, request)) || value.recent[0]?.path || value.projects[0]?.path || CUSTOM_FOLDER)
    }).catch(() => { if (!cancelled) setFolder(current => current || CUSTOM_FOLDER) })
    return () => { cancelled = true }
  }, [api, request])
  const cwd = (folder === CUSTOM_FOLDER ? custom : folder).trim()
  const submit = async () => {
    if (!cwd.startsWith('/')) { setError('Klasör mutlak bir yol olmalı (ör. /Users/ad/projects/repo).'); return }
    const message = withFiles(prompt, attachments.files)
    if (!message) { setError('İlk mesaj boş olamaz.'); return }
    setBusy(true); setError('')
    try {
      const started = await api.startChat({ cwd, prompt: message, ...(model ? { model } : {}), ...(mode ? { permission_mode: mode } : {}), ...(workItemKey ? { work_item: workItemKey } : {}) })
      await onStarted(started.id)
      onClose()
    } catch (e) { setError(e instanceof Error ? e.message : 'Sohbet başlatılamadı'); setBusy(false) }
  }
  return <><button className={modalScrim} aria-label="Vazgeç" onClick={onClose} /><form {...attachments.zone} className={cn(modalShell, 'w-[min(560px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="new-chat-title" data-testid="new-chat-dialog" onSubmit={event => { event.preventDefault(); void submit() }}><ModalClose /><DropHint attachments={attachments} />
    <span className={cn(modalIcon, modalIconSafe)}><MessageSquarePlus /></span>
    <h2 className={modalTitle} id="new-chat-title">{request && !request.unfinished ? 'Yeni ajan açılsın mı?' : 'Yeni sohbet'}</h2>
    <p className={modalCopy}>Claude Code bu klasörde AgentShell tarafından çalıştırılır. Sohbet baştan takibe alınır; araç izinlerini bu sayfadan verirsin.</p>
    <label className={modalLabel}>Klasör
      <select className={modalControl} data-testid="new-chat-folder" value={folder} onChange={event => { setFolder(event.target.value); setError('') }}>
        {folders.root && <option value={folders.root}>Bütün projeler · {folders.root}</option>}
        {folders.recent.some(item => item.path !== folders.root) && <optgroup label="Son kullanılanlar">{folders.recent.filter(item => item.path !== folders.root).map(item => <option key={`r-${item.path}`} value={item.path}>{item.name} · {item.path}</option>)}</optgroup>}
        {folders.projects.length > 0 && <optgroup label="~/projects">{folders.projects.map(item => <option key={`p-${item.path}`} value={item.path}>{item.name}</option>)}</optgroup>}
        <option value={CUSTOM_FOLDER}>Başka yol…</option>
      </select>
    </label>
    {folder === CUSTOM_FOLDER && <input className={cn(modalControl, 'mt-2 w-full font-mono')} data-testid="new-chat-path" placeholder="/Users/ad/projects/repo" aria-label="Klasör yolu" value={custom} autoFocus autoComplete="off" onChange={event => { setCustom(event.target.value); setError('') }} />}
    <div className="mt-3 grid grid-cols-2 gap-3 max-[520px]:grid-cols-1">
      <label className={cn(modalLabel, 'mt-0')}>Model<select className={modalControl} data-testid="new-chat-model" value={model} onChange={event => setModel(event.target.value)}>{CHAT_MODELS.map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
      <label className={cn(modalLabel, 'mt-0')}>İzin kipi<select className={modalControl} data-testid="new-chat-mode" value={mode} onChange={event => setMode(event.target.value)}>{CHAT_MODES.map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
    </div>
    <label className={modalLabel}>İlk mesaj
      <textarea {...takesFiles} className={cn(modalControl, 'h-auto min-h-24 py-2.5')} data-testid="new-chat-prompt" value={prompt} autoFocus={!!workItemKey || request?.unfinished} onFocus={request?.unfinished ? event => event.target.setSelectionRange(event.target.value.length, event.target.value.length) : undefined} onChange={event => { setPrompt(event.target.value); setError('') }} />
    </label>
    <div className="mt-2 flex items-start gap-2"><AttachButton attachments={attachments} /><AttachmentTray attachments={attachments} className="min-w-0 flex-1" /></div>
    {workItemKey && <p className="m-0 mt-1.5 text-[13px] text-muted">Sohbet <strong className="font-mono text-ink">{workItemKey}</strong> maddesine bağlanır.</p>}
    {error && <div className="mt-3 rounded-lg border border-red-border bg-red-soft p-2.5 text-[13px] text-red-text" role="alert" data-testid="new-chat-error">{error}</div>}
    <footer className={modalFoot}><button type="button" className={button} onClick={onClose} disabled={busy}>Vazgeç</button>{onMessage && <button type="button" className={button} onClick={onMessage} disabled={busy || attachments.uploading}>Yalnız mesaj gönder</button>}<button type="submit" className={cn(button, buttonPrimary)} data-testid="new-chat-submit" disabled={busy || attachments.uploading}><Send /> Başlat</button></footer>
  </form></>
}
