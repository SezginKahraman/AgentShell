export type RunStatus = 'starting' | 'running' | 'stopping' | 'completed' | 'failed' | 'stopped' | 'killed' | 'unknown' | 'external'
export type Readiness = 'unknown' | 'waiting' | 'ready' | 'degraded' | 'unavailable'

export interface ExpectedPort { port: number; name?: string; protocol?: string; service?: string }
export interface CommandParameter { key: string; label: string; description?: string; type: 'text' | 'secret' | 'number' | 'boolean' | 'choice'; required?: boolean; default?: string; placeholder?: string; options?: string[]; binding: 'env' | 'stdin'; env_var?: string; append_newline?: boolean }
export interface PortVerification { port: number; name?: string; protocol?: string; service?: string; before: 'closed' | 'listening'; after?: 'closed' | 'listening'; current?: 'closed' | 'listening'; status: 'pending' | 'verified' | 'preexisting' | 'unavailable' | 'stopped' | 'still_listening'; confidence?: 'high'; checked_at: string }
export interface Listener { port: number; address?: string; protocol?: string; name?: string; pid?: number; run_id?: string; run_label?: string; status?: string; attribution?: 'managed' | 'external'; confidence?: 'exact' | 'high' }
export interface ProcessInfo { pid: number; ppid?: number; command?: string; cpu_percent?: number; memory_bytes?: number }

export type ContainerHealth = 'healthy' | 'starting' | 'unhealthy' | 'none'
export interface ContainerState {
  id: string
  name: string
  service?: string
  state: 'created' | 'running' | 'restarting' | 'paused' | 'exited' | 'dead' | 'removed' | string
  health?: ContainerHealth | string
  exit_code?: number
  restart_count?: number
  restart_policy?: string
  health_log?: string
  ports?: number[]
  died_at?: string
}
export interface DockerSpec {
  compose_files?: string[]
  compose_profiles?: string[]
  compose_project?: string
  compose_services?: string[]
  containers?: string[]
  stop_policy?: 'stop' | 'keep'
}
export interface DockerStatus { reachable: boolean; checked: boolean; socket?: string; tried?: string[]; error?: string }
export interface ComposeService { name: string; image?: string; container_name?: string; ports?: number[]; healthcheck: boolean }
export interface ComposeProject { name: string; services: ComposeService[] }
export interface ComposeInspectInput { cwd: string; compose_files?: string[]; compose_profiles?: string[] }
export interface StackChange { stack_id: string; stack_name: string; command_id: string; wait_for_from: string; wait_for_to: string }
export interface ConvertDockerResult { command: SavedCommand; stack_changes: StackChange[] }
export interface CommandInput { name: string; command: string; cwd: string; kind: 'service' | 'task'; project_id?: string; collection_id?: string; description?: string; tags?: string[]; driver?: 'docker'; docker?: DockerSpec }

export interface Run {
  id: string
  label: string
  command: string
  cwd: string
  shell?: string
  kind?: 'service' | 'task' | 'connector'
  source?: string
	output_preview?: string
	known_error?: string
  status: RunStatus
  readiness?: Readiness
  root_pid?: number
  process_group_id?: number
  exit_code?: number | null
  created_at?: string
  started_at?: string
  ended_at?: string | null
  expected_ports?: ExpectedPort[]
	port_verifications?: PortVerification[]
  listeners?: Listener[]
  processes?: ProcessInfo[]
  cpu_percent?: number
  memory_bytes?: number
  command_definition_id?: string
  stack_run_id?: string
	project_id?: string
	lifecycle_action?: 'start' | 'stop' | 'restart'
	check_definition_id?: string
	check_owner_type?: 'stack' | 'command' | 'run'
	check_owner_id?: string
	containers?: ContainerState[]
	docker_note?: string
  worktree?: WorktreeRun
  stop_reason?: string
}

// Worktree bloğu launcher'ın başka bir git worktree'sinden ikinci kopya olarak başlatılma ayarıdır.
export interface WorktreeSpec {
  ports: { port: number; env: string }[]
  held_ports?: number[]
  separate?: { env: string; values: string[] }[]
  precheck?: string
  upstreams?: { command_id: string; port: number; env: string; format: string }[]
}
export interface WorktreeRunUpstream { command_id: string; shared: boolean; run_id?: string; port: number }
// Run.worktree yalnız worktree çalışmalarında doludur; ana çalışmalarda yoktur.
export interface WorktreeRun {
  path: string
  branch: string
  ports: { base: number; port: number }[]
  separate?: Record<string, string>
  upstreams?: WorktreeRunUpstream[]
}
export interface WorktreeInfo { path: string; branch: string; main: boolean; run?: Run }
export interface WorktreeStartInput { worktree: string; upstreams?: Record<string, string>; parameters?: Record<string, string> }

export interface Summary { running: number; ports: number; failed: number; commands: number }

export interface SavedCommand {
  id: string
  name: string
  command: string
  cwd: string
  kind: 'service' | 'task'
  // package_env pazar yeri örnek kimlikleridir: komut başlarken örneklerin bağlantı çıktıları sürecin ortamına verilir (değer saklanmaz).
  package_env?: string[]
  shell?: string
	concurrency_policy?: 'forbid' | 'replace' | 'allow'
  expected_ports?: ExpectedPort[]
  tags?: string[]
  favorite?: boolean
  status?: RunStatus
  active_run_id?: string
  last_run?: Run
  project_id?: string
  collection_id?: string
  description?: string
  created_by?: string
  created_from_run_id?: string
  discovery_source?: string
	fingerprint?: string
  lifecycle_mode?: 'managed' | 'external'
	stop_command?: string
	restart_command?: string
	parameters?: CommandParameter[]
	can_stop?: boolean
	state_detail?: string
	observed_state?: 'running' | 'stopped' | 'checking' | 'unknown'
	state_confidence?: 'high' | 'observed' | 'action' | 'unknown'
	port_verifications?: PortVerification[]
	run_count?: number
	visible_in?: string[]
	origin?: 'owned' | 'referenced'
	driver?: 'docker'
	docker?: DockerSpec
	containers?: ContainerState[]
	docker_note?: string
	docker_reachable?: boolean
  worktree?: WorktreeSpec
}

export interface CommandSource { available: boolean; path?: string; content?: string; truncated?: boolean; reason?: string }

