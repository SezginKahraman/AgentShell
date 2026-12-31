import { browserCode, signRequest } from './browserKey'
import type { SearchResult, Usage, Flow, FlowList, FlowPatch, Favorite, LoungeMessage, LoungeSeen, DayWork, WorkDay, FailedGate, ReplyPriority, LoungePage, LoungeSnapshot, OpenChat, AuthoringApproval, MarketplaceExternalSource, MarketplaceLocalRoots, MarketplaceManifest, MarketplaceRecipeResult, MarketplaceUpdateInput, MarketplaceUpdatePlan, MarketplaceRegistry, MarketplaceRegistryInput, MarketplaceSources, Connector, ConnectorApproval, ConnectorApprovalView, ConnectorCall, ConnectorCallPage, ConnectorTool, MarketplaceApproveInput, MarketplaceDetail, MarketplaceErrorBody, MarketplaceInstall, MarketplaceInstance, MarketplaceObject, MarketplaceRequestInput, MarketplaceSearch, MarketplaceSheet, MarketplaceSource, ChatCapabilities, ChatMode, ChatDecision, ChatEvent, ChatFolders, ChatMessagePage, ChatStartInput, ChatState, AgentEventPage, AgentSession, CheckDefinition, ClaudeCodeActions, ClaudeCodeChange, ClaudeCodeIntegration, ClaudeRepairState, CheckInput, Collection, CollectionInput, CommandInput, CommandSource, ComposeInspectInput, ComposeProject, ConvertDockerResult, DockerStatus, EnvironmentLibrary, HTTPCollection, HTTPCollectionInput, HTTPFolder, HTTPCompareResult, HTTPFolderInput, HTTPHistoryEntry, HTTPRequest, HTTPRequestInput, LogResponse, NeededStack, Project, ProjectInput, PromoteRunInput, PromoteRunResult, Run, RuntimeInfo, SavedCommand, ShutdownResult, Snapshot, Stack, StackInput, Summary, Listener, TimelinePage, WorktreeInfo, WorktreeStartInput, WorkAgent, WorkBoard, WorkItemDetail, WorkItemPatch, WorkSprint, WorkspaceSettings } from '../types'
import type { Notice } from '../notices'
import type { PostmanCollectionDocument } from '../httpCollectionTransfer'
import type { PostmanEnvironmentDocument } from '../environmentTransfer'

