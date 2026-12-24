import type { AgentSession, ChatMode, ChatApproval, ChatDecision, ChatEvent, ChatFolders, ChatMessage, ChatMessagePage, ChatStartInput, ChatState } from '../types'

// Demo web sohbetleri: gerçek claude çalışmaz; betikli bir konuşma (yazma izni isteği, sonra sonuç) bellekte yürür.

const WRITE_APPROVAL = (at: string): ChatApproval => ({
  request_id: 'req-demo-write', tool_name: 'Write', tool_use_id: 'toolu_demo_write', input_summary: 'Write /Users/dev/projects/agentshell/NOTES.md', description: 'NOTES.md',
  input: { file_path: '/Users/dev/projects/agentshell/NOTES.md', content: '# Notlar\n\n- chat sayfası demosu\n' }, at,
})

const ASK_APPROVAL = (at: string): ChatApproval => ({
  request_id: 'req-demo-ask', tool_name: 'AskUserQuestion', tool_use_id: 'toolu_demo_ask', input_summary: 'Soru: Hangi veritabanı?', at,
  questions: [{ question: 'Hangi veritabanı?', header: 'DB', options: [{ label: 'Postgres', description: 'İlişkisel' }, { label: 'SQLite', description: 'Gömülü' }] }],
})

interface DemoChat {
  state: ChatState
  history: ChatMessage[]
  listeners: Set<(event: ChatEvent) => void>
  approvalKind?: 'write' | 'ask'
}

// seedHistory sayfalama denenebilsin diye kullanıcı/asistan çiftleri, bir araç çağrısı, bir alt ajan satırı ve bir bölücü içeren n mesaj üretir (eskiden yeniye).
export function seedHistory(sessionID: string, count: number): ChatMessage[] {
  const start = Date.now() - count * 60_000
  const out: ChatMessage[] = []
  for (let i = 0; i < count; i++) {
    const at = new Date(start + i * 60_000).toISOString()
    const uuid = `${sessionID.slice(0, 8)}-m${String(i).padStart(3, '0')}`
    if (i === 3) out.push({ uuid, at, role: 'divider', text: 'Konuşma sıkıştırıldı' })
    else if (i % 7 === 5) out.push({ uuid, at, role: 'tool', tool: { id: `toolu_${i}`, name: 'Bash', input_summary: 'go test ./internal/runtime', input: { command: 'go test ./internal/runtime' } }, result: { tool_use_id: `toolu_${i}`, preview: 'ok  \tagentshell/internal/runtime\t3.1s' } })
    else if (i % 7 === 6) out.push({ uuid, at, role: 'assistant', sidechain: true, text: 'Alt ajan: dosyalar tarandı.' })
    else if (i % 2 === 0) out.push({ uuid, at, role: 'user', text: `Mesaj ${i / 2 + 1}: **bu bölümü** gözden geçir.` })
    else out.push({ uuid, at, role: 'assistant', text: `Tamam, ${Math.ceil(i / 2)}. adım:\n\n- değişiklik uygulandı\n- testler \`yeşil\`` })
  }
  return out
}

export class DemoChats {
  private chats = new Map<string, DemoChat>()
  private counter = 0
  readonly sessions: Omit<AgentSession, 'effective_state'>[] = []
  constructor(private onChange: () => void) {}

  private chat(id: string): DemoChat {
    let chat = this.chats.get(id)
    if (!chat) {
      chat = { state: { running: false, turn: false, pending_approvals: [], mode: 'default' }, history: seedHistory(id, 64), listeners: new Set() }
      // Onay bekleyen demo konuşması: panelden görülen çalışan bir tur ve bir yazma izni isteği.
      if (id.startsWith('b71e04d2')) {
        chat.state = { running: true, turn: true, pending_approvals: [WRITE_APPROVAL(new Date().toISOString())] }
        chat.approvalKind = 'write'
      }
      this.chats.set(id, chat)
    }
    return chat
  }

  private emit(id: string, event: Omit<ChatEvent, 'session_id' | 'at'>) {
    const chat = this.chat(id)
    const full = { session_id: id, at: new Date().toISOString(), ...event } as ChatEvent
    chat.listeners.forEach(listener => listener(full))
  }

