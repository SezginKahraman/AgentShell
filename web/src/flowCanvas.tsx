import { Clock, Plus, Send, X } from 'lucide-react'
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import type { FocusEvent, KeyboardEvent, ReactNode } from 'react'
import { centreOn, firstView, fitFlows, layoutFlows, type Box, type Lane, type LaneSpec } from './flowLayout'
import { addButton, addKey, AddSection, BUILTIN_HINT, canAddAfter, canPause, EmptyOwn, FlowDecision, FlowFooter, ModeSwitch, MODE_HINT, newStep, NewFlow, Picker, PrivateTag, resultText, RunnerWarning, Spinner, StepNote, StepTools, useStepEdit, whenText, Outcome } from './flowParts'
import type { Actions } from './flowParts'
import { effortName } from './labels'
import { keep, recall } from './places'
import type { Flow, FlowList, Watcher } from './types'
import { cn, iconButtonGhost } from './ui'
import { usePanZoom, ZoomToolbar, type GraphView } from './usePanZoom'
import { problemOf, stateOf } from './watchers'

const VIEW_KEY = 'agentshell.flows.view'
const DOT_GAP = 22

const readView = (): GraphView | null => {
  try {
    const view = JSON.parse(window.localStorage.getItem(VIEW_KEY) ?? 'null') as GraphView | null
    return view && [view.x, view.y, view.z].every(Number.isFinite) ? view : null
  } catch { return null }
}

// Modelin ağırlığı düğümün üst şeridinden de okunur; adı seçim kutusunda her zaman yazar.
const toneOf = (model: string) => model.includes('haiku') ? 'bg-teal' : model.includes('sonnet') ? 'bg-blue' : model.includes('opus') ? 'bg-purple' : model.includes('fable') ? 'bg-pink' : 'bg-line-strong'

const laneSpec = (flow: Flow): LaneSpec => ({ name: flow.name, when: !!whenText(flow), result: !!resultText(flow), canAdd: flow.steps.map((_, index) => canAddAfter(flow, index)) })

const boxStyle = (box: Box) => ({ left: box.x, top: box.y, width: box.width, height: box.height })

// Seçim paneldekini söyler: adım verilmezse akışın kendisi. nonce aynı adımın panelini yeniden kurdurur.
interface Selection { flow: string; step?: string; nonce: number }

interface Shared { data: FlowList; actions: Actions }

function StepNode({ flow, index, box, data, actions, selected, onOpen }: Shared & { flow: Flow; index: number; box: Box; selected: boolean; onOpen: () => void }) {
  const step = flow.steps[index], added = !!flow.builtin && !step.fixed
  const edit = useStepEdit(flow, step.id, change => actions.save(flow.name, change))
  return <div className={cn('absolute cursor-pointer rounded-xl border bg-surface shadow-card hover:border-line-strong', added ? 'border-dashed border-line-strong' : 'border-line', selected && 'ring-2 ring-accent')} style={boxStyle(box)} data-testid="flow-step" data-node={`${flow.name}/${step.id}`} data-reveal title={added ? 'eklediğin adım' : undefined}
    onClick={event => { if (step.id && !(event.target as Element).closest('select, label')) onOpen() }}>
    <span aria-hidden="true" className={cn('absolute inset-x-0 top-0 h-1.5 rounded-t-[11px]', toneOf(step.model))} />
    <button type="button" className="flex w-full cursor-pointer items-start gap-2 border-0 bg-transparent px-3 pt-3.5 pb-1.5 text-left focus-visible:outline-2 focus-visible:outline-blue" aria-pressed={selected} aria-label={`${index + 1}. adım: ${step.title}`} title={step.title} disabled={!step.id}>
      <span aria-hidden="true" className="flex size-6 shrink-0 items-center justify-center rounded-full bg-inset text-[13px] font-bold text-secondary">{index + 1}</span>
      <span className="line-clamp-2 min-h-10 min-w-0 flex-1 pt-0.5 text-[14px] leading-5 font-bold text-strong [overflow-wrap:anywhere]">{step.title}</span>
    </button>
    <div className="flex flex-col gap-1 px-3"><Picker compact step={step} models={data.models} efforts={data.efforts} disabled={!step.id} onPick={value => void edit.patch(value)} /></div>
    {edit.outcome && <div className={cn('absolute z-10 rounded-md border px-2 py-0.5', edit.outcome.error ? 'top-full left-0 mt-1 w-full border-red-border bg-red-soft' : '-top-3 right-2 border-green-border bg-surface')}><Outcome value={edit.outcome} /></div>}
  </div>
}