export interface AgentShellApi {
  mode: 'live' | 'demo'
  // httpResults false ise HTTP isteklerinin son yanıt gövdeleri gelmez: listenin neredeyse tamamı odur ve yalnız HTTP ekranları gösterir.
  getSnapshot(httpResults?: boolean): Promise<Snapshot>
  getRuntime(): Promise<RuntimeInfo>
  shutdownRuntime(): Promise<ShutdownResult>
  getRun(id: string): Promise<Run>
  getLogs(id: string, stream?: 'combined' | 'stdout' | 'stderr', tail?: number): Promise<LogResponse>
	getCommandRuns(id: string): Promise<Run[]>
	getCommandSource(id: string): Promise<CommandSource>
	getCheckRuns(id: string): Promise<Run[]>
	runCheck(id: string, parameters?: Record<string, string>, draft?: Partial<CheckInput>): Promise<Run>
	createCheck(input: CheckInput): Promise<CheckDefinition>
	updateCheck(id: string, input: Partial<CheckInput>): Promise<CheckDefinition>
	deleteCheck(id: string): Promise<void>
  stopRun(id: string): Promise<void>
  restartRun(id: string): Promise<void>
  commandAction(id: string, action: 'start' | 'stop' | 'restart', parameters?: Record<string, string>): Promise<void>
  stackAction(id: string, action: 'start' | 'stop' | 'restart', commandIDs?: string[], parameters?: Record<string, Record<string, string>>, startPrerequisites?: boolean, environment?: string, skipChecks?: boolean): Promise<void>
  listWorktrees(commandID: string): Promise<WorktreeInfo[]>
  startCommandFromWorktree(commandID: string, input: WorktreeStartInput): Promise<Run>
  promoteRun(id: string, input: PromoteRunInput): Promise<PromoteRunResult>
  updateCommand(id: string, input: Partial<SavedCommand>): Promise<SavedCommand>
	createCommand(input: CommandInput): Promise<SavedCommand>
	recreateCommand(id: string): Promise<void>
	getDockerStatus(): Promise<DockerStatus>
	inspectCompose(input: ComposeInspectInput): Promise<ComposeProject>
	convertDocker(id: string, dryRun: boolean): Promise<ConvertDockerResult>
  updateStack(id: string, input: Partial<Stack>): Promise<Stack>
	createStack(input: StackInput): Promise<Stack>
	deleteCommand(id: string): Promise<void>
	deleteStack(id: string): Promise<void>
  createProject(input: ProjectInput): Promise<Project>
  createCollection(input: CollectionInput): Promise<Collection>
  updateCollection(id: string, input: CollectionInput): Promise<Collection>
  deleteCollection(id: string): Promise<void>
  getEnvironments(): Promise<EnvironmentLibrary>
  updateEnvironments(library: EnvironmentLibrary): Promise<EnvironmentLibrary>
  exportPostmanEnvironment(column: string, revealSecrets: boolean): Promise<PostmanEnvironmentDocument>
  importPostmanEnvironment(document: unknown): Promise<EnvironmentLibrary & { warnings?: string[] }>
  createHTTPCollection(input: HTTPCollectionInput): Promise<HTTPCollection>
  updateHTTPCollection(id: string, input: Partial<HTTPCollectionInput>): Promise<HTTPCollection>
  deleteHTTPCollection(id: string): Promise<void>
  createHTTPFolder(input: HTTPFolderInput): Promise<HTTPFolder>
  updateHTTPFolder(id: string, input: Partial<HTTPFolderInput>): Promise<HTTPFolder>
  deleteHTTPFolder(id: string): Promise<void>
  createHTTPRequest(input: HTTPRequestInput): Promise<HTTPRequest>
  updateHTTPRequest(id: string, input: Partial<HTTPRequestInput>): Promise<HTTPRequest>
  deleteHTTPRequest(id: string): Promise<void>
  sendHTTPRequest(id: string, overlay?: Partial<Pick<HTTPRequestInput, 'method' | 'url' | 'headers' | 'body' | 'pre_script' | 'post_script' | 'timeout_ms' | 'package_env'>>): Promise<HTTPRequest>
  compareHTTPRequest(id: string, environments: string[], confirmUnsafe?: boolean): Promise<HTTPCompareResult>
  listHTTPHistory(requestID: string): Promise<HTTPHistoryEntry[]>
  getHTTPHistoryEntry(requestID: string, entryID: string): Promise<HTTPHistoryEntry>
  compareHTTPHistory(requestID: string, leftID: string, rightID: string): Promise<HTTPCompareResult>
  getSettings(): Promise<WorkspaceSettings>
  updateSettings(input: Partial<WorkspaceSettings>): Promise<WorkspaceSettings>
  importHTTPRequest(collectionID: string, curl: string): Promise<HTTPRequest>
  exportHTTPCollection(id: string): Promise<PostmanCollectionDocument>
  importHTTPCollection(document: unknown, projectID?: string): Promise<HTTPCollection & { warnings?: string[] }>
  listAgents(includeEnded: boolean, projectID?: string): Promise<AgentSession[]>
  agentEvents(id: string, cursor?: string, limit?: number): Promise<AgentEventPage>
  claudeCodeIntegration(): Promise<ClaudeCodeIntegration>
  installClaudeCodePlugin(confirm: boolean, repair?: boolean): Promise<ClaudeCodeActions>
  uninstallClaudeCodePlugin(confirm: boolean): Promise<ClaudeCodeActions>
  enableClaudeCodePlugin(confirm: boolean): Promise<ClaudeCodeActions>
  setClaudeCodeRepair(enabled: boolean): Promise<ClaudeRepairState>
  setAgentAutoTrack(enabled: boolean): Promise<{ enabled: boolean }>
  removeOldClaudeCodeHooks(dryRun: boolean, expectedSHA256?: string): Promise<ClaudeCodeChange>
  untrackAgent(id: string): Promise<AgentSession>
  // trackAgent bırakılmış bir konuşmayı yeniden takibe alır ("Geri al"); madde bağı ve geçmiş olduğu gibi kalır.
  trackAgent(id: string): Promise<AgentSession>
  agentMessages(id: string, before?: string, limit?: number): Promise<ChatMessagePage>
  // agentLastMessage konuşmanın son asistan metninin düz metin özetidir (en çok ~220 karakter); yoksa boş metin.
  agentLastMessage(id: string): Promise<string>
  chatFolders(): Promise<ChatFolders>
  startChat(input: ChatStartInput): Promise<{ id: string; session: AgentSession }>
  chatState(id: string): Promise<ChatState>
  sendChat(id: string, text: string): Promise<void>
  // uploadFile mesaja eklenecek dosyayı bu makineye kaydeder ve yolunu döner.
  uploadFile(file: File): Promise<string>
  interruptChat(id: string): Promise<void>
  setChatMode(id: string, mode: ChatMode): Promise<ChatMode>
  chatCapabilities(): Promise<ChatCapabilities>
  openAgentFolder(id: string, which: 'cwd' | 'repo', withApp?: 'code'): Promise<void>
  decideChat(id: string, requestID: string, decision: ChatDecision): Promise<void>
  subscribeChat(id: string, onEvent: (event: ChatEvent) => void): () => void
  listWorkItems(projectID?: string, sprint?: string): Promise<WorkBoard>
  // workDay takvimin bir günüdür; date 2026-12-25 biçimindedir.
  workDay(date: string, projectID?: string): Promise<WorkDay>
  // dayWork takvimdeki bir çalışma parçasında ne istendiğini, ajanın ne yazdığını ve ne yaptığını söyler.
  dayWork(id: string, from: string, to: string): Promise<DayWork>
  workSprints(): Promise<WorkSprint[]>
  getWorkItem(key: string): Promise<WorkItemDetail>
  workItemTimeline(key: string, options?: { cursor?: string; session?: string; limit?: number }): Promise<TimelinePage>
  updateWorkItem(key: string, patch: WorkItemPatch): Promise<WorkItemDetail>
  setAgentWorkItem(id: string, key: string): Promise<WorkAgent>
  createWorkItem(key: string, title: string): Promise<WorkItemDetail>
  addFollowUp(input: { key: string; question: string; due_at?: string; condition?: string }): Promise<void>
  actFollowUp(id: number, action: 'run' | 'done' | 'cancel'): Promise<void>
  pauseFollowUps(paused: boolean): Promise<void>
  addReminder(text: string, at: Date): Promise<void>
  // onAsk tarayıcı ilk kez tanıtılırken, Mac'te açılan soruda da yazan kodla çağrılır.
  decidePermission(id: string, allow: boolean, onAsk?: (code: string) => void): Promise<void>
  permissionText(id: string, onAsk?: (code: string) => void): Promise<string>
  closeReminder(id: number): Promise<void>
  // seeReview MR'ın bu commit'ine bakıldığını yazar.
  seeReview(url: string, sha: string): Promise<void>
  snoozeReminder(id: number, at: Date): Promise<void>
  lounge(before?: number): Promise<LoungeSnapshot>
  postLounge(text: string, picked?: string[], replyTo?: number): Promise<void>
  // loungeChats listeye eklenebilecek açık ve kapalı bütün sohbetlerdir.
  loungeChats(): Promise<OpenChat[]>
  // addLoungeMember sohbeti takibe alır; opened false ise sohbet kapalıdır, uygulamasında açılınca listeye gelir.
  addLoungeMember(id: string): Promise<{ opened: boolean }>
  // answerQuestion cevabı yalnız soruyu soran sohbete iletir.
  answerQuestion(id: number, text: string): Promise<void>
  deleteLoungeMessage(id: number): Promise<void>
  // loungeDone "bakıldı" diye ayrılanların bir sayfasıdır; search varsa hepsinde arar.
  loungeDone(before?: number, search?: string): Promise<LoungeMessage[]>
  markLoungeDone(ids: number[], undo?: boolean): Promise<void>
  loungePages(): Promise<LoungePage[]>
  // version sıfırsa son sürüm döner.
  loungePage(id: number, version?: number): Promise<LoungePage>
  deleteLoungePage(id: number): Promise<void>
  // loungePagePDF panelin çizdiği belgeyi PDF'e çevirir ve dosyanın bu makinedeki yolunu döner.
  loungePagePDF(id: number, html: string): Promise<string>
  decideLoungeReply(id: number, action: 'approve' | 'revise' | 'reject', input: { seen: string; known?: number; text?: string; note?: string }): Promise<void>
  setReplyPriority(id: number, priority: ReplyPriority): Promise<void>
  setLoungeNotifications(enabled: boolean): Promise<void>
  // saveLoungeSeen bu pencerede görülenleri bildirir; sunucu bütün pencereleri birleştirir.
  saveLoungeSeen(seen: LoungeSeen): Promise<void>
  favorites(): Promise<Favorite[]>
  usage(days: number): Promise<Usage>
  // search bütün kayıtlarda arar; signal eskiyen aramayı bırakır.
  search(query: string, signal?: AbortSignal): Promise<SearchResult>
  flows(): Promise<FlowList>
  saveFlow(name: string, patch: FlowPatch): Promise<Flow>
  // deleteFlow kendi akışını siler; yerleşik akışta adımları varsayılana döndürür.
  deleteFlow(name: string): Promise<void>
  tryFlow(name: string): Promise<Flow>
  // decideFlowProposal ajanın önerisini uygular ya da atar; seen okunan önerinin zamanıdır.
  decideFlowProposal(name: string, accept: boolean, seen: string): Promise<Flow>
  setFavorite(favorite: Favorite, on: boolean): Promise<Favorite[]>
  // tryNotice deneme bildirimi gönderir ve kimin gösterdiğini döner.
  tryNotice(): Promise<'app' | 'web' | 'system' | ''>
  renameLounge(sessionID: string, name: string): Promise<void>
  // onNotice verilirse bağlantı bildirim gösterebildiğini söyler ve sunucu bildirimleri buraya gönderir.
  subscribe(onChange: (event?: string) => void, onNotice?: (notice: Notice) => void): () => void
  // Pazar yeri: yalnız panel uçları (onay, ret, kaldırma, gösterme, parametre) gizli değer alabilir ya da döndürebilir.
  marketplaceSearch(query?: string, type?: string, source?: string): Promise<MarketplaceSearch>
  marketplaceDescribe(source: string, name: string, version?: string): Promise<MarketplaceDetail>
  marketplaceSheet(source: string, name: string, version?: string, params?: Record<string, string>): Promise<MarketplaceSheet>
  marketplaceSources(): Promise<MarketplaceSources>
  marketplaceSetExternalSource(source: string, enabled: boolean): Promise<MarketplaceExternalSource[]>
  marketplaceAddLocalSource(path: string): Promise<MarketplaceLocalRoots>
  marketplaceRemoveLocalSource(path: string): Promise<MarketplaceLocalRoots>
  marketplaceInstanceManifest(id: string): Promise<MarketplaceManifest>
  marketplaceRecipe(instanceID: string, name: string): Promise<MarketplaceRecipeResult>
  marketplaceRegistryPreview(input: MarketplaceRegistryInput): Promise<{ command: string }>
  marketplaceRegistryAdd(input: MarketplaceRegistryInput): Promise<MarketplaceRegistry>
  marketplaceRegistryRefresh(id: string): Promise<MarketplaceRegistry>
  marketplaceRegistryRemove(id: string): Promise<void>
  marketplaceRegistryAutoApprove(id: string, autoApprove: boolean): Promise<MarketplaceRegistry>
  marketplaceRequestInstall(input: MarketplaceRequestInput): Promise<MarketplaceInstall>
  marketplaceInstalls(status?: string): Promise<MarketplaceInstall[]>
  marketplaceInstall(id: string): Promise<MarketplaceInstall>
  marketplaceApprove(id: string, input: MarketplaceApproveInput): Promise<MarketplaceInstance>
  marketplaceReject(id: string, reason?: string): Promise<MarketplaceInstall>
  marketplaceInstances(): Promise<MarketplaceInstance[]>
  marketplaceAuthoringApprovals(status?: string): Promise<AuthoringApproval[]>
  marketplaceAuthoringApproval(id: string): Promise<AuthoringApproval>
  marketplaceAuthoringApprove(id: string, secrets?: Record<string, string>): Promise<AuthoringApproval>
  marketplaceAuthoringReject(id: string): Promise<AuthoringApproval>
  marketplaceInstance(id: string): Promise<MarketplaceInstance>
  marketplaceObjects(id: string): Promise<MarketplaceObject[]>
  marketplaceReveal(id: string): Promise<{ name: string; value: string; secret?: boolean }[]>
  marketplaceSetParameters(id: string, input: MarketplaceApproveInput): Promise<MarketplaceInstance>
  marketplaceUninstall(id: string, removeVolumes: boolean): Promise<{ kept_volumes: string[]; warning?: string }>
  marketplaceUpdatePlan(id: string): Promise<MarketplaceUpdatePlan>
  marketplaceUpdateApply(id: string, input: MarketplaceUpdateInput): Promise<MarketplaceInstance>
  connectors(): Promise<Connector[]>
  connectorTools(alias: string, query?: string): Promise<{ tools: ConnectorTool[]; truncated: boolean }>
  connectorCalls(alias: string, before?: number, limit?: number): Promise<ConnectorCallPage>
  connectorEnable(alias: string): Promise<void>
  connectorSettings(alias: string, input: { write_approval: boolean }): Promise<void>
  connectorApprovals(): Promise<ConnectorApproval[]>
  connectorApproval(id: string): Promise<ConnectorApprovalView>
  connectorApprove(id: string, argsDigest: string): Promise<ConnectorApproval>
  connectorDeny(id: string): Promise<ConnectorApproval>
}