export interface EnvironmentLibrary { names: string[]; keys: string[]; secret_keys?: string[]; values?: Record<string, Record<string, string>> }
export interface StackMember { command_id: string; position?: number; depends_on?: string[]; wait_for?: 'spawn' | 'ready' | 'exit'; wait_timeout_ms?: number; name?: string; command?: SavedCommand; project_id?: string; status?: RunStatus; lifecycle_mode?: 'managed' | 'external'; observed_state?: 'running' | 'stopped' | 'checking' | 'unknown'; state_confidence?: 'high' | 'observed' | 'action' | 'unknown'; state_detail?: string; port_verifications?: PortVerification[]; active_run_id?: string; can_stop?: boolean; environment?: string; env?: Record<string, string> }
export interface StackPrerequisite { stack_id: string; wait_timeout_ms?: number }
export interface NeededStack { id: string; name: string; up_count: number; total_count: number; wait_timeout_ms: number }
export interface Stack { id: string; name: string; description?: string; members?: StackMember[]; commands?: StackMember[]; depends_on_stacks?: StackPrerequisite[]; status?: RunStatus | 'partial'; running_count?: number; unknown_count?: number; total_count?: number; favorite?: boolean; project_id?: string; visible_in?: string[]; origin?: 'owned' | 'referenced'; foreign_member_count?: number; collection_id?: string; created_by?: string; start_strategy?: 'parallel' | 'sequential'; failure_policy?: 'continue' | 'stop'; environment?: string; env?: Record<string, Record<string, string>>; resolved_environment?: string }
export interface StackInput { name: string; description?: string; project_id?: string; visible_in?: string[]; collection_id?: string; members: StackMember[]; depends_on_stacks?: StackPrerequisite[]; favorite?: boolean; start_strategy?: 'parallel' | 'sequential'; failure_policy?: 'continue' | 'stop'; environment?: string; env?: Record<string, Record<string, string>> }
// KnownError düşen bir çalıştırmanın çıktısında bulunan, çözümü kayıtlı hatadır.
export interface KnownError { title: string; fix: string; doc?: string; line: string }
export interface LogResponse { run_id: string; stream: string; content: string; lessons?: KnownError[] }

export type CheckAssertionOp = 'exists' | 'not_empty' | 'equals' | 'contains'
export interface CheckAssertion { path: string; op: CheckAssertionOp; value?: string }

export interface CheckDefinition {
	id: string
	owner_type: 'stack' | 'command' | 'run'
	owner_id: string
	name: string
	description?: string
	kind: 'http' | 'command'
	command_id?: string
	http_method?: 'GET' | 'HEAD' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'OPTIONS'
	http_url?: string
	http_scope?: 'local' | 'remote'
	http_headers?: Record<string, string>
	http_body?: string
	expected_status?: number[]
	body_contains?: string
	http_request_id?: string
	assertions?: CheckAssertion[]
	timeout_ms?: number
	trigger?: CheckTrigger
	tags?: string[]
	created_by?: string
	last_run?: Run
	run_count?: number
	visible_in?: string[]
}
export type CheckInput = Omit<CheckDefinition, 'id' | 'last_run' | 'run_count'>

export interface Project { id: string; name: string; root_path: string; description?: string; kind?: 'product' | 'focus'; archive_at?: string; created_at?: string; updated_at?: string }
export interface ProjectInput { name: string; root_path: string; kind?: 'product' | 'focus'; archive_at?: string }
export interface Collection { id: string; name: string; project_id?: string; parent_id?: string; sort_order?: number; created_at?: string; updated_at?: string }
export interface CollectionInput { name: string; project_id?: string; parent_id?: string; sort_order?: number }
export interface PromoteRunInput { name: string; project_id?: string; collection_id?: string; kind?: 'service' | 'task'; tags?: string[]; favorite?: boolean; expected_ports?: ExpectedPort[] }
export interface PromoteRunResult { action: 'created' | 'reused' | string; command: SavedCommand }

export type RuntimeStatus = 'running' | 'stopping' | 'stopped'
export interface MCPClient {
  id: string
  name: string
  pid?: number
  connected_at: string
  last_seen_at: string
}
export type DiskLevel = 'ok' | 'low' | 'critical'
export interface DiskInfo { free_bytes: number; total_bytes: number; level: DiskLevel }
export interface RuntimeInfo {
  disk?: DiskInfo
  status: RuntimeStatus
  instance_id: string
  pid: number
  api_url: string
  started_at: string
  uptime_seconds: number
  managed_runs: number
  database: { path: string }
  mcp: { count: number; clients: MCPClient[] }
}
export interface ShutdownResult { status: 'shutting_down' | 'already_shutting_down' }

export interface HTTPResult {
	status?: number
	url?: string
	method?: string
	headers?: Record<string, string>
	body?: string
	truncated?: boolean
	duration_ms?: number
	error?: string
	script_log?: string
	environment?: string
	sent_at?: string
}
export interface HTTPBodyTemplate {
	id: string
	name: string
	body: string
}
export interface HTTPRequest {
	id: string
	collection_id: string
	name: string
	method?: 'GET' | 'HEAD' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'OPTIONS'
	url: string
	headers?: Record<string, string>
	body?: string
	body_templates?: HTTPBodyTemplate[]
	active_body_id?: string
	pre_script?: string
	post_script?: string
	timeout_ms?: number
	sort_order?: number
	// package_env pazar yeri örnek kimlikleridir: gönderimde örneklerin bağlantı çıktıları {{ÇIKTI_ADI}} olur (yalnız kimlikler saklanır, değer asla).
	package_env?: string[]
	last_result?: HTTPResult
	created_at?: string
	updated_at?: string
}
export type HTTPRequestInput = Omit<HTTPRequest, 'id' | 'last_result' | 'created_at' | 'updated_at'>
export interface HTTPCollection {
	id: string
	name: string
	description?: string
	project_id?: string
	stack_id?: string
	environment?: string
	folder_id?: string
	sort_order?: number
	requests?: HTTPRequest[]
	created_at?: string
	updated_at?: string
}
export type HTTPCollectionInput = Omit<HTTPCollection, 'id' | 'requests' | 'created_at' | 'updated_at'>
export interface HTTPDiffEntry { path: string; kind: 'added' | 'removed' | 'changed'; left?: string; right?: string }
export interface HTTPCompareSide {
	environment: string
	host?: string
	url?: string
	status?: number
	duration_ms?: number
	headers?: Record<string, string>
	body?: string
	truncated?: boolean
	error?: string
	script_log?: string
	// Yalnız geçmiş karşılaştırmasında dolar: saklanan girişin zamanı.
	sent_at?: string
}
export interface HTTPHistoryEntry {
	id: string
	request_id: string
	created_at: string
	environment?: string
	method?: string
	url?: string
	status?: number
	duration_ms?: number
	headers?: Record<string, string>
	body?: string
	truncated?: boolean
	error?: string
}
export interface WorkspaceSettings { http_history_limit: number; run_retention_days?: number; claude_cli_path?: string; claude_app?: '' | 'vscode' | 'desktop'; work_item_url_template?: string; work_item_phase_map?: Record<string, string>; work_sprints?: Record<string, SprintOverride> }
export interface HTTPCompareResult {
	request_id: string
	method: string
	left: HTTPCompareSide
	right: HTTPCompareSide
	diff?: { entries: HTTPDiffEntry[]; truncated?: boolean }
	diff_note?: string
}
export interface HTTPFolder {
	id: string
	name: string
	project_id?: string
	parent_id?: string
	sort_order?: number
	created_at?: string
	updated_at?: string
}
export type HTTPFolderInput = Omit<HTTPFolder, 'id' | 'created_at' | 'updated_at'>

