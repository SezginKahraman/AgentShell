import type { Connector, ConnectorApproval, ConnectorApprovalView, ConnectorCall, ConnectorCallPage, ConnectorTool, MarketplaceInstance } from '../types'

// Demo MCP bağlayıcıları: sunucusuz çalışır (Playwright ve demo kipi). Gerçek sunucunun davranışını taklit eder: yazan araç çağrısı onay açar, onay gerçek argümanların özetine (args_digest) bağlıdır,
// çağrı kaydı yalnız gizlenmiş argüman özetini taşır (sonuç içeriği yok), süresi dolan onay listeden düşer. Ajan çağrısı için panelin kendi arayüzü yoktur: tarayıcıda
// window.__agentshellDemo.callConnector(...) bir ajanın aracı çağırmasını taklit eder.

const demoError = (message: string, status: number) => Object.assign(new Error(message), { status, body: { error: message } })

const issueTools = [
  { tool: 'search_issues', description: 'Sorguya uyan issue kayıtlarını arar.', writes: false },
  { tool: 'get_issue', description: 'Tek bir issue kaydının ayrıntısını verir.', writes: false },
  { tool: 'create_issue', description: 'Yeni bir issue açar.', writes: true },
  { tool: 'close_issue', description: 'Bir issue kaydını kapatır.', writes: true },
]

const hiddenValue = '••• (hassas alan)'
const sensitive = /(token|secret|password|passwd|apikey|api_key|authorization|cookie)$/i

// Gerçek sunucudaki gizleme kuralının sadeleştirilmiş hâli: hassas anahtarın değeri gizlenir, 200 karakterden uzun metin kısaltılır; sayaçlar özet belgesine yazılır.
function scrubSummary(args: Record<string, unknown>) {
  let hidden = 0
  let truncatedStrings = 0
  const scrub = (value: unknown): unknown => {
    if (typeof value === 'string') { if (value.length > 200) { truncatedStrings++; return `${value.slice(0, 200)}…` } return value }
    if (Array.isArray(value)) return value.map(scrub)
    if (value && typeof value === 'object') return Object.fromEntries(Object.entries(value).map(([key, item]) => { if (sensitive.test(key)) { hidden++; return [key, hiddenValue] } return [key, scrub(item)] }))
    return value
  }
  const scrubbed = scrub(args)
  return JSON.stringify({ args: scrubbed, arg_bytes: JSON.stringify(args).length, hidden_fields: hidden, truncated_strings: truncatedStrings })
}

// fakeDigest demo içindir: gerçek sunucu sha256 kullanır; burada aynı girdi aynı 64 karakterlik özeti verir.
function fakeDigest(text: string): string {
  let out = ''
  for (let seed = 0; seed < 4; seed++) {
    let hash = 0xcbf29ce4 ^ (seed * 0x9e3779b1)
    for (let i = 0; i < text.length; i++) hash = Math.imul(hash ^ text.charCodeAt(i), 0x01000193)
    out += (hash >>> 0).toString(16).padStart(8, '0') + ((hash * 31) >>> 0).toString(16).padStart(8, '0')
  }
  return out
}

interface DemoApprovalItem { approval: ConnectorApproval; full: Record<string, unknown>; settle: (verdict: 'approved' | 'denied' | 'expired') => void }
type DemoConnector = Connector & { _tools: ConnectorTool[]; _writes: Set<string> }

export class DemoConnectors {
  private list: DemoConnector[] = []
  private calls: ConnectorCall[] = []
  private approvals = new Map<string, DemoApprovalItem>()
  private nextCall = 0
  private nextApproval = 0

  constructor(private emit: (event?: string) => void, private approvalMs = 120_000) {}

  // attach kurulu bir mcp örneğinin bağlayıcısını açar (kurulum bittiğinde).
  attach(instance: MarketplaceInstance, capability: string) {
    if (this.list.some(item => item.instance_id === instance.id)) return
    let alias = capability
    if (this.list.some(item => item.alias === alias)) alias = `${capability}-${instance.short_id}`
    const tools: ConnectorTool[] = issueTools.map(item => ({ name: `${alias}__${item.tool}`, alias, tool: item.tool, description: item.description, writes: item.writes, exposure: 'on_demand', status: 'ready' }))
    this.list.push({
      alias, instance_id: instance.id, capability_id: capability, transport: 'stdio', status: 'ready', reason: '2 araç izin listesi dışında bırakıldı', exposure: 'on_demand', tool_count: tools.length,
      created_at: new Date().toISOString(), package: instance.name, instance_short_id: instance.short_id, write_approval: true, has_writes: true, _tools: tools, _writes: new Set(['create_issue', 'close_issue']),
    })
    this.emit('connectors_changed')
  }

  detach(instanceID: string) {
    const gone = this.list.filter(item => item.instance_id === instanceID)
    this.list = this.list.filter(item => item.instance_id !== instanceID)
    for (const item of gone) for (const pending of [...this.approvals.values()].filter(entry => entry.approval.alias === item.alias)) pending.settle('denied')
    this.calls = this.calls.filter(call => !gone.some(item => item.alias === call.alias))
    if (gone.length) this.emit('connectors_changed')
  }

  private find(alias: string): DemoConnector {
    const found = this.list.find(item => item.alias === alias)
    if (!found) throw demoError('bağlayıcı bulunamadı', 404)
    return found
  }