const request = async <T>(path: string, init?: RequestInit): Promise<T> => {
  const response = await fetch(path, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...init?.headers },
  })
  if (!response.ok) {
	let detail = ''
	let neededStacks: NeededStack[] | undefined
	let failedChecks: FailedGate[] | undefined
	let errorBody: MarketplaceErrorBody | undefined
	try {
		const body = await response.json() as { error?: string; needed_stacks?: NeededStack[]; failed_checks?: FailedGate[] }
		detail = body.error ?? ''
		neededStacks = body.needed_stacks
		failedChecks = body.failed_checks
		errorBody = body as MarketplaceErrorBody
	} catch { /* non-JSON error */ }
	const error = new Error(detail || `${response.status} ${response.statusText}`) as Error & { status?: number; needed_stacks?: NeededStack[]; failed_checks?: FailedGate[]; body?: MarketplaceErrorBody }
	error.status = response.status
	error.needed_stacks = neededStacks
	error.failed_checks = failedChecks
	error.body = errorBody
	throw error
	}
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

const array = <T>(value: T[] | { items?: T[]; data?: T[] } | null | undefined): T[] => Array.isArray(value) ? value : value?.items ?? value?.data ?? []
const optionalArrayRequest = async <T>(path: string): Promise<T[]> => {
  try { return array(await request<T[] | { items?: T[] } | null>(path)) }
  catch (error) { if (error instanceof Error && ((error as Error & { status?: number }).status === 404 || error.message.startsWith('404 '))) return []; throw error }
}

