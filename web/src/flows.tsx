import { Plus, Sparkles } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { AgentRequest } from './agentRequest'
import { useMediaQuery } from './chatRail'
import { FlowCanvas } from './flowCanvas'
import { addButton, AddSection, BUILTIN_HINT, canAddAfter, canPause, EmptyOwn, FlowDecision, FlowFooter, ModeSwitch, MODE_HINT, NewFlow, Outcome, Picker, PrivateTag, resultText, RunnerWarning, small, StepNote, StepTools, useFlows, useStepEdit, whenText } from './flowParts'
import type { Actions, Change, FlowApi } from './flowParts'
import { PageActions } from './pageKit'
import type { Flow, FlowModel, Watcher } from './types'
import { button, buttonPrimary, card, cn } from './ui'

export { flowName, scheduleText } from './flowParts'
export type { FlowApi } from './flowParts'

// FLOW_REQUEST "Ajana anlat" ile açılan yeni sohbettir: cümleyi kullanıcı tamamlar.
export const FLOW_REQUEST: AgentRequest = { text: '', model: 'opus', unfinished: true, prompt: "Bana AgentShell'de yeni bir akış kur (save_flow aracıyla, önce gölgede, sonra try_flow ile dene ve sonucu göster). İstediğim: " }

// Tuval bu genişlikten itibaren açılır; daha dar ekranda akışlar alt alta listelenir.
export const CANVAS_QUERY = '(min-width: 880px)'

function StepRow({ flow, index, models, efforts, save }: { flow: Flow; index: number; models: FlowModel[]; efforts: string[]; save: (change: Change) => Promise<void> }) {
  const step = flow.steps[index], last = index === flow.steps.length - 1
  const edit = useStepEdit(flow, step.id, save)
  return <li className="relative flex gap-3 pb-4 last:pb-0" data-testid="flow-step">
    {!last && <span aria-hidden="true" className="absolute top-8 bottom-0 left-[13px] w-px bg-line" />}
    <span aria-hidden="true" className="flex size-7 shrink-0 items-center justify-center rounded-full border border-line bg-inset text-[14px] font-bold text-secondary">{index + 1}</span>
    <div className="flex min-w-0 flex-1 flex-col gap-1.5">
      <div className="flex min-h-7 items-start gap-2">
        <h4 className="m-0 min-w-0 flex-1 text-[15px] leading-7 font-bold [overflow-wrap:anywhere]">{step.title}{flow.builtin && !step.fixed && <span className="ml-2 text-[14px] font-normal text-muted">eklediğin adım</span>}</h4>
        <StepTools flow={flow} index={index} edit={edit} />
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <Picker step={step} models={models} efforts={efforts} disabled={!step.id} onPick={value => void edit.patch(value)} />
        <Outcome value={edit.outcome} />
      </div>
      <StepNote flow={flow} step={step} edit={edit} />
      {canAddAfter(flow, index) && <AddSection flow={flow} step={step} models={models} efforts={efforts} edit={edit}>{open => <div>{addButton(flow, step, open)}</div>}</AddSection>}
    </div>
  </li>
}

function FlowCard({ flow, models, efforts, actions }: { flow: Flow; models: FlowModel[]; efforts: string[]; actions: Actions }) {
  const titleID = `flow-title-${flow.name}`
  const ends = [whenText(flow), resultText(flow)].filter(Boolean).join(' · ')
  return <section id={`flow-${flow.name}`} className={cn(card, 'flex min-w-0 scroll-mt-4 flex-col gap-3 p-4')} aria-labelledby={titleID} data-testid={`flow-${flow.name}`}>
    <header className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h3 id={titleID} className="m-0 min-w-0 flex-1 text-[18px] leading-7 font-bold [overflow-wrap:anywhere]">{flow.title}</h3>
        {flow.builtin && flow.private && <PrivateTag />}
        {canPause(flow) && <ModeSwitch flow={flow} actions={actions} />}
      </div>
      {ends && <p className="m-0 text-[14px] leading-5 text-secondary">{ends}{!flow.builtin && flow.private && ' · Özel yazışmalarını da okur'}</p>}
      {!flow.builtin && MODE_HINT[flow.mode ?? ''] && <p className="m-0 text-[14px] leading-5 text-muted">{MODE_HINT[flow.mode ?? '']}</p>}
    </header>
    <FlowDecision flow={flow} models={models} actions={actions} />
    <ol className="m-0 list-none p-0">{flow.steps.map((step, index) => <StepRow key={step.id || `new-${index}`} flow={flow} index={index} models={models} efforts={efforts} save={change => actions.save(flow.name, change)} />)}</ol>
    <FlowFooter flow={flow} models={models} actions={actions} />
  </section>
}