function EndNode({ box, icon, name, text, onOpen }: { box: Box; icon: ReactNode; name: string; text: string; onOpen: () => void }) {
  return <button type="button" className="absolute flex cursor-pointer flex-col justify-center gap-1 overflow-hidden rounded-2xl border border-line bg-inset px-3 text-left hover:border-line-strong focus-visible:outline-2 focus-visible:outline-blue" style={boxStyle(box)} title={text} data-reveal onClick={onOpen}>
    <span className="flex items-center gap-1.5 text-[13px] leading-4 font-semibold text-muted [&_svg]:size-4 [&_svg]:shrink-0">{icon}{name}</span>
    <span className="line-clamp-3 text-[13px] leading-[18px] font-semibold text-strong">{text}</span>
  </button>
}

function LaneView({ lane, flow, watcher, now, selection, flash, data, actions, onOpen, onAdd }: Shared & { lane: Lane; flow: Flow; watcher?: Watcher; now: number; selection: Selection | null; flash: boolean; onOpen: (step?: string) => void; onAdd: (flow: Flow, step: Flow['steps'][number]) => void }) {
  const arrow = useId().replace(/[^a-zA-Z0-9]/g, '')
  const titleID = `flow-title-${flow.name}`
  const mine = selection?.flow === flow.name ? selection : null
  const trying = !!flow.trial && !flow.trial.at
  return <section id={`flow-${flow.name}`} className={cn('absolute rounded-xl', flash && 'bg-green-soft outline-2 outline-offset-8 outline-accent outline-solid')} style={boxStyle(lane)} aria-labelledby={titleID} data-testid={`flow-${flow.name}`}>
    <header className="absolute top-0 left-0 flex h-9 items-center gap-2.5 whitespace-nowrap" data-node={`${flow.name}/`}>
      <h3 id={titleID} className="m-0 text-[17px] leading-6 font-bold"><button type="button" className={cn('max-w-[340px] cursor-pointer truncate rounded-md border-0 bg-transparent px-1 py-0.5 align-middle font-bold text-strong hover:bg-hover focus-visible:outline-2 focus-visible:outline-blue', mine && !mine.step && 'bg-selected')} aria-pressed={!!mine && !mine.step} title={flow.title} onClick={() => onOpen()}>{flow.title}</button></h3>
      {flow.proposal && <button type="button" className="h-8 cursor-pointer rounded-full border border-amber-border bg-amber-soft px-3 text-[13px] font-bold text-amber-text hover:border-amber focus-visible:outline-2 focus-visible:outline-blue" onClick={() => onOpen()}>Ajan değişiklik önerdi</button>}
      {canPause(flow) && <ModeSwitch compact flow={flow} actions={actions} />}
      {flow.private && <PrivateTag />}
      {watcher && <span className={cn('text-[13px]', problemOf(watcher, now) ? 'font-semibold text-amber-text' : 'text-muted')} data-testid="flow-state">{stateOf(watcher, now)}</span>}
    </header>
    <svg aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-visible" width={lane.width} height={lane.height}>
      <defs><marker id={arrow} markerWidth="9" markerHeight="9" refX="8" refY="4.5" orient="auto" markerUnits="userSpaceOnUse"><path d="M0 0 L9 4.5 L0 9 Z" className="fill-faint" /></marker></defs>
      {lane.links.map(link => <path key={link.from} d={`M ${link.from} ${lane.middle} C ${link.from + 24} ${lane.middle}, ${link.to - 24} ${lane.middle}, ${link.to - 1} ${lane.middle}`} fill="none" strokeWidth={2} className="stroke-faint" markerEnd={link.arrow ? `url(#${arrow})` : undefined} />)}
    </svg>
    {lane.nodes.map(node => {
      if (node.kind === 'when') return <EndNode key="when" box={node} icon={<Clock aria-hidden="true" />} name="Ne zaman" text={whenText(flow)} onOpen={() => onOpen()} />
      if (node.kind === 'result') return <EndNode key="result" box={node} icon={trying ? <Spinner /> : <Send aria-hidden="true" />} name={trying ? 'Sonuç · deneniyor' : 'Sonuç'} text={resultText(flow)} onOpen={() => onOpen()} />
      const step = flow.steps[node.index], plus = lane.plus.find(item => item.after === node.index)
      // + düğümün hemen ardında çizilir: klavye sırası da soldan sağadır.
      return <div key={step.id || `new-${node.index}`} className="contents">
        <StepNode flow={flow} index={node.index} box={node} data={data} actions={actions} selected={!!mine && mine.step === step.id} onOpen={() => onOpen(step.id)} />
        {plus && <button type="button" className="absolute flex size-7 cursor-pointer items-center justify-center rounded-full border border-line-strong bg-surface p-0 text-secondary shadow-card hover:border-accent hover:text-green-strong focus-visible:outline-2 focus-visible:outline-blue disabled:cursor-not-allowed disabled:opacity-50 [&_svg]:size-4" style={{ left: plus.x - 14, top: lane.middle - 14 }} aria-label={`${step.title} adımından sonra adım ekle`} title="Adım ekle" disabled={!step.id} data-reveal onClick={() => onAdd(flow, step)}><Plus aria-hidden="true" /></button>}
      </div>
    })}
  </section>
}

