import { useEffect, useState } from 'react'
import { ArrowRight, Boxes, Container, Plus } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { ModalClose } from './modalClose'
import type { Collection, ComposeProject, ContainerState, ConvertDockerResult, DockerStatus, Project, SavedCommand } from './types'
import { button, buttonPrimary, cn } from './ui'
import { productWorkspaces } from './visibility'

const modalScrim = 'modal-scrim fixed inset-0 z-[49] border-0 bg-overlay-strong'
const modalShell = 'fixed top-1/2 left-1/2 z-50 max-h-[86vh] w-[min(560px,calc(100vw-28px))] -translate-x-1/2 -translate-y-1/2 overflow-auto rounded-[10px] border border-line-strong bg-raised p-[25px] shadow-[0_24px_80px_var(--shadow-color-strong)]'
const modalIcon = 'flex size-[42px] items-center justify-center rounded-lg border border-green-border bg-green-soft text-green [&_svg]:h-5 [&_svg]:w-auto'
const modalTitle = 'mt-[18px] mb-2 text-[18px]'
const modalCopy = 'm-0 text-[11px] leading-[1.6] text-muted'
const modalFoot = 'mt-[22px] flex justify-end gap-2'
const modalLabel = 'mt-3 flex flex-col gap-1.5 text-[12px] text-muted'
const modalControl = 'h-9 rounded-md border border-line-strong bg-subtle px-2.5 text-[13px] text-strong outline-none focus:border-blue'
const inlineError = 'mt-2.5 rounded-[5px] border border-red-border bg-red-soft p-2 text-[12px] text-red-text'
const chip = 'rounded-full border border-line bg-chip px-2 py-0.5 text-[11px] leading-[1.35] text-muted'

// Docker launcher'ının kartta ve ayrıntıda gösterilen durumu: Docker'ın bildirdiği container sağlığı Run durumunun üstüne işlenir.
export function dockerDisplayState(command: Pick<SavedCommand, 'status' | 'docker_note' | 'containers' | 'docker_reachable'>): string {
  const status = command.status ?? 'stopped'
  if (command.docker_reachable === false) return 'unknown'
  if (status !== 'running' && status !== 'starting') return status
  const note = command.docker_note ?? ''
  if (/degraded/.test(note)) return 'degraded'
  if (/unhealthy/.test(note)) return 'unhealthy'
  if (/restarting/.test(note)) return 'restarting'
  if (command.containers?.some(container => container.health === 'starting')) return 'starting'
  return status
}

const healthTone = (health?: string) =>
  health === 'healthy' ? 'border-green-border bg-green-soft text-green-strong'
  : health === 'starting' ? 'border-amber-border bg-amber-soft text-amber-text'
  : health === 'unhealthy' ? 'border-red-border bg-red-soft text-red-text'
  : 'border-line bg-chip text-muted'

export function DockerHealthBadge({ health }: { health?: string }) {
  const label = health === 'healthy' || health === 'starting' || health === 'unhealthy' ? health : 'no healthcheck'
  return <span className={cn('rounded-full border px-2 py-0.5 text-[11px] leading-[1.35]', healthTone(health))} data-testid="docker-health">{label}</span>
}

const stateTone = (state: string) =>
  state === 'running' ? 'text-green'
  : state === 'exited' || state === 'dead' || state === 'removed' ? 'text-red'
  : state === 'restarting' || state === 'paused' || state === 'created' ? 'text-amber'
  : 'text-muted'

const stateLabel = (container: ContainerState) => container.state === 'exited' && container.exit_code ? `exited (code ${container.exit_code})` : container.state

export function DockerContainerRows({ containers }: { containers: ContainerState[] }) {
  return <ul className="m-0 mt-3 flex list-none flex-col p-0" data-testid="docker-containers">
    {containers.map(container => <li className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 border-b border-line py-1.5 text-[12px] first:pt-0 last:border-b-0 last:pb-0" key={container.id || container.name} data-testid={`docker-container-${container.name}`}>
      <code className="min-w-0 truncate font-mono text-[12px] text-secondary" title={container.name}>{container.name}</code>
      <span className={stateTone(container.state)}>{stateLabel(container)}</span>
      <span className="col-span-2 flex flex-wrap items-center gap-x-2 gap-y-1"><DockerHealthBadge health={container.health} />{!!container.ports?.length && <span className="font-mono text-[11px] text-faint">{container.ports.map(port => `:${port}`).join(' ')}</span>}</span>
    </li>)}
  </ul>
}

