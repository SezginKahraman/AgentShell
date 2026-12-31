import { rootOf } from '../loungeFeed'
import type { AgentShellApi } from './client'
import { dateKey } from '../sprints'
import type { FlowPatch, Favorite, LoungeSeen, DayAlarm, DayWork, MyReminder, WorkDay, LoungeSnapshot, AuthoringApproval, ChatCapabilities, ChatMode, ChatDecision, ChatEvent, ChatStartInput, AgentEvent, AgentEventKind, AgentSession, ClaudeCodeActions, ClaudeCodeChange, ClaudeCodeIntegration, ClaudeRepairState, CheckDefinition, CheckInput, Collection, CollectionInput, CommandInput, ComposeInspectInput, ComposeProject, ContainerState, ConvertDockerResult, DockerStatus, EnvironmentLibrary, HTTPCollection, HTTPCollectionInput, HTTPCompareResult, HTTPFolder, HTTPFolderInput, HTTPHistoryEntry, HTTPRequest, HTTPRequestInput, MarketplaceApproveInput, MarketplaceUpdateInput, MarketplaceRegistryInput, MarketplaceRequestInput, Project, ProjectInput, PromoteRunInput, Run, RuntimeInfo, SavedCommand, Snapshot, Stack, StackInput, TimelinePage, WorkAgent, WorkBoard, WorkItemDetail, SprintOverride, WorkItemPatch, WorktreeInfo, WorktreeStartInput, WorkPhase, WorkSprint, WorkStep, WorkspaceSettings } from '../types'
import { httpCollectionVars, interpolateTemplate } from '../httpInterpolate'
import { exportPostmanCollectionDocument, parseHTTPCollectionDocument } from '../httpCollectionTransfer'
import { importPostmanEnvironmentDocument, postmanEnvironmentDocument } from '../environmentTransfer'
import { parseCurl, rewriteURLWithVars } from '../parseCurl'
import { assertionLine, evaluateAssertions } from '../checkAssertions'
import { diffJSONBodies } from '../compareDiff'
import { effectiveAgentState } from '../agents'
import { DemoFlows } from './demoFlows'
import { demoSearch, demoUsage } from './demoUsage'
import { demoLounge, demoLoungeMembers, demoLoungeReplies, demoPage, demoReviews, demoWatchers } from './demoLounge'
import { DemoChats } from './demoChat'
import { DemoMarketplace } from './demoMarketplace'
import { sprintsAround } from '../sprints'
import { demoDay, demoDayWork, applyDemoPatch, demoBoard, demoDefaultPhaseMap, demoDetail, demoItemTimeline, demoRecords, demoTimeline38017, demoUpdateEntries, demoWorkItems, demoWorkLinks, demoWorkSessions, emptyRecord, pageTimeline } from './demoWork'
import type { DemoRecordState, DemoWorkItem } from './demoWork'

const now = Date.now()
// Aynı milisaniyede açılan kayıtlar çakışmasın diye kimliğe sayaç eklenir.
let demoSeq = 0
const demoID = (prefix: string) => `${prefix}-${Date.now()}-${++demoSeq}`
const iso = (minutes: number) => new Date(now - minutes * 60_000).toISOString()

const runs: Run[] = [
  { id: 'run-api', label: 'Backend API', command: 'make go', cwd: '~/projects/butcembu-api', project_id: 'project-api', kind: 'service', source: 'Claude Code', output_preview: '[19:42:12] connected to database\n[19:42:12] server listening and ready', status: 'running', readiness: 'ready', root_pid: 18467, process_group_id: 18467, started_at: iso(12), cpu_percent: 2.4, memory_bytes: 142_000_000, expected_ports: [{ port: 8080, name: 'HTTP API', protocol: 'http' }, { port: 9090, name: 'Metrics', protocol: 'http' }], listeners: [{ port: 8080, name: 'HTTP API', protocol: 'http', pid: 18467, status: 'listening' }, { port: 9090, name: 'Metrics', protocol: 'http', pid: 18467, status: 'listening' }], processes: [{ pid: 18467, ppid: 792, command: './bin/api', cpu_percent: 2.4, memory_bytes: 142_000_000 }] },
  { id: 'run-web', label: 'Frontend', command: 'npm run dev', cwd: '~/projects/butcembu-web', project_id: 'project-web', kind: 'service', source: 'User', status: 'running', readiness: 'ready', root_pid: 18321, started_at: iso(16), cpu_percent: 1.1, memory_bytes: 198_000_000, listeners: [{ port: 3000, name: 'Web', protocol: 'http', pid: 18321, status: 'listening' }], processes: [{ pid: 18321, command: 'vite', cpu_percent: 1.1, memory_bytes: 198_000_000 }] },
  // Docker sürücüsünün Run'ı: process ve PID yok, durum container listesinden okunur.
  { id: 'run-docker-redis', label: 'Redis', command: 'docker: redis-master, redis-replica-1, redis-replica-2, redis-sentinel', cwd: '~/projects/shared', shell: 'native/docker', kind: 'service', source: 'User', status: 'running', readiness: 'ready', command_definition_id: 'cmd-docker-redis', started_at: iso(41), docker_note: 'degraded: shared-redis-sentinel-1 exited (code 1)', containers: [{ id: 'demo-shared-redis-master-1', name: 'shared-redis-master-1', service: 'redis-master', state: 'running', health: 'none', ports: [6379] }, { id: 'demo-shared-redis-replica-1-1', name: 'shared-redis-replica-1-1', service: 'redis-replica-1', state: 'running', health: 'none', ports: [6380] }, { id: 'demo-shared-redis-replica-2-1', name: 'shared-redis-replica-2-1', service: 'redis-replica-2', state: 'running', health: 'none', ports: [6381] }, { id: 'demo-shared-redis-sentinel-1', name: 'shared-redis-sentinel-1', service: 'redis-sentinel', state: 'exited', health: 'none', exit_code: 1, ports: [26379] }] },
  { id: 'run-db', label: 'PostgreSQL', command: 'docker compose up postgres', cwd: '~/projects/butcembu-api', kind: 'service', source: 'User', status: 'running', readiness: 'ready', root_pid: 18111, started_at: iso(24), cpu_percent: 0.6, memory_bytes: 156_000_000, listeners: [{ port: 5432, name: 'PostgreSQL', protocol: 'tcp', pid: 18111, status: 'listening' }], processes: [{ pid: 18111, command: 'postgres', cpu_percent: 0.6, memory_bytes: 156_000_000 }] },
  // Backend API'nin bir worktree'den başlatılmış ikinci kopyası: ana çalışma 8080'de, bu 8180'de.
  { id: 'run-api-worktree', label: 'Backend API · feature/payment-retry', command: 'make go', cwd: '~/projects/butcembu-api-worktrees/payment-retry', project_id: 'project-api', command_definition_id: 'cmd-api', kind: 'service', source: 'Claude Code', status: 'running', readiness: 'ready', root_pid: 18702, started_at: iso(6), cpu_percent: 1.2, memory_bytes: 98_000_000, expected_ports: [{ port: 8180, name: 'HTTP API', protocol: 'http' }], listeners: [{ port: 8180, name: 'HTTP API', protocol: 'http', pid: 18702, status: 'listening' }], worktree: { path: '~/projects/butcembu-api-worktrees/payment-retry', branch: 'feature/payment-retry', ports: [{ base: 8080, port: 8180 }] } },
]

// Demo'ya sonradan eklenen worktree kopyası ve eski ana çalışma sona yazılır: Dashboard'un kısa geçmiş listesi değişmez.
const history: Run[] = [
  ...runs.filter(run => !run.worktree),
	{ id: 'run-external-infra', label: 'Detached infrastructure', command: 'docker compose up -d mysql redis', cwd: '~/projects/shared', kind: 'service', source: 'catalog', status: 'completed', exit_code: 0, command_definition_id: 'cmd-external-infra', lifecycle_action: 'start', started_at: iso(20), ended_at: iso(19.9), expected_ports: [{ port: 3306, name: 'MySQL' }], port_verifications: [{ port: 3306, name: 'MySQL', before: 'closed', after: 'listening', current: 'listening', status: 'verified', confidence: 'high', checked_at: iso(19.9) }] },
  { id: 'hist-test', label: 'Go tests', command: 'go test ./...', cwd: '~/projects/butcembu-api', kind: 'task', source: 'Cursor', output_preview: 'ok github.com/agentshell/runtime\nok github.com/agentshell/store', status: 'completed', exit_code: 0, started_at: iso(29), ended_at: iso(28.95) },
  { id: 'hist-build', label: 'Web build', command: 'npm run build', cwd: '~/projects/butcembu-web', kind: 'task', source: 'Claude Code', output_preview: 'building application\nERROR build failed: module not found', known_error: 'Paketler kurulmamış', status: 'failed', exit_code: 1, command_definition_id: 'cmd-build', started_at: iso(36), ended_at: iso(35.75) },
  // Backend API'nin biten eski ana çalışması: çalışan ana Run durdurulunca launcher'ın "son çalışması" budur.
  { id: 'hist-api', label: 'Backend API', command: 'make go', cwd: '~/projects/butcembu-api', project_id: 'project-api', kind: 'service', source: 'User', output_preview: '[18:02:40] server listening and ready\n[18:31:05] shutting down', status: 'stopped', command_definition_id: 'cmd-api', started_at: iso(52), ended_at: iso(44) },
  ...runs.filter(run => run.worktree),
]
// Komutların son çalışması kimlikle bulunur; dizi sırası yeni demo çalışması eklenince kayar.
const historyRun = (id: string) => history.find(run => run.id === id)

const demoComposeProject: ComposeProject = {
	name: 'shared',
	services: [
		{ name: 'mysql', image: 'mysql:8.4', ports: [3306], healthcheck: true },
		{ name: 'redis', image: 'redis:7', ports: [6379], healthcheck: false },
		{ name: 'rabbitmq', image: 'rabbitmq:4-management', ports: [5672, 15672], healthcheck: true },
	],
}
const dockerContainer = (name: string, state: string, health: string, ports: number[] = [], extra: Partial<ContainerState> = {}): ContainerState => ({ id: `demo-${name}`, name, state, health, exit_code: 0, restart_count: 0, ports, ...extra })
// Docker launcher'ı çalışırken Docker'ın bildireceği container listesi; compose hizmetleri demo projesinden, hazır container'lar adıyla gelir.
const demoContainers = (command: SavedCommand): ContainerState[] => [
	...(command.docker?.compose_services ?? []).map(service => {
		const known = demoComposeProject.services.find(item => item.name === service)
		return dockerContainer(`${demoComposeProject.name}-${service}-1`, 'running', known?.healthcheck === false ? 'none' : 'healthy', known?.ports ?? [], { service })
	}),
	...(command.docker?.containers ?? []).map(name => dockerContainer(name, 'running', name === 'hotel-vault' ? 'healthy' : 'none')),
]
const applyDockerState = (command: SavedCommand, active: boolean) => {
	if (command.driver !== 'docker') return
	command.containers = active ? demoContainers(command) : undefined
	command.docker_note = undefined
	command.observed_state = active ? 'running' : 'stopped'
	command.state_confidence = 'high'
}