function StepPanel({ flow, index, data, actions }: Shared & { flow: Flow; index: number }) {
  const step = flow.steps[index]
  const edit = useStepEdit(flow, step.id, change => actions.save(flow.name, change))
  const model = data.models.find(item => item.id === step.model)?.name ?? step.model
  return <>
    <div>
      <p className="m-0 text-[13px] leading-5 text-muted">{flow.title} · {index + 1}. adım{flow.builtin && !step.fixed && ' · eklediğin adım'}</p>
      <h2 className="m-0 text-[18px] leading-7 font-bold [overflow-wrap:anywhere]">{step.title}</h2>
      <p className="m-0 flex items-center gap-1.5 text-[13px] leading-5 text-secondary"><span aria-hidden="true" className={cn('size-2.5 rounded-full', toneOf(step.model))} />{model}, düşünme {effortName(step.effort).toLocaleLowerCase('tr')}</p>
    </div>
    <StepNote flow={flow} step={step} edit={edit} full />
    <div className="flex items-center gap-1 empty:hidden"><StepTools flow={flow} index={index} edit={edit} horizontal /></div>
    <Outcome value={edit.outcome} />
    {canAddAfter(flow, index) && <AddSection flow={flow} step={step} models={data.models} efforts={data.efforts} edit={edit}>{open => <div>{addButton(flow, step, open)}</div>}</AddSection>}
  </>
}

function FlowPanel({ flow, data, actions, watcher, now }: Shared & { flow: Flow; watcher?: Watcher; now: number }) {
  const ends = [whenText(flow), resultText(flow)].filter(Boolean).join(' · ')
  return <>
    <div className="flex flex-col items-start gap-1">
      <h2 className="m-0 text-[18px] leading-7 font-bold [overflow-wrap:anywhere]">{flow.title}</h2>
      {flow.private && <PrivateTag />}
      {ends && <p className="m-0 text-[14px] leading-5 text-secondary">{ends}</p>}
      {watcher && <p className={cn('m-0 text-[14px] leading-5', problemOf(watcher, now) ? 'text-amber-text' : 'text-muted')}>{stateOf(watcher, now)}</p>}
      {!flow.builtin && MODE_HINT[flow.mode ?? ''] && <p className="m-0 text-[14px] leading-5 text-muted">{MODE_HINT[flow.mode ?? '']}</p>}
    </div>
    <FlowDecision flow={flow} models={data.models} actions={actions} />
    <FlowFooter flow={flow} models={data.models} actions={actions} />
  </>
}

const heading = 'm-0 text-[20px] leading-7 font-bold'

