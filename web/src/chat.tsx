import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ArrowLeft, Bot, Check, ChevronRight, Copy, Folder, GitBranch, MessageSquarePlus, Monitor, Send, ShieldQuestion, Square, X } from 'lucide-react'
import { agentColor, agentTitle, baseName, clientLabel, folderOf, latestRepo, StatePill, stateText } from './agents'
import type { AgentShellApi } from './api/client'
import { Markdown } from './markdown'
import { ModalClose } from './modalClose'
import type { AgentSession, ChatApproval, ChatDecision, ChatEvent, ChatFolders, ChatMessage, ChatState, ChatToolCall, ChatToolResult } from './types'
import { button, buttonDanger, buttonPrimary, buttonSmall, card, cn, field, fieldSmall, modalControl, modalCopy, modalFoot, modalIcon, modalIconSafe, modalLabel, modalScrim, modalShell, modalTitle, rowDivider } from './ui'

// ---- Saf yardımcılar (testler bunları doğrudan çağırır) ----

export const EMPTY_CHAT_STATE: ChatState = { running: false, turn: false, pending_approvals: [] }

// resumeCommand VS Code'da (ya da terminalde) aynı konuşmayı açmak için yazılacak komuttur.
export const resumeCommand = (agent: Pick<AgentSession, 'id'>) => `claude --resume ${agent.id}`


// activeElsewhere konuşmanın AgentShell dışında (ör. VS Code) sürdüğünü söyler (tek yazıcı kuralı). Yazma alanı AgentShell konuşmayı çalıştırıyorsa (bizim süreç açık)
// ya da konuşma bittiyse / uykuya daldıysa açıktır. Panelden başlatılmış (web_run) konuşmada, süreci AgentShell'in kapattığı (boşta) hâl de yazılabilirdir: yalnız
// çalışıyor ya da onay bekliyor görünen konuşma başka yerde sayılır. Panelden başlatılmamış konuşmada VS Code'da bekleyen (sırada sende) hâl de "başka yerde açık"tır.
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

// ---- Parçalar ----

const clock = (iso: string) => new Date(iso).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })

const toText = (value: unknown) => typeof value === 'string' ? value : JSON.stringify(value, null, 2)

function ToolRow({ tool, result }: { tool: ChatToolCall; result?: ChatToolResult }) {
  return <details className={cn('group overflow-hidden rounded-[10px] border bg-raised text-[13px]', rowDivider)} data-testid={`chat-tool-${tool.id}`}>
    <summary className="flex cursor-pointer list-none items-center gap-2.5 px-3.5 py-2 [&::-webkit-details-marker]:hidden">
      <ChevronRight className="size-3.5 shrink-0 text-muted transition-transform group-open:rotate-90" aria-hidden="true" />
      <strong className="shrink-0 rounded bg-chip px-1.5 text-[11px] leading-5 font-bold text-secondary">{tool.name}</strong>
      <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-secondary">{tool.input_summary}</span>
      {result
        ? <span className={cn('inline-flex shrink-0 items-center gap-1 text-[12px] font-semibold [&_svg]:size-3', result.is_error ? 'text-red-text' : 'text-green-strong')}>{result.is_error ? <X aria-hidden="true" /> : <Check aria-hidden="true" />}{result.is_error ? 'hata' : 'tamam'}</span>
        : <span className="shrink-0 text-[12px] text-muted">çalışıyor</span>}
    </summary>
    <div className={cn('border-t px-3.5 py-2.5', rowDivider)}>
      {tool.input !== undefined && <pre className="m-0 max-h-48 overflow-auto rounded-lg bg-inset p-2.5 font-mono text-[12px] whitespace-pre-wrap [overflow-wrap:anywhere]">{toText(tool.input)}</pre>}
      {result && <pre className={cn('m-0 mt-2 max-h-48 overflow-auto rounded-lg bg-inset p-2.5 font-mono text-[12px] whitespace-pre-wrap [overflow-wrap:anywhere]', result.is_error && 'text-red-text')} data-testid="chat-tool-result">{result.preview}{result.truncated ? '\n…' : ''}</pre>}
    </div>
  </details>
}

// AgentAvatar asistan mesajlarının solundaki konuşma rengiyle boyanmış simge kutusudur.
function AgentAvatar({ color }: { color: string }) {
  return <span className="flex size-8 shrink-0 items-center justify-center rounded-[10px] [&_svg]:size-[17px]" style={{ backgroundColor: `color-mix(in srgb, ${color} 16%, transparent)`, color }} aria-hidden="true"><Bot /></span>
}