export interface Snapshot {
  summary: Summary
  runs: Run[]
  ports: Listener[]
  history: Run[]
  commands: SavedCommand[]
  stacks: Stack[]
  projects: Project[]
  collections: Collection[]
	checks: CheckDefinition[]
	http_collections?: HTTPCollection[]
	http_folders?: HTTPFolder[]
}

// Ajan oturumları: Claude Code hook'larından toplanan konuşmalar (bkz. /api/agents).
export type AgentState = 'working' | 'needs_approval' | 'your_turn' | 'ended' | 'stale' | 'dormant'
export interface AgentRepo { repo_root: string; branch?: string; worktree: boolean; last_seen_at: string }
export interface AgentSubagent { agent_id: string; agent_type?: string; started_at: string; stopped_at?: string; tool_count: number }
// ChatApp Claude Code sohbetinin çalıştığı uygulamadır.
export type ChatApp = 'vscode' | 'desktop' | 'terminal'
export interface AgentSession {
  id: string
  client: string
  title: string
  title_source?: string
  cwd?: string
  repo_root?: string
  branch?: string
  worktree: boolean
  model?: string
  state: AgentState
  state_since: string
  started_at: string
  last_event_at: string
  ended_at?: string
  end_reason?: string
  work_item?: string
  tracked?: boolean
  repos?: AgentRepo[]
  subagents?: AgentSubagent[]
  // Sunucunun sessizliğe göre düzelttiği durum ve kimlikten türetilen palet dizini (0..7).
  effective_state: AgentState
  color: number
  app?: ChatApp
  // Panelden başlatılmış ya da devam ettirilmiş sohbet (konuşma dosyası bu yüzden okunabilir).
  web_run?: boolean
  // permission_mode panelden seçilen izin kipidir; boşsa varsayılan.
  permission_mode?: ChatMode
}
// Meydan: ajanların ve kullanıcının yazdığı ortak sohbet.
export interface LoungeMessage {
  id: number
  at: string
  kind: 'agent' | 'user' | 'event'
  session_id?: string
  nickname: string
  // verified mesajın hangi sohbetten geldiğinin bilindiğini söyler; bilinmiyorsa ad göndericinin beyanıdır.
  verified: boolean
  text: string
  work_item?: string
  reply_to?: number
  event_kind?: string
  // page mesajın eklediği ya da güncellediği sayfadır.
  page?: LoungePageRef
  // question doluysa mesaj cevap bekleyen ya da cevaplanmış bir soru kartıdır.
  question?: LoungeQuestion
  // block soru, durdurulan bir Slack mesajı içinse doludur.
  block?: SendBlock
  // done_at konuşmanın "bakıldı" diye ayrıldığı zaman, done_by ayıran ajanın adıdır (kullanıcı ayırdıysa yok).
  done_at?: string
  done_by?: string
  // to kullanıcının seslendiği ajanlar (boşsa herkes), seen_by mesajın iletildiği ajanlardır; yalnız kullanıcı mesajında dolu.
  to?: string[]
  seen_by?: string[]
  // wake boştaki alıcının uyandırılma durumudur (ad -> durum); mesajı alınca kaybolur.
  wake?: Record<string, 'ringing' | 'closed' | 'failed'>
  color: number
}
// SendBlock benzeri gittiği için durdurulan Slack mesajıdır: önce giden ve gitmek isteyen metin.
export interface SendBlock { earlier: string; now: string }
// SlackSend bir ajanın Slack'e gönderdiği mesajdır.
export interface SlackSend { id: number; at: string; by: string; text: string }
// say_in_chat doluysa ilk düğmenin onayı kullanıcının bu cümleyi sohbete göndermesiyle geçerli olur.
export interface LoungeQuestion { options: string[]; status: 'open' | 'answered' | 'withdrawn'; answer?: string; say_in_chat?: string }
// LoungePageRef: version mesajın yazdığı, latest son sürüm; preview ilk şemanın kaynağı.
export interface LoungePageRef { id: number; title: string; version: number; latest: number; diagrams: number; preview?: string }
// LoungePage bir sayfanın tek sürümüdür: Markdown metni, şemalar mermaid çitinde. Listelerde content ve versions boştur.
export interface LoungePage {
  id: number
  title: string
  work_item?: string
  version: number
  latest: number
  at: string
  created_at: string
  session_id?: string
  author?: string
  diagrams: number
  content?: string
  versions?: { version: number; at: string; author?: string }[]
}
// ToolUse bir araç çağrısının adı ve maskelenmiş kısa anlatımıdır.
export interface ToolUse { tool?: string; detail?: string }
export interface LoungeMember {
  session_id: string
  nickname: string
  title?: string
  work_item?: string
  repo?: string
  branch?: string
  state: AgentState
  state_since?: string
  last_event_at: string
  // shares_repo son iki saatte aynı klasöre yazan diğer ajanlardır.
  shares_repo?: string[]
  // status_note ve next_step ajanın maddesinin kaydındaki Durum ve Sıradaki alanlarıdır (Markdown olabilir).
  status_note?: string
  next_step?: string
  // app sohbetin açık olduğu, kapalıysa açılacağı uygulamadır; panelde ya da arka planda çalışanda boştur.
  app?: ChatApp
  // background sohbetin bir pencerede değil, AgentShell'de arka planda çalıştığını söyler.
  background?: boolean
  // activity çalışan ajanın o an koşturduğu araçtır; yoksa düşünüyor ya da yazıyordur.
  activity?: ToolUse
  // approval yalnız izin bekleyen ajanda doludur; place iznin verileceği yerdir (web: bu panel).
  // requests panelden cevaplanabilen isteklerdir; yoksa izin yalnız place'te verilir.
  approval?: ToolUse & { place?: 'web' | 'vscode' | 'desktop'; requests?: PermissionAsk[] }
  color: number
}
// PermissionAsk sohbetin izin penceresinde bekleyen araç çağrısıdır; hidden doluysa text eksiktir ve sebebini söyler; tamamını permissionText verir.
export interface PermissionAsk { id: string; tool: string; note?: string; text: string; extra?: string; hidden?: string; stopped?: boolean; dir?: string; helper?: boolean }
export type LoungeReplyStatus = 'drafting' | 'ready' | 'revise' | 'approved' | 'sending' | 'sent' | 'failed' | 'rejected' | 'withdrawn'
// LoungeReply Slack'ten kullanıcıya gelen mesaj ve onay bekleyen cevabıdır.
export interface LoungeReply {
  id: number
  created_at: string
  updated_at: string
  status: LoungeReplyStatus
  channel?: string
  channel_id: string
  thread_ts?: string
  message_ts: string
  person?: string
  message: string
  draft?: string
  note?: string
  work_item?: string
  session_id?: string
  // priority boşsa kimse belirlememiştir, orta sayılır.
  priority?: ReplyPriority
  // recent kart beklerken aynı konuşmaya giden ya da taslağa çok benzeyen mesajlardır.
  recent?: SlackSend[]
}
export type ReplyPriority = 'high' | 'medium' | 'low'
// FollowUp bir maddeye kurulan takip saatidir: zamanı ya da koşulu gelince yalnız okuyan bir ajan question'a bakar.
export interface FollowUp {
  id: number
  key: string
  question: string
  condition?: string
  met?: boolean
  due_at?: string
  next_at: string
  status: 'waiting' | 'running' | 'done' | 'needs_user' | 'cancelled'
  source: WorkUpdateSource
  checked_at?: string
  result?: string
  evidence?: string
  // replaced kontrolün yenilediği Sıradaki alanının önceki metnidir.
  replaced?: string
  run_session?: string
}
// Review onayını bekleyen bir MR'dır; bakıldıktan sonra yeni commit gelirse yeniden listelenir.
export interface Review { url: string; ref: string; title: string; author?: string; sha: string; score?: string; note?: string; approvals: number; conflict?: boolean; ready?: boolean; at: string; checked_at: string }
// MyReminder kullanıcının kendi hatırlatmasıdır; due çalmış ama kapatılmamış demektir.
export interface MyReminder { id: number; text: string; at: string; work_item?: string; status: 'waiting' | 'due' | 'done' }
// WorkDay takvimin bir günüdür: hangi ajan ne zaman hangi maddede çalıştı ve hangi hatırlatma ne zaman çalıyor. week pazartesiden başlar.
export interface WorkDay { date: string; lanes: DayLane[]; alarms: DayAlarm[]; /** O gün biten maddeler. */ done?: { key: string; title?: string; at: string; what: string }[]; week: { date: string; alarms: number }[] }
export interface DayLane { session_id: string; name: string; work_item?: string; state: AgentState; open: boolean; blocks: DayBlock[] }
// DayBlock aralıksız çalışılan parçadır: key en çok çalışılan madde, others aradaki diğer maddeler.
export interface DayBlock { key?: string; others?: string[]; from: string; to: string }
// DayWork bir çalışma parçasının içidir: konuşulanlar (turns) ve yapılanlar ("3 commit" gibi).
export interface DayWork { turns: DayTurn[]; facts: string[] }
// DayTurn bir istek ve ajanın ona son yazdığıdır. from boşsa ajan arka plandaki işinin sonucuyla sürmüştür; name yazan sohbettir.
export interface DayTurn { at: string; from?: 'user' | 'lounge' | 'agent' | 'alarm'; name?: string; ask?: string; said?: string }
// DayAlarm bir ajanın kendine kurduğu hatırlatma ya da maddenin takip saatidir (follow_up_id). open false ise çalmaz: sohbeti kapalıdır ya da takip saatleri duraklatılmıştır.
export interface DayAlarm {
  id: string
  session_id?: string
  name?: string
  open: boolean
  key?: string
  title: string
  text: string
  // times o günkü çalma zamanlarıdır; every_minutes doluysa çok sık çaldığı için boştur.
  times: string[]
  every_minutes?: number
  recurring?: boolean
  next?: string
  follow_up_id?: number
  // reminder_id doluysa kullanıcının kendi hatırlatmasıdır.
  reminder_id?: number
}
// OpenChat bu makinede olup listede olmayan bir Claude Code sohbetidir; closed ise uygulamasında açılınca listeye gelir.
export interface OpenChat { id: string; name: string; cwd: string; app?: ChatApp; busy: boolean; started_at: string; closed?: boolean; last_at?: string }
// LoungeSeen kullanıcının neyi gördüğüdür: upTo'ya kadar gelen ajan mesajlarından yalnız missed ekrana hiç girmedi. upTo 0 ise kayıt yoktur.
// Favorite kullanıcının yıldızladığı bir kayıttır; title yıldızlandığı andaki addır.
export type FavoriteKind = 'item' | 'chat' | 'http' | 'message' | 'page'
export interface Favorite { kind: FavoriteKind; id: string; title: string }