  async listConnectors(): Promise<Connector[]> { return this.list.map(({ _tools, _writes, ...rest }) => { void _tools; void _writes; return structuredClone(rest) }) }

  async tools(alias: string, query = ''): Promise<{ tools: ConnectorTool[]; truncated: boolean }> {
    const found = this.find(alias)
    const words = query.toLowerCase().split(/\s+/).filter(Boolean)
    const tools = found._tools.filter(item => words.every(word => `${item.name} ${item.description ?? ''}`.toLowerCase().includes(word)))
    return { tools: structuredClone(tools), truncated: false }
  }

  async callPage(alias: string, before = 0, limit = 20): Promise<ConnectorCallPage> {
    this.find(alias)
    const rows = this.calls.filter(call => call.alias === alias && (!before || call.id < before)).sort((a, b) => b.id - a.id)
    const page = rows.slice(0, limit)
    return { calls: structuredClone(page), next_before: rows.length > limit ? page[page.length - 1].id : 0 }
  }

  async enable(alias: string) {
    const found = this.find(alias)
    if (found.status !== 'disabled') throw demoError('bağlayıcı devre dışı değil', 409)
    found.status = 'connecting'
    found.reason = ''
    this.emit('connectors_changed')
    setTimeout(() => { found.status = 'ready'; found.reason = '2 araç izin listesi dışında bırakıldı'; this.emit('connectors_changed') }, 600)
  }

  async settings(alias: string, input: { write_approval: boolean }) {
    const found = this.find(alias)
    found.write_approval = input.write_approval
    this.emit('connectors_changed')
  }

  // disable bağlayıcıyı art arda çökmüş gibi devre dışı bırakır (yalnız demo kancası).
  disable(alias: string) {
    const found = this.find(alias)
    found.status = 'disabled'
    found.reason = 'art arda çöktü: süreç beklenmedik biçimde kapandı'
    this.emit('connectors_changed')
  }

  async pending(): Promise<ConnectorApproval[]> { return structuredClone([...this.approvals.values()].map(item => item.approval)) }

  async approval(id: string): Promise<ConnectorApprovalView> {
    const item = this.approvals.get(id)
    if (!item) throw demoError('onay bulunamadı ya da artık beklemiyor', 404)
    return structuredClone({ approval: item.approval, full_args: item.full })
  }

  async resolve(id: string, approve: boolean, digest = ''): Promise<ConnectorApproval> {
    const item = this.approvals.get(id)
    if (!item) throw demoError('onay bulunamadı ya da artık beklemiyor', 404)
    if (approve && digest !== item.approval.args_digest) throw demoError('onaylanan argümanların özeti bekleyen çağrınınkiyle uyuşmuyor', 409)
    const resolved = { ...item.approval, status: approve ? 'approved' : 'denied' }
    item.settle(approve ? 'approved' : 'denied')
    return structuredClone(resolved)
  }

  private record(found: DemoConnector, tool: ConnectorTool, caller: string, args: Record<string, unknown>, status: string, durationMs: number) {
    const row: ConnectorCall = { id: ++this.nextCall, at: new Date().toISOString(), alias: found.alias, tool: tool.name, real_tool: tool.tool, caller, duration_ms: durationMs, status, is_error: status !== 'ok', result_bytes: status === 'ok' ? 64 : 0, args: scrubSummary(args) }
    this.calls.push(row)
    this.emit('connector_call')
    return row
  }

  // call bir ajanın aracı çağırmasını taklit eder: yazan araç ve onay açıkken çağrı panelde karar verilene (ya da süre dolana) dek bekler.
  async call(exposed: string, args: Record<string, unknown> = {}, caller = 'ajan:Claude Code'): Promise<{ status: string; call_id: number }> {
    const found = this.list.find(item => item._tools.some(tool => tool.name === exposed))
    const tool = found?._tools.find(item => item.name === exposed)
    if (!found || !tool) throw demoError('bilinmeyen araç', 404)
    if (found.status !== 'ready') throw demoError(`bağlayıcı ${found.alias} şu an hazır değil`, 409)
    const started = Date.now()
    if (tool.writes && found.write_approval) {
      const id = `ca_demo_${++this.nextApproval}`
      const createdAt = new Date()
      const approval: ConnectorApproval = { id, alias: found.alias, tool: exposed, caller, args: scrubSummary(args), args_digest: fakeDigest(JSON.stringify(args)), status: 'pending', created_at: createdAt.toISOString(), expires_at: new Date(createdAt.getTime() + this.approvalMs).toISOString() }
      const verdict = await new Promise<'approved' | 'denied' | 'expired'>(resolve => {
        const timer = setTimeout(() => settle('expired'), this.approvalMs)
        const settle = (value: 'approved' | 'denied' | 'expired') => { clearTimeout(timer); if (this.approvals.delete(id)) { this.emit('connector_approval'); resolve(value) } }
        this.approvals.set(id, { approval, full: args, settle })
        this.emit('connector_approval')
      })
      if (verdict !== 'approved') {
        const row = this.record(found, tool, caller, args, verdict === 'denied' ? 'denied' : 'approval_timeout', Date.now() - started)
        return { status: row.status, call_id: row.id }
      }
    }
    const row = this.record(found, tool, caller, args, 'ok', Date.now() - started + 12 + Math.floor(Math.random() * 40))
    return { status: row.status, call_id: row.id }
  }
}
