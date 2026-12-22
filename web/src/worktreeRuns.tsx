import { useEffect, useRef, useState } from 'react'
import { GitBranch, RotateCcw, Square } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import { ModalClose } from './modalClose'
import { ParameterField } from './parameterField'
import type { CommandParameter, Run, SavedCommand, WorktreeInfo, WorktreeRunUpstream } from './types'
import { button, buttonDanger, buttonPrimary, buttonSmall, cn, field, fieldSmall, modalCopy, modalFoot, modalIcon, modalIconSafe, modalScrim, modalShell, modalTitle } from './ui'

// Kartın worktree satırlarına ve başlatma düğmesine gereken her şey. busy meşgul Run'ın kimliğidir.
export type WorktreeActions = { runs: Run[]; commands: SavedCommand[]; busy: string; stop: (run: Run) => void; restart: (run: Run) => void; start: (command: SavedCommand) => void }

const active = (run: Run) => run.status === 'running' || run.status === 'starting' || run.status === 'stopping'

// Launcher'ın "son çalışması" aranırken worktree çalışmaları sayılmaz: ana servisin yerine geçemezler.
export const mainRuns = (runs: Run[]) => runs.filter(run => !run.worktree)

// Parametreli launcher'ın ana çalışması launcher eyleminden (parametre penceresi) yeniden başlar. Worktree çalışması her
// zaman Run eyleminden başlar: launcher eylemi ana servisi yeniden başlatırdı.
export const usesLauncherForm = (run: Run, command?: SavedCommand) => !run.worktree && !!command?.parameters?.length

const worktreeRunsOf = (command: SavedCommand, runs: Run[]) => runs.filter(run => run.command_definition_id === command.id && run.worktree && active(run))

// Worktree Run etiketi "launcher · dal" biçimindedir; dal rozetle gösterilen yerlerde etiketten düşülür.
export const runTitle = (run: Run) => run.worktree && run.label.endsWith(` · ${run.worktree.branch}`) ? run.label.slice(0, -(run.worktree.branch.length + 3)) : run.label

export function BranchBadge({ run }: { run: Run }) {
  if (!run.worktree) return null
  return <span className="inline-flex max-w-[220px] min-w-0 shrink items-center gap-1 rounded bg-blue-soft px-1.5 font-mono text-[11px] leading-5 font-semibold text-blue-text" title={`worktree: ${run.worktree.path}`}><GitBranch className="size-3 shrink-0" /><span className="truncate">{run.worktree.branch}</span></span>
}

// "gateway: ortak (:2222)" ortak servis; "gateway: <dal> (:2322)" o portu sunan etkin worktree çalışması; yoksa kapalı.
// Run kimliğine bakılmaz: yeniden başlatılan upstream aynı portu yeni kimlikle sunar.
function upstreamText(upstream: WorktreeRunUpstream, runs: Run[], commands: SavedCommand[]) {
  const name = commands.find(command => command.id === upstream.command_id)?.name ?? upstream.command_id
  if (upstream.shared) return `${name}: ortak (:${upstream.port})`
  const serving = runs.find(run => run.command_definition_id === upstream.command_id && active(run) && run.worktree?.ports.some(port => port.port === upstream.port))
  return serving ? `${name}: ${serving.worktree!.branch} (:${upstream.port})` : `${name}: kapalı`
}

const runState = (run: Run) => run.status === 'starting' ? 'başlıyor' : run.status === 'stopping' ? 'duruyor' : run.readiness === 'waiting' ? 'hazırlanıyor' : 'çalışıyor'
const ports = (run: Run) => run.worktree?.ports.map(port => `:${port.port}`).join(' ') ?? ''