function RowView({ row, color }: { row: ChatRow; color: string }) {
  switch (row.type) {
    case 'user':
      return <div className="flex justify-end" data-testid="chat-user"><div className="max-w-[78%] rounded-xl border border-blue-border bg-blue-soft px-3.5 py-2.5"><Markdown text={row.text} className="text-strong" /><span className="mt-1 block text-right text-[11px] text-muted">{clock(row.at)}</span></div></div>
    case 'assistant':
      return <div className="flex gap-3.5" data-testid="chat-assistant"><AgentAvatar color={color} /><div className="min-w-0 max-w-[88%] flex-1"><Markdown text={row.text} className="text-strong" /></div></div>
    case 'tool':
      return <ToolRow tool={row.tool} result={row.result} />
    case 'divider':
      return <div className="flex items-center gap-3 py-1 text-[12px] text-muted" data-testid="chat-divider"><span className={cn('h-px flex-1 bg-line-soft')} />{row.text}<span className="h-px flex-1 bg-line-soft" /></div>
    case 'subagent':
      return <details className="rounded-[10px] border border-dashed border-line px-3.5 py-2 text-[13px] text-muted" data-testid="chat-subagent"><summary className="cursor-pointer">alt ajan çalışması · {row.steps.length} adım</summary><div className="mt-2 grid gap-2">{row.steps.map(step => <RowView key={step.key} row={step} color={color} />)}</div></details>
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
        return <button key={option.label} type="button" aria-pressed={selected} title={option.description} data-testid={`chat-option-${option.label}`} className={cn(button, buttonSmall, selected && buttonPrimary)} disabled={busy} onClick={() => pick(question.question, option.label, !!question.multi_select)}>{selected && <Check />}{option.label}</button>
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

type ChatApi = Pick<AgentShellApi, 'agentMessages' | 'subscribeChat' | 'sendChat' | 'interruptChat' | 'decideChat'>

const HISTORY_PAGE = 40

// ChatPage bir konuşmanın sayfasıdır: geçmiş konuşma dosyasından (yukarı kaydırınca eski sayfalar), canlı olaylar akıştan gelir.
// Onaylar satır içi çözülür, Durdur turu keser; konuşma başka yerde açık görünüyorsa yazma alanı kapalıdır (tek yazıcı kuralı).
export function ChatPage({ api, agent, backLabel = 'Agents', onBack, onDetails, onOpenItem, now = new Date() }: { api: ChatApi; agent: AgentSession; backLabel?: string; onBack: () => void; onDetails?: () => void; onOpenItem?: () => void; now?: Date }) {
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
  const [copied, setCopied] = useState(false)
  const scroller = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const known = useRef(new Set<string>())
  const id = agent.id

  const loadNewest = useCallback(async () => {
    try {
      const page = await api.agentMessages(id, undefined, HISTORY_PAGE)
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
      setHistoryError(e instanceof Error ? e.message : 'Konuşma okunamadı')
      return false
    }
  }, [api, id])

  useEffect(() => { known.current = new Set(); setHistory([]); setNext(''); setLive(emptyLive()); setStateKnown(false); setForced(false); void loadNewest() }, [id, loadNewest])

  // Tur bitince konuşma dosyasından yeniden okunur; yeni mesajlar geldiyse canlı satırlar çıkarılır (dosya geç yazılırsa bir kez daha denenir).
  const reconcile = useCallback((attempt = 0) => {
    window.setTimeout(() => {
      void loadNewest().then(grew => {
        if (grew) setLive(current => ({ ...current, items: current.items.filter(item => item.kind === 'result'), results: {} }))
        else if (attempt < 2) reconcile(attempt + 1)
      })
    }, attempt === 0 ? 600 : 1500)
  }, [loadNewest])

  useEffect(() => api.subscribeChat(id, event => {
    if (event.type === 'state') setStateKnown(true)
    setLive(current => applyChatEvent(current, event))
    if (event.type === 'result') reconcile()
  }), [api, id, reconcile])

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
      page.messages.forEach(message => known.current.add(message.uuid))
      setHistory(current => [...page.messages, ...current])
      setNext(page.next_cursor)
      window.requestAnimationFrame(() => { if (element) element.scrollTop += element.scrollHeight - before })
    } catch (e) { setHistoryError(e instanceof Error ? e.message : 'Eski mesajlar okunamadı') } finally { setLoadingOlder(false) }
  }, [api, id, next, loadingOlder])

  const onScroll = () => {
    const element = scroller.current
    if (!element) return
    stick.current = element.scrollHeight - element.scrollTop - element.clientHeight < 80
    if (element.scrollTop < 40) void loadOlder()
  }

  const state = live.state
  const elsewhere = activeElsewhere(agent, state, stateKnown) && !forced
  const send = async () => {
    const message = text.trim()
    if (!message || sending) return
    setSending(true); setSendError('')
    try {
      await api.sendChat(id, message)
      stick.current = true
      setLive(current => ({ ...current, items: [...current.items, { key: liveKey(), at: new Date().toISOString(), kind: 'user', text: message }], state: { ...current.state, running: true, turn: true } }))
      setText('')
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
  const repo = latestRepo(agent)
  const cwd = agent.cwd || repo?.repo_root || ''

  const color = agentColor(agent)
  const pillState = state.pending_approvals.length ? 'needs_approval' : state.turn ? 'working' : agent.effective_state
  const sessionRows: [string, string][] = [['Session', agent.id], ['Klasör', cwd || '-'], ['Repo', repo ? `${baseName(repo.repo_root)}${repo.branch ? ` · ${repo.branch}` : ''}` : '-'], ['Model', agent.model || '-']]
  if (agent.work_item) sessionRows.push(['Madde', agent.work_item])

  return <section className="flex flex-col gap-4" data-testid="chat-page" data-session={id}>
    <button type="button" className="inline-flex min-h-8 cursor-pointer items-center gap-1.5 self-start border-0 bg-transparent p-0 text-[14px] font-semibold text-secondary hover:text-strong [&_svg]:size-4" data-testid="chat-back" onClick={onBack}><ArrowLeft /> {backLabel}</button>
    <header className="flex flex-wrap items-start justify-between gap-4">
      <div className="flex min-w-0 flex-[1_1_480px] flex-col gap-2">
        <h2 className="m-0 text-[22px] leading-7 font-bold tracking-[-0.01em] [overflow-wrap:anywhere]" data-testid="chat-title">{agentTitle(agent)}</h2>
        <div className="flex flex-wrap items-center gap-2 text-[12px] leading-[18px] text-secondary">
          <StatePill state={pillState}><span data-testid="chat-state">{state.pending_approvals.length ? 'onay bekliyor' : state.turn ? 'çalışıyor' : stateText(agent, now)}</span></StatePill>
          <span className="rounded bg-chip px-1.5 py-px font-bold">{clientLabel(agent.client)}</span>
          {agent.model && <span className="rounded bg-chip px-1.5 py-px font-mono">{agent.model}</span>}
          {cwd && <span className="inline-flex items-center gap-1 font-mono [&_svg]:size-[13px]" data-testid="chat-cwd" title={cwd}><Folder aria-hidden="true" />{folderOf(agent) || baseName(cwd)}</span>}
          {repo?.branch && <span className="inline-flex items-center gap-1 font-mono [&_svg]:size-[13px]"><GitBranch aria-hidden="true" />{repo.branch}</span>}
          {agent.work_item && onOpenItem && <button type="button" className="inline-flex cursor-pointer items-center gap-1 rounded border-0 bg-blue-soft px-1.5 py-px font-mono font-bold text-blue-text hover:underline" data-testid="chat-item-link" onClick={onOpenItem} title="Madde sayfasını aç">{agent.work_item}</button>}
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <button type="button" className={button} data-testid="chat-open-vscode" onClick={() => void copyResume()} title="Komutu panoya kopyalar"><Copy /> VS Code'da aç</button>
        {onDetails && <button type="button" className={button} data-testid="chat-details" onClick={onDetails}>Ayrıntılar</button>}
        {state.turn && <button type="button" className={cn(button, buttonDanger)} data-testid="chat-stop" onClick={() => void api.interruptChat(id).catch(() => undefined)}><Square /> Durdur</button>}
      </div>
    </header>
    {copied && <div className="rounded-lg border border-green-border bg-green-soft px-3 py-2 text-[13px] text-green-strong" role="status" data-testid="chat-resume-note">Panoya kopyalandı: <code className="font-mono">{resumeCommand(agent)}</code>{cwd && <> · klasör <code className="font-mono">{cwd}</code></>}</div>}
    <div className="flex flex-wrap items-start gap-5">
      <div className={cn(card, 'flex h-[calc(100vh-380px)] min-h-[460px] min-w-0 flex-[999_1_640px] flex-col overflow-hidden')}>
        <div ref={scroller} onScroll={onScroll} className="min-h-0 flex-1 overflow-y-auto px-7 py-6 max-[620px]:px-3.5 max-[620px]:py-4" data-testid="chat-messages">
          <div className="mx-auto grid max-w-[820px] gap-4">
            {next && <button type="button" className={cn(button, buttonSmall, 'justify-self-center')} data-testid="chat-older" disabled={loadingOlder} onClick={() => void loadOlder()}>{loadingOlder ? 'Yükleniyor…' : 'Daha eski mesajlar'}</button>}
            {historyError && <div className="rounded-lg border border-amber-border bg-amber-soft p-2.5 text-[13px] text-amber-text" role="status" data-testid="chat-history-error">{historyError}</div>}
            {!rows.length && !historyError && <div className="py-10 text-center text-[13px] text-faint" data-testid="chat-empty">Henüz mesaj yok.</div>}
            {rows.map(row => <RowView key={row.key} row={row} color={color} />)}
            {state.pending_approvals.map(approval => <ApprovalCard key={approval.request_id} approval={approval} onDecide={decide(approval)} />)}
            {state.last_error && !state.running && <div className="text-center text-[12px] text-red-text" data-testid="chat-last-error">{state.last_error}</div>}
          </div>
        </div>
        <footer className={cn('border-t bg-raised px-7 py-4 max-[620px]:px-3.5', rowDivider)}>
          <div className="mx-auto flex max-w-[820px] flex-col gap-2.5">
            {elsewhere && <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-[13px] leading-[19px] text-secondary" role="status" data-testid="chat-elsewhere">
              <Monitor className="size-4 shrink-0 text-amber-text" aria-hidden="true" />
              <span className="min-w-60 flex-1">Bu sohbet VS Code'da açık görünüyor. İki yerden yazmak çakışma yaratabilir.</span>
              <button type="button" className={cn(button, buttonSmall)} data-testid="chat-write-anyway" onClick={() => setForced(true)}>Yine de buradan yaz</button>
            </div>}
            <div className={cn('flex flex-col gap-2 rounded-xl py-2.5 pr-2.5 pl-3.5', elsewhere ? 'border border-line-soft bg-inset' : 'border-[1.5px] border-accent bg-surface shadow-[0_0_0_3px_var(--green-soft)]')}>
              <textarea className="resize-none border-0 bg-transparent text-[14px] leading-5 text-strong outline-none placeholder:text-faint disabled:cursor-not-allowed" rows={2} placeholder={elsewhere ? 'Başka yerde açık olduğu için kapalı' : 'Mesaj yaz (Enter gönderir, Shift+Enter satır ekler)'} aria-label="Mesaj" data-testid="chat-input" value={text} disabled={elsewhere} onChange={event => setText(event.target.value)} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void send() } }} />
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] leading-4 text-faint">Enter gönderir · Shift+Enter yeni satır</span>
                <button type="button" aria-label="Gönder" className={cn('flex size-10 shrink-0 cursor-pointer items-center justify-center rounded-[10px] border-0 bg-accent text-on-primary hover:bg-accent-hover disabled:cursor-not-allowed disabled:bg-line-strong disabled:opacity-60 [&_svg]:size-4')} data-testid="chat-send" disabled={elsewhere || sending || !text.trim()} onClick={() => void send()}><Send /></button>
              </div>
            </div>
            {sendError && <div className="text-[13px] text-red-text" role="alert" data-testid="chat-send-error">{sendError}</div>}
          </div>
        </footer>
      </div>
      <aside className="flex min-w-0 flex-[1_1_300px] flex-col gap-4" aria-label="Oturum">
        <section className={cn(card, 'flex flex-col gap-2.5 px-[18px] py-4')}>
          <h3 className="m-0 text-[11px] font-extrabold tracking-[.06em] text-muted uppercase">Oturum</h3>
          <dl className="m-0 grid grid-cols-[72px_1fr] gap-x-2.5 gap-y-2 text-[13px] leading-[19px]">
            {sessionRows.map(([key, value]) => <div key={key} className="contents"><dt className="text-muted">{key}</dt><dd className="m-0 font-mono text-[12px] [overflow-wrap:anywhere]">{value}</dd></div>)}
          </dl>
          <div className="flex items-center gap-2 rounded-lg bg-terminal px-2.5 py-2">
            <code className="min-w-0 flex-1 truncate font-mono text-[11.5px] text-terminal-text before:mr-1.5 before:text-terminal-green before:content-['$']">{resumeCommand(agent)}</code>
            <button type="button" aria-label="Resume komutunu kopyala" className="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md border border-terminal-line bg-transparent text-terminal-text hover:bg-terminal-surface [&_svg]:size-[13px]" onClick={() => void copyResume()}>{copied ? <Check /> : <Copy />}</button>
          </div>
        </section>
      </aside>
    </div>
  </section>
}

