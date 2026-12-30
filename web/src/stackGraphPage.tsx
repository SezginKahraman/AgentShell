import { useState } from 'react'
import { Link2, Play, RotateCcw, ScrollText, Settings2, Square } from 'lucide-react'
import { GraphCanvas } from './graph'
import { stateText, waitName } from './labels'
import { buildStackGraph, connectedStacks, neighbours } from './stackGraph'
import type { StackGraphMember } from './stackGraph'
import type { SavedCommand, Stack } from './types'
import { button, buttonDanger, buttonPrimary, buttonSmall, card, cn } from './ui'

// Yığın grafı sayfası (/stacks/{id}/graph): başlatma sırası katmanlı graf olarak tam genişlikte; bir üyeyi seçince yan panelde durumu, kimi beklediği, kimin onu beklediği,
// bekleme koşulu ve mevcut üye eylemleri görünür. Yan panelin altında "Connected stacks". Kenar düzenleme bu sayfada yok: Orchestration formu açılır.

export interface GraphMemberView extends StackGraphMember {
  command?: SavedCommand
  active: boolean
}

const toneText: Record<string, string> = { running: 'text-green-strong', pending: 'text-amber-text', failed: 'text-red-text', neutral: 'text-muted' }
const stateTone = (state: string) => {
  const value = state.replaceAll(' ', '_')
  if (['running', 'ready', 'listening', 'external_verified'].includes(value)) return 'running'
  if (['failed', 'killed', 'unhealthy'].includes(value)) return 'failed'
  if (['starting', 'stopping', 'waiting', 'checking', 'partial', 'degraded', 'restarting'].includes(value)) return 'pending'
  return 'neutral'
}

const RELATION_TEXT = { prerequisite: 'Önkoşul · önce çalışmalı', dependent: 'Bu yığına bağımlı', shares: 'Ortak üye' } as const