// FlowCanvas akışları nokta ızgaralı, kaydırılan ve yakınlaşan bir tuvalde gösterir; seçilenin ayrıntısı sağdaki sütundadır.
export function FlowCanvas({ data, flows, actions, watchers, creating, setCreating, onTell }: Shared & { flows: Flow[]; watchers?: Watcher[]; creating: boolean; setCreating: (value: boolean) => void; onTell: () => void }) {
  const viewport = useRef<HTMLDivElement>(null)
  const aside = useRef<HTMLElement>(null)
  const opener = useRef<HTMLElement | null>(null)
  const pressing = useRef(false)
  const { view, setView, areaSize, zoomBy, handlers } = usePanZoom(viewport, { enabled: true, wheelPans: true, ignore: '[data-graph-toolbar], select, input, textarea' })
  const [selection, setSelection] = useState<Selection | null>(null)
  const [wanted, setWanted] = useState('')
  const [flash, setFlash] = useState('')
  const [now, setNow] = useState(Date.now)
  const [placed, setPlaced] = useState(false)
  const clusters = [flows.filter(flow => flow.builtin), flows.filter(flow => !flow.builtin)]
  const layout = layoutFlows(clusters.map(list => list.map(laneSpec)))
  const fit = () => { const area = areaSize(); if (area) setView(fitFlows(layout, area)) }

  // Açılışta bu tarayıcıdaki son görünüm, yoksa okunaklı ilk görünüm; ?flow= ile gelinen akış ortalanır.
  useLayoutEffect(() => {
    const area = areaSize(), saved = readView()
    const start = saved ?? (area ? firstView(layout, area) : { x: 0, y: 0, z: 1 })
    const lane = layout.lanes.find(item => item.name === new URLSearchParams(window.location.search).get('flow'))
    setView(lane && area ? centreOn(lane, start.z, area) : start)
    if (lane) setFlash(lane.name)
    setPlaced(true)
  }, [])
  // Yerleşmeden önceki boş görünüm yazılmaz.
  useEffect(() => {
    if (!placed) return
    try { window.localStorage.setItem(VIEW_KEY, JSON.stringify(view)) } catch { /* depolama kapalı olabilir */ }
  }, [view, placed])
  // Yeni kurulan akış listeye girince ortalanır.
  useEffect(() => {
    const lane = layout.lanes.find(item => item.name === wanted), area = areaSize()
    if (!lane) return
    if (area) setView(current => centreOn(lane, current.z, area))
    setFlash(wanted); setWanted('')
  }, [wanted, layout.lanes.length])
  useEffect(() => {
    if (!flash) return
    const timer = window.setTimeout(() => setFlash(''), 2500)
    return () => window.clearTimeout(timer)
  }, [flash])
  useEffect(() => { const timer = window.setInterval(() => setNow(Date.now()), 30_000); return () => window.clearInterval(timer) }, [])

  // reveal öğeyi görünür alana kaydırır; üstte araç çubuğuna yer bırakır.
  const reveal = (element: Element) => {
    const area = viewport.current!.getBoundingClientRect(), box = element.getBoundingClientRect()
    const shift = (start: number, end: number, min: number, max: number) => start < min ? min - start : end > max ? Math.max(max - end, min - start) : 0
    const dx = shift(box.left, box.right, area.left + 16, area.right - 16), dy = shift(box.top, box.bottom, area.top + 52, area.bottom - 16)
    if (dx || dy) setView(current => ({ ...current, x: current.x + dx, y: current.y + dy }))
  }

  const selected = flows.find(flow => flow.name === selection?.flow)
  const stepIndex = selected && selection?.step ? selected.steps.findIndex(step => step.id === selection.step) : -1
  const open = (flow: string, step?: string) => {
    opener.current = document.activeElement as HTMLElement | null
    setCreating(false)
    setSelection({ flow, step, nonce: Date.now() })
  }
  const close = () => { setCreating(false); setSelection(null); opener.current?.focus() }
  const add = (flow: Flow, step: Flow['steps'][number]) => {
    const key = addKey(flow, step.id)
    keep(key, recall(key, null) ?? newStep(flow, data.models))
    open(flow.name, step.id)
  }
  const shown = creating || (!!selected && (!selection?.step || stepIndex >= 0))
  const panelKey = creating ? 'new' : shown ? `${selection!.flow}/${selection!.step ?? ''}/${selection!.nonce}` : ''
  useEffect(() => {
    if (!panelKey) return
    const target = !creating && viewport.current?.querySelector(`[data-node="${selection!.flow}/${selection!.step ?? ''}"]`)
    if (target) reveal(target)
    if (!aside.current?.contains(document.activeElement)) aside.current?.focus({ preventScroll: true })
    const onKey = (event: globalThis.KeyboardEvent) => { if (event.key === 'Escape' && !event.defaultPrevented && !document.querySelector('.modal-scrim')) close() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [panelKey])

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if ((event.target as Element).closest('input, textarea, select') || event.metaKey || event.ctrlKey) return
    const pan: Record<string, [number, number]> = { ArrowLeft: [80, 0], ArrowRight: [-80, 0], ArrowUp: [0, 80], ArrowDown: [0, -80] }
    if (event.key === '+' || event.key === '=') zoomBy(1.25)
    else if (event.key === '-') zoomBy(0.8)
    else if (event.key === '0') fit()
    else if (event.target === event.currentTarget && pan[event.key]) setView(current => ({ ...current, x: current.x + pan[event.key][0], y: current.y + pan[event.key][1] }))
    else return
    event.preventDefault()
  }
  // Odaklanan düğüm görünür alana kaydırılır. Fareyle basınca kaydırılmaz: tıklanan yer elin altından kaçmasın.
  const onFocusCapture = (event: FocusEvent<HTMLDivElement>) => {
    const el = viewport.current!
    el.scrollLeft = 0
    el.scrollTop = 0
    const target = event.target as Element
    // Araç çubuğu sahnenin parçası değildir.
    if (!pressing.current && target !== el && !target.closest('[data-graph-toolbar]')) reveal(target.closest('[data-reveal]') ?? target)
  }
  const onPointerDownCapture = () => {
    pressing.current = true
    window.addEventListener('pointerup', () => window.setTimeout(() => { pressing.current = false }, 0), { once: true })
  }
  const watcherOf = (name: string) => watchers?.find(item => item.name === name)
  const names = [{ id: 'flows-builtin', title: 'Nöbetçiler' }, { id: 'flows-own', title: 'Senin akışların' }]

  return <div className="flex min-h-[420px] flex-1">
    <div ref={viewport} tabIndex={0} role="region" aria-label="Akış tuvali" data-testid="flow-canvas" className="relative min-w-0 flex-1 cursor-grab touch-none overflow-hidden border-t border-line bg-raised select-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-blue active:cursor-grabbing"
      style={{ backgroundImage: 'radial-gradient(var(--line-strong) 1px, transparent 1.5px)', backgroundSize: `${DOT_GAP * view.z}px ${DOT_GAP * view.z}px`, backgroundPosition: `${view.x}px ${view.y}px` }}
      {...handlers} onPointerDownCapture={onPointerDownCapture} onKeyDown={onKeyDown} onFocusCapture={onFocusCapture}
      // Tuval yalnız dönüşümle kayar: tarayıcının kendi kaydırması (sayfada arama, odak) geri alınır.
      onScroll={event => { event.currentTarget.scrollLeft = 0; event.currentTarget.scrollTop = 0 }}>
      <ZoomToolbar testId="canvas" zoom={view.z} zoomBy={zoomBy} fit={fit} textClassName="text-[13px]" />
      <div className="absolute top-0 left-0 origin-top-left" style={{ width: layout.width, height: layout.height, transform: `translate(${view.x}px, ${view.y}px) scale(${view.z})` }} data-testid="flow-scene">
        {clusters.map((list, at) => {
          const { x, y, empty } = layout.headings[at], { id, title } = names[at]
          return <section key={id} aria-labelledby={id} className="contents">
            <div className="absolute whitespace-nowrap" style={{ left: x, top: y }}>
              <h2 id={id} className={heading}>{title}</h2>
              {at === 0 ? <p className="m-0 text-[14px] leading-5 text-muted">{BUILTIN_HINT}</p> : <RunnerWarning data={data} />}
            </div>
            {empty && (at === 0
              ? <p className="absolute m-0 flex items-center rounded-xl border-2 border-dashed border-line-strong p-4 text-[14px] text-muted" style={boxStyle(empty)}>Nöbetçiler çalışınca adımları burada görünür.</p>
              : <div className="absolute" style={boxStyle(empty)}><EmptyOwn className="h-full" onTell={onTell} onCreate={() => setCreating(true)} /></div>)}
            {list.map(flow => <LaneView key={flow.name} lane={layout.lanes.find(lane => lane.name === flow.name)!} flow={flow} watcher={watcherOf(flow.name)} now={now} selection={shown && !creating ? selection : null} flash={flash === flow.name} data={data} actions={actions} onOpen={step => open(flow.name, step)} onAdd={add} />)}
          </section>
        })}
      </div>
    </div>
    {shown && <aside ref={aside} tabIndex={-1} aria-label="Akış ayrıntısı" data-testid="flow-panel" className="relative flex w-[380px] shrink-0 flex-col gap-3 overflow-y-auto border-t border-l border-line bg-surface p-4 outline-none">
      <button type="button" className={cn(iconButtonGhost, 'absolute top-3 right-3')} aria-label="Paneli kapat" title="Kapat (Esc)" onClick={close}><X /></button>
      {creating
        ? <NewFlow models={data.models} efforts={data.efforts} taken={data.flows.map(flow => flow.name)} actions={actions} onClose={name => { setCreating(false); if (name) setWanted(name) }} />
        : <div key={panelKey} className="flex flex-col gap-3 [&>*:first-child]:pr-10">
          {selection!.step
            ? <StepPanel flow={selected!} index={stepIndex} data={data} actions={actions} />
            : <FlowPanel flow={selected!} data={data} actions={actions} watcher={watcherOf(selected!.name)} now={now} />}
        </div>}
    </aside>}
  </div>
}