export class HttpApi implements AgentShellApi {
  mode = 'live' as const
  async health() { return request<{ status: string }>('/api/health') }
  async getSnapshot(httpResults = true): Promise<Snapshot> {
    const [summary, runs, ports, history, commands, stacks, projects, collections, checks, httpCollections, httpFolders] = await Promise.all([
      request<Summary>('/api/summary'), request<Run[] | { items?: Run[] } | null>('/api/runs'),
      request<Listener[] | { items?: Listener[] } | null>('/api/ports'), request<Run[] | { items?: Run[] } | null>('/api/history'),
      request<SavedCommand[] | { items?: SavedCommand[] } | null>('/api/commands'), request<Stack[] | { items?: Stack[] } | null>('/api/stacks'),
      request<Project[] | { items?: Project[] } | null>('/api/projects'), optionalArrayRequest<Collection>('/api/collections'),
		optionalArrayRequest<CheckDefinition>('/api/checks'),
		optionalArrayRequest<HTTPCollection>(`/api/http-collections${httpResults ? '' : '?omit_result_body=1'}`),
		optionalArrayRequest<HTTPFolder>('/api/http-folders'),
    ])
    return { summary, runs: array(runs), ports: array(ports), history: array(history), commands: array(commands), stacks: array(stacks), projects: array(projects), collections: array(collections), checks: array(checks), http_collections: array(httpCollections), http_folders: array(httpFolders) }
  }
  getRuntime() { return request<RuntimeInfo>('/api/runtime') }
  shutdownRuntime() { return request<ShutdownResult>('/api/runtime/shutdown', { method: 'POST', body: JSON.stringify({ confirm: true }) }) }
  getRun(id: string) { return request<Run>(`/api/runs/${id}`) }
  getLogs(id: string, stream: 'combined' | 'stdout' | 'stderr' = 'combined', tail = 300) { return request<LogResponse>(`/api/runs/${id}/logs?stream=${stream}&tail=${tail}`) }
	async getCommandRuns(id: string) { return array(await request<Run[] | { items?: Run[] } | null>(`/api/commands/${id}/runs`)) }
	getCommandSource(id: string) { return request<CommandSource>(`/api/commands/${id}/source`) }
	async getCheckRuns(id: string) { return array(await request<Run[] | { items?: Run[] } | null>(`/api/checks/${id}/runs`)) }
	runCheck(id: string, parameters?: Record<string, string>, draft?: Partial<CheckInput>) { return request<Run>(`/api/checks/${id}/run`, { method: 'POST', body: parameters || draft ? JSON.stringify({ parameters, draft }) : undefined }) }
	createCheck(input: CheckInput) { return request<CheckDefinition>('/api/checks', { method: 'POST', body: JSON.stringify(input) }) }
	updateCheck(id: string, input: Partial<CheckInput>) { return request<CheckDefinition>(`/api/checks/${id}`, { method: 'PUT', body: JSON.stringify(input) }) }
	async deleteCheck(id: string) { await request(`/api/checks/${id}`, { method: 'DELETE' }) }
  async stopRun(id: string) { await request(`/api/runs/${id}/stop`, { method: 'POST' }) }
  async restartRun(id: string) { await request(`/api/runs/${id}/restart`, { method: 'POST' }) }
  async commandAction(id: string, action: 'start' | 'stop' | 'restart', parameters?: Record<string, string>) { await request(`/api/commands/${id}/${action}`, { method: 'POST', body: parameters ? JSON.stringify({ parameters }) : undefined }) }
  async stackAction(id: string, action: 'start' | 'stop' | 'restart', commandIDs?: string[], parameters?: Record<string, Record<string, string>>, startPrerequisites?: boolean, environment?: string, skipChecks?: boolean) {
		const payload = { ...(action === 'start' && commandIDs ? { command_ids: commandIDs } : {}), ...(parameters ? { parameters } : {}), ...(startPrerequisites ? { start_prerequisites: true } : {}), ...(skipChecks ? { skip_checks: true } : {}), ...(environment ? { environment } : {}) }
		await request(`/api/stacks/${id}/${action}`, { method: 'POST', body: Object.keys(payload).length ? JSON.stringify(payload) : undefined })
	}
	async listWorktrees(commandID: string) { return array(await request<WorktreeInfo[] | null>(`/api/commands/${commandID}/worktrees`)) }
	startCommandFromWorktree(commandID: string, input: WorktreeStartInput) { return request<Run>(`/api/commands/${commandID}/start`, { method: 'POST', body: JSON.stringify(input) }) }
  promoteRun(id: string, input: PromoteRunInput) { return request<PromoteRunResult>(`/api/runs/${id}/promote`, { method: 'POST', body: JSON.stringify(input) }) }
  updateCommand(id: string, input: Partial<SavedCommand>) { return request<SavedCommand>(`/api/commands/${id}`, { method: 'PUT', body: JSON.stringify(input) }) }
	createCommand(input: CommandInput) { return request<SavedCommand>('/api/commands', { method: 'POST', body: JSON.stringify(input) }) }
	async recreateCommand(id: string) { await request(`/api/commands/${id}/recreate`, { method: 'POST' }) }
	getDockerStatus() { return request<DockerStatus>('/api/docker/status') }
	inspectCompose(input: ComposeInspectInput) { return request<ComposeProject>('/api/docker/compose/inspect', { method: 'POST', body: JSON.stringify(input) }) }
	convertDocker(id: string, dryRun: boolean) { return request<ConvertDockerResult>(`/api/commands/${id}/convert-docker`, { method: 'POST', body: JSON.stringify({ dry_run: dryRun }) }) }
  updateStack(id: string, input: Partial<Stack>) { return request<Stack>(`/api/stacks/${id}`, { method: 'PUT', body: JSON.stringify(input) }) }
	createStack(input: StackInput) { return request<Stack>('/api/stacks', { method: 'POST', body: JSON.stringify(input) }) }
	async deleteCommand(id: string) { await request(`/api/commands/${id}`, { method: 'DELETE' }) }
	async deleteStack(id: string) { await request(`/api/stacks/${id}`, { method: 'DELETE' }) }
  createProject(input: ProjectInput) { return request<Project>('/api/projects', { method: 'POST', body: JSON.stringify(input) }) }
  createCollection(input: CollectionInput) { return request<Collection>('/api/collections', { method: 'POST', body: JSON.stringify(input) }) }
  updateCollection(id: string, input: CollectionInput) { return request<Collection>(`/api/collections/${id}`, { method: 'PUT', body: JSON.stringify(input) }) }
  async deleteCollection(id: string) { await request(`/api/collections/${id}`, { method: 'DELETE' }) }
  getEnvironments() { return request<EnvironmentLibrary>('/api/environments') }
  updateEnvironments(library: EnvironmentLibrary) { return request<EnvironmentLibrary>('/api/environments', { method: 'PUT', body: JSON.stringify(library) }) }
  exportPostmanEnvironment(column: string, revealSecrets: boolean) { return request<PostmanEnvironmentDocument>(`/api/environments/postman?column=${encodeURIComponent(column)}${revealSecrets ? '&reveal_secrets=1' : ''}`) }
  importPostmanEnvironment(document: unknown) { return request<EnvironmentLibrary & { warnings?: string[] }>('/api/environments/import', { method: 'POST', body: JSON.stringify(document) }) }
  createHTTPCollection(input: HTTPCollectionInput) { return request<HTTPCollection>('/api/http-collections', { method: 'POST', body: JSON.stringify(input) }) }
  updateHTTPCollection(id: string, input: Partial<HTTPCollectionInput>) { return request<HTTPCollection>(`/api/http-collections/${id}`, { method: 'PUT', body: JSON.stringify(input) }) }
  async deleteHTTPCollection(id: string) { await request(`/api/http-collections/${id}`, { method: 'DELETE' }) }
  createHTTPFolder(input: HTTPFolderInput) { return request<HTTPFolder>('/api/http-folders', { method: 'POST', body: JSON.stringify(input) }) }
  updateHTTPFolder(id: string, input: Partial<HTTPFolderInput>) { return request<HTTPFolder>(`/api/http-folders/${id}`, { method: 'PUT', body: JSON.stringify(input) }) }
  async deleteHTTPFolder(id: string) { await request(`/api/http-folders/${id}`, { method: 'DELETE' }) }
  createHTTPRequest(input: HTTPRequestInput) { return request<HTTPRequest>('/api/http-requests', { method: 'POST', body: JSON.stringify(input) }) }
  updateHTTPRequest(id: string, input: Partial<HTTPRequestInput>) { return request<HTTPRequest>(`/api/http-requests/${id}`, { method: 'PUT', body: JSON.stringify(input) }) }
  async deleteHTTPRequest(id: string) { await request(`/api/http-requests/${id}`, { method: 'DELETE' }) }
  sendHTTPRequest(id: string, overlay?: Partial<Pick<HTTPRequestInput, 'method' | 'url' | 'headers' | 'body' | 'pre_script' | 'post_script' | 'timeout_ms' | 'package_env'>>) { return request<HTTPRequest>(`/api/http-requests/${id}/send`, { method: 'POST', body: overlay ? JSON.stringify(overlay) : undefined }) }
  compareHTTPRequest(id: string, environments: string[], confirmUnsafe = false) { return request<HTTPCompareResult>(`/api/http-requests/${id}/compare`, { method: 'POST', body: JSON.stringify({ environments, confirm_unsafe: confirmUnsafe }) }) }
  async listHTTPHistory(requestID: string) { return array(await request<HTTPHistoryEntry[] | null>(`/api/http-requests/${requestID}/history`)) }
  getHTTPHistoryEntry(requestID: string, entryID: string) { return request<HTTPHistoryEntry>(`/api/http-requests/${requestID}/history/${entryID}`) }
  compareHTTPHistory(requestID: string, leftID: string, rightID: string) { return request<HTTPCompareResult>(`/api/http-requests/${requestID}/history/compare`, { method: 'POST', body: JSON.stringify({ left: leftID, right: rightID }) }) }
  getSettings() { return request<WorkspaceSettings>('/api/settings') }
  updateSettings(input: Partial<WorkspaceSettings>) { return request<WorkspaceSettings>('/api/settings', { method: 'PUT', body: JSON.stringify(input) }) }
  importHTTPRequest(collectionID: string, curl: string) { return request<HTTPRequest>(`/api/http-collections/${collectionID}/import`, { method: 'POST', body: JSON.stringify({ curl }) }) }
  exportHTTPCollection(id: string) { return request<PostmanCollectionDocument>(`/api/http-collections/${id}/export`) }
  importHTTPCollection(document: unknown, projectID?: string) {
		const params = new URLSearchParams()
		if (projectID) params.set('project_id', projectID)
		const query = params.toString()
		return request<HTTPCollection & { warnings?: string[] }>(`/api/http-collections/import${query ? `?${query}` : ''}`, { method: 'POST', body: JSON.stringify(document) })
	}
  async listAgents(includeEnded: boolean, projectID?: string) {
    const params = new URLSearchParams()
    if (includeEnded) params.set('include_ended', 'true')
    if (projectID) params.set('project_id', projectID)
    const query = params.toString()
    return array((await request<{ agents?: AgentSession[] } | null>(`/api/agents${query ? `?${query}` : ''}`))?.agents)
  }
  async agentEvents(id: string, cursor?: string, limit?: number) {
    const params = new URLSearchParams()
    if (cursor) params.set('cursor', cursor)
    if (limit) params.set('limit', String(limit))
    const query = params.toString()
    const page = await request<Partial<AgentEventPage> | null>(`/api/agents/${encodeURIComponent(id)}/events${query ? `?${query}` : ''}`)
    return { events: page?.events ?? [], next_cursor: page?.next_cursor ?? '' }
  }
  claudeCodeIntegration() { return request<ClaudeCodeIntegration>('/api/integrations/claude-code') }
  installClaudeCodePlugin(confirm: boolean, repair?: boolean) { return request<ClaudeCodeActions>('/api/integrations/claude-code/install', { method: 'POST', body: JSON.stringify({ confirm, ...(repair === undefined ? {} : { repair }) }) }) }
  uninstallClaudeCodePlugin(confirm: boolean) { return request<ClaudeCodeActions>('/api/integrations/claude-code/uninstall', { method: 'POST', body: JSON.stringify({ confirm }) }) }
  enableClaudeCodePlugin(confirm: boolean) { return request<ClaudeCodeActions>('/api/integrations/claude-code/enable', { method: 'POST', body: JSON.stringify({ confirm }) }) }
  setAgentAutoTrack(enabled: boolean) { return request<{ enabled: boolean }>('/api/integrations/claude-code/auto-track', { method: 'PUT', body: JSON.stringify({ enabled }) }) }
  setClaudeCodeRepair(enabled: boolean) { return request<ClaudeRepairState>('/api/integrations/claude-code/repair', { method: 'PUT', body: JSON.stringify({ enabled }) }) }
  removeOldClaudeCodeHooks(dryRun: boolean, expectedSHA256?: string) { return request<ClaudeCodeChange>('/api/integrations/claude-code/remove-old-hooks', { method: 'POST', body: JSON.stringify({ dry_run: dryRun, ...(expectedSHA256 ? { expected_sha256: expectedSHA256 } : {}) }) }) }
  untrackAgent(id: string) { return request<AgentSession>(`/api/agents/${encodeURIComponent(id)}/untrack`, { method: 'POST' }) }
  trackAgent(id: string) { return request<AgentSession>(`/api/agents/${encodeURIComponent(id)}/track`, { method: 'POST' }) }
  async agentMessages(id: string, before?: string, limit?: number) {
    const params = new URLSearchParams()
    if (before) params.set('before', before)
    if (limit) params.set('limit', String(limit))
    const query = params.toString()
    const page = await request<Partial<ChatMessagePage> | null>(`/api/agents/${encodeURIComponent(id)}/messages${query ? `?${query}` : ''}`)
    return { messages: page?.messages ?? [], next_cursor: page?.next_cursor ?? '' }
  }
  async agentLastMessage(id: string) { return (await request<{ text?: string } | null>(`/api/agents/${encodeURIComponent(id)}/last-message`))?.text ?? '' }
  async chatFolders() {
    const folders = await request<Partial<ChatFolders> | null>('/api/chats/folders')
    return { recent: folders?.recent ?? [], projects: folders?.projects ?? [], root: folders?.root || undefined }
  }
  startChat(input: ChatStartInput) { return request<{ id: string; session: AgentSession }>('/api/chats', { method: 'POST', body: JSON.stringify(input) }) }
  async chatState(id: string) { return (await request<{ state: ChatState }>(`/api/chats/${encodeURIComponent(id)}`)).state }
  async uploadFile(file: File) { return (await request<{ path: string }>(`/api/files?name=${encodeURIComponent(file.name)}`, { method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' } })).path }
  async sendChat(id: string, text: string) { await request(`/api/chats/${encodeURIComponent(id)}/messages`, { method: 'POST', body: JSON.stringify({ text }) }) }
  async interruptChat(id: string) { await request(`/api/chats/${encodeURIComponent(id)}/interrupt`, { method: 'POST' }) }
  async setChatMode(id: string, mode: ChatMode) { return (await request<{ mode: ChatMode }>(`/api/chats/${encodeURIComponent(id)}/mode`, { method: 'POST', body: JSON.stringify({ mode }) })).mode }
  async chatCapabilities() { const value = await request<Partial<ChatCapabilities> | null>('/api/chats/capabilities'); return { open_folder: !!value?.open_folder, code: !!value?.code } }
  async openAgentFolder(id: string, which: 'cwd' | 'repo', withApp?: 'code') { await request(`/api/agents/${encodeURIComponent(id)}/open-folder`, { method: 'POST', body: JSON.stringify({ which, ...(withApp ? { with: withApp } : {}) }) }) }
  async decideChat(id: string, requestID: string, decision: ChatDecision) { await request(`/api/chats/${encodeURIComponent(id)}/approvals/${encodeURIComponent(requestID)}`, { method: 'POST', body: JSON.stringify(decision) }) }
  subscribeChat(id: string, onEvent: (event: ChatEvent) => void) {
    const source = new EventSource(`/api/chats/${encodeURIComponent(id)}/events`)
    const types: ChatEvent['type'][] = ['assistant', 'tool_use', 'tool_result', 'approval', 'approval_done', 'result', 'state', 'exit', 'user_message', 'interrupted']
    const handler = (event: Event) => { try { onEvent(JSON.parse((event as MessageEvent<string>).data) as ChatEvent) } catch { /* bozuk olay atlanır */ } }
    types.forEach(type => source.addEventListener(type, handler))
    return () => source.close()
  }
  async listWorkItems(projectID?: string, sprint?: string) {
    const query = new URLSearchParams()
    if (projectID) query.set('project_id', projectID)
    if (sprint) query.set('sprint', sprint)
    const board = await request<Partial<WorkBoard> | null>(`/api/work-items${query.size ? `?${query}` : ''}`)
    return { groups: board?.groups ?? [], unlinked: board?.unlinked ?? [], waiting_count: board?.waiting_count ?? 0, jira_gaps: board?.jira_gaps ?? [], ...(board?.sprint ? { sprint: board.sprint } : {}), sprints: board?.sprints ?? [] }
  }
  dayWork(id: string, from: string, to: string) { return request<DayWork>(`/api/agents/${encodeURIComponent(id)}/turns?${new URLSearchParams({ from, to })}`) }
  workDay(date: string, projectID?: string) { return request<WorkDay>(`/api/work-day?${new URLSearchParams({ date, ...(projectID ? { project_id: projectID } : {}) })}`) }
  async workSprints() { return (await request<{ sprints?: WorkSprint[] }>('/api/work-sprints')).sprints ?? [] }
  getWorkItem(key: string) { return request<WorkItemDetail>(`/api/work-items/${encodeURIComponent(key)}`) }
  async workItemTimeline(key: string, options: { cursor?: string; session?: string; limit?: number } = {}) {
    const params = new URLSearchParams()
    if (options.cursor) params.set('cursor', options.cursor)
    if (options.session) params.set('session', options.session)
    if (options.limit) params.set('limit', String(options.limit))
    const query = params.toString()
    const page = await request<Partial<TimelinePage> | null>(`/api/work-items/${encodeURIComponent(key)}/timeline${query ? `?${query}` : ''}`)
    return { entries: page?.entries ?? [], next_cursor: page?.next_cursor ?? '' }
  }
  updateWorkItem(key: string, patch: WorkItemPatch) { return request<WorkItemDetail>(`/api/work-items/${encodeURIComponent(key)}`, { method: 'PUT', body: JSON.stringify(patch) }) }
  createWorkItem(key: string, title: string) { return request<WorkItemDetail>('/api/work-items', { method: 'POST', body: JSON.stringify({ key, title }) }) }
  setAgentWorkItem(id: string, key: string) { return request<WorkAgent>(`/api/agents/${encodeURIComponent(id)}/work-item`, { method: 'PUT', body: JSON.stringify({ key }) }) }
  marketplaceSearch(query = '', type = '', source = '') {
    const params = new URLSearchParams()
    if (query) params.set('q', query)
    if (type) params.set('type', type)
    if (source) params.set('source', source)
    return request<MarketplaceSearch>(`/api/marketplace/packages${params.size ? `?${params}` : ''}`).then(result => ({ packages: result?.packages ?? [], warnings: result?.warnings ?? [], unverified_errors: result?.unverified_errors ?? [] }))
  }
  marketplaceDescribe(source: string, name: string, version?: string) {
    return request<MarketplaceDetail>(`/api/marketplace/packages/${encodeURIComponent(source)}/${name.split('/').map(encodeURIComponent).join('/')}${version ? `?version=${encodeURIComponent(version)}` : ''}`)
  }
  // Form değerleri (ör. Docker Hub ENV satırları) adres satırına konmaz: özet POST gövdesiyle istenir.
  marketplaceSheet(source: string, name: string, version?: string, params?: Record<string, string>) {
    return request<MarketplaceSheet>(`/api/marketplace/packages/${encodeURIComponent(source)}/${name.split('/').map(encodeURIComponent).join('/')}/sheet`, { method: 'POST', body: JSON.stringify({ version: version ?? '', params: params ?? {} }) })
  }
  async marketplaceSources() {
    const result = await request<Partial<MarketplaceSources>>('/api/marketplace/sources')
    return { sources: result.sources ?? [], registries: result.registries ?? [], warnings: result.warnings ?? [], external: result.external ?? [] }
  }
  async marketplaceSetExternalSource(source: string, enabled: boolean) { return (await request<{ external?: MarketplaceExternalSource[] }>(`/api/marketplace/sources/${encodeURIComponent(source)}`, { method: 'PUT', body: JSON.stringify({ enabled }) })).external ?? [] }
  marketplaceAddLocalSource(path: string) { return request<MarketplaceLocalRoots>('/api/marketplace/sources/local', { method: 'POST', body: JSON.stringify({ path }) }) }
  marketplaceRemoveLocalSource(path: string) { return request<MarketplaceLocalRoots>('/api/marketplace/sources/local', { method: 'DELETE', body: JSON.stringify({ path }) }) }
  async marketplaceInstanceManifest(id: string) { return (await request<{ manifest: MarketplaceManifest }>(`/api/marketplace/instances/${encodeURIComponent(id)}/manifest`)).manifest }
  marketplaceRecipe(instanceID: string, name: string) { return request<MarketplaceRecipeResult>(`/api/marketplace/instances/${encodeURIComponent(instanceID)}/recipe`, { method: 'POST', body: JSON.stringify({ name }) }) }
  marketplaceRegistryPreview(input: MarketplaceRegistryInput) { return request<{ command: string }>('/api/marketplace/registries/preview', { method: 'POST', body: JSON.stringify(input) }) }
  marketplaceRegistryAdd(input: MarketplaceRegistryInput) { return request<MarketplaceRegistry>('/api/marketplace/registries', { method: 'POST', body: JSON.stringify(input) }) }
  marketplaceRegistryRefresh(id: string) { return request<MarketplaceRegistry>(`/api/marketplace/registries/${encodeURIComponent(id)}/refresh`, { method: 'POST' }) }
  async marketplaceRegistryRemove(id: string) { await request<unknown>(`/api/marketplace/registries/${encodeURIComponent(id)}`, { method: 'DELETE' }) }
  marketplaceRegistryAutoApprove(id: string, autoApprove: boolean) { return request<MarketplaceRegistry>(`/api/marketplace/registries/${encodeURIComponent(id)}/settings`, { method: 'PUT', body: JSON.stringify({ auto_approve: autoApprove }) }) }
  marketplaceRequestInstall(input: MarketplaceRequestInput) { return request<MarketplaceInstall>('/api/marketplace/installs', { method: 'POST', body: JSON.stringify(input) }) }
  async marketplaceInstalls(status?: string) { return (await request<{ installs?: MarketplaceInstall[] }>(`/api/marketplace/installs${status ? `?status=${encodeURIComponent(status)}` : ''}`)).installs ?? [] }
  marketplaceInstall(id: string) { return request<MarketplaceInstall>(`/api/marketplace/installs/${encodeURIComponent(id)}`) }
  marketplaceApprove(id: string, input: MarketplaceApproveInput) { return request<MarketplaceInstance>(`/api/marketplace/installs/${encodeURIComponent(id)}/approve`, { method: 'POST', body: JSON.stringify(input) }) }
  marketplaceReject(id: string, reason?: string) { return request<MarketplaceInstall>(`/api/marketplace/installs/${encodeURIComponent(id)}/reject`, { method: 'POST', body: JSON.stringify(reason ? { reason } : {}) }) }
  async marketplaceAuthoringApprovals(status?: string) { return (await request<{ approvals: AuthoringApproval[] }>(`/api/marketplace/authoring/approvals${status ? `?status=${encodeURIComponent(status)}` : ''}`)).approvals }
  marketplaceAuthoringApproval(id: string) { return request<AuthoringApproval>(`/api/marketplace/authoring/approvals/${encodeURIComponent(id)}`) }
  marketplaceAuthoringApprove(id: string, secrets?: Record<string, string>) { return request<AuthoringApproval>(`/api/marketplace/authoring/approvals/${encodeURIComponent(id)}/approve`, { method: 'POST', body: JSON.stringify(secrets && Object.keys(secrets).length ? { secrets } : {}) }) }
  marketplaceAuthoringReject(id: string) { return request<AuthoringApproval>(`/api/marketplace/authoring/approvals/${encodeURIComponent(id)}/reject`, { method: 'POST', body: '{}' }) }
  async marketplaceInstances() { return (await request<{ instances?: MarketplaceInstance[] }>('/api/marketplace/instances')).instances ?? [] }
  marketplaceInstance(id: string) { return request<MarketplaceInstance>(`/api/marketplace/instances/${encodeURIComponent(id)}`) }
  async marketplaceObjects(id: string) { return (await request<{ objects?: MarketplaceObject[] }>(`/api/marketplace/instances/${encodeURIComponent(id)}/objects`)).objects ?? [] }
  async marketplaceReveal(id: string) { return (await request<{ connection?: { name: string; value: string; secret?: boolean }[] }>(`/api/marketplace/instances/${encodeURIComponent(id)}/reveal`, { method: 'POST' })).connection ?? [] }
  marketplaceSetParameters(id: string, input: MarketplaceApproveInput) { return request<MarketplaceInstance>(`/api/marketplace/instances/${encodeURIComponent(id)}/parameters`, { method: 'PUT', body: JSON.stringify(input) }) }
  marketplaceUpdatePlan(id: string) { return request<MarketplaceUpdatePlan>(`/api/marketplace/instances/${encodeURIComponent(id)}/update`) }
  marketplaceUpdateApply(id: string, input: MarketplaceUpdateInput) { return request<MarketplaceInstance>(`/api/marketplace/instances/${encodeURIComponent(id)}/update`, { method: 'POST', body: JSON.stringify(input) }) }
  async marketplaceUninstall(id: string, removeVolumes: boolean) { const result = await request<{ kept_volumes?: string[]; warning?: string }>(`/api/marketplace/instances/${encodeURIComponent(id)}?remove_volumes=${removeVolumes}`, { method: 'DELETE' }); return { kept_volumes: result?.kept_volumes ?? [], warning: result?.warning } }
  async connectors() { return (await request<{ connectors?: Connector[] }>('/api/connectors')).connectors ?? [] }
  async connectorTools(alias: string, query = '') {
    const params = new URLSearchParams({ alias })
    if (query.trim()) params.set('query', query.trim())
    const result = await request<{ tools?: ConnectorTool[]; truncated?: boolean }>(`/api/connectors/tools?${params}`)
    return { tools: result?.tools ?? [], truncated: Boolean(result?.truncated) }
  }
  // Çağrı kaydı yalnız sayfa imleciyle okunur; sonuç içeriği için hiçbir parametre yoktur (sunucu da döndürmez).
  async connectorCalls(alias: string, before?: number, limit = 20) {
    const params = new URLSearchParams({ limit: String(limit) })
    if (before) params.set('before', String(before))
    const result = await request<{ calls?: ConnectorCall[]; next_before?: number }>(`/api/connectors/${encodeURIComponent(alias)}/calls?${params}`)
    return { calls: result?.calls ?? [], next_before: result?.next_before ?? 0 }
  }
  async connectorEnable(alias: string) { await request<unknown>(`/api/connectors/${encodeURIComponent(alias)}/enable`, { method: 'POST' }) }
  async connectorSettings(alias: string, input: { write_approval: boolean }) { await request<unknown>(`/api/connectors/${encodeURIComponent(alias)}/settings`, { method: 'PUT', body: JSON.stringify(input) }) }
  async connectorApprovals() { return (await request<{ approvals?: ConnectorApproval[] }>('/api/connector-approvals?status=pending')).approvals ?? [] }
  connectorApproval(id: string) { return request<ConnectorApprovalView>(`/api/connector-approvals/${encodeURIComponent(id)}`) }
  // Onay, panelin sunucudan aldığı args_digest'i AYNEN geri yollar; tarayıcı özet hesaplamaz.
  connectorApprove(id: string, argsDigest: string) { return request<ConnectorApproval>(`/api/connector-approvals/${encodeURIComponent(id)}/approve`, { method: 'POST', body: JSON.stringify({ args_digest: argsDigest }) }) }
  connectorDeny(id: string) { return request<ConnectorApproval>(`/api/connector-approvals/${encodeURIComponent(id)}/deny`, { method: 'POST' }) }
  async lounge(before?: number) {
    const page = await request<Partial<Omit<LoungeSnapshot, 'seen'>> & { seen?: { up_to: number; missed: number[] } } | null>(`/api/lounge?limit=100${before ? `&before=${before}` : ''}`)
    // Bütün alanlar geçer: burada tek tek sayılınca sunucuya eklenen alan panele hiç ulaşmıyordu.
    return { ...page, messages: page?.messages ?? [], members: page?.members ?? [], mac_notifications: page?.mac_notifications ?? false, seen: page?.seen && { upTo: page.seen.up_to, missed: page.seen.missed } }
  }
  async addFollowUp(input: { key: string; question: string; due_at?: string; condition?: string }) { await request('/api/follow-ups', { method: 'POST', body: JSON.stringify(input) }) }
  async actFollowUp(id: number, action: 'run' | 'done' | 'cancel') { await request(`/api/follow-ups/${id}/${action}`, { method: 'POST' }) }
  async pauseFollowUps(paused: boolean) { await request('/api/follow-ups/settings', { method: 'PUT', body: JSON.stringify({ paused }) }) }
  async decidePermission(id: string, allow: boolean, onAsk?: (code: string) => void) { await this.sendSigned(`/api/permissions/${encodeURIComponent(id)}`, { allow }, onAsk) }
  // permissionText isteğin maskesiz tam metnidir.
  async permissionText(id: string, onAsk?: (code: string) => void) { return (await this.sendSigned<{ text: string }>(`/api/permissions/${encodeURIComponent(id)}/text`, {}, onAsk)).text }
  // sendSigned isteği tarayıcının anahtarıyla imzalar. Tarayıcı tanınmıyorsa AgentShell Mac'te bir kez sorar; Evet denince istek yeniden gönderilir.
  private async sendSigned<T = void>(path: string, input: object, onAsk?: (code: string) => void): Promise<T> {
    const body = JSON.stringify(input)
    const { key, signature } = await signRequest(path, body)
    const send = () => request<T>(path, { method: 'POST', body, headers: { 'X-AgentShell-Browser': key, 'X-AgentShell-Signature': signature } })
    try { return await send() } catch (error) {
      if ((error as { status?: number }).status !== 401) throw error
      onAsk?.(await browserCode(key))
      await request('/api/permissions/browser', { method: 'POST', body: JSON.stringify({ key }) })
      return await send()
    }
  }
  async addReminder(text: string, at: Date) { await request('/api/reminders', { method: 'POST', body: JSON.stringify({ text, at }) }) }
  async seeReview(url: string, sha: string) { await request('/api/reviews/seen', { method: 'POST', body: JSON.stringify({ url, sha }) }) }
  async closeReminder(id: number) { await request(`/api/reminders/${id}/done`, { method: 'POST' }) }
  async snoozeReminder(id: number, at: Date) { await request(`/api/reminders/${id}/snooze`, { method: 'POST', body: JSON.stringify({ at }) }) }
  async renameLounge(sessionID: string, name: string) { await request(`/api/lounge/names/${encodeURIComponent(sessionID)}`, { method: 'PUT', body: JSON.stringify({ name }) }) }
  async loungeChats() { return (await request<{ chats?: OpenChat[] } | null>('/api/lounge/chats'))?.chats ?? [] }
  addLoungeMember(id: string) { return request<{ opened: boolean }>(`/api/lounge/members/${encodeURIComponent(id)}`, { method: 'POST' }) }
  async answerQuestion(id: number, text: string) { await request(`/api/lounge/questions/${id}/answer`, { method: 'POST', body: JSON.stringify({ text }) }) }
  async loungeDone(before?: number, search = '') { return (await request<{ messages: LoungeMessage[] | null }>(`/api/lounge?done=1&limit=100${before ? `&before=${before}` : ''}${search ? `&q=${encodeURIComponent(search)}` : ''}`)).messages ?? [] }
  // markLoungeDone konuşmayı "bakıldı" diye ayırır; ayrılmayanın sebebini hata olarak söyler.
  async markLoungeDone(ids: number[], undo = false) {
    const { skipped } = await request<{ skipped?: { reason: string }[] }>('/api/lounge/done', { method: 'PUT', body: JSON.stringify({ ids, undo }) })
    if (skipped?.length) throw new Error(`Ayrılamadı: ${skipped[0].reason}`)
  }
  async deleteLoungeMessage(id: number) { await request(`/api/lounge/messages/${id}`, { method: 'DELETE' }) }
  async loungePages() { return (await request<{ pages?: LoungePage[] }>('/api/lounge/pages')).pages ?? [] }
  loungePage(id: number, version = 0) { return request<LoungePage>(`/api/lounge/pages/${id}${version ? `?version=${version}` : ''}`) }
  async loungePagePDF(id: number, html: string) { return (await request<{ path: string }>(`/api/lounge/pages/${id}/pdf`, { method: 'POST', body: html, headers: { 'Content-Type': 'text/html; charset=utf-8' } })).path }
  async deleteLoungePage(id: number) { await request(`/api/lounge/pages/${id}`, { method: 'DELETE' }) }
  async decideLoungeReply(id: number, action: 'approve' | 'revise' | 'reject', input: { seen: string; known?: number; text?: string; note?: string }) { await request(`/api/lounge/replies/${id}/decide`, { method: 'POST', body: JSON.stringify({ action, ...input }) }) }
  async setReplyPriority(id: number, priority: ReplyPriority) { await request(`/api/lounge/replies/${id}/priority`, { method: 'POST', body: JSON.stringify({ priority }) }) }
  async tryNotice() { return (await request<{ shown_by: 'app' | 'web' | 'system' | '' }>('/api/lounge/try-notice', { method: 'POST', body: '{}' })).shown_by }
  favorites() { return request<Favorite[]>('/api/favorites') }
  async usage(days: number) { const usage = await request<Usage>(`/api/usage?days=${days}`); return { ...usage, limits: usage.limits ?? [], models: usage.models ?? [], days: usage.days ?? [], sources: usage.sources ?? [] } }
  async search(query: string, signal?: AbortSignal) { const found = await request<SearchResult>(`/api/search?q=${encodeURIComponent(query)}`, { signal }); return { ...found, groups: found.groups ?? [] } }
  async flows() { const list = await request<FlowList>('/api/flows'); return { ...list, flows: list.flows ?? [] } }
  saveFlow(name: string, patch: FlowPatch) { return request<Flow>(`/api/flows/${encodeURIComponent(name)}`, { method: 'PUT', body: JSON.stringify(patch) }) }
  async deleteFlow(name: string) { await request(`/api/flows/${encodeURIComponent(name)}`, { method: 'DELETE' }) }
  tryFlow(name: string) { return request<Flow>(`/api/flows/${encodeURIComponent(name)}/try`, { method: 'POST', body: '{}' }) }
  decideFlowProposal(name: string, accept: boolean, seen: string) { return request<Flow>(`/api/flows/${encodeURIComponent(name)}/proposal`, { method: 'POST', body: JSON.stringify({ accept, seen }) }) }
  setFavorite(favorite: Favorite, on: boolean) { return request<Favorite[]>('/api/favorites', { method: 'PUT', body: JSON.stringify({ ...favorite, on }) }) }
  async saveLoungeSeen(seen: LoungeSeen) {
    if (navigator.webdriver) return // ajanın tarayıcısında açılan panel, kullanıcı görmüş sayılmasın
    await request('/api/lounge/seen', { method: 'PUT', body: JSON.stringify({ up_to: seen.upTo, missed: seen.missed }) })
  }
  async setLoungeNotifications(enabled: boolean) { await request('/api/lounge/settings', { method: 'PUT', body: JSON.stringify({ mac_notifications: enabled }) }) }
  async postLounge(text: string, picked: string[] = [], replyTo = 0) { await request('/api/lounge/messages', { method: 'POST', body: JSON.stringify({ text, picked, reply_to: replyTo }) }) }
  subscribe(onChange: (event?: string) => void, onNotice?: (notice: Notice) => void) {
    const source = new EventSource(onNotice ? '/api/events?notify=web' : '/api/events')
    if (onNotice) source.addEventListener('notice', event => onNotice(JSON.parse((event as MessageEvent<string>).data) as Notice))
    const handler = (event: Event) => onChange(event.type)
    source.addEventListener('run', handler)
    source.addEventListener('catalog', handler)
    source.addEventListener('runtime', handler)
    source.addEventListener('agent', handler)
    source.addEventListener('lounge', handler)
    source.addEventListener('favorites', handler)
    source.addEventListener('flows', handler)
    source.addEventListener('marketplace', handler)
    source.addEventListener('connectors_changed', handler)
    source.addEventListener('connector_call', handler)
    source.addEventListener('connector_approval', handler)
    source.onmessage = handler
    // Sunucu yeniden başlayınca EventSource kendiliğinden yeniden bağlanır; aradaki olaylar kaçtığı için yeniden yükle.
    let opened = false
    source.onopen = () => {
      if (opened) onChange('reconnect')
      opened = true
    }
    return () => source.close()
  }
}