// ---- Yeni sohbet ----

export const CHAT_MODELS: [string, string][] = [['', 'Varsayılan'], ['opus', 'Opus'], ['sonnet', 'Sonnet'], ['haiku', 'Haiku']]
export const CHAT_MODES: [string, string][] = [['', 'Varsayılan (her işlem için sorar)'], ['acceptEdits', 'Düzenlemeleri kabul et'], ['plan', 'Plan']]
const CUSTOM_FOLDER = '__custom'

// NewChatDialog "Yeni sohbet" penceresidir: klasör, model, izin kipi ve ilk mesaj. workItemKey doluysa anahtar mesaja yazılır ve work_item olarak gönderilir.
export function NewChatDialog({ api, workItemKey, onClose, onStarted }: { api: Pick<AgentShellApi, 'chatFolders' | 'startChat'>; workItemKey?: string; onClose: () => void; onStarted: (id: string) => void | Promise<void> }) {
  const [folders, setFolders] = useState<ChatFolders>({ recent: [], projects: [] })
  const [folder, setFolder] = useState('')
  const [custom, setCustom] = useState('')
  const [model, setModel] = useState('')
  const [mode, setMode] = useState('')
  const [prompt, setPrompt] = useState(workItemKey ? `${workItemKey} ` : '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    api.chatFolders().then(value => {
      if (cancelled) return
      setFolders(value)
      setFolder(current => current || value.recent[0]?.path || value.projects[0]?.path || CUSTOM_FOLDER)
    }).catch(() => { if (!cancelled) setFolder(current => current || CUSTOM_FOLDER) })
    return () => { cancelled = true }
  }, [api])
  const cwd = (folder === CUSTOM_FOLDER ? custom : folder).trim()
  const submit = async () => {
    if (!cwd.startsWith('/')) { setError('Klasör mutlak bir yol olmalı (ör. /Users/ad/projects/repo).'); return }
    if (!prompt.trim()) { setError('İlk mesaj boş olamaz.'); return }
    setBusy(true); setError('')
    try {
      const started = await api.startChat({ cwd, prompt: prompt.trim(), ...(model ? { model } : {}), ...(mode ? { permission_mode: mode } : {}), ...(workItemKey ? { work_item: workItemKey } : {}) })
      await onStarted(started.id)
      onClose()
    } catch (e) { setError(e instanceof Error ? e.message : 'Sohbet başlatılamadı'); setBusy(false) }
  }
  return <><button className={modalScrim} aria-label="Vazgeç" onClick={onClose} /><form className={cn(modalShell, 'w-[min(560px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="new-chat-title" data-testid="new-chat-dialog" onSubmit={event => { event.preventDefault(); void submit() }}><ModalClose />
    <span className={cn(modalIcon, modalIconSafe)}><MessageSquarePlus /></span>
    <h2 className={modalTitle} id="new-chat-title">Yeni sohbet</h2>
    <p className={modalCopy}>Claude Code bu klasörde AgentShell tarafından çalıştırılır. Sohbet baştan takibe alınır; araç izinlerini bu sayfadan verirsin.</p>
    <label className={modalLabel}>Klasör
      <select className={modalControl} data-testid="new-chat-folder" value={folder} onChange={event => { setFolder(event.target.value); setError('') }}>
        {folders.recent.length > 0 && <optgroup label="Son kullanılanlar">{folders.recent.map(item => <option key={`r-${item.path}`} value={item.path}>{item.name} · {item.path}</option>)}</optgroup>}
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
      <textarea className={cn(modalControl, 'h-auto min-h-24 py-2.5')} data-testid="new-chat-prompt" value={prompt} autoFocus={!!workItemKey} onChange={event => { setPrompt(event.target.value); setError('') }} />
    </label>
    {workItemKey && <p className="m-0 mt-1.5 text-[13px] text-muted">Sohbet <strong className="font-mono text-ink">{workItemKey}</strong> maddesine bağlanır.</p>}
    {error && <div className="mt-3 rounded-lg border border-red-border bg-red-soft p-2.5 text-[13px] text-red-text" role="alert" data-testid="new-chat-error">{error}</div>}
    <footer className={modalFoot}><button type="button" className={button} onClick={onClose} disabled={busy}>Vazgeç</button><button type="submit" className={cn(button, buttonPrimary)} data-testid="new-chat-submit" disabled={busy}><Send /> Başlat</button></footer>
  </form></>
}