const commands: SavedCommand[] = [
  { id: 'cmd-api', name: 'Backend API', command: 'make go', cwd: '~/projects/butcembu-api', project_id: 'project-api', collection_id: 'collection-core', kind: 'service', description: 'Primary internal HTTP API', expected_ports: [{ port: 8080, name: 'HTTP API', protocol: 'http' }], tags: ['internal', 'backend'], favorite: true, status: 'running', active_run_id: 'run-api', created_by: 'Claude Code', discovery_source: 'Makefile', fingerprint: 'demo-api', worktree: { ports: [{ port: 8080, env: 'PORT' }] } },
  { id: 'cmd-web', name: 'Frontend', command: 'npm run dev', cwd: '~/projects/butcembu-web', project_id: 'project-web', collection_id: 'collection-web-dev', kind: 'service', expected_ports: [{ port: 3000, name: 'Web', protocol: 'http' }], tags: ['web'], favorite: true, status: 'running', active_run_id: 'run-web', created_by: 'User', worktree: { ports: [{ port: 3000, env: 'PORT' }], upstreams: [{ command_id: 'cmd-api', port: 8080, env: 'API_URL', format: 'http://localhost:{port}' }] } },
  { id: 'cmd-worker', name: 'Notification Worker', command: './scripts/worker.sh', cwd: '~/projects/notification', project_id: 'project-api', collection_id: 'collection-workers', kind: 'service', tags: ['internal', 'worker'], status: 'stopped', created_by: 'AI', discovery_source: 'scripts/worker.sh' },
  { id: 'cmd-test', name: 'Backend Tests', command: 'go test ./...', cwd: '~/projects/butcembu-api', project_id: 'project-api', collection_id: 'collection-quality', kind: 'task', tags: ['test'], status: 'completed', last_run: historyRun('hist-test'), created_from_run_id: 'hist-test', created_by: 'User' },
  { id: 'cmd-build', name: 'Frontend Build', command: 'npm run build', cwd: '~/projects/butcembu-web', project_id: 'project-web', collection_id: 'collection-web-dev', kind: 'task', tags: ['build'], status: 'failed', last_run: historyRun('hist-build'), created_by: 'Cursor', discovery_source: 'package.json' },
  { id: 'cmd-vault-unseal', name: 'Vault unseal', command: 'docker exec -i hotel-vault vault operator unseal -', cwd: '~/projects/shared', kind: 'task', tags: ['vault', 'security'], status: 'stopped', created_by: 'Claude Code', parameters: [{ key: 'unseal_key', label: 'Vault unseal key', description: 'Used once through stdin for this Run.', type: 'secret', required: true, binding: 'stdin', placeholder: 'Enter the unseal key' }] },
  { id: 'cmd-global-db', name: 'Local PostgreSQL', command: 'docker compose up -d postgres', stop_command: 'docker compose stop postgres', lifecycle_mode: 'external', expected_ports: [{ port: 5432, name: 'PostgreSQL', service: 'postgresql' }], cwd: '~/projects/shared', kind: 'service', tags: ['global', 'database'], status: 'stopped', favorite: true, created_by: 'User' },
	{ id: 'cmd-external-infra', name: 'Detached infrastructure', command: 'docker compose up -d mysql redis', stop_command: 'docker compose stop mysql redis', restart_command: 'docker compose restart mysql redis', lifecycle_mode: 'external', expected_ports: [{ port: 3306, name: 'MySQL', service: 'mysql' }], port_verifications: [{ port: 3306, name: 'MySQL', before: 'closed', after: 'listening', current: 'listening', status: 'verified', confidence: 'high', checked_at: iso(19.9) }], cwd: '~/projects/shared', kind: 'service', tags: ['infra', 'external'], status: 'external', observed_state: 'running', state_confidence: 'high', state_detail: 'All expected ports changed from closed to listening after start. External health is verified; process ownership is not managed.', can_stop: true, last_run: historyRun('run-external-infra'), run_count: 1, created_by: 'AI' },
	{ id: 'cmd-docker-vault', name: 'Vault', command: 'docker: hotel-vault', cwd: '~/projects/shared', kind: 'service', driver: 'docker', lifecycle_mode: 'managed', docker: { containers: ['hotel-vault'], stop_policy: 'keep' }, description: 'Secrets store; stays up when stacks stop.', tags: ['vault'], status: 'running', can_stop: true, observed_state: 'running', state_confidence: 'high', docker_reachable: true, active_run_id: 'run-docker-vault', containers: [dockerContainer('hotel-vault', 'running', 'healthy', [8200])], created_by: 'User' },
	{ id: 'cmd-docker-redis', name: 'Redis', command: 'docker: redis-master, redis-replica-1, redis-replica-2, redis-sentinel', cwd: '~/projects/shared', kind: 'service', driver: 'docker', lifecycle_mode: 'managed', docker: { compose_files: ['compose.yaml'], compose_project: 'shared', compose_services: ['redis-master', 'redis-replica-1', 'redis-replica-2', 'redis-sentinel'], stop_policy: 'stop' }, description: 'Redis with two replicas and a sentinel.', tags: ['cache'], status: 'running', can_stop: true, observed_state: 'running', state_confidence: 'high', docker_reachable: true, active_run_id: 'run-docker-redis', docker_note: 'degraded: shared-redis-sentinel-1 exited (code 1)', containers: [dockerContainer('shared-redis-master-1', 'running', 'none', [6379], { service: 'redis-master' }), dockerContainer('shared-redis-replica-1-1', 'running', 'none', [6380], { service: 'redis-replica-1' }), dockerContainer('shared-redis-replica-2-1', 'running', 'none', [6381], { service: 'redis-replica-2' }), dockerContainer('shared-redis-sentinel-1', 'exited', 'none', [26379], { service: 'redis-sentinel', exit_code: 1 })], created_by: 'User' },
	{ id: 'cmd-docker-rabbitmq', name: 'RabbitMQ', command: 'docker: rabbitmq', cwd: '~/projects/shared', kind: 'service', driver: 'docker', lifecycle_mode: 'managed', docker: { compose_files: ['compose.yaml'], compose_project: 'shared', compose_services: ['rabbitmq'], stop_policy: 'stop' }, tags: ['queue'], status: 'running', can_stop: true, observed_state: 'running', state_confidence: 'high', docker_reachable: true, active_run_id: 'run-docker-rabbitmq', containers: [dockerContainer('shared-rabbitmq-1', 'running', 'starting', [5672, 15672], { service: 'rabbitmq' })], created_by: 'User' },
]

// Demo depoları: ana checkout ve iki worktree.
const demoWorktrees = (command: SavedCommand): WorktreeInfo[] => [
  { path: command.cwd, branch: 'main', main: true },
  { path: `${command.cwd}-worktrees/payment-retry`, branch: 'feature/payment-retry', main: false },
  { path: `${command.cwd}-worktrees/cart-total`, branch: 'fix/cart-total', main: false },
]
const activeWorktreeRun = (commandID: string, path: string) => runs.find(run => run.command_definition_id === commandID && run.worktree?.path === path && runningStatus(run.status))

const projects: Project[] = [
  { id: 'project-api', name: 'Butcembu API', root_path: '~/projects/butcembu-api', description: 'Internal Go services' },
  { id: 'project-web', name: 'Butcembu Web', root_path: '~/projects/butcembu-web', description: 'Customer web application' },
]

const collections: Collection[] = [
  { id: 'collection-core', project_id: 'project-api', name: 'Core services', sort_order: 0 },
  { id: 'collection-workers', project_id: 'project-api', name: 'Workers', sort_order: 1 },
  { id: 'collection-quality', project_id: 'project-api', name: 'Quality', sort_order: 2 },
  { id: 'collection-web-dev', project_id: 'project-web', name: 'Development', sort_order: 0 },
]

const stacks: Stack[] = [
	{ id: 'stack-internal', name: 'Internal Microservices', project_id: 'project-api', collection_id: 'collection-core', description: 'Core APIs and background workers. The backend API starts first and the notification worker waits for it to be ready; members are independent launchers, so you can restart only one of them. Start the stack once at the beginning of the day.', favorite: true, created_by: 'Claude Code', status: 'partial', start_strategy: 'parallel', failure_policy: 'stop', environment: 'local', resolved_environment: 'local', running_count: 1, total_count: 2, depends_on_stacks: [{ stack_id: 'stack-external', wait_timeout_ms: 90000 }], members: [{ command_id: 'cmd-api', position: 0, wait_for: 'ready', wait_timeout_ms: 30000, name: 'Backend API', status: 'running', active_run_id: 'run-api' }, { command_id: 'cmd-worker', position: 1, depends_on: ['cmd-api'], wait_for: 'spawn', wait_timeout_ms: 30000, name: 'Notification Worker', status: 'stopped' }] },
	{ id: 'stack-external', name: 'External infrastructure', description: 'Detached resources with port-based observed state.', status: 'running', start_strategy: 'parallel', failure_policy: 'stop', environment: 'local', resolved_environment: 'local', running_count: 1, total_count: 1, members: [{ command_id: 'cmd-external-infra', position: 0, wait_for: 'exit', wait_timeout_ms: 30000, name: 'Detached infrastructure', status: 'external', lifecycle_mode: 'external', observed_state: 'running', state_confidence: 'high', state_detail: 'Expected MySQL port is listening; process ownership remains external.', port_verifications: [{ port: 3306, name: 'MySQL', before: 'closed', after: 'listening', current: 'listening', status: 'verified', confidence: 'high', checked_at: iso(19.9) }], can_stop: true }] },
	{ id: 'stack-docker', name: 'Docker infrastructure', description: 'Containers whose state comes from Docker.', status: 'running', start_strategy: 'parallel', failure_policy: 'stop', environment: 'local', resolved_environment: 'local', running_count: 3, total_count: 3, members: [
		{ command_id: 'cmd-docker-vault', position: 0, wait_for: 'ready', wait_timeout_ms: 30000, name: 'Vault', status: 'running', observed_state: 'running', can_stop: true, active_run_id: 'run-docker-vault' },
		{ command_id: 'cmd-docker-redis', position: 1, wait_for: 'ready', wait_timeout_ms: 30000, name: 'Redis', status: 'running', observed_state: 'running', can_stop: true, active_run_id: 'run-docker-redis' },
		{ command_id: 'cmd-docker-rabbitmq', position: 2, wait_for: 'ready', wait_timeout_ms: 30000, name: 'RabbitMQ', status: 'running', observed_state: 'running', can_stop: true, active_run_id: 'run-docker-rabbitmq' },
	] },
]

let environmentLibrary: EnvironmentLibrary = { names: ['local', 'prod', 'stage', 'test'], keys: ['API_URL'], secret_keys: [], values: { API_URL: { local: 'http://127.0.0.1:8080', prod: 'https://api.example.com', stage: 'https://staging.example.com', test: 'http://127.0.0.1:8081' } } }

const httpFolders: HTTPFolder[] = []
const httpCollections: HTTPCollection[] = [
	{ id: 'http-hotel', name: 'Hotel Meta API', project_id: 'project-api', stack_id: 'stack-internal', sort_order: 0, requests: [
		{ id: 'http-health', collection_id: 'http-hotel', name: 'Health', method: 'GET', url: '{{API_URL}}/health', timeout_ms: 5000, sort_order: 0 },
	] },
]

// İstek başına yanıt geçmişi (eskiden yeniye) ve çalışma alanı sınırı; sunucudaki http_request_history ile aynı kurallar.
let httpHistoryLimit = 5
const httpHistory = new Map<string, HTTPHistoryEntry[]>()
const httpSendCounts = new Map<string, number>()
const demoError = (message: string, status: number) => Object.assign(new Error(message), { status })
const findHTTPRequest = (id: string) => httpCollections.flatMap(collection => collection.requests ?? []).find(value => value.id === id)
const historySide = (entry: HTTPHistoryEntry) => {
	let host = ''
	try { host = new URL(entry.url ?? '').host } catch { host = '' }
	return { environment: entry.environment ?? '', host, url: entry.url, status: entry.status, duration_ms: entry.duration_ms, headers: entry.headers, body: entry.body, truncated: entry.truncated, error: entry.error, sent_at: entry.created_at }
}

// Bağlı/beklentili check Run'larının log metni; diğer Run'lar sabit demo logunu kullanır.
const checkRunLogs = new Map<string, string>()

const checks: CheckDefinition[] = [
	{ id: 'check-health', owner_type: 'stack', owner_id: 'stack-internal', name: 'API health', description: 'Verify the stack API is accepting requests.', kind: 'http', http_method: 'GET', http_url: 'http://127.0.0.1:8080/health', expected_status: [200], timeout_ms: 5000, trigger: 'after_ready', tags: ['smoke', 'api'] },
	{ id: 'check-staging-health', owner_type: 'stack', owner_id: 'stack-internal', name: 'Staging health', description: 'Verify the deployed test environment.', kind: 'http', http_method: 'GET', http_url: 'https://staging.example.com/health', http_scope: 'remote', expected_status: [200], timeout_ms: 10000, trigger: 'manual', tags: ['remote'] },
	{ id: 'check-smoke', owner_type: 'command', owner_id: 'cmd-api', name: 'Backend smoke test', description: 'Run the saved project test task.', kind: 'command', command_id: 'cmd-test', trigger: 'manual', tags: ['test'] },
	{ id: 'check-run-health', owner_type: 'run', owner_id: 'run-api', name: 'Current Run health', kind: 'http', http_method: 'GET', http_url: 'http://127.0.0.1:8080/health', expected_status: [200], trigger: 'manual' },
]