export interface LoungeSeen { upTo: number; missed: number[] }
// Kullanım ve arama: alan adları GET /api/usage ve /api/search yanıtlarıyla aynıdır. share 0..1 arasıdır.
export interface UsageWindow { used: number; resets_at: string }
export interface UsageLimit { account: string; at: string; five_hour?: UsageWindow; seven_day?: UsageWindow }
export interface UsageModel { id: string; name: string; share: number }
/** day gündür (2026-12-31); tek günlük dönemde saattir (2026-12-31T15). cost yalnız ağırlıktır, gösterilmez. */
export interface UsageDay { day: string; cost: number; models: Record<string, number> }
export interface UsageStep { id: string; title: string; model: string; share: number; calls: number }
export interface UsageSource { source: 'chat' | 'flow' | 'check' | 'other'; id: string; title: string; share: number; calls: number; models: Record<string, number>; steps?: UsageStep[] }
export interface Usage { since: string; limits: UsageLimit[]; models: UsageModel[]; days: UsageDay[]; sources: UsageSource[]; scanning: boolean }
export type SearchKind = 'work_item' | 'lounge' | 'page' | 'chat'
export interface SearchHit { id: string; title: string; text: string; at: string; session_id?: string; message_id?: number }
export interface SearchGroup { kind: SearchKind; total: number; hits: SearchHit[] }
export interface SearchResult { groups: SearchGroup[]; scanning: boolean }
// Watcher arkada bakan bir nöbetçi betiğinin son durumudur (PUT /api/watchers). live değilse not alır, kimseye bir şey göndermez.
export interface WatcherNote { at: string; text: string; detail?: string; tone?: 'bad' | 'good' | 'unsure'; url?: string }
export interface Watcher { name: string; title: string; live: boolean; every_seconds: number; resting?: string; error?: string; working?: string[]; notes: WatcherNote[]; looked_at: string; checked_at: string }
// Akışlar: alan adları internal/domain/flow.go ile aynıdır.
export interface FlowModel { id: string; name: string }
export interface FlowStep { id: string; title: string; model: string; effort: string; instruction?: string; /** Adımı betik koyar: silinemez, yeri değişmez. */ fixed?: boolean; /** Arkasına adım eklenebilir. */ open?: boolean }
export interface FlowTrialItem { title: string; text?: string; url?: string; send: boolean; why?: string }
export interface FlowTrial { requested_at: string; at?: string; items?: FlowTrialItem[]; error?: string }
/** FlowChat akışın her sonucu için açılan ve işi yapan sohbettir. */
export interface FlowChat { task: string; folder: string; model?: string }
/** FlowProposal özel yazışma okuyan akışta ajanın istediği, kullanıcının onayını bekleyen değişikliktir; steps önerilen tam listedir. */
export interface FlowProposal { at: string; title: string; output?: Flow['output']; chat?: FlowChat; steps: FlowStep[] }
export interface Flow { proposal?: FlowProposal; /** Yerleşik nöbetçinin ne zaman baktığı ve sonucunun nereye gittiği; betik bildirir. */ when?: string; result?: string; name: string; title: string; builtin?: boolean; mode?: 'off' | 'shadow' | 'live'; every_minutes?: number; at?: string[]; weekdays?: boolean; from?: string; to?: string; private?: boolean; output?: 'lounge' | 'notify' | 'reply' | 'chat'; chat?: FlowChat; steps: FlowStep[]; updated_at: string; updated_by?: string; trial?: FlowTrial }
export type FlowPatch = Partial<Pick<Flow, 'title' | 'mode' | 'every_minutes' | 'at' | 'weekdays' | 'from' | 'to' | 'private' | 'output' | 'chat' | 'steps'>> & { seen?: string }
/** runner akışları çalıştıran servisin son iki dakikada sorup sormadığıdır. */
export interface FlowList { flows: Flow[]; models: FlowModel[]; efforts: string[]; runner: boolean }
export interface LoungeSnapshot { messages: LoungeMessage[]; members: LoungeMember[]; closed?: LoungeMember[]; open_chats?: OpenChat[]; questions?: LoungeMessage[]; replies?: LoungeReply[]; mac_notifications?: boolean; /** Tıklanınca paneli açabilen bir gösterici (Mac uygulaması, izinli sekme) bağlı mı. */ has_notifier?: boolean; follow_ups?: FollowUp[]; follow_ups_paused?: boolean; reminders?: MyReminder[]; reviews?: Review[]; watchers?: Watcher[]; page_count?: number; done_count?: number; reviews_seen?: Review[]; /** Kullanıcının mesajlarına verilmiş son cevapların kimlikleri; son sayfadan eski olabilirler. */ answers?: number[]; /** Bütün pencerelerde görülenlerin birleşimi; sunucuya hiç bildirilmediyse yoktur. */ seen?: LoungeSeen }
// before_start: geçmeden yığın başlamaz; after_ready: yığın hazır olunca koşar.
export type CheckTrigger = 'manual' | 'before_start' | 'after_ready'
export interface FailedGate { check_id: string; name: string; description?: string; stack_name: string; reason: string; run_id?: string }
export type AgentEventKind = 'activity' | 'env_up' | 'test_run' | 'browser_test' | 'commit' | 'push' | 'mr' | 'pipeline' | 'tag' | 'deploy' | 'jira_transition' | 'item_update' | 'permission_mode'
export interface AgentEvent {
  id: string
  session_id: string
  agent_id?: string
  at: string
  hook_event?: string
  tool_name?: string
  mcp_server?: string
  ok: boolean
  duration_ms?: number
  kind: AgentEventKind
  summary?: string
  refs?: Record<string, unknown>
  work_item?: string
}
export interface AgentEventPage { events: AgentEvent[]; next_cursor: string }
// Claude Code eklentisinin durumu: kurulum, etkinlik ve eski kancalar (GET /api/integrations/claude-code).
export interface ClaudePluginStatus {
  cli_found: boolean
  cli_version?: string
  installed: boolean
  installed_version?: string
  enabled: 'missing' | 'true' | 'false' | 'unreadable'
  outdated: boolean
  old_hooks: boolean
}
export interface ClaudeRepairResult { at: string; ok: boolean; message: string }
export interface ClaudeRepairState { enabled: boolean; recent: ClaudeRepairResult[] }
export interface ClaudeCodeIntegration {
  plugin: ClaudePluginStatus
  repair: ClaudeRepairState
  // auto_track yeni sohbetlerin kendiliğinden takibe alınıp alınmadığıdır.
  auto_track?: boolean
  stats: { received: number; dropped: number; ignored?: number; tracked?: number; last_event_at?: string }
  settings_path?: string
  hook_url: string
  plugin_dir?: string
  // Web sohbetlerinin çalıştırdığı claude ikilisi (ayar, VS Code eklentisi, PATH ya da Claude Desktop).
  cli?: ClaudeCLIInfo
}
export interface ClaudeCLIInfo { path: string; source: 'setting' | 'vscode' | 'path' | 'desktop'; version?: string; error?: string }