// DockerNote docker_note'u state_detail yuvasında gösterir: bozulma ve yeniden başlama sarı, dışarıdan başlatma mavi.
export function DockerNote({ note }: { note?: string }) {
  if (!note) return null
  const warning = /degraded|restarting|unhealthy/.test(note)
  return <small className={cn('mt-2.5 block rounded-md border px-2 py-1.5 text-[12px] leading-[1.45]', warning ? 'border-amber-border bg-amber-soft text-amber-text' : 'border-blue-border bg-blue-soft text-blue-text')} data-testid="docker-note">{note}</small>
}

export function DockerBanner({ status }: { status?: DockerStatus }) {
  if (!status?.checked || status.reachable) return null
  return <div role="alert" data-testid="docker-banner" className="mx-[26px] mb-[15px] flex items-center gap-2.5 rounded-md border border-amber-border bg-amber-soft px-3 py-[9px] text-[12px] font-medium text-amber-text max-[620px]:mx-3.5 max-[620px]:mb-3 [&_svg]:size-[15px] [&_svg]:shrink-0">
    <Container aria-hidden="true" />
    <span>Docker is not reachable{status.tried?.length ? <> (tried <code className="font-mono text-[11px]">{status.tried.join(', ')}</code>)</> : null}. Docker launchers show unknown until it answers.</span>
  </div>
}

export function dockerOverviewRows(command: SavedCommand): Array<[string, string]> {
  const spec = command.docker
  if (!spec) return []
  const rows: Array<[string, string]> = []
  if (spec.compose_project) rows.push(['Compose project', spec.compose_project])
  if (spec.compose_files?.length) rows.push(['Compose files', spec.compose_files.join(', ')])
  if (spec.compose_profiles?.length) rows.push(['Profiles', spec.compose_profiles.join(', ')])
  if (spec.compose_services?.length) rows.push(['Services', spec.compose_services.join(', ')])
  if (spec.containers?.length) rows.push(['Containers', spec.containers.join(', ')])
  rows.push(['Stop policy', spec.stop_policy === 'keep' ? 'Kept running when stacks stop' : 'Stopped with the launcher'])
  return rows
}

export function DockerContainersSection({ command }: { command: SavedCommand }) {
  return <>
    <h3>Containers</h3>
    <DockerNote note={command.docker_note} />
    {command.containers?.length ? <DockerContainerRows containers={command.containers} /> : <p className="mt-2 text-[12px] leading-[1.5] text-faint">{command.docker_reachable === false ? 'Docker is not reachable, so container state is unknown.' : 'Containers are listed while the launcher is running.'}</p>}
  </>
}

type ComposeImportProps = {
  api: AgentShellApi
  projects: Project[]
  collections: Collection[]
  selectedProject?: string
  close: () => void
  created: () => void
}