  private setAgentState(id: string, state: AgentSession['state']) {
    const session = this.sessions.find(item => item.id === id)
    if (session) { session.state = state; session.state_since = session.last_event_at = new Date().toISOString() }
    this.onChange()
  }

  private later(ms: number, fn: () => void) { window.setTimeout(fn, ms) }

  private addHistory(id: string, role: ChatMessage['role'], text: string) {
    const chat = this.chat(id)
    chat.history.push({ uuid: `${id.slice(0, 8)}-n${chat.history.length}`, at: new Date().toISOString(), role, text })
  }

  private finishTurn(id: string, text: string) {
    const chat = this.chat(id)
    this.addHistory(id, 'assistant', text)
    this.emit(id, { type: 'assistant', text })
    chat.state = { ...chat.state, turn: false }
    this.emit(id, { type: 'result', is_error: false, terminal_reason: 'completed' })
    this.setAgentState(id, 'your_turn')
  }

  private requestPermission(id: string, ask: boolean) {
    const chat = this.chat(id)
    const approval = (ask ? ASK_APPROVAL : WRITE_APPROVAL)(new Date().toISOString())
    chat.approvalKind = ask ? 'ask' : 'write'
    chat.state = { ...chat.state, running: true, turn: true, pending_approvals: [approval] }
    if (!ask) this.emit(id, { type: 'tool_use', tool: { id: 'toolu_demo_write', name: 'Write', input_summary: 'Write /Users/dev/projects/agentshell/NOTES.md', input: approval.input } })
    this.emit(id, { type: 'approval', approval })
    this.setAgentState(id, 'needs_approval')
  }

  async messages(id: string, before?: string, limit = 40): Promise<ChatMessagePage> {
    const all = this.chat(id).history
    const end = before ? Math.max(0, Number(before)) : all.length
    const start = Math.max(0, end - limit)
    return structuredClone({ messages: all.slice(start, end), next_cursor: start > 0 ? String(start) : '' })
  }