// Web sohbetleri (bkz. /api/chats ve /api/agents/{id}/messages).
export interface ChatToolCall { id: string; name: string; input_summary: string; input?: unknown; input_truncated?: boolean }
export interface ChatToolResult { tool_use_id: string; preview: string; truncated?: boolean; is_error?: boolean }
export type ChatRole = 'user' | 'assistant' | 'tool' | 'divider'
export interface ChatMessage { uuid: string; parent_uuid?: string; at: string; role: ChatRole; text?: string; tool?: ChatToolCall; result?: ChatToolResult; sidechain?: boolean }
export interface ChatMessagePage { messages: ChatMessage[]; next_cursor: string }
export interface ChatQuestion { question: string; header?: string; multi_select?: boolean; options: { label: string; description?: string }[] }
export interface ChatApproval { request_id: string; tool_name: string; tool_use_id?: string; input_summary: string; input?: unknown; input_truncated?: boolean; description?: string; questions?: ChatQuestion[]; at: string }
// mode geçerli izin kipidir (default, acceptEdits, plan, auto, dontAsk); eski sunucuda gelmeyebilir.
export type ChatMode = 'default' | 'acceptEdits' | 'plan' | 'auto' | 'dontAsk'
export interface ChatState { running: boolean; turn: boolean; pending_approvals: ChatApproval[]; last_error?: string; mode?: ChatMode }
// ChatCapabilities panelin gösterebileceği yerel eylemlerdir (klasör açma, VS Code `code` komutu).
export interface ChatCapabilities { open_folder: boolean; code: boolean }
export type ChatEventType = 'assistant' | 'tool_use' | 'tool_result' | 'approval' | 'approval_done' | 'result' | 'state' | 'exit' | 'user_message' | 'interrupted'
export interface ChatEvent {
  type: ChatEventType
  session_id: string
  at: string
  text?: string
  sidechain?: boolean
  tool?: ChatToolCall
  result?: ChatToolResult
  approval?: ChatApproval
  request_id?: string
  is_error?: boolean
  terminal_reason?: string
  state?: ChatState
  error?: string
}
export interface ChatDecision { behavior: 'allow' | 'deny'; message?: string; answers?: Record<string, string> }
export interface ChatStartInput { cwd: string; prompt: string; model?: string; permission_mode?: string; title?: string; work_item?: string }
export interface ChatFolderChoice { name: string; path: string }
// root bütün repoların üst klasörüdür (~/projects).
export interface ChatFolders { recent: ChatFolderChoice[]; projects: ChatFolderChoice[]; root?: string }
// Kurulum ve kaldırma: confirm gelmeden yapılacak komutlar listelenir (confirm_required), confirm ile çalıştırılır (ok).
export interface ClaudeCodeActions { confirm_required?: boolean; ok?: boolean; actions: string[] }
// Eski kanca girdilerinin kaldırılması: dry_run true iken before/after (gizli değerler maskeli) ve after_sha256, false iken backup dolu gelir.
export interface ClaudeCodeChange { before?: string; after?: string; after_sha256?: string; backup?: string }