// ComposeImportDialog bir compose dosyasının hizmetlerini listeler ve seçilenlerden docker launcher'ları oluşturur.
export function ComposeImportDialog({ api, projects, collections, selectedProject, close, created }: ComposeImportProps) {
  const eligible = productWorkspaces(projects).filter(project => project?.id)
  const initialProject = eligible.find(project => project.id === selectedProject) ?? eligible[0]
  const [cwd, setCwd] = useState(initialProject?.root_path ?? '')
  const [files, setFiles] = useState('')
  const [profiles, setProfiles] = useState('')
  const [project, setProject] = useState<ComposeProject | null>(null)
  const [picked, setPicked] = useState<string[]>([])
  const [grouped, setGrouped] = useState(false)
  const [groupName, setGroupName] = useState('')
  const [keep, setKeep] = useState(false)
  const [projectID, setProjectID] = useState(initialProject?.id ?? '')
  const [collectionID, setCollectionID] = useState('')
  const [working, setWorking] = useState<'' | 'inspect' | 'create'>('')
  const [error, setError] = useState('')
  const list = (value: string) => value.split(',').map(item => item.trim()).filter(Boolean)
  const projectCollections = collections.filter(collection => collection.project_id === projectID)
  const inspect = async () => {
    setWorking('inspect'); setError(''); setProject(null); setPicked([])
    try { setProject(await api.inspectCompose({ cwd: cwd.trim(), compose_files: list(files), compose_profiles: list(profiles) })) }
    catch (e) { setError(e instanceof Error ? e.message : 'Unable to read the compose project') }
    finally { setWorking('') }
  }
  const toggle = (name: string) => setPicked(current => current.includes(name) ? current.filter(item => item !== name) : [...current, name])
  const create = async () => {
    if (!project || !picked.length) return
    setWorking('create'); setError('')
    const base = { cwd: cwd.trim(), kind: 'service' as const, command: '', ...(projectID ? { project_id: projectID } : {}), ...(collectionID ? { collection_id: collectionID } : {}), driver: 'docker' as const }
    const docker = (services: string[]) => ({ compose_files: list(files), compose_profiles: list(profiles), compose_services: services, stop_policy: keep ? 'keep' as const : 'stop' as const })
    const batches = grouped ? [{ name: groupName.trim(), services: picked }] : picked.map(name => ({ name, services: [name] }))
    let done = 0
    try {
      for (const batch of batches) {
        await api.createCommand({ ...base, name: batch.name, docker: docker(batch.services) })
        done += 1
      }
      created()
    } catch (e) {
      const message = e instanceof Error ? e.message : 'Unable to create the launcher'
      setError(done ? `${message} (${done} of ${batches.length} launchers were created)` : message)
      if (done) created()
    } finally { setWorking('') }
  }
  const canCreate = !!project && picked.length > 0 && (!grouped || !!groupName.trim()) && working === ''
  return <><button className={modalScrim} aria-label="Cancel compose import" onClick={close} /><form className={modalShell} role="dialog" aria-modal="true" aria-labelledby="compose-import-title" data-testid="compose-import-dialog" onSubmit={event => { event.preventDefault(); if (canCreate) void create() }}>
    <ModalClose />
    <span className={modalIcon}><Boxes /></span>
    <h2 className={modalTitle} id="compose-import-title">New launcher from compose</h2>
    <p className={modalCopy}>Pick the services of a docker compose project. AgentShell creates the containers with compose and follows what Docker reports.</p>
    <label className={modalLabel}>Directory<input className={modalControl} aria-label="Directory" autoFocus value={cwd} onChange={event => setCwd(event.target.value)} placeholder="/path/to/project" /></label>
    <div className="grid grid-cols-2 gap-2.5 max-[620px]:grid-cols-1">
      <label className={modalLabel}>Compose files<input className={modalControl} aria-label="Compose files" value={files} onChange={event => setFiles(event.target.value)} placeholder="compose.yaml, compose.dev.yaml" /></label>
      <label className={modalLabel}>Profiles<input className={modalControl} aria-label="Profiles" value={profiles} onChange={event => setProfiles(event.target.value)} placeholder="dev, infra" /></label>
    </div>
    <div className="mt-3 flex items-center justify-between gap-3"><small className="text-[11px] text-faint">Leave the files empty to use the default compose file.</small><button type="button" className={cn(button, buttonPrimary)} data-testid="compose-inspect" onClick={() => void inspect()} disabled={!cwd.trim() || working !== ''}>{working === 'inspect' ? 'Reading…' : 'Inspect'}</button></div>
    {project && <>
      <div className="mt-3 max-h-[220px] overflow-auto rounded-[7px] border border-line" data-testid="compose-services" role="group" aria-label={`Services of ${project.name}`}>
        {project.services.map(service => <label className="flex cursor-pointer items-center gap-2.5 border-b border-line px-3 py-2 text-[12px] last:border-b-0 hover:bg-hover" key={service.name}>
          <input type="checkbox" data-testid={`compose-service-${service.name}`} checked={picked.includes(service.name)} onChange={() => toggle(service.name)} />
          <strong className="font-mono text-[12px] font-medium text-strong">{service.name}</strong>
          {service.image && <span className="min-w-0 truncate text-faint">{service.image}</span>}
          <span className="ml-auto flex shrink-0 items-center gap-1.5">{!!service.ports?.length && <span className="font-mono text-[11px] text-faint">{service.ports.map(port => `:${port}`).join(' ')}</span>}{!service.healthcheck && <span className={chip}>no healthcheck</span>}</span>
        </label>)}
      </div>
      <fieldset className="m-0 mt-3 flex flex-col gap-1.5 border-0 p-0 text-[12px] text-secondary">
        <label className="flex cursor-pointer items-center gap-2"><input type="radio" name="compose-mode" data-testid="compose-mode-each" checked={!grouped} onChange={() => setGrouped(false)} /> One launcher per service</label>
        <label className="flex cursor-pointer items-center gap-2"><input type="radio" name="compose-mode" data-testid="compose-mode-group" checked={grouped} onChange={() => setGrouped(true)} /> One launcher for the selected group</label>
      </fieldset>
      {grouped && <label className={modalLabel}>Launcher name<input className={modalControl} aria-label="Launcher name" value={groupName} onChange={event => setGroupName(event.target.value)} placeholder="Infrastructure" /></label>}
      <label className="mt-3 flex cursor-pointer items-center gap-2 text-[12px] text-secondary"><input type="checkbox" data-testid="compose-keep" checked={keep} onChange={event => setKeep(event.target.checked)} /> Keep running when stacks stop</label>
      <div className="grid grid-cols-2 gap-2.5 max-[620px]:grid-cols-1">
        <label className={modalLabel}>Project<select className={modalControl} aria-label="Project" value={projectID} onChange={event => { setProjectID(event.target.value); setCollectionID('') }}><option value="">Unassigned</option>{eligible.map(item => <option value={item.id} key={item.id}>{item.name || 'Unnamed project'}</option>)}</select></label>
        <label className={modalLabel}>Collection<select className={modalControl} aria-label="Collection" value={collectionID} onChange={event => setCollectionID(event.target.value)}><option value="">Project root (no collection)</option>{projectCollections.map(item => <option value={item.id} key={item.id}>{item.name || 'Unnamed collection'}</option>)}</select></label>
      </div>
    </>}
    {error && <p className={inlineError} role="alert">{error}</p>}
    <footer className={modalFoot}><button type="button" className={button} onClick={close}>Cancel</button><button type="submit" className={cn(button, buttonPrimary)} data-testid="compose-create" disabled={!canCreate}><Plus />{working === 'create' ? 'Creating…' : picked.length > 1 && !grouped ? `Create ${picked.length} launchers` : 'Create'}</button></footer>
  </form></>
}