// Ajan konuşmaları: çalışan (alt ajanlı), onay bekleyen ve biten bir konuşma. Olaylar yeniden eskiye sıralıdır.
const demoAgentSessions: Omit<AgentSession, 'effective_state'>[] = [
  { id: '3f9c21ab-5d7e-4c1a-9b0e-0a1b2c3d4e5f', client: 'claude-code', title: 'HOT-38017 yatak tipi ve adedi', title_source: 'custom', cwd: '/Users/dev/projects', repo_root: '/Users/dev/projects/hotel-wt-38017', branch: 'feature/HOT-38017', worktree: true, model: 'claude-sonnet-5-5', state: 'working', state_since: iso(14), started_at: iso(150), last_event_at: iso(1), work_item: 'HOT-38017', color: 0,
    repos: [{ repo_root: '/Users/dev/projects/hotel-wt-38017', branch: 'feature/HOT-38017', worktree: true, last_seen_at: iso(1) }, { repo_root: '/Users/dev/projects/hotel-next-js', branch: 'feature/HOT-38017', worktree: false, last_seen_at: iso(95) }],
    subagents: [{ agent_id: 'sub-jira', agent_type: 'jira-paperclip-takip', started_at: iso(6), tool_count: 2 }] },
  { id: 'b71e04d2-8a31-4f6b-a2c4-1d2e3f405162', client: 'claude-code', title: 'OTS booking_room migration', title_source: 'ai', cwd: '/Users/dev/projects', repo_root: '/Users/dev/projects/hotel-admin', branch: 'feature/HOT-38017-ots', worktree: false, model: 'claude-sonnet-5-5', state: 'needs_approval', state_since: iso(8), started_at: iso(75), last_event_at: iso(8), work_item: 'HOT-38017', web_run: true, color: 1,
    repos: [{ repo_root: '/Users/dev/projects/hotel-admin', branch: 'feature/HOT-38017-ots', worktree: false, last_seen_at: iso(8) }] },
  { id: '5713d0cc-423c-4903-b705-e36d5ee087ac', client: 'claude-code', title: 'Detay sayfası yatak seçimi', title_source: 'ai', cwd: '/Users/dev/projects', repo_root: '/Users/dev/projects/hotel-next-js', branch: 'feature/HOT-38017', worktree: false, model: 'claude-sonnet-5-5', state: 'ended', state_since: iso(1500), started_at: iso(1800), last_event_at: iso(1500), ended_at: iso(1500), end_reason: 'prompt_input_exit', work_item: 'HOT-38017', color: 2,
    repos: [{ repo_root: '/Users/dev/projects/hotel-next-js', branch: 'feature/HOT-38017', worktree: false, last_seen_at: iso(1500) }] },
  // Hiçbir maddeye bağlı olmayan konuşma: tahtada "Maddesiz chat'ler" altında görünür.
  { id: 'a9d3e6f1-2b4c-4d5e-8f60-71829304a5b6', client: 'claude-code', title: 'AgentShell', title_source: 'ai', cwd: '/Users/dev/projects/agentshell', repo_root: '/Users/dev/projects/agentshell', branch: 'main', worktree: false, model: 'claude-sonnet-5-5', state: 'working', state_since: iso(3), started_at: iso(95), last_event_at: iso(2), color: 3,
    repos: [{ repo_root: '/Users/dev/projects/agentshell', branch: 'main', worktree: false, last_seen_at: iso(2) }] },
]
const demoEvent = (session: string, n: number, minutes: number, kind: AgentEventKind, summary: string, patch: Partial<AgentEvent> = {}): AgentEvent =>
  ({ id: `${session.slice(0, 4)}-ev${String(n).padStart(2, '0')}`, session_id: session, at: iso(minutes), ok: true, kind, summary, hook_event: 'PostToolUse', work_item: 'HOT-38017', ...patch })
const demoAgentEvents: Record<string, AgentEvent[]> = Object.fromEntries([
  ['3f9c21ab-5d7e-4c1a-9b0e-0a1b2c3d4e5f', [
    demoEvent('3f9c21ab', 1, 9, 'deploy', "Stage'e deploy etti: stage-deployer #1288 ✓", { tool_name: 'mcp__jenkins__getBuild', mcp_server: 'jenkins', refs: { job: 'stage-deployer', build: 1288, result: 'SUCCESS' } }),
    demoEvent('3f9c21ab', 2, 31, 'mr', 'MR açtı: hotel !7840', { tool_name: 'Bash', refs: { iid: 7840, url: 'https://git.example.com/hotel/-/merge_requests/7840' } }),
    demoEvent('3f9c21ab', 3, 52, 'browser_test', 'Tarayıcıda test: browser_take_screenshot', { tool_name: 'mcp__plugin_playwright_playwright__browser_take_screenshot', mcp_server: 'plugin_playwright_playwright', refs: { screenshot: '/Users/dev/projects/.claude/screenshots/HOT-38017/yatak-secimi.png' } }),
    demoEvent('3f9c21ab', 4, 64, 'test_run', 'Unit testler ✓ · go test 7 paket', { tool_name: 'Bash', refs: { runner: 'go test', passed: 7, failed: 0 } }),
    demoEvent('3f9c21ab', 5, 80, 'env_up', 'Lokal ortamı kaldırdı: Booking / Funnel', { tool_name: 'mcp__agentshell__start_stack', mcp_server: 'agentshell', refs: { stack: 'Booking / Funnel' } }),
    demoEvent('3f9c21ab', 6, 112, 'activity', 'Edit · internal/booking/bed.go'),
    demoEvent('3f9c21ab', 7, 130, 'activity', 'Read · internal/booking/room.go'),
    demoEvent('3f9c21ab', 8, 142, 'activity', 'Read · internal/booking/offer.go'),
    demoEvent('3f9c21ab', 9, 148, 'activity', 'Bash · git status'),
  ]],
  ['b71e04d2-8a31-4f6b-a2c4-1d2e3f405162', [
    demoEvent('b71e04d2', 1, 8, 'activity', 'Bash · php bin/console doctrine:migrations:diff', { tool_name: 'Bash' }),
    demoEvent('b71e04d2', 2, 15, 'test_run', 'Unit testler ✗ · phpunit 2 test', { ok: false, tool_name: 'Bash', hook_event: 'PostToolUseFailure', refs: { runner: 'phpunit', passed: 0, failed: 2 } }),
    demoEvent('b71e04d2', 3, 40, 'activity', 'Edit · src/Migrations/Version20261209.php'),
    demoEvent('b71e04d2', 4, 52, 'activity', 'Read · src/Entity/BookingRoom.php'),
    demoEvent('b71e04d2', 5, 70, 'activity', 'Read · src/Entity/Booking.php'),
  ]],
  ['5713d0cc-423c-4903-b705-e36d5ee087ac', [
    demoEvent('5713', 1, 1500, 'mr', 'MR açtı: hotel-next-js !2211', { tool_name: 'Bash', refs: { iid: 2211 } }),
    demoEvent('5713', 2, 1530, 'browser_test', 'Tarayıcıda test: browser_snapshot', { tool_name: 'mcp__plugin_playwright_playwright__browser_snapshot', mcp_server: 'plugin_playwright_playwright' }),
    demoEvent('5713', 3, 1560, 'activity', 'Edit · src/components/BedSelect.tsx'),
    demoEvent('5713', 4, 1580, 'activity', 'Read · src/components/RoomCard.tsx'),
    demoEvent('5713', 5, 1600, 'activity', 'Read · src/pages/detail.tsx'),
  ]],
] as [string, AgentEvent[]][])
const demoSettingsBefore = '{\n  "theme": "dark",\n  "permissions": {\n    "allow": ["Bash(ls:*)"]\n  }\n}\n'
const demoHookEvents = ['SessionStart', 'UserPromptSubmit', 'PostToolUse', 'PostToolUseFailure', 'Notification', 'Stop', 'SubagentStart', 'SubagentStop', 'SessionEnd']
const demoHookURL = 'http://127.0.0.1:4242/api/agent-events/claude-code'
const demoSettingsAfter = (installed: boolean) => installed
  ? `{\n  "theme": "dark",\n  "permissions": {\n    "allow": ["Bash(ls:*)"]\n  },\n  "hooks": {\n${demoHookEvents.map(event => `    "${event}": [\n      {\n        "hooks": [\n          {\n            "type": "http",\n            "url": "${demoHookURL}",\n            "timeout": 2\n          }\n        ]\n      }\n    ]`).join(',\n')}\n  }\n}\n`
  : demoSettingsBefore