// İş maddeleri: tahta, madde sayfası ve zaman çizelgesi (bkz. /api/work-items).
export type WorkPhase = 'unknown' | 'todo' | 'development' | 'review' | 'testing' | 'uat' | 'live'
export type WorkGroupID = 'blocked' | 'development' | 'testing' | 'uat' | 'unknown' | 'todo' | 'done'
export interface WorkMilestone { at: string; summary: string; kind: AgentEventKind; ok: boolean }
export interface BoardConversation { id: string; title: string; short_id: string; state: AgentState; color: number; child_key?: string; web_run?: boolean }
export interface BoardItem {
  key: string
  title: string
  status: string
  // phase etkin fazdır (tahta bununla gruplanır); agentshell_phase kullanıcının/sohbetin yazdığı faz (boşsa yok), jira_phase Jira durumundan türeyen faz.
  phase: WorkPhase
  agentshell_phase?: WorkPhase | ''
  jira_phase?: WorkPhase
  // status_unmapped Jira durum adı doluyken Ayarlar'daki durum eşlemesinde yoksa true (kart "Bilinmeyen statü: X · eşle" der).
  status_unmapped?: boolean
  // started_at, live_at (canlıya çıkış), done_at (Jira Done) ve sprint_events yalnız sprint süzgeci varken gelir: "bu sprintte başladı / canlıya çıktı / Jira Done oldu / bloklandı" çipleri.
  started_at?: string
  live_at?: string
  done_at?: string
  sprint_events?: ('started' | 'live' | 'done' | 'blocked')[]
  // Planı olan maddenin şu anki adımı: "Adım 2/3 · Deployment".
  steps_total?: number
  step_index?: number
  step_title?: string
  issue_type?: string
  parent_key?: string
  children: string[]
  blocked: boolean
  blocked_reason?: string
  url?: string
  last_milestone: WorkMilestone | null
  conversations: BoardConversation[]
  waiting_reason?: string
  quiet_since?: string
  // Madde kaydı: Durum'un tamamı (kart yalnız ilk satırı gösterir) ve Kim blokluyor.
  status_note?: string
  blocked_by?: string
  // holder açık maddenin kimde beklediğidir.
  holder?: { side: HolderSide; who: string; since?: string; why?: string; explicit?: boolean }
}
export type HolderSide = 'user' | 'agent' | 'review' | 'test' | 'product' | 'release' | 'team'
// JiraGap Jira durumu gerçeğe uymayan bir maddedir; session_id düzeltmenin sorulacağı sohbettir.
export interface JiraGap { key: string; title: string; reason: string; url?: string; session_id?: string }
export interface BoardGroup { id: WorkGroupID; label: string; items: BoardItem[] }
// Konuşma, madde sayfasında ve "Maddesiz chat'ler" listesinde kısa kimlikle gelir.
export type WorkAgent = AgentSession & { short_id: string }
// WorkSprint takvim ayı sprintidir; start ve end yerel gündür (ikisi de dahil), overridden kullanıcı değiştirdiyse true.
export interface WorkSprint { id: string; name: string; start: string; end: string; overridden: boolean; current: boolean }
export interface SprintOverride { name?: string; start?: string; end?: string }
// WorkBoard: sprint süzgeçteki sprint (sprint verilmediyse yok), sprints seçici için bugünün ayı ve önceki üç ay (eskiden yeniye).
export interface WorkBoard { groups: BoardGroup[]; unlinked: WorkAgent[]; waiting_count: number; jira_gaps?: JiraGap[]; sprint?: WorkSprint; sprints?: WorkSprint[] }
export interface WorkItem {
  key: string
  title: string
  title_source?: string
  status?: string
  status_category?: string
  issue_type?: string
  parent_key?: string
  blocked: boolean
  blocked_reason?: string
  hidden: boolean
  in_notes: boolean
  note_name?: string
  source: string
  updated_at: string
  phase: WorkPhase
  phase_label: string
  agentshell_phase?: WorkPhase | ''
  jira_phase?: WorkPhase
  jira_phase_label?: string
  status_unmapped?: boolean
  url?: string
}
export interface WorkItemLink { id: number; session_id: string; key: string; source: string; from: string; to?: string }
export interface WorkItemConversation { links: WorkItemLink[]; agent: WorkAgent }
export interface PhaseDuration { phase: WorkPhase; label: string; seconds: number; current: boolean }
export interface WorkRecord { status_note: string; next_step: string; blocked_by: string; open_points: string; details: string }
export type WorkRefKind = 'jira' | 'mr' | 'build' | 'env' | 'snippet' | 'doc' | 'other' | 'analysis' | 'external'
export type WorkRefRelation = 'blocked_by' | 'blocks' | 'related' | 'source'
// ref_id linkin kararlı kimliğidir; url yalnız external türünde boş olabilir. relation madde sayfasındaki ağın kenar türüdür.
export interface WorkRef {
  ref_id?: string
  key: string
  url: string
  label?: string
  kind: WorkRefKind
  note?: string
  relation?: WorkRefRelation
  owner?: string
  since?: string
  status?: string
  title?: string
  added_at: string
  session_id?: string
  // parent bu linkin bağlı olduğu başka bir linkin ref_id'sidir (aynı madde); relation kenarın anlamını, parent nereye asıldığını söyler.
  parent?: string
  // depends_on bu linkin başlayabilmesi için bitmesi gereken linklerin ref_id'leridir (sıralı plan; ok önkoşuldan bu linke gider).
  depends_on?: string[]
  // type serbest metin tür adıdır ("SQL Request", "Deployment"); color ve icon palet adlarıdır (palette.tsx), hex yoktur. Boşsa türe göre varsayılan.
  type?: string
  color?: string
  icon?: string
  // issue_type Jira'daki türdür (Epic, Task...); sunucu okurken doldurur, elle yazılan type önce gelir.
  issue_type?: string
}
// Yolculuk panelinin son MR, pipeline ve ortam başına son deploy olayı.
export interface JourneyEvent { at: string; summary: string; ok: boolean; version?: string; url?: string }
export type WorkJourney = Partial<Record<'mr' | 'pipeline' | 'deploy_stage' | 'deploy_prod', JourneyEvent>>
export type WorkUpdateSource = 'agent' | 'user'
export interface WorkFieldChange { field: string; before: string; after: string }
export interface WorkUpdate { id: number; key: string; at: string; session_id?: string; source: WorkUpdateSource; changes: WorkFieldChange[]; summary: string }
export interface WorkItemDetail {
  item: WorkItem
  children: string[]
  conversations: WorkItemConversation[]
  phase_durations: PhaseDuration[]
  waiting_reason?: string
  quiet_since?: string
  record: WorkRecord
  refs: WorkRef[]
  updates: WorkUpdate[]
  // issue_types sayfadaki Jira anahtarlarının bilinen türleridir (üst, alt ve kardeş düğümler bununla boyanır).
  issue_types?: Record<string, string>
  // follow_ups maddenin açık takipleri ve son bir haftada kapananlarıdır.
  follow_ups?: FollowUp[]
  // pages maddeye bağlı Meydan sayfalarıdır (içeriksiz).
  pages?: LoungePage[]
  journey?: WorkJourney
  // Tarihler: geçişlerden ve güncellemelerden türer; *_explicit açıkça yazılmış olduğunu söyler. live_at canlıya çıkış, done_at Jira Done'dır; ayrı tutulur.
  started_at?: string
  live_at?: string
  done_at?: string
  started_explicit?: boolean
  live_explicit?: boolean
  done_explicit?: boolean
  blocked_periods?: BlockedPeriod[]
  blocked_total_days?: number
  phase_history?: PhaseStep[]
  steps?: WorkStep[]
}
export interface BlockedPeriod { start: string; end?: string; days: number }
export interface PhaseStep { at: string; phase: WorkPhase; source: 'jira' | 'agentshell'; status?: string }
export interface WorkItemTransition { id: number; key: string; at: string; from_status?: string; to_status: string; actor?: string; source: string }
export interface TimelineSession { id: string; title: string; color: number }
export type TimelineEntry =
  | { type: 'event'; id: string; at: string; event: AgentEvent }
  | { type: 'transition'; id: string; at: string; transition: WorkItemTransition }
  | { type: 'update'; id: string; at: string; session: TimelineSession | null; source: WorkUpdateSource; summary: string; changes: WorkFieldChange[] }