export function WorktreeRunRows({ command, runs, commands, onStop, onRestart, busy, accepting = true }: { command: SavedCommand; runs: Run[]; commands: SavedCommand[]; onStop: (run: Run) => void; onRestart: (run: Run) => void; busy: string; accepting?: boolean }) {
  const own = worktreeRunsOf(command, runs)
  if (!own.length) return null
  return <ul className="m-0 flex cursor-default list-none flex-col border-t border-line-soft bg-table p-0" aria-label={`${command.name} worktree çalışmaları`} onClick={event => event.stopPropagation()}>
    {own.map(run => <li key={run.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line-soft py-2 pr-5 pl-[76px] last:border-b-0 max-[620px]:pr-3.5 max-[620px]:pl-3.5" data-testid={`worktree-run-${run.id}`}>
      <div className="flex min-w-0 flex-[1_1_220px] flex-col gap-0.5">
        <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <GitBranch className="size-3.5 shrink-0 text-faint" />
          <strong className="min-w-0 truncate font-mono text-[13px] leading-5 text-strong" title={run.worktree!.path}>{run.worktree!.branch}</strong>
          <span className="shrink-0 rounded-full border border-line bg-chip px-2 font-mono text-[12px] leading-5 text-secondary">{ports(run)}</span>
          <span className={cn('shrink-0 text-[12px]', run.status === 'running' && run.readiness !== 'waiting' ? 'text-green' : 'text-amber-text')}>{runState(run)}</span>
        </span>
        {run.worktree!.upstreams?.map(upstream => <small className="pl-[22px] text-[12px] leading-[18px] text-muted [overflow-wrap:anywhere]" key={`${upstream.command_id}-${upstream.port}`}>{upstreamText(upstream, runs, commands)}</small>)}
      </div>
      <div className="ml-auto flex flex-wrap justify-end gap-1.5">
        <button type="button" className={cn(button, buttonSmall, buttonDanger)} aria-label={`Durdur: ${run.worktree!.branch}`} onClick={() => onStop(run)} disabled={busy === run.id || run.status === 'stopping'}><Square /> Durdur</button>
        <button type="button" className={cn(button, buttonSmall)} aria-label={`Yeniden başlat: ${run.worktree!.branch}`} onClick={() => onRestart(run)} disabled={busy === run.id || run.status === 'stopping' || !accepting}><RotateCcw /> Yeniden başlat</button>
      </div>
    </li>)}
  </ul>
}

type StartApi = Pick<AgentShellApi, 'listWorktrees' | 'startCommandFromWorktree'>
// Upstream seçimi Run kimliği ve worktree yoluyla tutulur: aynı worktree yeniden başlatılınca seçim korunur.
type Choice = { runID: string; path: string }
const STALE = 'stale'
// Varsayılanı olmayan zorunlu boolean, parametre penceresindeki gibi "false" başlar ve dokunulmasa da gönderilir.
const startsFalse = (parameter: CommandParameter) => parameter.type === 'boolean' && !!parameter.required && parameter.default === undefined

export function WorktreeStartDialog({ command, commands, runs, api, close, started, failed }: { command: SavedCommand; commands: SavedCommand[]; runs: Run[]; api: StartApi; close: () => void; started: (run: Run) => void; failed?: (message: string) => void }) {
  const [list, setList] = useState<WorktreeInfo[]>()
  const [path, setPath] = useState('')
  const [chosen, setChosen] = useState<Record<string, Choice | undefined>>({})
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries((command.parameters ?? []).map(parameter => [parameter.key, parameter.default ?? (startsFalse(parameter) ? 'false' : '')])))
  const [touched, setTouched] = useState<ReadonlySet<string>>(new Set())
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<Run>()
  // Durum güncellenmeden gelen ikinci gönderim de engellenir.
  const sending = useRef(false)
  // Pencere kapandıktan sonra gelen ret uygulamanın hata bandına gider.
  const shown = useRef(true)
  useEffect(() => {
    shown.current = true
    return () => { shown.current = false }
  }, [])

  useEffect(() => {
    let cancelled = false
    api.listWorktrees(command.id)
      .then(found => { if (!cancelled) setList(found) })
      .catch(cause => { if (!cancelled) setError(cause instanceof Error ? cause.message : 'Worktree listesi okunamadı') })
    return () => { cancelled = true }
  }, [api, command.id])

  const own = worktreeRunsOf(command, runs)
  // Canlı Run listesi esastır; listede henüz görünmeyen bir çalışma için sunucunun yanıtı kullanılır.
  const runningAt = (worktree: WorktreeInfo) => own.find(run => run.worktree!.path === worktree.path) ?? (worktree.run && !runs.some(run => run.id === worktree.run!.id) ? worktree.run : undefined)
  const selectable = !!list?.some(worktree => worktree.path === path && !runningAt(worktree))
  const firstFree = list?.find(worktree => !runningAt(worktree))?.path

  const specs = command.worktree?.upstreams ?? []
  const upstreams = [...new Set(specs.map(spec => spec.command_id))].map(id => {
    const bases = specs.filter(spec => spec.command_id === id).map(spec => spec.port)
    const options = runs.filter(run => run.command_definition_id === id && active(run) && bases.every(base => run.worktree?.ports.some(port => port.base === base)))
    const choice = chosen[id]
    const picked = choice && (options.find(run => run.id === choice.runID) ?? options.find(run => run.worktree!.path === choice.path))
    // Seçilen çalışma durduysa sessizce ortak servise dönülmez: kullanıcı yeniden seçene dek başlatılamaz.
    const stale = !!choice && !picked
    return { id, base: bases[0], name: commands.find(item => item.id === id)?.name ?? id, options, stale, value: stale ? STALE : picked?.id ?? '' }
  }).filter(upstream => upstream.options.length > 0 || upstream.stale)
  const stale = upstreams.some(upstream => upstream.stale)

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (sending.current || !selectable || stale) return
    const parameters: Record<string, string> = {}
    for (const parameter of command.parameters ?? []) {
      const value = values[parameter.key] ?? ''
      if (parameter.required && value === '') { setError(`${parameter.label} gerekli.`); return }
      // Yalnız dokunulan ve dolu alanlar gider: gönderilen değer (boş dize de) worktree env'ini ezer.
      if ((touched.has(parameter.key) || startsFalse(parameter)) && value !== '') parameters[parameter.key] = value
    }
    const picked = Object.fromEntries(upstreams.filter(upstream => upstream.value).map(upstream => [upstream.id, upstream.value]))
    sending.current = true
    setSubmitting(true)
    setError('')
    try {
      const run = await api.startCommandFromWorktree(command.id, { worktree: path, ...(Object.keys(picked).length ? { upstreams: picked } : {}), ...(Object.keys(parameters).length ? { parameters } : {}) })
      setResult(run)
      started(run)
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : 'Başlatılamadı'
      if (shown.current) setError(message)
      else failed?.(`${command.name}: ${message}`)
    } finally {
      sending.current = false
      setSubmitting(false)
    }
  }

  const option = 'flex cursor-pointer items-start gap-2.5 border-b border-line-soft px-3 py-2 last:border-b-0 hover:bg-hover has-[:disabled]:cursor-default has-[:disabled]:opacity-60'
  return <>
    <button type="button" className={modalScrim} aria-label="Worktree penceresini kapat" onClick={close} />
    <form className={cn(modalShell, 'w-[min(560px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="worktree-title" data-testid="worktree-dialog" onSubmit={submit} noValidate>
      <ModalClose />
      <span className={cn(modalIcon, modalIconSafe)}><GitBranch /></span>
      <h2 className={cn(modalTitle, '[overflow-wrap:anywhere]')} id="worktree-title">Worktree'den başlat: {command.name}</h2>
      {result ? <>
        <div className="grid gap-1 rounded-lg border border-green-border bg-green-soft p-3.5 text-[13px] text-strong" role="status">
          <strong className="[overflow-wrap:anywhere]">{result.worktree?.branch} başladı</strong>
          <span className="font-mono text-[14px]">{result.worktree?.ports.map(port => `localhost:${port.port}`).join(' · ')}</span>
          {result.worktree?.upstreams?.map(upstream => <small className="text-[12px] text-secondary" key={`${upstream.command_id}-${upstream.port}`}>{upstreamText(upstream, runs, commands)}</small>)}
        </div>
        <footer className={modalFoot}><button type="button" className={cn(button, buttonPrimary)} onClick={close} autoFocus>Kapat</button></footer>
      </> : <>
        <p className={modalCopy}>Servis seçilen worktree'den ayrı bir portta başlar; ana çalışma etkilenmez. Veritabanı, Redis indeksi ve kuyruklar ana servisle ortaktır.</p>
        <fieldset className="m-0 mt-4 min-w-0 border-0 p-0" disabled={submitting}>
          <legend className="p-0 text-[13px] font-semibold text-secondary">Worktree</legend>
          {!list ? !error && <p className="mb-0 text-[13px] text-muted">Worktree'ler okunuyor…</p> : <div className="mt-1.5 max-h-[240px] overflow-auto rounded-lg border border-line">
            {list.map(worktree => {
              const running = runningAt(worktree)
              return <label className={option} key={worktree.path}>
                <input className="mt-1" type="radio" name="worktree" value={worktree.path} checked={path === worktree.path} disabled={!!running} onChange={() => setPath(worktree.path)} autoFocus={worktree.path === firstFree} />
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="flex min-w-0 flex-wrap items-center gap-x-2"><strong className="font-mono text-[13px] text-strong [overflow-wrap:anywhere]">{worktree.branch}</strong>{worktree.main && <span className="rounded bg-chip px-1.5 text-[11px] text-muted">ana checkout</span>}{running && <span className="text-[12px] text-amber-text">çalışıyor ({ports(running)})</span>}</span>
                  <small className="truncate text-[11px] text-faint" title={worktree.path}>{worktree.path}</small>
                </span>
              </label>
            })}
          </div>}
          {upstreams.map(upstream => <div className="mt-3 flex flex-col gap-1.5" key={upstream.id}>
            <label className="text-[13px] font-semibold text-secondary" htmlFor={`worktree-upstream-${upstream.id}`}>{upstream.name}</label>
            <select id={`worktree-upstream-${upstream.id}`} className={cn(field, fieldSmall, 'w-full', upstream.stale && 'border-red-border')} value={upstream.value} onChange={event => {
              const run = upstream.options.find(item => item.id === event.target.value)
              setChosen(current => ({ ...current, [upstream.id]: run && { runID: run.id, path: run.worktree!.path } }))
            }}>
              {upstream.stale && <option value={STALE} disabled>Seçilen çalışma durdu</option>}
              <option value="">Ortak servis (:{upstream.base})</option>
              {upstream.options.map(run => <option key={run.id} value={run.id}>{run.worktree!.branch} (:{run.worktree!.ports.find(port => port.base === upstream.base)!.port})</option>)}
            </select>
            {upstream.stale && <p className="m-0 text-[12px] text-red-text" role="alert">Seçilen {upstream.name} çalışması durdu; yeniden seçin.</p>}
          </div>)}
          {!!command.parameters?.length && <div className="mt-3 grid gap-3 rounded-lg border border-line p-3.5">
            {command.parameters.map(parameter => <ParameterField key={parameter.key} id={`worktree-${parameter.key}`} parameter={parameter} value={values[parameter.key] ?? ''} turkish onChange={value => { setValues(current => ({ ...current, [parameter.key]: value })); setTouched(current => new Set(current).add(parameter.key)) }} />)}
          </div>}
        </fieldset>
        {error && <p className="mt-3 mb-0 max-h-[180px] overflow-auto rounded-md border border-red-border bg-red-soft px-3 py-2 text-[12px] whitespace-pre-wrap text-red-text [overflow-wrap:anywhere]" role="alert">{error}</p>}
        {submitting && <p className="mt-3 mb-0 text-[12px] text-muted" role="status">Başlatılıyor; ön denetim bir dakika sürebilir. Pencereyi kapatmak isteği iptal etmez.</p>}
        <footer className={modalFoot}>
          <button type="button" className={button} onClick={close}>İptal</button>
          <button type="submit" className={cn(button, buttonPrimary)} disabled={!selectable || stale || submitting}>{submitting ? 'Başlatılıyor…' : 'Başlat'}</button>
        </footer>
      </>}
    </form>
  </>
}