type ConvertProps = { command: SavedCommand; api: AgentShellApi; onApplied: () => void | Promise<void> }

// ConvertDockerButton external bir launcher'ın docker sürücüsüne çevrilebildiğini kuru çalıştırmayla yoklar; 422 ise gizlenir.
export function ConvertDockerButton({ command, api, onApplied }: ConvertProps) {
  const [preview, setPreview] = useState<ConvertDockerResult | null>(null)
  const [state, setState] = useState<'checking' | 'ready' | 'hidden'>('checking')
  const [open, setOpen] = useState(false)
  useEffect(() => {
    let cancelled = false
    setState('checking'); setPreview(null)
    api.convertDocker(command.id, true).then(result => { if (!cancelled) { setPreview(result); setState('ready') } }).catch(error => { if (!cancelled) setState((error as { status?: number }).status === 422 ? 'hidden' : 'ready') })
    return () => { cancelled = true }
  }, [api, command.id, command.driver, command.command])
  if (state === 'hidden' || command.driver === 'docker') return null
  return <>
    <h3>Docker driver</h3>
    <p className="m-0 mb-2.5 text-[12px] leading-[1.5] text-muted">This launcher starts containers with a shell command. The Docker driver follows container health directly instead of watching ports.</p>
    <button type="button" className={button} data-testid="convert-docker" onClick={() => setOpen(true)} disabled={state === 'checking'}><Container /> Convert to Docker driver</button>
    {open && <ConvertDockerDialog command={command} api={api} preview={preview} close={() => setOpen(false)} applied={async () => { setOpen(false); await onApplied() }} />}
  </>
}