export function StackGraphPage({ stack, stacks, members, busy, accepting, onOpenGraph, onOpenLauncher, onStackAction, onMemberAction, onOrchestration, nameOf }: {
  stack: Stack
  stacks: Stack[]
  members: GraphMemberView[]
  busy: boolean
  accepting: boolean
  onOpenGraph: (stackID: string) => void
  onOpenLauncher: (commandID: string) => void
  onStackAction: (action: 'start' | 'stop' | 'restart') => void
  onMemberAction: (command: SavedCommand, action: 'start' | 'stop' | 'restart') => void
  onOrchestration: () => void
  nameOf: (commandID: string) => string
}) {
  const [selectedID, setSelectedID] = useState('')
  const prerequisites = (stack.depends_on_stacks ?? []).map(edge => { const other = stacks.find(item => item.id === edge.stack_id); return { id: edge.stack_id, name: other?.name ?? edge.stack_id, wait_timeout_ms: edge.wait_timeout_ms, running: other?.running_count, total: other?.total_count } })
  const graph = buildStackGraph(members, prerequisites)
  const selected = members.find(member => member.id === selectedID)
  const around = selected ? neighbours(members, selected.id) : { waitsFor: [], neededBy: [] }
  const connected = connectedStacks(stack, stacks, nameOf)
  const up = stack.running_count ?? members.filter(member => member.active).length
  const total = stack.total_count ?? members.length
  const nodes = graph.nodes.map(node => node.id.startsWith('stack:')
    ? { ...node, onSelect: () => onOpenGraph(node.id.slice('stack:'.length)) }
    : { ...node, selected: node.id === selectedID, onSelect: () => setSelectedID(current => current === node.id ? '' : node.id) })
  const command = selected?.command
  const description = command?.description?.trim()
  return <div className="flex flex-col gap-5" data-testid="stack-graph-page">
    <header className="flex flex-wrap items-start justify-between gap-4">
      <div className="min-w-0 flex-[999_1_420px]">
        <div className="flex flex-wrap items-center gap-2.5"><h2 className="m-0 text-[28px] leading-9 font-bold tracking-[-0.01em]" data-testid="stack-graph-title">{stack.name}</h2><span lang="en" className="rounded bg-chip px-1.5 text-[11px] leading-[18px] font-bold tracking-[.04em] text-secondary uppercase">{stack.resolved_environment ?? stack.environment ?? 'local'}</span><span className="text-[14px] font-semibold text-muted" data-testid="stack-graph-count">{up}/{total} çalışıyor</span></div>
        {stack.description && <p className="mt-1 mb-0 max-w-[820px] truncate text-[13px] leading-[19px] text-muted" title={stack.description}>{stack.description}</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        <button type="button" className={button} data-testid="stack-graph-orchestration" onClick={onOrchestration}><Settings2 /> Orkestrasyon</button>
        <button type="button" className={cn(button, buttonPrimary)} data-testid="stack-graph-start-all" disabled={busy || !accepting} onClick={() => onStackAction('start')}><Play /> {up > 0 ? 'Eksikleri başlat' : `Tümünü başlat (${total})`}</button>
      </div>
    </header>
    <div className="grid items-start gap-5 @[960px]:grid-cols-[minmax(0,1fr)_minmax(300px,360px)]">
      <section className={cn(card, 'flex min-w-0 flex-col gap-3 overflow-hidden px-0 pt-0 pb-0')} aria-label="Bağımlılık grafı">
        <div className="flex flex-wrap items-center gap-x-5 gap-y-2 border-b border-line-soft px-[18px] py-3 text-[12px] leading-[18px] text-muted" aria-hidden="true">
          <strong className="text-[13px] text-strong">Başlatma sırası</strong>
          {prerequisites.length > 0 && <span className="flex items-center gap-1.5"><i className="w-[22px] border-t-2 border-dashed border-purple" />Önkoşul yığın</span>}
          <span className="flex items-center gap-1.5"><i className="w-[22px] border-t-2 border-muted" />Hazır olunca başlar</span>
          <span className="flex items-center gap-1.5"><i className="size-3 rounded-[3px] border-2 border-accent" />Seçili</span>
        </div>
        {graph.warnings.map(warning => <div key={warning} role="status" data-testid="stack-graph-warning" className="mx-[18px] rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[12px] text-amber-text">{warning}</div>)}
        <GraphCanvas testId="stack-graph" className="rounded-none border-0" ariaLabel="Yığın başlatma sırası grafı" nodes={nodes} edges={graph.edges} layerLabels={graph.layerLabels} options={{ nodeWidth: 196, nodeHeight: 64, gapMain: 72, gapCross: 18, padding: 32 }} />
      </section>
      <aside className="flex min-w-0 flex-col gap-5">
        <section className={cn(card, 'flex flex-col gap-3 px-5 py-5')} data-testid="stack-graph-panel">
          {selected ? <>
            <div className="flex items-center justify-between gap-2"><span className="text-[11px] font-bold tracking-[.04em] text-muted uppercase">Seçili üye</span><span className={cn('inline-flex items-center gap-1.5 text-[12px] font-semibold', toneText[stateTone(selected.state)])} data-testid="stack-graph-state"><i className="size-2 rounded-full bg-current" />{stateText(selected.state)}</span></div>
            <h3 className="m-0 text-[18px] leading-6 font-bold" data-testid="stack-graph-selected">{selected.name}</h3>
            {description && <p className="m-0 line-clamp-3 text-[13px] leading-[19px] text-muted" title={description}>{description}</p>}
            {!!command?.expected_ports?.length && <div className="flex flex-wrap gap-1.5">{command.expected_ports.map(port => <span key={port.port} className="rounded-full border border-line bg-chip px-2.5 py-0.5 text-[12px] text-secondary"><b className="font-mono">:{port.port}</b> {port.name}</span>)}</div>}
            <dl className="m-0 grid grid-cols-[96px_minmax(0,1fr)] gap-x-3 gap-y-2.5 text-[13px] [&_dd]:m-0 [&_dt]:text-muted">
              <dt>Beklediği</dt><dd className="flex flex-wrap gap-1.5" data-testid="stack-graph-waits">{around.waitsFor.length ? around.waitsFor.map(item => <button key={item.id} type="button" className="cursor-pointer rounded border border-line bg-chip px-1.5 text-[12px] text-secondary hover:border-line-strong" onClick={() => setSelectedID(item.id)}>{item.name}</button>) : <span className="text-muted">{prerequisites.length ? 'önkoşul yığınlar' : 'hiçbir şey (kök)'}</span>}</dd>
              <dt>Onu bekleyen</dt><dd className="flex flex-wrap gap-1.5" data-testid="stack-graph-needed">{around.neededBy.length ? around.neededBy.map(item => <button key={item.id} type="button" className="cursor-pointer rounded border border-line bg-chip px-1.5 text-[12px] text-secondary hover:border-line-strong" onClick={() => setSelectedID(item.id)}>{item.name}</button>) : <span className="text-muted">yok</span>}</dd>
              <dt>Bekleme koşulu</dt><dd data-testid="stack-graph-wait" className="font-mono text-[12px]">{waitName(selected.wait_for ?? 'spawn')} · {Math.round((selected.wait_timeout_ms ?? 30000) / 1000)} sn</dd>
              {command?.cwd && <><dt>Yol</dt><dd className="truncate font-mono text-[12px]" title={command.cwd}>{command.cwd}</dd></>}
            </dl>
            <div className="flex flex-wrap items-center gap-2" data-testid="stack-graph-actions">
              {command && !selected.active && <button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid="stack-graph-start" disabled={busy || !accepting} onClick={() => onMemberAction(command, 'start')}><Play /> {command.kind === 'task' ? 'Çalıştır' : 'Başlat'}</button>}
              {command && selected.active && <><button type="button" className={cn(button, buttonSmall, buttonDanger)} data-testid="stack-graph-stop" disabled={busy} onClick={() => onMemberAction(command, 'stop')}><Square /> Durdur</button><button type="button" className={cn(button, buttonSmall)} data-testid="stack-graph-restart" disabled={busy || !accepting} onClick={() => onMemberAction(command, 'restart')}><RotateCcw /> Yeniden başlat</button></>}
              <button type="button" className={cn(button, buttonSmall)} data-testid="stack-graph-logs" onClick={() => onOpenLauncher(selected.id)}><ScrollText /> Günlükler</button>
              <button type="button" className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline [&_svg]:size-3.5" data-testid="stack-graph-launcher" onClick={() => onOpenLauncher(selected.id)}><Link2 /> Kayıtlı komut</button>
            </div>
          </> : <div className="text-[13px] leading-[19px] text-muted" data-testid="stack-graph-panel-empty">Neyi beklediğini, onu neyin beklediğini ve hızlı eylemleri görmek için graftan bir üye seç.</div>}
        </section>
        <section className={cn(card, 'flex flex-col gap-1 px-5 py-5')} data-testid="stack-graph-connected">
          <h3 className="m-0 mb-1 text-[16px] leading-6 font-bold">Bağlantılı yığınlar</h3>
          {connected.length === 0 && <div className="text-[13px] text-muted" data-testid="stack-graph-connected-empty">Bu üyeleri kullanan ya da bu yığına bağımlı başka yığın yok.</div>}
          {connected.map(item => <button key={item.id} type="button" data-testid={`stack-graph-connected-${item.id}`} className="grid w-full cursor-pointer grid-cols-[minmax(0,1fr)_auto] items-center gap-3 border-0 border-t border-line-soft bg-transparent px-0 py-2.5 text-left text-inherit first:border-t-0 hover:bg-hover" onClick={() => onOpenGraph(item.id)}>
            <span className="flex min-w-0 flex-col"><span className="truncate text-[14px] font-semibold text-strong">{item.name}</span><span className="truncate text-[12px] text-muted">{item.relation === 'shares' ? `Ortak: ${item.shared.slice(0, 3).join(', ')}${item.shared.length > 3 ? ` +${item.shared.length - 3}` : ''}` : RELATION_TEXT[item.relation]}</span></span>
            <strong className="font-mono text-[13px] text-secondary">{item.up}/{item.total}</strong>
          </button>)}
        </section>
      </aside>
    </div>
  </div>
}