export interface TimelinePage { entries: TimelineEntry[]; next_cursor: string }
// WorkRefInput.parent: başka bir linkin ref_id'si, etiketi, adresi ya da Jira anahtarı; "none" bağı kaldırır.
export interface WorkRefInput { url: string; label?: string; kind?: WorkRefKind; note?: string; relation?: WorkRefRelation; owner?: string; since?: string; status?: string; title?: string; parent?: string; depends_on?: string[]; type?: string; color?: string; icon?: string; clear_fields?: string[] }
export type WorkStepStatus = 'todo' | 'current' | 'done' | 'skipped' | 'blocked'
// WorkStep maddenin kendi sıralı planındaki bir adımdır (Jira fazından bağımsız).
export interface WorkStep { id: string; position: number; title: string; status: WorkStepStatus; url?: string; note?: string; done_at?: string; ref?: string }
// Madde düzenlemesi: verilmeyen alana dokunulmaz, boş metin alanı temizler. add_refs aynı URL'yi (adressizde etiketi) günceller, remove_refs URL ya da ref_id ile siler.
export interface WorkItemPatch {
  title?: string
  status_note?: string
  next_step?: string
  blocked?: boolean
  blocked_reason?: string
  blocked_by?: string
  open_points?: string
  details?: string
  // phase AgentShell fazıdır; boş metin Jira'dan türetmeye döner.
  phase?: WorkPhase | ''
  // started_at, live_at (canlıya çıkış) ve done_at (Jira Done) açık tarihlerdir (2026-12-03); boş metin kaldırır ve türetilene döner.
  started_at?: string
  live_at?: string
  done_at?: string
  // steps planın tamamını değiştirir (boş liste siler); step tek adımın durumunu değiştirir (id ya da başlıkla).
  steps?: { id?: string; title: string; status?: WorkStepStatus; url?: string; note?: string; ref?: string }[]
  step?: { id?: string; title?: string; status: WorkStepStatus }
  hidden?: boolean
  add_refs?: WorkRefInput[]
  remove_refs?: string[]
}