const heading = 'm-0 text-[20px] leading-7 font-bold'
const empty = cn(card, 'm-0 p-4 text-[14px] leading-5 text-muted')

// FlowsPage nöbetçilerin ve kullanıcının akışlarını gösterir: geniş ekranda tuval, dar ekranda liste. refreshToken "flows" olayında artar; watchers
// nöbetçilerin son durumudur.
export function FlowsPage({ api, refreshToken, onTell, watchers }: { api: FlowApi; refreshToken: number; onTell: () => void; watchers?: Watcher[] }) {
  const { data, flows, error, actions } = useFlows(api, refreshToken)
  const [creating, setCreating] = useState(false)
  const wide = useMediaQuery(CANVAS_QUERY)
  const ready = !!data
  useEffect(() => {
    const name = !wide && ready && new URLSearchParams(window.location.search).get('flow')
    if (!name) return
    // Sayfa geçişinin başa kaydırması bittikten sonra.
    const timer = window.setTimeout(() => document.getElementById(`flow-${name}`)?.scrollIntoView?.({ block: 'start' }), 120)
    return () => window.clearTimeout(timer)
  }, [ready, wide])
  const builtin = flows?.filter(flow => flow.builtin) ?? [], own = flows?.filter(flow => !flow.builtin) ?? []
  const cards = (list: Flow[]) => list.map(flow => <FlowCard key={flow.name} flow={flow} models={data!.models} efforts={data!.efforts} actions={actions} />)
  return <>
    <PageActions>
      <button type="button" className={cn(button, buttonPrimary)} onClick={onTell}><Sparkles />Ajana anlat</button>
      <button type="button" className={button} disabled={!ready} onClick={() => setCreating(true)}><Plus />Yeni akış</button>
    </PageActions>
    {error && <div role="alert" className={cn('mb-4 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-red-border bg-red-soft px-4 py-2.5 text-[14px] text-red-text', wide && 'mx-6')}>{error}<button type="button" className={small} onClick={() => void actions.load()}>Tekrar dene</button></div>}
    {!ready ? !error && <p className={cn(empty, wide && 'mx-6')}>Yükleniyor…</p> : wide
      ? <FlowCanvas data={data} flows={flows!} actions={actions} watchers={watchers} creating={creating} setCreating={setCreating} onTell={onTell} />
      : <div className="mx-auto flex w-full max-w-[720px] flex-col gap-8">
        <section aria-labelledby="flows-builtin" className="flex flex-col gap-3">
          <div><h2 id="flows-builtin" className={heading}>Nöbetçiler</h2><p className="m-0 text-[14px] leading-5 text-muted">{BUILTIN_HINT}</p></div>
          {builtin.length ? cards(builtin) : <p className={empty}>Nöbetçiler çalışınca adımları burada görünür.</p>}
        </section>
        <section aria-labelledby="flows-own" className="flex flex-col gap-3">
          <h2 id="flows-own" className={heading}>Senin akışların</h2>
          <RunnerWarning data={data} />
          {creating && <NewFlow className={cn(card, 'p-4')} models={data.models} efforts={data.efforts} taken={data.flows.map(flow => flow.name)} actions={actions} onClose={() => setCreating(false)} />}
          {own.length ? cards(own) : !creating && <EmptyOwn onTell={onTell} onCreate={() => setCreating(true)} />}
        </section>
      </div>}
  </>
}