function ConvertDockerDialog({ command, api, preview, close, applied }: { command: SavedCommand; api: AgentShellApi; preview: ConvertDockerResult | null; close: () => void; applied: () => Promise<void> }) {
  const [working, setWorking] = useState(false)
  const [error, setError] = useState('')
  const after = preview?.command
  const apply = async () => {
    setWorking(true); setError('')
    try { await api.convertDocker(command.id, false); await applied() }
    catch (e) { setError(e instanceof Error ? e.message : 'Unable to convert the launcher'); setWorking(false) }
  }
  const row = (label: string, before: string, next: string) => <div className="grid grid-cols-[96px_minmax(0,1fr)_16px_minmax(0,1fr)] items-start gap-2 border-b border-line px-3 py-2 text-[12px] last:border-b-0 max-[620px]:grid-cols-1" key={label}>
    <span className="text-muted">{label}</span>
    <code className="font-mono text-[12px] [overflow-wrap:anywhere] text-secondary line-through decoration-red-text/60" data-testid={`convert-before-${label.toLowerCase().replace(/\s+/g, '-')}`}>{before}</code>
    <ArrowRight className="mt-0.5 size-3.5 text-faint max-[620px]:hidden" aria-hidden="true" />
    <code className="font-mono text-[12px] [overflow-wrap:anywhere] text-strong" data-testid={`convert-after-${label.toLowerCase().replace(/\s+/g, '-')}`}>{next}</code>
  </div>
  const spec = after?.docker
  return <><button className={modalScrim} aria-label="Cancel conversion" onClick={close} /><section className={modalShell} role="dialog" aria-modal="true" aria-labelledby="convert-docker-title" data-testid="convert-docker-dialog">
    <ModalClose />
    <span className={modalIcon}><Container /></span>
    <h2 className={modalTitle} id="convert-docker-title">Convert {command.name} to the Docker driver?</h2>
    <p className={modalCopy}>The launcher keeps its name, project and favorite state. Review what changes before applying.</p>
    {after ? <div className="mt-4 overflow-hidden rounded-[7px] border border-line bg-subtle">
      {row('Command', command.command, after.command)}
      {row('Stop command', command.stop_command || '—', after.stop_command || '— (managed by Docker)')}
      {row('Lifecycle', command.lifecycle_mode ?? 'managed', after.lifecycle_mode ?? 'managed')}
      {row('Docker', '—', [spec?.compose_services?.length ? `services ${spec.compose_services.join(', ')}` : '', spec?.containers?.length ? `containers ${spec.containers.join(', ')}` : '', spec?.compose_project ? `project ${spec.compose_project}` : '', `stop policy ${spec?.stop_policy ?? 'stop'}`].filter(Boolean).join(' · '))}
    </div> : <p className={inlineError}>The conversion preview could not be loaded.</p>}
    {!!preview?.stack_changes.length && <ul className="mt-3 flex list-none flex-col gap-1.5 p-0" data-testid="convert-stack-changes">
      {preview.stack_changes.map(change => <li className="rounded-md border border-amber-border bg-amber-soft px-2.5 py-1.5 text-[12px] text-amber-text" key={`${change.stack_id}-${change.command_id}`}><strong className="font-medium">{change.stack_name}</strong>: wait_for {change.wait_for_from} → {change.wait_for_to}</li>)}
    </ul>}
    {error && <p className={inlineError} role="alert">{error}</p>}
    <footer className={modalFoot}><button type="button" className={button} onClick={close} disabled={working}>Cancel</button><button type="button" className={cn(button, buttonPrimary)} data-testid="confirm-convert-docker" onClick={() => void apply()} disabled={working || !after}>{working ? 'Converting…' : 'Apply'}</button></footer>
  </section></>
}