  // lastMessage demoda son asistan metninin düz özetidir (sunucudaki PlainExcerpt'in sade karşılığı).
  async lastMessage(id: string): Promise<string> {
    const all = this.chat(id).history
    const last = [...all].reverse().find(message => message.role === 'assistant' && !message.sidechain && (message.text ?? '').trim())
    const plain = (last?.text ?? '').replace(/```[\s\S]*?```/g, ' ').replace(/[`*_#>]/g, '').replace(/^\s*[-+]\s+/gm, '').replace(/\s+/g, ' ').trim()
    return plain.length > 220 ? `${plain.slice(0, 219).trimEnd()}…` : plain
  }

  async folders(known: AgentSession[]): Promise<ChatFolders> {
    const recent = [...new Set(known.map(agent => agent.repo_root || agent.cwd).filter((path): path is string => !!path))].slice(0, 6).map(path => ({ name: path.split('/').pop() ?? path, path }))
    const projects = ['agentshell', 'hotel', 'hotel-next-js', 'hotel-search-core'].map(name => ({ name, path: `/Users/dev/projects/${name}` }))
    return { recent, projects, root: '/Users/dev/projects' }
  }

  async start(input: ChatStartInput): Promise<{ id: string; session: AgentSession }> {
    if (!input.cwd.startsWith('/')) throw Object.assign(new Error('geçersiz istek: klasör mutlak yol olmalı'), { status: 400 })
    const id = `d3m0c4a7-0000-4000-8000-${String(++this.counter).padStart(12, '0')}`
    const now = new Date().toISOString()
    const session: Omit<AgentSession, 'effective_state'> = {
      id, client: 'claude-code', title: input.title || input.prompt.split('\n')[0].slice(0, 80), title_source: 'custom', cwd: input.cwd, repo_root: input.cwd, branch: 'main', worktree: false,
      model: input.model || 'claude-sonnet-5-5', state: 'working', state_since: now, started_at: now, last_event_at: now, work_item: input.work_item, color: this.counter % 8, tracked: true, web_run: true,
      repos: [{ repo_root: input.cwd, branch: 'main', worktree: false, last_seen_at: now }],
    }
    this.sessions.push(session)
    const chat = this.chat(id)
    chat.history = []
    this.addHistory(id, 'user', input.prompt)
    chat.state = { running: true, turn: true, pending_approvals: [] }
    this.onChange()
    this.later(250, () => {
      this.emit(id, { type: 'state', state: chat.state })
      this.emit(id, { type: 'assistant', text: 'Başlıyorum. Önce bir not dosyası oluşturacağım.' })
      this.addHistory(id, 'assistant', 'Başlıyorum. Önce bir not dosyası oluşturacağım.')
      this.requestPermission(id, /soru/i.test(input.prompt))
    })
    return structuredClone({ id, session: { ...session, effective_state: session.state } as AgentSession })
  }

  async state(id: string): Promise<ChatState> { return structuredClone(this.chat(id).state) }

  subscribe(id: string, onEvent: (event: ChatEvent) => void): () => void {
    const chat = this.chat(id)
    chat.listeners.add(onEvent)
    this.later(0, () => onEvent({ type: 'state', session_id: id, at: new Date().toISOString(), state: structuredClone(chat.state) }))
    return () => { chat.listeners.delete(onEvent) }
  }

  async send(id: string, text: string): Promise<void> {
    if (!text.trim()) throw Object.assign(new Error('geçersiz istek'), { status: 400 })
    const chat = this.chat(id)
    this.addHistory(id, 'user', text)
    chat.state = { ...chat.state, running: true, turn: true }
    this.emit(id, { type: 'user_message' })
    this.setAgentState(id, 'working')
    this.later(300, () => this.finishTurn(id, `Anladım: "${text.slice(0, 60)}". Üzerinde çalışıyorum ve bitince haber vereceğim.`))
  }

  // setMode demoda izin kipini değiştirir: yalnız default, acceptEdits, plan, auto, dontAsk (bypass 400); durum olayı yeni kipi taşır.
  async setMode(id: string, mode: ChatMode): Promise<ChatMode> {
    if (!['default', 'acceptEdits', 'plan', 'auto', 'dontAsk'].includes(mode)) throw Object.assign(new Error('geçersiz istek: izin kipi default, acceptEdits, plan, auto ya da dontAsk olmalı'), { status: 400 })
    const chat = this.chat(id)
    chat.state = { ...chat.state, mode }
    const session = this.sessions.find(item => item.id === id)
    if (session) session.permission_mode = mode
    this.emit(id, { type: 'state', state: structuredClone(chat.state) })
    this.onChange()
    return mode
  }

  async interrupt(id: string): Promise<void> {
    const chat = this.chat(id)
    chat.state = { ...chat.state, turn: false, pending_approvals: [] }
    this.emit(id, { type: 'interrupted' })
    this.emit(id, { type: 'result', is_error: true, terminal_reason: 'aborted_streaming' })
    this.setAgentState(id, 'your_turn')
  }

  async decide(id: string, requestID: string, decision: ChatDecision): Promise<void> {
    const chat = this.chat(id)
    const approval = chat.state.pending_approvals.find(item => item.request_id === requestID)
    if (!approval) throw Object.assign(new Error('bu istek için bekleyen onay yok'), { status: 404 })
    if (decision.behavior === 'allow' && chat.approvalKind === 'ask' && !Object.keys(decision.answers ?? {}).length) throw Object.assign(new Error('geçersiz istek: yanıt gerekli'), { status: 400 })
    chat.state = { ...chat.state, pending_approvals: chat.state.pending_approvals.filter(item => item.request_id !== requestID) }
    this.emit(id, { type: 'approval_done', request_id: requestID })
    this.setAgentState(id, 'working')
    const denied = decision.behavior === 'deny'
    if (approval.tool_use_id) this.emit(id, { type: 'tool_result', result: { tool_use_id: approval.tool_use_id, preview: denied ? (decision.message || 'Kullanıcı reddetti') : chat.approvalKind === 'ask' ? `Yanıt: ${Object.values(decision.answers ?? {}).join(', ')}` : 'Dosya oluşturuldu: NOTES.md', is_error: denied } })
    this.later(250, () => this.finishTurn(id, denied ? 'İzin verilmediği için dosyayı yazmadım.' : 'Tamam, dosyayı oluşturdum.'))
  }
}