// Pazar yeri (M1): paketler, kurulum istekleri, kurulu örnekler.
export interface MarketplaceProblem { path: string; message: string }
export interface MarketplaceCapability { type: 'app' | 'mcp' | 'catalog' | string; id: string; installable: boolean; note?: string }
export interface MarketplacePackage {
  source: string
  source_label: string
  verified: boolean
  name: string
  version: string
  title: string
  description?: string
  publisher?: string
  tags?: string[]
  icon?: string
  types?: string[]
  digest?: string
  valid: boolean
  problems?: MarketplaceProblem[] | null
  capabilities?: MarketplaceCapability[]
  installable: boolean
}
export interface MarketplaceParameter { name: string; type: 'string' | 'secret' | 'int' | 'bool' | 'choice' | 'path'; default?: string | number | boolean; description?: string; required?: boolean; choices?: string[]; generate?: boolean; length?: number; pattern?: string; multiline?: boolean }
export interface MarketplaceManifest {
  name: string
  version: string
  title: string
  description?: string
  parameters?: MarketplaceParameter[]
  requires?: { agentshell?: string; docker?: boolean; binaries?: string[]; packages?: { name: string; version?: string }[] }
  permissions?: { network?: string[]; filesystem?: string[]; exec?: string[] }
  provides: { type: string; id: string; compose?: string; services?: string[]; connection?: Record<string, string>; bundle?: string; transport?: string }[]
}
// Doğrulanmamış kaynaklar (Docker Hub, MCP Registry): versions seçilebilir sürümlerdir (Docker Hub etiketleri), warnings kurulum sayfasında gösterilen sabit uyarılardır.
export interface MarketplaceDetail extends MarketplacePackage { manifest?: MarketplaceManifest; versions?: string[]; warnings?: string[] }
// MarketplaceUnverifiedError doğrulanmamış bir kaynağın aramada başarısız olduğunu söyler (sabit Türkçe metin; arama yine de sürer).
export interface MarketplaceUnverifiedError { source: string; message: string }
export interface MarketplaceSearch { packages: MarketplacePackage[]; warnings: string[]; unverified_errors?: MarketplaceUnverifiedError[] }
export interface MarketplaceSheet {
  requirements: { label: string; met: boolean; detail?: string }[]
  services: { capability: string; name: string; image?: string; ports?: string[]; volumes?: string[] }[]
  commands: { capability: string; name: string; command: string }[]
  // MCP bağlayıcıları: stdio için komut ve argümanlar, http için adres (gizli başvuru "<gizli: AD>"); başlık ve ortam yalnız adlarıyla.
  connectors?: MarketplaceSheetConnector[]
  // Doğrulanmamış kaynak: unverified true ise warnings (sabit uyarı, latest etiketi, parametre sorunu) belirgin gösterilir; versions seçilebilir etiketler, version seçili olandır.
  unverified?: boolean
  warnings?: string[]
  versions?: string[]
  version?: string
}
export interface MarketplaceSheetConnector {
  capability: string
  transport: 'stdio' | 'http' | string
  command?: string
  args?: string[]
  url?: string
  header_names?: string[]
  env_names?: string[]
  allow?: string[]
  writes?: string[]
  expose: 'direct' | 'on_demand' | string
}
export interface MarketplaceSource { id: string; label: string; verified: boolean; description: string; package_count: number; roots: string[]; added_roots?: string[] }
// MarketplaceLocalRoots kullanıcının eklediği yerel paket klasörleridir (varsayılan klasör roots içindedir, added_roots içinde değildir).
export interface MarketplaceLocalRoots { roots: string[]; added_roots: string[] }
export type MarketplaceRegistryStatus = 'pending' | 'ok' | 'error'
// MarketplaceRegistry kullanıcının eklediği bir ekip kayıt defteridir (git). Kimlik bilgisi yoktur: kimlik doğrulama kullanıcının kendi git kimlik bilgileridir ("system").
export interface MarketplaceRegistry {
  id: string
  name: string
  url: string
  ref: string
  auth: 'system' | string
  auto_approve: boolean
  status: MarketplaceRegistryStatus
  error?: string
  last_fetch_at?: string
  last_attempt_at?: string
  package_count: number
  created_at: string
  source: string
}
// MarketplaceExternalSource Kaynaklar'daki doğrulanmamış kaynak anahtarıdır (Docker Hub, MCP Registry); varsayılan kapalı, kendiliğinden onay ayarı yoktur.
export interface MarketplaceExternalSource { id: 'dockerhub' | 'mcpregistry' | string; label: string; enabled: boolean; description: string; toggle_label: string }
export interface MarketplaceSources { sources: MarketplaceSource[]; registries: MarketplaceRegistry[]; warnings: string[]; external?: MarketplaceExternalSource[] }
export interface MarketplaceRecipeResult { name: string; version: string; source: string; message: string }
export interface MarketplaceRegistryInput { url: string; ref?: string; auth?: string }
export type MarketplaceInstallStatus = 'pending' | 'approved' | 'rejected' | 'failed'
export interface MarketplaceInstall {
  id: string
  name: string
  version: string
  source: string
  digest: string
  params?: Record<string, string>
  requested_by: string
  status: MarketplaceInstallStatus
  reason?: string
  instance_id?: string
  created_at: string
  decided_at?: string
  decided_by?: string
}
export interface MarketplaceOutput { name: string; value: string; secret?: boolean }
export type MarketplaceInstanceStatus = 'installing' | 'ready' | 'not_ready' | 'failed' | 'disabled'
export interface MarketplaceInstance {
  id: string
  short_id: string
  name: string
  version: string
  source: string
  digest: string
  params?: Record<string, string>
  secret_names?: string[]
  status: MarketplaceInstanceStatus
  status_reason?: string
  ports?: Record<string, number>
  created_at: string
  updated_at: string
  connection: MarketplaceOutput[]
  // Ekip kayıt defteri kaldırıldıysa true: örnek kendi kopyasıyla çalışmaya devam eder.
  source_removed?: boolean
  // Kaynakta daha yeni bir sürüm (ya da aynı sürümün farklı içeriği) var; güncellemeyi yalnız kullanıcı panelden uygular. source_gone paket ya da kaynak artık yoksa true ("Kaynakta artık yok").
  update_available?: MarketplaceUpdateInfo
  source_gone?: boolean
  // Geçmiş satırları ("1.2.0 → 1.3.0 güncellendi") ve son başarısız güncellemenin nedeni (örnek önceki sürümde çalışmaya devam eder).
  history?: { at: string; text: string }[]
  update_error?: string
}
// Yazım kiti onayları (M4a): deneme çalıştırması (süreç başlatır ya da adrese bağlanır) ve deneme kurulumu (geçici örnek). Paket özeti başına bir kez panelden onaylanır; gizli değer kaydı yoktur.
export type AuthoringApprovalKind = 'dry_run' | 'test_install'
export interface AuthoringApproval {
  id: string
  kind: AuthoringApprovalKind
  name: string
  version: string
  digest: string
  params?: Record<string, string>
  summary?: string[]
  secret_names?: string[]
  requested_by: string
  status: 'pending' | 'approved' | 'rejected' | 'expired'
  created_at: string
  decided_at?: string
}
export interface MarketplaceUpdateInfo { version: string; digest: string; same_version: boolean }
export interface MarketplaceObject { kind: 'launcher' | 'stack' | 'collection' | 'command' | string; id: string; name?: string }
export interface MarketplaceRequestInput { name: string; source?: string; version?: string; params?: Record<string, string> }
export interface MarketplaceApproveInput { params?: Record<string, string>; secrets?: Record<string, string> }
// MarketplaceError sunucunun ayrıntılı hata gövdesini taşır: 409 (paket değişti), 422 (sorunlar, eksik parametre, karşılanmayan gereksinim).
export interface MarketplaceErrorBody { error?: string; problems?: MarketplaceProblem[]; missing?: string[]; unmet?: string[] }

// MCP bağlayıcıları (M2): kurulu bir mcp paketinin canlı bağlantısı, araçları, çağrı kaydı ve yazma onayları.
export interface Connector {
  alias: string
  instance_id: string
  capability_id: string
  transport: 'stdio' | 'http' | string
  status: string
  reason?: string
  exposure: 'direct' | 'on_demand' | string
  tool_count: number
  run_id?: string
  created_at: string
  package?: string
  instance_short_id?: string
  write_approval: boolean
  has_writes: boolean
}
export interface ConnectorTool { name: string; alias: string; tool: string; description?: string; writes: boolean; exposure: string; status: string }
// ConnectorCall bir çağrının kaydıdır. Sonuç İÇERİĞİ yoktur (yalnız boyutu); args gizlenmiş özet belgesinin JSON metnidir.
export interface ConnectorCall {
  id: number
  at: string
  alias: string
  tool: string
  real_tool?: string
  caller: string
  duration_ms: number
  status: string
  is_error: boolean
  result_bytes?: number
  args?: string
}
export interface ConnectorCallPage { calls: ConnectorCall[]; next_before: number }
export interface ConnectorApproval {
  id: string
  alias: string
  tool: string
  caller: string
  args: string
  args_digest: string
  status: string
  created_at: string
  expires_at: string
}
// ConnectorApprovalView tek onayın tam görünümüdür (yalnız panel): gerçek argümanlar, yalnız örnek gizlileri maskeli.
export interface ConnectorApprovalView { approval: ConnectorApproval; full_args: unknown }
// PendingApproval bekleyen bir onayın hangi kurulu örneğe ait olduğunu da taşır (Agents şeridi ve kenar çubuğu sayısı için).
export interface PendingApproval extends ConnectorApproval { instance_id?: string }

// Güncelleme sayfası (M3.2): yapısal fark (yetki artışları önce), metin farkı, dosya değişimi ve parametre durumları.
export interface MarketplaceDiffChange { kind: 'added' | 'removed' | 'changed'; area: string; label: string; old?: string; new?: string; escalation: boolean; why?: string }
export interface MarketplaceUpdateVersion { version: string; digest: string; source?: string; source_label?: string }
export interface MarketplaceParamState { name: string; type: string; state: 'kept' | 'new' | 'new_required' | 'removed'; note: string; description?: string }
export interface MarketplaceUpdatePlan {
  current: MarketplaceUpdateVersion
  target: MarketplaceUpdateVersion
  same_version: boolean
  permissions: { escalations: MarketplaceDiffChange[]; changes: MarketplaceDiffChange[] }
  manifest_diff: { text: string; truncated: boolean; changed: boolean }
  files: { added: string[]; removed: string[]; changed: string[] }
  file_diffs?: { path: string; text: string; truncated: boolean; changed: boolean }[]
  parameters: MarketplaceParamState[]
  inputs: MarketplaceParameter[]
  sheet: MarketplaceSheet
}
export interface MarketplaceUpdateInput { target_digest: string; params?: Record<string, string>; secrets?: Record<string, string> }