export class DemoApi implements AgentShellApi {
  // Demo Claude Code durumu: eklenti kurulu değil, önceki kurulumdan kalma kancalar var, onarım kapalı.
  private claudePluginInstalled = false
  private claudeOldHooks = true
  private claudeRepair = false
  private claudePluginEnabled = true
  private untrackedAgents = new Set<string>()
  private claudeCLIPath = ''
  private chats = new DemoChats(() => this.emit())
  private demoFlows = new DemoFlows(() => this.emit('flows'))
  private market = new DemoMarketplace(event => this.emit(event), typeof window === 'undefined' ? '' : new URLSearchParams(window.location.search).get('agent_install') ?? '')
  // Konuşma -> madde anahtarı bağları ve elle bağlanan, tanımı olmayan anahtarlar için üretilen boş maddeler.
  private workLinks = demoWorkLinks()
  private stubItems: DemoWorkItem[] = []
  private itemPatches = new Map<string, WorkItemPatch>()
  // Madde kaydı (alanlar, linkler, güncelleme satırları).
  private records = demoRecords(new Date())
  private nextUpdateID = 100
  mode = 'demo' as const
  private listeners = new Set<(event?: string) => void>()
  private runtimeStatus: RuntimeInfo['status'] = 'running'
  private emit(event?: string) { this.listeners.forEach(fn => fn(event)) }
  async getSnapshot(): Promise<Snapshot> {
    const ports = runs.flatMap(run => (run.listeners ?? []).map(port => ({ ...port, run_id: run.id, run_label: run.label })))
    const listedHTTP = structuredClone(httpCollections)
      .sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id))
      .map(item => ({ ...item, requests: [...(item.requests ?? [])].sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id)) }))
    return { summary: { running: runs.filter(r => r.status === 'running').length, ports: ports.length, failed: history.filter(r => r.status === 'failed').length, commands: history.length }, runs: structuredClone(runs), ports, history: structuredClone(history), commands: structuredClone(commands), stacks: structuredClone(stacks), projects: structuredClone(projects), collections: structuredClone(collections), checks: structuredClone(checks), http_collections: listedHTTP, http_folders: structuredClone(httpFolders).sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id)) }
  }
  async getRuntime(): Promise<RuntimeInfo> {
    return { status: this.runtimeStatus, instance_id: 'demo-browser-runtime', pid: 0, api_url: 'browser demo adapter', started_at: new Date(now).toISOString(), uptime_seconds: Math.max(0, Math.round((Date.now() - now) / 1000)), managed_runs: runs.filter(run => runningStatus(run.status)).length, database: { path: 'No database (browser demo)' }, mcp: { count: 0, clients: [] }, disk: { free_bytes: 180e9, total_bytes: 500e9, level: 'ok' } }
  }
  async shutdownRuntime() { this.runtimeStatus = 'stopped' as const; this.emit(); return { status: 'shutting_down' as const } }
  async getRun(id: string) { const run = runs.find(r => r.id === id) ?? history.find(r => r.id === id); if (!run) throw new Error('Run not found'); return structuredClone(run) }
  async getLogs(id: string, stream: 'combined' | 'stdout' | 'stderr' = 'combined', tail = 300) {
    const run = runs.find(item => item.id === id) ?? history.find(item => item.id === id)
    const checkLog = checkRunLogs.get(id)
    if (checkLog !== undefined) return { run_id: id, stream, content: stream === 'stderr' ? checkLog.split('\n').filter(line => line.startsWith('ERROR:')).join('\n') : checkLog }
    const stdout = `[19:42:11] starting ${run?.command ?? 'command'}\n[19:42:12] connected to database\n[19:42:12] server listening and ready\n{"level":"warn","msg":"slow query"}\n[19:42:13] GET /health 200 1.8ms\n`
    const stderr = id === 'hist-build' ? '[19:42:14] ERROR build failed: module not found\n' : ''
    const content = stream === 'stderr' ? stderr : stream === 'stdout' ? stdout : stdout + stderr
    const lines = content.split('\n')
    if (lines.at(-1) === '') lines.pop()
    const lessons = id === 'hist-build' ? [{ title: 'Paketler kurulmamış', fix: 'Branch değişince paketler eski kalır. Önce npm ci çalıştır, sonra http://127.0.0.1:4873 açık mı bak.', doc: '/Users/dev/projects/.claude/lessons/web-packages.md', line: 'ERROR build failed: module not found' }] : undefined
    return { run_id: id, stream, content: lines.slice(-tail).join('\n') + (lines.length ? '\n' : ''), ...(lessons ? { lessons } : {}) }
  }
	async getCommandRuns(id: string) { return structuredClone(history.filter(run => commands.find(command => command.id === id)?.active_run_id === run.id || run.command_definition_id === id)) }
	async getCommandSource(id: string) { const command = commands.find(item => item.id === id); return command?.command.endsWith('.sh') ? { available: true, path: command.command.replace(/^exec\s+/, ''), content: '#!/usr/bin/env bash\nset -euo pipefail\n\necho "Demo script source"\n' } : { available: false, reason: 'This launcher does not directly reference a .sh file.' } }
	async getCheckRuns(id: string) { return structuredClone(history.filter(run => run.check_definition_id === id)) }
	async runCheck(id: string, _parameters?: Record<string, string>, draft?: Partial<CheckInput>) {
		const saved = checks.find(item => item.id === id)
		if (!saved) throw new Error('Check not found')
		const check = { ...saved, ...structuredClone(draft ?? {}), id: saved.id }
		const referenced = commands.find(command => command.id === check.command_id)
		const started = new Date().toISOString()
		// Bağlı check kayıtlı isteği çalışma anında okur; yanıt olarak isteğin son sonucu, yoksa demo gövdesi kullanılır.
		const linked = check.http_request_id ? httpCollections.flatMap(collection => collection.requests ?? []).find(item => item.id === check.http_request_id) : undefined
		const runID = demoID('check-run')
		let failure = check.http_request_id && !linked ? 'linked HTTP request no longer exists' : ''
		if (check.kind === 'http' && !failure) {
			const results = evaluateAssertions(linked?.last_result?.body ?? '{"status":"ok"}', check.assertions ?? [])
			if (results.length) checkRunLogs.set(runID, `> ${linked?.method ?? check.http_method ?? 'GET'} ${linked?.url ?? check.http_url}\n< 200 OK\nassertions:\n${results.map(assertionLine).join('\n')}\n`)
			const failed = results.find(item => !item.passed)
			if (failed) failure = `assertion failed: ${assertionLine(failed).slice(2)}`
		}
		if (failure && !checkRunLogs.has(runID)) checkRunLogs.set(runID, `ERROR: ${failure}\n`)
		const run: Run = { id: runID, label: check.name, command: check.kind === 'http' ? `HTTP ${linked?.method ?? check.http_method ?? 'GET'} ${linked?.url ?? check.http_url}` : referenced?.command ?? 'check task', cwd: referenced?.cwd ?? '~/projects/butcembu-api', kind: 'task', source: 'check', status: failure ? 'failed' : 'completed', exit_code: failure ? 1 : 0, started_at: started, ended_at: new Date().toISOString(), command_definition_id: referenced?.id, check_definition_id: check.id, check_owner_type: check.owner_type, check_owner_id: check.owner_id }
		history.unshift(run); saved.last_run = run; saved.run_count = (saved.run_count ?? 0) + 1; this.emit(); return structuredClone(run)
	}
	async createCheck(input: CheckInput) {
		const check: CheckDefinition = { ...structuredClone(input), id: demoID('check'), run_count: 0 }
		checks.push(check); this.emit(); return structuredClone(check)
	}
	async updateCheck(id: string, input: Partial<CheckInput>) {
		const check = checks.find(item => item.id === id)
		if (!check) throw new Error('Check not found')
		Object.assign(check, structuredClone(input)); this.emit(); return structuredClone(check)
	}
	async deleteCheck(id: string) {
		const index = checks.findIndex(item => item.id === id)
		if (index < 0) throw new Error('Check not found')
		checks.splice(index, 1); this.emit()
	}
  async listWorktrees(commandID: string) {
    const command = commands.find(item => item.id === commandID)
    if (!command) throw new Error('Command not found')
    return structuredClone(demoWorktrees(command).map(tree => ({ ...tree, run: activeWorktreeRun(commandID, tree.path) })))
  }
  async startCommandFromWorktree(commandID: string, input: WorktreeStartInput) {
    const command = commands.find(item => item.id === commandID)
    const spec = command?.worktree
    const tree = command && demoWorktrees(command).find(item => item.path === input.worktree)
    if (!command || !spec || !tree) throw new Error('worktree başlatılamadı: launcher ya da worktree bulunamadı')
    if (activeWorktreeRun(commandID, tree.path)) throw new Error('command is already running')
    let step = 100
    while (runs.some(run => runningStatus(run.status) && run.worktree?.ports.some(moved => spec.ports.some(port => port.port + step === moved.port)))) step += 100
    const ports = spec.ports.map(port => ({ base: port.port, port: port.port + step }))
    const upstreams = spec.upstreams?.map(upstream => {
      const runID = input.upstreams?.[upstream.command_id]
      const served = runs.find(run => run.id === runID)?.worktree?.ports.find(port => port.base === upstream.port)
      return served ? { command_id: upstream.command_id, shared: false, run_id: runID, port: served.port } : { command_id: upstream.command_id, shared: true, port: upstream.port }
    })
    const run: Run = { id: demoID('run-worktree'), label: `${command.name} · ${tree.branch}`, command: command.command, cwd: tree.path, project_id: command.project_id, command_definition_id: command.id, kind: command.kind, source: 'User', status: 'running', readiness: 'ready', started_at: new Date().toISOString(), expected_ports: ports.map(port => ({ port: port.port })), worktree: { path: tree.path, branch: tree.branch, ports, upstreams } }
    runs.push(run)
    history.unshift(run)
    this.emit()
    return structuredClone(run)
  }
  async stopRun(id: string) { const run = runs.find(r => r.id === id); if (run) run.status = 'stopped'; commands.filter(c => c.active_run_id === id).forEach(c => { c.status = 'stopped'; c.active_run_id = undefined }); this.emit() }
  async restartRun(id: string) { const run = runs.find(r => r.id === id); if (run) { run.status = 'running'; run.started_at = new Date().toISOString() } this.emit() }
  async commandAction(id: string, action: 'start' | 'stop' | 'restart', _parameters?: Record<string, string>) {
		const item = commands.find(command => command.id === id)
		if (!item) return
		const external = item.lifecycle_mode === 'external'
		item.status = action === 'stop' ? 'stopped' : external ? 'external' : 'running'
		item.can_stop = action !== 'stop'
		item.active_run_id = action === 'stop' || external ? undefined : item.active_run_id ?? `demo-${id}`
		applyDockerState(item, action !== 'stop')
		if (external) {
			item.observed_state = action === 'stop' ? 'stopped' : 'unknown'
			item.state_confidence = 'action'
			item.state_detail = action === 'stop' ? 'The external stop action completed.' : 'The start action succeeded; external process health is not verified.'
		}
		stacks.forEach(stack => {
			const member = stack.members?.find(candidate => candidate.command_id === id)
			if (!member) return
			member.status = item.status
			member.active_run_id = item.active_run_id
			member.can_stop = item.can_stop
			member.observed_state = item.observed_state
			member.state_confidence = item.state_confidence
			member.state_detail = item.state_detail
			stack.running_count = stack.members?.filter(candidate => candidate.can_stop ?? runningStatus(candidate.status)).length ?? 0
			stack.status = stack.running_count === 0 ? 'stopped' : stack.running_count === (stack.total_count ?? stack.members?.length ?? 0) ? 'running' : 'partial'
		})
		this.emit()
	}
  private passedGates = new Set<string>()
  async stackAction(id: string, action: 'start' | 'stop' | 'restart', commandIDs?: string[], _parameters?: Record<string, Record<string, string>>, startPrerequisites?: boolean, environment?: string, skipChecks?: boolean) {
		const stack = stacks.find(s => s.id === id); if (!stack) return
		if (environment) {
			stack.environment = environment
			stack.resolved_environment = environment
			stack.members?.forEach(member => { member.environment = undefined })
		}
		const memberReady = (member: NonNullable<Stack['members']>[number]) => member.lifecycle_mode === 'external'
			? member.observed_state === 'running' || member.observed_state === 'checking' || (member.observed_state === 'unknown' && !!member.can_stop)
			: !!(member.can_stop ?? runningStatus(member.status))
		if ((action === 'start' || action === 'restart') && !startPrerequisites) {
			const needed = (stack.depends_on_stacks ?? []).flatMap(edge => {
				const prereq = stacks.find(item => item.id === edge.stack_id)
				if (!prereq) return []
				const members = prereq.members ?? []
				if (members.length > 0 && members.every(memberReady)) return []
				return [{ id: prereq.id, name: prereq.name, up_count: prereq.running_count ?? 0, total_count: prereq.total_count ?? members.length, wait_timeout_ms: edge.wait_timeout_ms ?? 90000 }]
			})
			if (needed.length) {
				const error = new Error('prerequisite stacks are not ready') as Error & { status: number; needed_stacks: typeof needed }
				error.status = 409
				error.needed_stacks = needed
				throw error
			}
		}
		// Demoda her before_start kontrolü ilk denemede geçmez, sonrakinde geçer.
		if (action !== 'stop' && !skipChecks) {
			const failed = checks.filter(check => check.owner_id === id && check.trigger === 'before_start' && !this.passedGates.has(check.id))
			if (failed.length) {
				failed.forEach(check => this.passedGates.add(check.id))
				throw Object.assign(new Error('başlamadan önceki kontrol geçmedi'), { status: 409, failed_checks: failed.map(check => ({ check_id: check.id, name: check.name, description: check.description, stack_name: stack.name, reason: 'expected status 200; received 503' })) })
			}
		}
		if ((action === 'start' || action === 'restart') && startPrerequisites) {
			for (const edge of stack.depends_on_stacks ?? []) {
				await this.stackAction(edge.stack_id, 'start', undefined, undefined, true)
			}
		}
		const selected = action === 'start' && commandIDs ? new Set(commandIDs) : undefined
		stack.members?.forEach(member => {
			if (selected && !selected.has(member.command_id)) return
			// stop_policy keep: stack durdurulurken bu container'lar çalışmaya devam eder.
			if (action === 'stop' && commands.find(item => item.id === member.command_id)?.docker?.stop_policy === 'keep') return
			member.status = action === 'stop' ? 'stopped' : 'running'
			member.can_stop = action !== 'stop'
			if (member.lifecycle_mode === 'external') {
				member.observed_state = action === 'stop' ? 'stopped' : member.observed_state === 'running' ? 'running' : 'unknown'
				member.can_stop = action !== 'stop'
				if (action === 'stop') member.status = 'stopped'
			}
			const command = commands.find(item => item.id === member.command_id)
			if (command) { command.status = member.status; command.can_stop = member.can_stop; if (command.lifecycle_mode === 'external') command.observed_state = member.observed_state; applyDockerState(command, action !== 'stop') }
		})
		stack.running_count = stack.members?.filter(member => runningStatus(member.status)).length ?? 0
		stack.status = stack.running_count === 0 ? 'stopped' : stack.running_count === (stack.total_count ?? stack.members?.length ?? 0) ? 'running' : 'partial'
		this.emit()
	}
  async promoteRun(id: string, input: PromoteRunInput) {
    const run = runs.find(item => item.id === id) ?? history.find(item => item.id === id)
    if (!run) throw new Error('Run not found')
    const reused = commands.find(item => item.fingerprint === `run:${id}`)
    if (reused) return { action: 'reused', command: structuredClone(reused) }
    const command: SavedCommand = { id: `cmd-promoted-${id}`, name: input.name, command: run.command, cwd: run.cwd, kind: input.kind ?? (run.kind === 'service' ? 'service' : 'task'), project_id: input.project_id, collection_id: input.collection_id, tags: input.tags ?? [], favorite: input.favorite ?? false, expected_ports: input.expected_ports ?? [], status: 'stopped', created_by: 'User', created_from_run_id: id, fingerprint: `run:${id}` }
    commands.push(command); this.emit(); return { action: 'created', command: structuredClone(command) }
  }
  async updateCommand(id: string, input: Partial<SavedCommand>) { const item = commands.find(value => value.id === id); if (!item) throw new Error('Command not found'); Object.assign(item, input); this.emit(); return structuredClone(item) }
	async getDockerStatus(): Promise<DockerStatus> { return { reachable: true, checked: true, socket: '/demo/docker.sock' } }
	async inspectCompose(_input: ComposeInspectInput): Promise<ComposeProject> { return structuredClone(demoComposeProject) }
	async createCommand(input: CommandInput) {
		const item: SavedCommand = { ...structuredClone(input), id: demoID('cmd'), tags: input.tags ?? [], status: 'stopped', created_by: 'User', favorite: false }
		if (input.driver === 'docker') {
			const spec = structuredClone(input.docker ?? {})
			for (const service of spec.compose_services ?? []) {
				if (!demoComposeProject.services.some(known => known.name === service)) throw new Error(`service "${service}" is not defined in compose project ${demoComposeProject.name}`)
			}
			if (spec.compose_services?.length) spec.compose_project = demoComposeProject.name
			spec.stop_policy = spec.stop_policy ?? 'stop'
			item.docker = spec
			item.lifecycle_mode = 'managed'
			item.command = `docker: ${[...(spec.compose_services ?? []), ...(spec.containers ?? [])].join(', ')}`
			item.observed_state = 'stopped'
			item.state_confidence = 'high'
			item.docker_reachable = true
		}
		commands.push(item); this.emit(); return structuredClone(item)
	}
	async recreateCommand(id: string) {
		const item = commands.find(value => value.id === id)
		if (!item) throw new Error('Command not found')
		if (item.driver !== 'docker' || !item.docker?.compose_services?.length) throw new Error('recreate applies only to docker launchers that use compose_services')
		item.status = 'running'; item.can_stop = true; item.active_run_id = item.active_run_id ?? `demo-${id}`
		applyDockerState(item, true); this.emit()
	}
	async convertDocker(id: string, dryRun: boolean): Promise<ConvertDockerResult> {
		const item = commands.find(value => value.id === id)
		if (!item) throw new Error('Command not found')
		const services = item.driver === 'docker' ? undefined : /^docker compose up -d (.+)$/.exec(item.command)?.[1]?.split(' ')
		if (!services) {
			const error = new Error(item.driver === 'docker' ? 'launcher already uses the docker driver' : "this launcher's commands are not a recognizable docker compose up or docker start") as Error & { status: number }
			error.status = 422
			throw error
		}
		const converted: SavedCommand = { ...structuredClone(item), driver: 'docker', lifecycle_mode: 'managed', stop_command: '', restart_command: '', command: `docker: ${services.join(', ')}`, docker: { compose_project: demoComposeProject.name, compose_services: services, stop_policy: 'stop' } }
		const changes = stacks.flatMap(stack => (stack.members ?? []).filter(member => member.command_id === id && member.wait_for === 'exit').map(member => ({ stack_id: stack.id, stack_name: stack.name, command_id: member.command_id, wait_for_from: 'exit', wait_for_to: 'ready' })))
		if (!dryRun) {
			Object.assign(item, converted)
			item.state_detail = undefined
			item.port_verifications = undefined
			item.docker_reachable = true
			applyDockerState(item, item.can_stop ?? false)
			item.status = item.can_stop ? 'running' : 'stopped'
			stacks.forEach(stack => stack.members?.forEach(member => { if (member.command_id === id) { member.lifecycle_mode = 'managed'; member.status = item.status; member.state_detail = undefined; member.port_verifications = undefined; if (member.wait_for === 'exit') member.wait_for = 'ready' } }))
			this.emit()
		}
		return structuredClone({ command: dryRun ? converted : item, stack_changes: changes })
	}
  async updateStack(id: string, input: Partial<Stack>) {
		const item = stacks.find(value => value.id === id)
		if (!item) throw new Error('Stack not found')
		const members = input.members?.map(member => ({ ...(item.members?.find(current => current.command_id === member.command_id) ?? {}), ...member }))
		Object.assign(item, input, members ? { members } : {})
		if (input.environment && !input.members) {
			item.members?.forEach(member => { member.environment = undefined })
			item.resolved_environment = input.environment
		} else {
			const pins = new Set((item.members ?? []).map(member => member.environment || item.environment || 'local'))
			item.resolved_environment = pins.size > 1 ? 'custom' : (item.environment || 'local')
		}
		this.emit()
		return structuredClone(item)
	}
  async createStack(input: StackInput) { const item: Stack = { ...input, id: `stack-${Date.now()}`, status: 'stopped', running_count: 0, total_count: input.members.length, environment: input.environment || 'local', resolved_environment: input.environment || 'local' }; stacks.push(item); this.emit(); return structuredClone(item) }
	async deleteCommand(id: string) {
		const item = commands.find(value => value.id === id)
		if (!item) throw new Error('Launcher not found')
		if (item.can_stop || runningStatus(item.status)) throw new Error('Stop the launcher before deleting it')
		const owner = stacks.find(stack => (stack.members ?? []).some(member => member.command_id === id))
		if (owner) throw new Error(`Launcher is used by stack "${owner.name}"`)
		commands.splice(commands.indexOf(item), 1); this.emit()
	}
	async deleteStack(id: string) {
		const item = stacks.find(value => value.id === id)
		if (!item) throw new Error('Stack not found')
		if (item.status === 'running' || item.status === 'partial' || (item.running_count ?? 0) > 0) throw new Error('Stop all stack members before deleting it')
		stacks.splice(stacks.indexOf(item), 1); this.emit()
	}
  async createProject(input: ProjectInput) { const item: Project = { ...input, id: `project-${Date.now()}` }; projects.push(item); this.emit(); return structuredClone(item) }
  async createCollection(input: CollectionInput) { const item: Collection = { ...input, id: `collection-${Date.now()}` }; collections.push(item); this.emit(); return structuredClone(item) }
  async updateCollection(id: string, input: CollectionInput) { const item = collections.find(value => value.id === id); if (!item) throw new Error('Collection not found'); Object.assign(item, input); this.emit(); return structuredClone(item) }
  async deleteCollection(id: string) { const index = collections.findIndex(value => value.id === id); if (index >= 0) collections.splice(index, 1); commands.filter(value => value.collection_id === id).forEach(value => value.collection_id = undefined); this.emit() }
  async getEnvironments() { return structuredClone(environmentLibrary) }
  async updateEnvironments(library: EnvironmentLibrary) {
		if (!library.names?.length) throw new Error('at least one environment name is required')
		environmentLibrary = structuredClone({ names: library.names, keys: library.keys ?? [], secret_keys: library.secret_keys ?? [], values: library.values ?? {} })
		this.emit()
		return structuredClone(environmentLibrary)
	}
  async exportPostmanEnvironment(column: string, revealSecrets: boolean) { return postmanEnvironmentDocument(environmentLibrary, column, revealSecrets) }
  async importPostmanEnvironment(document: unknown) {
		const { library, warnings } = importPostmanEnvironmentDocument(environmentLibrary, document)
		environmentLibrary = structuredClone(library)
		this.emit()
		return { ...structuredClone(environmentLibrary), warnings }
	}
  async createHTTPCollection(input: HTTPCollectionInput) {
		const item: HTTPCollection = { ...structuredClone(input), id: demoID('http-col'), requests: [] }
		httpCollections.push(item)
		this.emit()
		return structuredClone(item)
	}
  async updateHTTPCollection(id: string, input: Partial<HTTPCollectionInput>) {
		const item = httpCollections.find(value => value.id === id)
		if (!item) throw new Error('HTTP collection not found')
		Object.assign(item, structuredClone(input))
		this.emit()
		return structuredClone(item)
	}
  async deleteHTTPCollection(id: string) {
		const index = httpCollections.findIndex(value => value.id === id)
		if (index < 0) throw new Error('HTTP collection not found')
		httpCollections[index].requests?.forEach(value => httpHistory.delete(value.id))
		httpCollections.splice(index, 1)
		this.emit()
	}
  async createHTTPFolder(input: HTTPFolderInput) {
		const item: HTTPFolder = { ...structuredClone(input), id: `http-folder-${Date.now()}` }
		httpFolders.push(item)
		this.emit()
		return structuredClone(item)
	}
  async updateHTTPFolder(id: string, input: Partial<HTTPFolderInput>) {
		const item = httpFolders.find(value => value.id === id)
		if (!item) throw new Error('HTTP folder not found')
		Object.assign(item, structuredClone(input))
		this.emit()
		return structuredClone(item)
	}
  async deleteHTTPFolder(id: string) {
		const index = httpFolders.findIndex(value => value.id === id)
		if (index < 0) throw new Error('HTTP folder not found')
		const [removed] = httpFolders.splice(index, 1)
		httpFolders.forEach(item => { if (item.parent_id === id) item.parent_id = removed.parent_id ?? '' })
		httpCollections.forEach(item => { if (item.folder_id === id) item.folder_id = '' })
		this.emit()
	}
  async createHTTPRequest(input: HTTPRequestInput) {
		const collection = httpCollections.find(value => value.id === input.collection_id)
		if (!collection) throw new Error('HTTP collection not found')
		const item: HTTPRequest = { ...structuredClone(input), id: demoID('http-req') }
		collection.requests = [...(collection.requests ?? []), item]
		this.emit()
		return structuredClone(item)
	}
  async updateHTTPRequest(id: string, input: Partial<HTTPRequestInput>) {
		for (const collection of httpCollections) {
			const item = collection.requests?.find(value => value.id === id)
			if (!item) continue
			Object.assign(item, structuredClone(input))
			this.emit()
			return structuredClone(item)
		}
		throw new Error('HTTP request not found')
	}
  async deleteHTTPRequest(id: string) {
		for (const collection of httpCollections) {
			const index = collection.requests?.findIndex(value => value.id === id) ?? -1
			if (index < 0) continue
			collection.requests?.splice(index, 1)
			httpHistory.delete(id)
			this.emit()
			return
		}
		throw new Error('HTTP request not found')
	}
  async sendHTTPRequest(id: string, overlay?: Partial<Pick<HTTPRequestInput, 'method' | 'url' | 'headers' | 'body' | 'pre_script' | 'post_script' | 'timeout_ms' | 'package_env'>>) {
		for (const collection of httpCollections) {
			const item = collection.requests?.find(value => value.id === id)
			if (!item) continue
			const stack = stacks.find(value => value.id === collection.stack_id)
			const { name, vars } = httpCollectionVars(environmentLibrary, collection, stack)
			// package_env: kurulu paket örneklerinin çıktıları yalnız bu gönderim için çözülür (sunucudaki gibi geçici; kayda yazılmaz).
			Object.assign(vars, await this.market.packageVars([...new Set([...(item.package_env ?? []), ...(overlay?.package_env ?? [])])]))
			const url = interpolateTemplate(overlay?.url ?? item.url, vars)
			// Her gönderim farklı bir gövde döner ki geçmiş karşılaştırması anlamlı bir fark göstersin.
			const sequence = (httpSendCounts.get(id) ?? 0) + 1
			httpSendCounts.set(id, sequence)
			item.last_result = { status: 200, url, method: overlay?.method ?? item.method ?? 'GET', headers: { 'Content-Type': 'application/json' }, body: `{"status":"ok","sequence":${sequence}}`, environment: name, duration_ms: 12 + sequence, sent_at: new Date().toISOString() }
			const entry: HTTPHistoryEntry = { id: demoID('http-hist'), request_id: id, created_at: item.last_result.sent_at ?? new Date().toISOString(), environment: name, method: item.last_result.method, url, status: 200, duration_ms: item.last_result.duration_ms, headers: structuredClone(item.last_result.headers), body: item.last_result.body }
			httpHistory.set(id, [...(httpHistory.get(id) ?? []), entry].slice(-httpHistoryLimit))
			this.emit()
			return structuredClone(item)
		}
		throw new Error('HTTP request not found')
	}
  async compareHTTPRequest(id: string, environments: string[], confirmUnsafe = false): Promise<HTTPCompareResult> {
		const names = environmentLibrary.names
		const picked = environments.map(value => value.trim().toLowerCase())
		if (picked.length !== 2 || new Set(picked).size !== 2 || picked.some(name => !names.includes(name))) throw new Error('exactly two different environments from the library are required')
		for (const collection of httpCollections) {
			const item = collection.requests?.find(value => value.id === id)
			if (!item) continue
			const method = item.method ?? 'GET'
			if (!['GET', 'HEAD', 'OPTIONS'].includes(method) && !confirmUnsafe) throw new Error(`${method} changes state; set confirm_unsafe=true to send it to both environments`)
			const stack = stacks.find(value => value.id === collection.stack_id)
			// Her taraf kendi adlı profilinden çözülür; demo iki ortam için bilerek farklı gövde üretir.
			const side = (env: string, index: number) => {
				const { vars } = httpCollectionVars(environmentLibrary, { ...collection, environment: env }, stack ? { ...stack, environment: env } : undefined)
				const url = interpolateTemplate(item.url, vars)
				const body = JSON.stringify(env === 'local'
					? { status: 'ok', request_id: `req-${env}-0001`, generated_at: '2026-12-08T10:00:00Z', hotels: [{ id: 7, final_rate: 1250.5, currency: 'TRY' }], debug: true }
					: { status: 'ok', request_id: `req-${env}-9f3a`, generated_at: '2026-12-08T10:00:04Z', hotels: [{ id: 7, final_rate: 1310, currency: 'TRY' }], cache: 'warm' })
				let host = ''
				try { host = new URL(url).host } catch { host = '' }
				return { environment: env, host, url, status: 200, duration_ms: index === 0 ? 12 : 48, headers: { 'Content-Type': 'application/json' }, body }
			}
			const left = side(picked[0], 0)
			const right = side(picked[1], 1)
			const diff = diffJSONBodies(left.body, right.body)
			return structuredClone({ request_id: id, method, left, right, ...('error' in diff ? { diff_note: diff.error } : { diff }) })
		}
		throw new Error('HTTP request not found')
	}
	async listHTTPHistory(requestID: string): Promise<HTTPHistoryEntry[]> {
		if (!findHTTPRequest(requestID)) throw demoError('not found', 404)
		return [...(httpHistory.get(requestID) ?? [])].reverse().map(({ headers: _headers, body: _body, ...summary }) => structuredClone(summary))
	}
	async getHTTPHistoryEntry(requestID: string, entryID: string): Promise<HTTPHistoryEntry> {
		if (!findHTTPRequest(requestID)) throw demoError('not found', 404)
		const entry = httpHistory.get(requestID)?.find(item => item.id === entryID)
		if (!entry) throw demoError('not found', 404)
		return structuredClone(entry)
	}
	async compareHTTPHistory(requestID: string, leftID: string, rightID: string): Promise<HTTPCompareResult> {
		const left = await this.getHTTPHistoryEntry(requestID, leftID)
		const right = await this.getHTTPHistoryEntry(requestID, rightID)
		const diff = diffJSONBodies(left.body ?? '', right.body ?? '')
		return structuredClone({ request_id: requestID, method: left.method ?? 'GET', left: historySide(left), right: historySide(right), ...('error' in diff ? { diff_note: diff.error } : { diff }) })
	}
  async listAgents(includeEnded: boolean, projectID?: string): Promise<AgentSession[]> {
    const project = projectID ? projects.find(item => item.id === projectID) : undefined
    const inProject = (agent: Omit<AgentSession, 'effective_state'>) => !projectID || !!project && (agent.repos ?? []).some(repo => repo.repo_root === project.root_path || repo.repo_root.startsWith(`${project.root_path}/`))
    return structuredClone([...demoAgentSessions, ...this.chats.sessions].filter(agent => !this.untrackedAgents.has(agent.id) && (includeEnded || agent.state !== 'ended') && inProject(agent)).map(agent => ({ ...agent, app: agent.web_run ? undefined : 'vscode' as const, work_item: this.workLinks.get(agent.id), effective_state: effectiveAgentState(agent, new Date()) })))
  }
  async agentEvents(id: string, cursor?: string, limit = 50) {
    const all = demoAgentEvents[id]
    if (!all) throw demoError('not found', 404)
    const start = cursor ? all.findIndex(event => event.id === cursor) + 1 : 0
    const page = all.slice(start, start + limit)
    return structuredClone({ events: page, next_cursor: start + limit < all.length ? page[page.length - 1].id : '' })
  }
  async claudeCodeIntegration(): Promise<ClaudeCodeIntegration> {
    return {
      plugin: { cli_found: true, cli_version: '2.1.227 (Claude Code)', installed: this.claudePluginInstalled, installed_version: this.claudePluginInstalled ? '0.2.0' : undefined, enabled: this.claudePluginInstalled ? (this.claudePluginEnabled ? 'true' : 'missing') : 'missing', outdated: false, old_hooks: this.claudeOldHooks },
      repair: { enabled: this.claudeRepair, recent: this.claudeRepair && this.claudePluginInstalled ? [{ at: iso(12), ok: true, message: 'Eklenti yeniden etkinleştirildi' }] : [] },
      auto_track: this.autoTrack,
      stats: { received: 148, dropped: 0, ignored: 31, tracked: demoAgentSessions.filter(agent => !this.untrackedAgents.has(agent.id)).length, last_event_at: iso(1) },
      settings_path: '~/.claude/settings.json', hook_url: demoHookURL, plugin_dir: '~/.agentshell/claude-plugin',
      cli: this.claudeCLIPath ? { path: this.claudeCLIPath, source: 'setting', version: '2.1.340 (Claude Code)' } : { path: '/Users/dev/.vscode/extensions/anthropic.claude-code-2.1.340-darwin-arm64/resources/native-binary/claude', source: 'vscode', version: '2.1.340 (Claude Code)' },
    }
  }
  private pluginActions(install: boolean): string[] {
    return install
      ? ['Eklenti klasörü yazılır: ~/.agentshell/claude-plugin', 'claude plugin marketplace add ~/.agentshell/claude-plugin', 'claude plugin install agentshell@agentshell-local --scope user']
      : ['claude plugin uninstall agentshell@agentshell-local --scope user', 'claude plugin marketplace remove agentshell-local']
  }
  // Demo yalnız bellekteki durumu değiştirir; hiçbir komut çalışmaz, hiçbir dosyaya yazılmaz.
  async installClaudeCodePlugin(confirm: boolean, repair?: boolean): Promise<ClaudeCodeActions> {
    if (confirm) { this.claudePluginInstalled = true; if (repair !== undefined) this.claudeRepair = repair }
    return confirm ? { ok: true, actions: this.pluginActions(true) } : { confirm_required: true, actions: this.pluginActions(true) }
  }
  async uninstallClaudeCodePlugin(confirm: boolean): Promise<ClaudeCodeActions> {
    if (confirm) { this.claudePluginInstalled = false; this.claudeRepair = false } // kaldırma onarımı da kapatır
    return confirm ? { ok: true, actions: this.pluginActions(false) } : { confirm_required: true, actions: this.pluginActions(false) }
  }
  async enableClaudeCodePlugin(confirm: boolean): Promise<ClaudeCodeActions> {
    const actions = ['claude plugin enable agentshell@agentshell-local --scope user']
    if (confirm) this.claudePluginEnabled = true
    return confirm ? { ok: true, actions } : { confirm_required: true, actions }
  }
  private autoTrack = false
  async setAgentAutoTrack(enabled: boolean) { this.autoTrack = enabled; return { enabled } }
  async setClaudeCodeRepair(enabled: boolean): Promise<ClaudeRepairState> {
    this.claudeRepair = enabled
    return (await this.claudeCodeIntegration()).repair
  }
  async removeOldClaudeCodeHooks(dryRun: boolean, _expectedSHA256?: string): Promise<ClaudeCodeChange> {
    const before = demoSettingsAfter(true)
    const after = demoSettingsAfter(false)
    if (dryRun) return { before, after, after_sha256: 'demo' }
    this.claudeOldHooks = false
    return { backup: '~/.claude/settings.json.agentshell-backup-demo' }
  }
  private recordOf(key: string): DemoRecordState {
    let state = this.records.get(key)
    if (!state) { state = { record: emptyRecord(), refs: [], updates: [] }; this.records.set(key, state) }
    return state
  }
  private workItems(): DemoWorkItem[] {
    return [...demoWorkItems, ...this.stubItems].map(item => {
      const patch = this.itemPatches.get(item.key)
      const record = this.records.get(item.key)?.record
      const blockedBy = record?.blocked_by ?? ''
      const merged = patch ? { ...item, agentshellPhase: patch.phase ?? item.agentshellPhase, title: patch.title ?? item.title, blocked: patch.blocked ?? item.blocked, blocked_reason: patch.blocked ? (patch.blocked_reason ?? item.blocked_reason) : patch.blocked === false ? undefined : item.blocked_reason } : item
      // Elle yazılan tarihler türetilenin yerine geçer (gün sayısına çevrilir) ve "elle yazıldı" diye işaretlenir.
      const dates = this.explicitDates.get(item.key) ?? {}
      const daysSince = (value: string) => (Date.now() - new Date(`${value}T12:00:00`).getTime()) / 86_400_000
      const withDates = { ...merged, ...(dates.started_at ? { startedDaysAgo: daysSince(dates.started_at) } : {}), ...(dates.live_at ? { liveDaysAgo: daysSince(dates.live_at) } : {}), ...(dates.done_at ? { doneDaysAgo: daysSince(dates.done_at) } : {}), explicit: { started: !!dates.started_at, live: !!dates.live_at, done: !!dates.done_at } }
      return { ...withDates, statusNote: record?.status_note || undefined, blockedBy: blockedBy || undefined, blocked: merged.blocked || blockedBy !== '' }
    })
  }
  private stepsByKey(): Record<string, WorkStep[]> { return Object.fromEntries([...this.records].map(([key, state]) => [key, state.steps ?? []])) }
  // Elle yazılan tarihler (anahtar -> alan -> 2026-12-03); workItems() bunları gün sayısına çevirip türetilen tarihin yerine koyar.
  private explicitDates = new Map<string, Record<string, string>>()
  private phaseMap: Record<string, string> = demoDefaultPhaseMap()
  private statusMapped = (status: string) => Object.keys(this.phaseMap).some(name => name.trim().toLowerCase() === status.trim().toLowerCase())
  private workSessions() { return [...demoAgentSessions.filter(agent => !this.untrackedAgents.has(agent.id)), ...this.chats.sessions, ...demoWorkSessions] }
  private sprintOverrides: Record<string, SprintOverride> = {}
  async workSprints(): Promise<WorkSprint[]> { return sprintsAround(new Date(), this.sprintOverrides, 6, 3) }
  async dayWork(_id: string, from: string, to: string): Promise<DayWork> { return demoDayWork(from, to) }
  async workDay(date: string): Promise<WorkDay> {
    const day = demoDay(date, this.workSessions(), new Date())
    const mine = this.reminders.filter(item => item.status !== 'done').map((item): DayAlarm => ({ id: `benim-${item.id}`, reminder_id: item.id, name: 'Sen', open: true, title: item.text, text: item.text, times: dateKey(new Date(item.at)) === date ? [item.at] : [], ...(item.status === 'waiting' ? { next: item.at } : {}) }))
    return { ...day, alarms: [...mine, ...day.alarms].sort((a, b) => (a.next ?? '').localeCompare(b.next ?? '')) }
  }
  private reminders: MyReminder[] = []
  private reviews = demoReviews()
  async seeReview(url: string) { this.reviews = this.reviews.filter(item => item.url !== url); this.listeners.forEach(listener => listener('lounge')) }
  private setReminder(id: number, patch: Partial<MyReminder>) { this.reminders = this.reminders.map(item => item.id === id ? { ...item, ...patch } : item); this.listeners.forEach(listener => listener('lounge')) }
  async addReminder(text: string, at: Date) { const id = this.reminders.length + 1; this.reminders.push({ id, text, at: at.toISOString(), status: 'waiting' }); this.setReminder(id, {}) }
  async closeReminder(id: number) { this.setReminder(id, { status: 'done' }) }
  async snoozeReminder(id: number, at: Date) { this.setReminder(id, { status: 'waiting', at: at.toISOString() }) }
  async listWorkItems(projectID?: string, sprintRef?: string): Promise<WorkBoard> {
    const now = new Date()
    const sprint = sprintRef && sprintRef !== 'all' ? sprintsAround(now, this.sprintOverrides, 12, 3).find(entry => (sprintRef === 'current' ? entry.current : entry.id === sprintRef)) : undefined
    const board = { ...demoBoard(this.workItems(), this.workSessions(), this.workLinks, now, this.statusMapped, sprint, this.stepsByKey()), sprints: sprintsAround(now, this.sprintOverrides, 3, 0) }
    if (!projectID) return structuredClone(board)
    // Çalışma alanı süzgeci: yalnız kökü proje içinde olan bir konuşması bulunan kartlar ve maddesiz konuşmalar kalır.
    const project = projects.find(item => item.id === projectID)
    if (!project) throw demoError('not found', 404)
    const inProject = (id: string) => (this.workSessions().find(agent => agent.id === id)?.repos ?? []).some(repo => repo.repo_root === project.root_path || repo.repo_root.startsWith(`${project.root_path}/`))
    const groups = board.groups.map(group => ({ ...group, items: group.items.filter(card => this.workSessions().some(agent => this.workLinks.get(agent.id) === card.key && inProject(agent.id))) }))
    return structuredClone({ ...board, groups, unlinked: board.unlinked.filter(agent => inProject(agent.id)), waiting_count: groups.flatMap(group => group.items).filter(card => card.waiting_reason).length })
  }
  async getWorkItem(key: string): Promise<WorkItemDetail> {
    // Panoda olmayan üst madde: yalnız çocuk anahtarlarını bilir (madde sayfası kardeşleri buradan çıkarır).
    if (key === 'HOT-39700') {
      const detail = await this.getWorkItem('HOT-39734')
      return { ...detail, item: { ...detail.item, key, title: 'NEXO uluslararası bildirimler', parent_key: undefined }, children: ['HOT-39734', 'HOT-39735', 'HOT-39736'], conversations: [], refs: [], updates: [] }
    }
    const item = this.workItems().find(entry => entry.key === key)
    if (!item) throw demoError('not found', 404)
    const sessions = this.workSessions()
    const detail = structuredClone(demoDetail(item, sessions, this.workLinks, demoBoard(this.workItems(), sessions, this.workLinks, new Date(), this.statusMapped), new Date(), this.recordOf(key), this.statusMapped))
    return { ...detail, pages: (await this.loungePages()).filter(page => page.work_item === key) }
  }
  async workItemTimeline(key: string, options: { cursor?: string; session?: string; limit?: number } = {}): Promise<TimelinePage> {
    const item = this.workItems().find(entry => entry.key === key)
    if (!item) throw demoError('not found', 404)
    const first = this.workSessions().find(agent => this.workLinks.get(agent.id) === key)
    const base = key === 'HOT-38017' ? demoTimeline38017(new Date(now)) : demoItemTimeline(item, first?.id ?? 'demo', new Date(now))
    const entries = [...base, ...demoUpdateEntries(this.recordOf(key).updates, this.workSessions())].sort((a, b) => b.at.localeCompare(a.at) || b.id.localeCompare(a.id))
    return structuredClone(pageTimeline(entries, options))
  }
  async updateWorkItem(key: string, patch: WorkItemPatch): Promise<WorkItemDetail> {
    const item = this.workItems().find(entry => entry.key === key)
    if (!item) throw demoError('not found', 404)
    if (patch.title !== undefined && !patch.title.trim()) throw demoError('başlık boş olamaz', 400)
    const state = this.recordOf(key)
    const title = { value: item.title }
    const agentPhase = { value: item.agentshellPhase ?? '' }
    const explicitDates = { value: { ...(this.explicitDates.get(key) ?? {}) } }
    const update = applyDemoPatch(state, patch, title, new Date().toISOString(), key, agentPhase, explicitDates)
    this.explicitDates.set(key, explicitDates.value)
    const blockedPatch = this.itemPatches.get(key) ?? {}
    // Kim blokluyor doluysa madde bloklu olur; açık blocked=false hepsini temizler (sunucudaki kural).
    if (patch.blocked === false) { state.record.blocked_by = ''; this.itemPatches.set(key, { ...blockedPatch, blocked: false }) }
    else if (patch.blocked_by !== undefined && state.record.blocked_by) this.itemPatches.set(key, { ...blockedPatch, blocked: true, blocked_reason: patch.blocked_reason ?? blockedPatch.blocked_reason })
    else if (patch.blocked_reason !== undefined) this.itemPatches.set(key, { ...blockedPatch, blocked_reason: patch.blocked_reason })
    if (title.value !== item.title) this.itemPatches.set(key, { ...(this.itemPatches.get(key) ?? {}), title: title.value })
    if (agentPhase.value !== (item.agentshellPhase ?? '')) this.itemPatches.set(key, { ...(this.itemPatches.get(key) ?? {}), phase: agentPhase.value as WorkPhase | '' })
    if (update) state.updates.unshift({ ...update, id: ++this.nextUpdateID, key })
    this.emit()
    return this.getWorkItem(key)
  }
  async createWorkItem(key: string, title: string): Promise<WorkItemDetail> {
    const clean = key.trim()
    if (!/^[A-Z][A-Z0-9]+-\d+$/.test(clean)) throw demoError('madde anahtarı HOT-123 biçiminde olmalı', 400)
    if (!title.trim()) throw demoError('başlık boş olamaz', 400)
    if (this.workItems().some(entry => entry.key === clean)) throw demoError('madde zaten var', 409)
    this.stubItems.push({ key: clean, title: title.trim(), status: '', phase: 'unknown' })
    this.recordOf(clean).updates.unshift({ id: ++this.nextUpdateID, key: clean, at: new Date().toISOString(), source: 'user', summary: 'Başlık güncellendi', changes: [{ field: 'title', before: '', after: title.trim() }] })
    this.emit()
    return this.getWorkItem(clean)
  }
  async setAgentWorkItem(id: string, key: string): Promise<WorkAgent> {
    const session = demoAgentSessions.find(agent => agent.id === id)
    if (!session) throw demoError('not found', 404)
    if (this.untrackedAgents.has(id)) throw demoError('konuşma takipte değil', 409)
    const clean = key.trim()
    if (clean && !/^[A-Z][A-Z0-9]+-\d+$/.test(clean)) throw demoError('madde anahtarı HOT-123 biçiminde olmalı', 400)
    if (!clean) this.workLinks.delete(id)
    else {
      this.workLinks.set(id, clean)
      if (!this.workItems().some(entry => entry.key === clean)) this.stubItems.push({ key: clean, title: '', status: 'To Do', phase: 'todo' })
    }
    this.emit()
    return structuredClone({ ...session, work_item: clean || undefined, tracked: true, effective_state: effectiveAgentState(session, new Date()), short_id: id.slice(0, 8) })
  }
  async untrackAgent(id: string): Promise<AgentSession> {
    const session = [...demoAgentSessions, ...this.chats.sessions].find(agent => agent.id === id) ?? (id === 'closed-1' ? { ...demoAgentSessions[0], id } : undefined)
    if (!session) throw demoError('not found', 404)
    this.untrackedAgents.add(id)
    this.emit()
    return structuredClone({ ...session, tracked: false, effective_state: effectiveAgentState(session, new Date()) })
  }
  async trackAgent(id: string): Promise<AgentSession> {
    const session = [...demoAgentSessions, ...this.chats.sessions].find(agent => agent.id === id)
    if (!session) throw demoError('not found', 404)
    this.untrackedAgents.delete(id)
    this.emit()
    return structuredClone({ ...session, work_item: this.workLinks.get(id), tracked: true, effective_state: effectiveAgentState(session, new Date()) })
  }
  agentMessages(id: string, before?: string, limit?: number) { return this.chats.messages(id, before, limit) }
  async agentLastMessage(id: string) { return this.chats.lastMessage(id) }
  async chatFolders() { return this.chats.folders(await this.listAgents(true)) }
  async startChat(input: ChatStartInput) {
    const started = await this.chats.start(input)
    if (input.work_item) this.workLinks.set(started.id, input.work_item)
    return started
  }
  chatState(id: string) { return this.chats.state(id) }
  async uploadFile(file: File) { return `/demo/files/${(++this.fileCount).toString(16).padStart(8, '0')}/${file.name.toLowerCase().replace(/[^a-z0-9.]+/g, '-')}` }
  private fileCount = 0
  sendChat(id: string, text: string) { return this.chats.send(id, text) }
  interruptChat(id: string) { return this.chats.interrupt(id) }
  setChatMode(id: string, mode: ChatMode) { return this.chats.setMode(id, mode) }
  async chatCapabilities(): Promise<ChatCapabilities> { return { open_folder: true, code: true } }
  async openAgentFolder(id: string, which: 'cwd' | 'repo', withApp?: 'code') { this.openedFolders.push({ id, which, with: withApp }) }
  // openedFolders demoda "klasörü aç" çağrılarının kaydıdır (gerçek bir klasör açılmaz); testler bakar.
  readonly openedFolders: { id: string; which: 'cwd' | 'repo'; with?: 'code' }[] = []
  decideChat(id: string, requestID: string, decision: ChatDecision) { return this.chats.decide(id, requestID, decision) }
  subscribeChat(id: string, onEvent: (event: ChatEvent) => void) { return this.chats.subscribe(id, onEvent) }
	private claudeApp: NonNullable<WorkspaceSettings['claude_app']> = ''
	private runRetention = 30
	async runStorage() { return this.runRetention === 7 ? { runs: 291, run_bytes: 112e6 } : { runs: 2165, run_bytes: 386e6 } }
	async getSettings(): Promise<WorkspaceSettings> { return { run_retention_days: this.runRetention, http_history_limit: httpHistoryLimit, claude_cli_path: this.claudeCLIPath, claude_app: this.claudeApp, work_item_phase_map: { ...this.phaseMap }, work_sprints: { ...this.sprintOverrides } } }
	async updateSettings(input: Partial<WorkspaceSettings>): Promise<WorkspaceSettings> {
		if (input.run_retention_days !== undefined) this.runRetention = input.run_retention_days
		if (input.http_history_limit !== undefined) {
			if (!Number.isInteger(input.http_history_limit) || input.http_history_limit < 1 || input.http_history_limit > 50) throw demoError('http_history_limit must be between 1 and 50', 400)
			httpHistoryLimit = input.http_history_limit
		}
		if (input.claude_cli_path !== undefined) {
			if (input.claude_cli_path !== '' && !input.claude_cli_path.startsWith('/')) throw demoError('claude_cli_path must be an absolute path to an executable file', 400)
			this.claudeCLIPath = input.claude_cli_path
		}
		if (input.claude_app !== undefined) this.claudeApp = input.claude_app
		if (input.work_item_phase_map !== undefined) {
			const seen = new Set<string>()
			for (const [name, phase] of Object.entries(input.work_item_phase_map)) {
				const key = name.trim().toLowerCase()
				if (!key || seen.has(key) || !['todo', 'development', 'review', 'testing', 'uat', 'live'].includes(phase)) throw demoError('geçersiz durum eşlemesi', 400)
				seen.add(key)
			}
			this.phaseMap = Object.fromEntries(Object.entries(input.work_item_phase_map).map(([name, phase]) => [name.trim(), phase]))
			this.emit()
		}
		if (input.work_sprints !== undefined) {
			for (const [id, override] of Object.entries(input.work_sprints)) {
				if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(id) || (override.start && override.end && override.start > override.end)) throw demoError('geçersiz sprint ayarı', 400)
			}
			this.sprintOverrides = { ...input.work_sprints }
			this.emit()
		}
		return { run_retention_days: this.runRetention, http_history_limit: httpHistoryLimit, claude_cli_path: this.claudeCLIPath, claude_app: this.claudeApp, work_item_phase_map: { ...this.phaseMap }, work_sprints: { ...this.sprintOverrides } }
	}
  async importHTTPRequest(collectionID: string, curl: string) {
		const collection = httpCollections.find(value => value.id === collectionID)
		if (!collection) throw new Error('HTTP collection not found')
		const parsed = parseCurl(curl)
		const stack = stacks.find(value => value.id === collection.stack_id)
		const { vars } = httpCollectionVars(environmentLibrary, collection, stack)
		return this.createHTTPRequest({
			collection_id: collectionID,
			name: parsed.name,
			method: parsed.method as HTTPRequest['method'],
			url: rewriteURLWithVars(parsed.url, vars),
			headers: parsed.headers,
			body: parsed.body,
			timeout_ms: parsed.timeout_ms || 10000,
			sort_order: collection.requests?.length ?? 0,
		})
	}
  async exportHTTPCollection(id: string) {
		const collection = httpCollections.find(value => value.id === id)
		if (!collection) throw new Error('HTTP collection not found')
		return exportPostmanCollectionDocument(collection)
	}
  async importHTTPCollection(document: unknown, _projectID?: string) {
		const parsed = parseHTTPCollectionDocument(document)
		const created = await this.createHTTPCollection({
			name: parsed.name,
			description: parsed.description,
			environment: parsed.environment,
			sort_order: httpCollections.length,
		})
		for (const [index, item] of parsed.requests.entries()) {
			await this.createHTTPRequest({
				collection_id: created.id,
				name: item.name,
				method: (item.method ?? 'GET') as HTTPRequest['method'],
				url: item.url,
				headers: item.headers,
				body: item.body,
				body_templates: item.body_templates,
				active_body_id: item.active_body_id,
				pre_script: item.pre_script,
				post_script: item.post_script,
				timeout_ms: item.timeout_ms,
				sort_order: index,
			})
		}
		return structuredClone(httpCollections.find(value => value.id === created.id)!)
	}
  marketplaceSearch(query?: string, type?: string, source?: string) { return this.market.search(query, type, source) }
  marketplaceDescribe(source: string, name: string, version?: string) { return this.market.describe(source, name, version) }
  marketplaceSheet(source: string, name: string, version?: string, params?: Record<string, string>) { return this.market.sheet(source, name, version, params) }
  marketplaceSetExternalSource(source: string, enabled: boolean) { return this.market.setExternal(source, enabled) }
  marketplaceRecipe(instanceID: string, name: string) { return this.market.recipe(instanceID, name) }
  marketplaceInstanceManifest(id: string) { return this.market.instanceManifest(id) }
  marketplaceSources() { return this.market.sources() }
  marketplaceAddLocalSource(path: string) { return this.market.addLocalSource(path) }
  marketplaceRemoveLocalSource(path: string) { return this.market.removeLocalSource(path) }
  marketplaceRegistryPreview(input: MarketplaceRegistryInput) { return this.market.registryPreview(input) }
  marketplaceRegistryAdd(input: MarketplaceRegistryInput) { return this.market.registryAdd(input) }
  marketplaceRegistryRefresh(id: string) { return this.market.registryRefresh(id) }
  marketplaceRegistryRemove(id: string) { return this.market.registryRemove(id) }
  marketplaceRegistryAutoApprove(id: string, autoApprove: boolean) { return this.market.registryAutoApprove(id, autoApprove) }
  marketplaceRequestInstall(input: MarketplaceRequestInput) { return this.market.requestInstall(input) }
  marketplaceInstalls(status?: string) { return this.market.listInstalls(status) }
  marketplaceInstall(id: string) { return this.market.getInstall(id) }
  marketplaceApprove(id: string, input: MarketplaceApproveInput) { return this.market.approve(id, input) }
  marketplaceReject(id: string, reason?: string) { return this.market.reject(id, reason) }
  // Yazım kiti onayları (demo): iki tohum kayıt (deneme çalıştırması ve deneme kurulumu); karar yalnız durumu değiştirir.
  private authoring: AuthoringApproval[] = [
    { id: 'aa_demo_dry', kind: 'dry_run', name: 'acme/notlar-mcp', version: '0.1.0', digest: 'sha256:' + 'a1'.repeat(32), summary: ['Süreç başlatılır (notlar): npx -y notlar-mcp@1.0.0'], requested_by: 'ajan:Claude Code', status: 'pending', created_at: new Date().toISOString() },
    { id: 'aa_demo_test', kind: 'test_install', name: 'acme/onbellek', version: '0.1.0', digest: 'sha256:' + 'b2'.repeat(32), params: { CACHE_PORT: '6379' }, summary: ['Konteyner: cache (imaj: redis:7.4.1-alpine)', 'Yayınlanan portlar rastgele boş 127.0.0.1 portlarına eşlenir'], secret_names: ['API_KEY'], requested_by: 'ajan:Claude Code', status: 'pending', created_at: new Date().toISOString() },
  ]
  async marketplaceAuthoringApprovals(status?: string) { return structuredClone(this.authoring.filter(item => !status || item.status === status)) }
  async marketplaceAuthoringApproval(id: string) {
    const found = this.authoring.find(item => item.id === id)
    if (!found) throw new Error('onay isteği bulunamadı')
    return structuredClone(found)
  }
  async marketplaceAuthoringApprove(id: string, secrets?: Record<string, string>) {
    const found = this.authoring.find(item => item.id === id)
    if (!found) throw new Error('onay isteği bulunamadı')
    if (found.status !== 'pending') throw new Error('bu onay isteği artık beklemiyor')
    const missing = (found.secret_names ?? []).filter(name => !(secrets?.[name] ?? '').trim())
    if (missing.length) throw new Error(`zorunlu parametre eksik: ${missing.join(', ')}`)
    found.status = 'approved'
    found.decided_at = new Date().toISOString()
    return structuredClone(found)
  }
  async marketplaceAuthoringReject(id: string) {
    const found = this.authoring.find(item => item.id === id)
    if (!found) throw new Error('onay isteği bulunamadı')
    if (found.status !== 'pending') throw new Error('bu onay isteği artık beklemiyor')
    found.status = 'rejected'
    found.decided_at = new Date().toISOString()
    return structuredClone(found)
  }
  marketplaceInstances() { return this.market.listInstances() }
  marketplaceInstance(id: string) { return this.market.getInstance(id) }
  marketplaceObjects(id: string) { return this.market.objects(id) }
  marketplaceReveal(id: string) { return this.market.reveal(id) }
  marketplaceSetParameters(id: string, input: MarketplaceApproveInput) { return this.market.setParameters(id, input) }
  marketplaceUninstall(id: string, removeVolumes: boolean) { return this.market.uninstall(id, removeVolumes) }
  // installDemoHook demo ajan kancasını (window.__agentshellDemo) kurar; api/index.ts demo API'yi seçtiğinde çağırır.
  installDemoHook() { if (typeof window !== 'undefined') this.market.installHook(window) }
  marketplaceUpdatePlan(id: string) { return this.market.updatePlan(id) }
  marketplaceUpdateApply(id: string, input: MarketplaceUpdateInput) { return this.market.updateApply(id, input) }
  connectors() { return this.market.connectors.listConnectors() }
  connectorTools(alias: string, query?: string) { return this.market.connectors.tools(alias, query) }
  connectorCalls(alias: string, before?: number, limit?: number) { return this.market.connectors.callPage(alias, before, limit) }
  connectorEnable(alias: string) { return this.market.connectors.enable(alias) }
  connectorSettings(alias: string, input: { write_approval: boolean }) { return this.market.connectors.settings(alias, input) }
  connectorApprovals() { return this.market.connectors.pending() }
  connectorApproval(id: string) { return this.market.connectors.approval(id) }
  connectorApprove(id: string, argsDigest: string) { return this.market.connectors.resolve(id, true, argsDigest) }
  connectorDeny(id: string) { return this.market.connectors.resolve(id, false) }
  private loungeMessages = demoLounge()
  async lounge(before?: number): Promise<LoungeSnapshot> {
    const list = this.loungeMessages.filter(item => !item.done_at && (!before || item.id < before))
    const named = <T extends { session_id?: string; nickname: string }>(item: T): T => ({ ...item, nickname: this.loungeNames.get(item.session_id ?? '') ?? item.nickname })
    return { messages: list.slice(-100).map(named), members: [...demoLoungeMembers().map(item => {
      const requests = item.approval?.requests?.filter(ask => !this.answeredPermissions.has(ask.id))
      return !requests ? item : requests.length ? { ...item, approval: { ...item.approval, requests } } : { ...item, state: 'working' as const, approval: undefined }
    }), ...this.addedChats.map(item => ({ session_id: item.id, nickname: item.name, title: item.name, state: 'your_turn' as const, last_event_at: new Date().toISOString(), color: 3 }))].map(named), open_chats: this.openChats, closed: [{ session_id: 'closed-1', app: 'desktop' as const, nickname: 'Nexo', title: 'Nexo', work_item: 'HOT-39734', state: 'ended' as const, last_event_at: iso(200), color: 2 }].filter(item => !this.untrackedAgents.has(item.session_id)), questions: this.loungeMessages.filter(item => item.question?.status === 'open').map(named), replies: this.loungeReplies, reviews: this.reviews, watchers: demoWatchers(), reminders: this.reminders, mac_notifications: this.loungeNotify, done_count: this.loungeMessages.filter(item => item.done_at && !item.reply_to).length, page_count: this.loungePageGone ? 0 : 1, answers: [7], seen: this.loungeSeen }
  }
  private loungeNames = new Map<string, string>()
  async addFollowUp() { /* deneme verisi değişmez */ }
  async actFollowUp() { /* deneme verisi değişmez */ }
  async pauseFollowUps() { /* deneme verisi değişmez */ }
  async renameLounge(sessionID: string, name: string) {
    if (name) this.loungeNames.set(sessionID, name)
    else this.loungeNames.delete(sessionID)
    this.listeners.forEach(listener => listener('lounge'))
  }
  private loungePageGone = false
  async loungePages() { return this.loungePageGone ? [] : [{ ...demoPage(), content: undefined, versions: undefined }] }
  async loungePage(_id: number, version = 0) { if (this.loungePageGone) throw new Error('not found'); return demoPage(version) }
  async loungePagePDF(id: number) { return `/demo/files/${id.toString(16).padStart(8, '0')}/sayfa.pdf` }
  async deleteLoungePage() {
    this.loungePageGone = true
    this.loungeMessages = this.loungeMessages.map(item => ({ ...item, page: undefined }))
    this.listeners.forEach(listener => listener('lounge'))
  }
  private answeredPermissions = new Set<string>()
  async permissionText(id: string) { return demoLoungeMembers().flatMap(member => member.approval?.requests ?? []).find(ask => ask.id === id)?.text.replace('***', 'demo-parola') ?? '' }
  async decidePermission(id: string) { this.answeredPermissions.add(id); this.listeners.forEach(listener => listener('lounge')) }
  private loungeReplies = demoLoungeReplies()
  private loungeNotify = false
  async setReplyPriority(id: number, priority: 'high' | 'medium' | 'low') { this.loungeReplies = this.loungeReplies.map(item => item.id === id ? { ...item, priority } : item); this.listeners.forEach(listener => listener('lounge')) }
  async tryNotice() { return '' as const }
  private loungeSeen?: LoungeSeen
  async saveLoungeSeen(seen: LoungeSeen) { this.loungeSeen = seen }
  private starred: Favorite[] = [{ kind: 'item', id: 'HOT-38017', title: 'HOT-38017' }]
  async favorites() { return this.starred }
  async usage(days: number) { return demoUsage(days) }
  async search(query: string) { return demoSearch(query) }
  async flows() { return this.demoFlows.list() }
  async saveFlow(name: string, patch: FlowPatch) { return this.demoFlows.save(name, patch) }
  async deleteFlow(name: string) { this.demoFlows.remove(name) }
  async tryFlow(name: string) { return this.demoFlows.tryOnce(name) }
  async decideFlowProposal(name: string, accept: boolean, seen: string) { return this.demoFlows.decide(name, accept, seen) }
  async setFavorite(favorite: Favorite, on: boolean) {
    const rest = this.starred.filter(item => item.kind !== favorite.kind || item.id !== favorite.id)
    this.starred = on ? [favorite, ...rest] : rest
    return this.starred
  }
  async setLoungeNotifications(enabled: boolean) { this.loungeNotify = enabled; this.listeners.forEach(listener => listener('lounge')) }
  async loungeDone(before = Infinity, search = '') { return this.loungeMessages.filter(item => item.done_at && item.id < before && item.text.toLocaleLowerCase('tr').includes(search.toLocaleLowerCase('tr'))).slice(-100) }
  async markLoungeDone(ids: number[], undo = false) {
    const byID = new Map(this.loungeMessages.map(item => [item.id, item])), talks = new Set(ids.map(id => rootOf(byID.get(id)!, byID).id))
    this.loungeMessages = this.loungeMessages.map(item => talks.has(rootOf(item, byID).id) ? { ...item, done_at: undo ? undefined : new Date().toISOString() } : item)
    this.listeners.forEach(listener => listener('lounge'))
  }
  async deleteLoungeMessage(id: number) { this.loungeMessages = this.loungeMessages.filter(item => item.id !== id); this.listeners.forEach(listener => listener('lounge')) }
  async decideLoungeReply(id: number, action: 'approve' | 'revise' | 'reject', input: { seen: string; known?: number; text?: string; note?: string }) {
    const status = action === 'approve' ? 'sending' as const : action === 'revise' ? 'revise' as const : 'rejected' as const
    this.loungeReplies = this.loungeReplies.map(item => item.id === id ? { ...item, status, draft: input.text ?? item.draft, note: input.note ?? '', updated_at: new Date().toISOString() } : item)
    this.listeners.forEach(listener => listener('lounge'))
  }
  private openChats = [{ id: 'open-1', name: 'Region sıralama', cwd: '/Users/demo/projects/hotel', busy: false, started_at: iso(30) }, { id: 'open-2', name: 'Voice Agent', cwd: '/Users/demo/projects/voice', busy: false, started_at: iso(12) }]
  private addedChats: typeof this.openChats = []
  async addLoungeMember(id: string) {
    this.addedChats = [...this.addedChats, ...this.openChats.filter(item => item.id === id)]
    this.openChats = this.openChats.filter(item => item.id !== id)
    this.listeners.forEach(listener => listener('lounge'))
    return { opened: true }
  }
  async loungeChats() { return [...this.openChats, { id: 'past-1', name: 'Kupon hatası', cwd: '/Users/demo/projects/hotel', busy: false, started_at: iso(9000), closed: true, app: 'vscode' as const, last_at: iso(4000) }] }
  async answerQuestion(id: number, text: string) {
    this.loungeMessages = this.loungeMessages.map(item => item.id === id && item.question ? { ...item, question: { ...item.question, status: 'answered' as const, answer: text } } : item)
    await this.postLounge(text, [], id)
  }
  async postLounge(text: string, _picked: string[] = [], replyTo = 0) {
    const asked = this.loungeMessages.find(item => item.id === replyTo)?.nickname
    const to = demoLoungeMembers().map(member => member.nickname).filter(name => name === asked || text.includes(`@${name}`))
    this.loungeMessages = [...this.loungeMessages, { to, seen_by: to, id: this.loungeMessages[this.loungeMessages.length - 1].id + 1, at: new Date().toISOString(), kind: 'user', nickname: '', verified: true, text, color: 0, reply_to: replyTo || undefined }]
    this.listeners.forEach(listener => listener('lounge'))
  }
  subscribe(onChange: (event?: string) => void) { this.listeners.add(onChange); return () => this.listeners.delete(onChange) }
}

const runningStatus = (status?: string) => status === 'running' || status === 'starting'

export const demoApi = new DemoApi()
