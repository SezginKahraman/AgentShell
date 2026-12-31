import { ArrowDown, ArrowUp, ExternalLink, LoaderCircle, MoreHorizontal, Pencil, Play, Plus, Sparkles, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import type { AgentRequest } from './agentRequest'
import type { AgentShellApi } from './api/client'
import { effortName } from './labels'
import { PageActions } from './pageKit'
import { openPlace } from './places'
import { plainClick } from './plainClick'
import type { Flow, FlowList, FlowModel, FlowPatch, FlowProposal, FlowStep, FlowTrial } from './types'
import { button, buttonDanger, buttonPrimary, card, cn, field, iconButtonGhost, segmented, segmentItem, segmentItemActive } from './ui'
import { buildPath, parseLocation } from './workspace'

export type FlowApi = Pick<AgentShellApi, 'flows' | 'saveFlow' | 'deleteFlow' | 'tryFlow' | 'decideFlowProposal'>

// FLOW_REQUEST "Ajana anlat" ile açılan yeni sohbettir: cümleyi kullanıcı tamamlar.
export const FLOW_REQUEST: AgentRequest = { text: '', model: 'opus', unfinished: true, prompt: "Bana AgentShell'de yeni bir akış kur (save_flow aracıyla, önce gölgede, sonra try_flow ile dene ve sonucu göster). İstediğim: " }

const MODES = [['off', 'Kapalı'], ['shadow', 'Gölge'], ['live', 'Canlı']] as const
const MODE_HINT: Record<string, string> = { off: 'Kapalı: çalışmaz.', shadow: 'Gölge: bakar, kimseye bir şey göndermez.' }
const OUTPUTS = { lounge: "Meydan'a yazar", notify: 'Bildirim gönderir', reply: 'Onayına Slack cevabı koyar' }
const STEPS_MAX = 8

const small = cn(button, 'min-h-9 px-3 text-[14px] [&_svg]:size-4')
const control = cn(field, 'h-9 min-w-0 px-2 text-[14px]')
const textBox = cn(field, 'h-auto w-full resize-y py-2 text-[14px] leading-5')
const linkButton = 'inline-flex min-h-6 cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[14px] leading-5 font-semibold text-blue-text hover:underline disabled:cursor-not-allowed disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0'
const label = 'flex flex-col gap-1 text-[14px] font-semibold text-secondary'
const check = 'flex cursor-pointer items-center gap-2 text-[14px] text-strong'

const message = (reason: unknown, fallback = 'Kaydedilemedi') => reason instanceof Error ? reason.message : fallback

// scheduleText akışın ne zaman baktığını tek cümlede söyler.
export function scheduleText(flow: Pick<Flow, 'every_minutes' | 'at' | 'weekdays' | 'from' | 'to'>): string {
  const days = flow.weekdays ? 'Hafta içi' : 'Her gün'
  const times = flow.at ?? []
  if (times.length) return `${days} ${times.length > 1 ? `${times.slice(0, -1).join(', ')} ve ${times[times.length - 1]}` : times[0]}`
  const minutes = flow.every_minutes ?? 0
  const every = minutes % 60 ? `${minutes} dakikada bir` : minutes === 60 ? 'saatte bir' : `${minutes / 60} saatte bir`
  return `${days}${flow.from ? ` ${flow.from}-${flow.to} arası,` : ''} ${every}`
}

// flowName başlıktan adreste kullanılabilen, başka akışta olmayan bir ad türetir.
export function flowName(title: string, taken: string[]): string {
  const base = title.toLocaleLowerCase('tr').replaceAll('ı', 'i').normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/[^a-z0-9]+/g, '-').replace(/^-+/, '').slice(0, 27).replace(/-+$/, '') || 'akis'
  let name = base
  for (let next = 2; taken.includes(name); next++) name = `${base}-${next}`
  return name
}

type Change = (flow: Flow) => FlowPatch

// useFlows listeyi tutar ve yazar. Okuma ve yazma tek sıradadır: her yazma bir öncekinin yanıtından yola çıkar, eski bir liste yeni kaydın üstüne düşmez.
function useFlows(api: FlowApi, refreshToken: number) {
  const [data, setData] = useState<FlowList>()
  const [pending, setPending] = useState<{ name: string; change: Change }[]>([])
  const [error, setError] = useState('')
  const latest = useRef<FlowList>(undefined)
  const queue = useRef<Promise<unknown>>(Promise.resolve())
  const actions = useMemo(() => {
    const show = (next: FlowList) => { latest.current = next; setData(next) }
    const inTurn = <T,>(job: () => Promise<T>) => { const next = queue.current.then(job); queue.current = next.catch(() => undefined); return next }
    const read = async () => { try { show(await api.flows()); setError('') } catch (reason) { setError(message(reason, 'Akışlar okunamadı')) } }
    const write = async (job: () => Promise<Flow>) => {
      try {
        const saved = await job(), list = latest.current!
        show({ ...list, flows: list.flows.some(flow => flow.name === saved.name) ? list.flows.map(flow => flow.name === saved.name ? saved : flow) : [...list.flows, saved] })
      } catch (reason) {
        if ((reason as { status?: number }).status === 409) await read()
        throw reason
      }
    }
    return {
      load: () => inTurn(read),
      save: (name: string, change: Change) => {
        const entry = { name, change }
        setPending(list => [...list, entry])
        return inTurn(async () => {
          try {
            const base = latest.current?.flows.find(flow => flow.name === name)
            if (!base) throw new Error('Bu akış artık yok.')
            await write(() => api.saveFlow(name, { ...change(base), seen: base.updated_at }))
          } finally { setPending(list => list.filter(item => item !== entry)) }
        })
      },
      create: (name: string, patch: FlowPatch) => inTurn(() => write(() => api.saveFlow(name, patch))),
      tryOnce: (name: string) => inTurn(() => write(() => api.tryFlow(name))),
      decide: (name: string, accept: boolean, seen: string) => inTurn(() => write(() => api.decideFlowProposal(name, accept, seen))),
      remove: (name: string) => inTurn(async () => { await api.deleteFlow(name); await read() }),
    }
  }, [api])
  useEffect(() => { void actions.load() }, [actions, refreshToken])
  // Ekranda bekleyen değişiklikler de görünür; yazılamayan kendiliğinden eski değerine döner.
  const flows = data?.flows.map(flow => pending.reduce((shown, item) => item.name === shown.name ? { ...shown, ...item.change(shown) } as Flow : shown, flow))
  return { data, flows, error, actions }
}
type Actions = ReturnType<typeof useFlows>['actions']

// useOutcome bir yazmanın sonucudur: "Kaydedildi" kısa süre görünür, hata bir sonraki denemeye kadar kalır.
function useOutcome() {
  const [outcome, setOutcome] = useState<{ error?: string }>()
  useEffect(() => {
    if (!outcome || outcome.error) return
    const timer = window.setTimeout(() => setOutcome(undefined), 2500)
    return () => window.clearTimeout(timer)
  }, [outcome])
  const report = async (work: Promise<unknown>) => {
    setOutcome(undefined)
    try { await work; setOutcome({}); return true } catch (reason) { setOutcome({ error: message(reason) }); return false }
  }
  return [outcome, report] as const
}

function Outcome({ value }: { value?: { error?: string } }) {
  if (!value) return null
  return value.error ? <span role="alert" className="basis-full text-[14px] leading-5 text-red-text [overflow-wrap:anywhere]">{value.error}</span> : <span role="status" className="text-[14px] leading-5 font-semibold text-green-strong">Kaydedildi</span>
}

// useDraft açık bir düzenleyicinin yazdığıdır. Düzenlenen değer o arada başka yerden değiştiyse ilk Kaydet yazmaz, haber verir.
function useDraft<T>(current: T) {
  const [state, setState] = useState<{ draft: T; base: string; clash?: boolean }>()
  return {
    draft: state?.draft,
    clash: !!state?.clash,
    open: () => setState({ draft: current, base: JSON.stringify(current) }),
    close: () => setState(undefined),
    change: (draft: T) => setState(value => value && { ...value, draft }),
    // take yazılabileceğini söyler.
    take: () => {
      const now = JSON.stringify(current)
      if (!state || now === state.base) return true
      setState({ ...state, base: now, clash: true })
      return false
    },
  }
}

const CLASH = 'Bu arada başka yerden değişti. Yazdığın duruyor; yeniden Kaydet dersen onun yerine geçer.'

// Dar ekranda iki seçim alt alta gelir: adları ve kutuları hizalı durur.
const pickerLabel = 'flex items-center gap-1.5 text-[14px] text-muted'
const pickerName = 'max-[520px]:w-[68px]'
const pickerSelect = cn(control, 'max-[520px]:w-36')

function Picker({ step, models, efforts, disabled, onPick }: { step: Pick<FlowStep, 'title' | 'model' | 'effort'>; models: FlowModel[]; efforts: string[]; disabled?: boolean; onPick: (patch: Partial<FlowStep>) => void }) {
  return <>
    <label className={pickerLabel}><span className={pickerName}>Model</span>
      <select className={pickerSelect} aria-label={`${step.title}: model`} value={step.model} disabled={disabled} onChange={event => onPick({ model: event.target.value })}>{models.map(model => <option key={model.id} value={model.id}>{model.name}</option>)}</select>
    </label>
    <label className={pickerLabel}><span className={pickerName}>Düşünme</span>
      <select className={pickerSelect} aria-label={`${step.title}: düşünme düzeyi`} value={step.effort} disabled={disabled} onChange={event => onPick({ effort: event.target.value })}>{efforts.map(effort => <option key={effort} value={effort}>{effortName(effort)}</option>)}</select>
    </label>
  </>
}

function StepRow({ flow, index, models, efforts, save }: { flow: Flow; index: number; models: FlowModel[]; efforts: string[]; save: (change: Change) => Promise<void> }) {
  const step = flow.steps[index], last = index === flow.steps.length - 1
  const [outcome, report] = useOutcome()
  const editor = useDraft(step.instruction ?? '')
  const [saving, setSaving] = useState(false)
  const [adding, setAdding] = useState(false)
  const [added, setAdded] = useState({ title: '', model: '', effort: 'medium', instruction: '' })
  // Kimliği henüz gelmemiş adım yazılıyordur.
  const unsaved = !step.id
  const own = !flow.builtin
  // Yerleşikte yeni adım yalnız açık adımın ve arkasına eklenenlerin sonuna gelir.
  const anchor = flow.steps.slice(0, index + 1).reverse().find(item => item.fixed)
  const canAdd = own || (!!anchor?.open && (last || !!flow.steps[index + 1].fixed))
  const noteName = step.fixed ? 'Ek not' : 'Yönerge'
  const steps = (change: (list: FlowStep[]) => FlowStep[]) => report(save(current => ({ steps: change(current.steps) })))
  const patch = (value: Partial<FlowStep>) => steps(list => list.map(item => item.id === step.id ? { ...item, ...value } : item))
  const move = (by: -1 | 1) => steps(list => {
    const from = list.findIndex(item => item.id === step.id), to = from + by
    if (from < 1 || to < 1 || to >= list.length) return list
    const next = [...list]
    ;[next[from], next[to]] = [next[to], next[from]]
    return next
  })
  const submitNote = async (event: FormEvent) => {
    event.preventDefault()
    if (!editor.take()) return
    setSaving(true)
    if (await patch({ instruction: editor.draft!.trim() })) editor.close()
    setSaving(false)
  }
  const openAdd = () => {
    setAdded(flow.builtin ? { title: 'Kontrol', model: modelOf(models, 'sonnet'), effort: 'medium', instruction: 'Önceki sonucu denetle, yanlış ya da eksik yeri düzelt.' } : { title: '', model: modelOf(models, 'sonnet'), effort: 'medium', instruction: '' })
    setAdding(true)
  }
  const submitAdd = async (event: FormEvent) => {
    event.preventDefault()
    setAdding(false)
    const next: FlowStep = { ...added, id: '', title: added.title.trim(), instruction: added.instruction.trim() }
    // Form kapanır; yazılamazsa yazılanla yeniden açılır.
    const ok = await steps(list => { const at = list.findIndex(item => item.id === step.id), end = at < 0 ? list.length : at + 1; return [...list.slice(0, end), next, ...list.slice(end)] })
    if (!ok) setAdding(true)
  }
  return <li className="relative flex gap-3 pb-4 last:pb-0" data-testid="flow-step">
    {!last && <span aria-hidden="true" className="absolute top-8 bottom-0 left-[13px] w-px bg-line" />}
    <span aria-hidden="true" className="flex size-7 shrink-0 items-center justify-center rounded-full border border-line bg-inset text-[14px] font-bold text-secondary">{index + 1}</span>
    <div className="min-w-0 flex-1">
      <div className="flex min-h-7 items-start gap-2">
        <h4 className="m-0 min-w-0 flex-1 text-[15px] leading-7 font-bold [overflow-wrap:anywhere]">{step.title}{flow.builtin && !step.fixed && <span className="ml-2 text-[14px] font-normal text-muted">eklediğin adım</span>}</h4>
        {own && index > 0 && <>
          <button type="button" className={iconButtonGhost} aria-label={`${step.title}: yukarı taşı`} title="Yukarı taşı" disabled={unsaved || index === 1} onClick={() => void move(-1)}><ArrowUp /></button>
          <button type="button" className={iconButtonGhost} aria-label={`${step.title}: aşağı taşı`} title="Aşağı taşı" disabled={unsaved || last} onClick={() => void move(1)}><ArrowDown /></button>
        </>}
        {!step.fixed && (flow.builtin || index > 0) && <button type="button" className={iconButtonGhost} aria-label={`${step.title}: adımı sil`} title="Adımı sil" disabled={unsaved} onClick={() => void steps(list => list.filter(item => item.id !== step.id))}><Trash2 /></button>}
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-2">
        <Picker step={step} models={models} efforts={efforts} disabled={unsaved} onPick={value => void patch(value)} />
        <Outcome value={outcome} />
      </div>
      {editor.draft === undefined
        ? <div className="mt-1.5 flex min-w-0 items-baseline gap-2">
          <button type="button" className={linkButton} aria-expanded="false" aria-label={`${step.title}: ${noteName.toLocaleLowerCase('tr')}`} disabled={unsaved} onClick={editor.open}><Pencil aria-hidden="true" />{noteName}</button>
          {step.instruction && <span className="min-w-0 flex-1 truncate text-[14px] leading-5 text-muted">{step.instruction}</span>}
        </div>
        : <form className="mt-2 flex flex-col gap-2 rounded-lg bg-inset p-3" onSubmit={event => void submitNote(event)}>
          <label className={label}>{noteName}
            <textarea autoFocus rows={4} maxLength={4000} required={!step.fixed} aria-label={`${step.title}: ${noteName.toLocaleLowerCase('tr')} metni`} className={textBox} value={editor.draft} onChange={event => editor.change(event.target.value)} />
          </label>
          {editor.clash && <p role="alert" className="m-0 text-[14px] leading-5 text-amber-text">{CLASH}</p>}
          <div className="flex gap-2"><button type="submit" className={cn(small, buttonPrimary)} disabled={saving}>Kaydet</button><button type="button" className={small} onClick={editor.close}>Vazgeç</button></div>
        </form>}
      {canAdd && flow.steps.length < STEPS_MAX && (adding
        ? <form className="mt-3 flex flex-col gap-2 rounded-lg border border-dashed border-line-strong p-3" aria-label="Yeni adım" onSubmit={event => void submitAdd(event)}>
          <label className={label}>Başlık<input autoFocus required maxLength={60} aria-label="Yeni adımın başlığı" className={cn(control, 'w-full')} value={added.title} onChange={event => setAdded({ ...added, title: event.target.value })} /></label>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2"><Picker step={{ ...added, title: 'Yeni adım' }} models={models} efforts={efforts} onPick={value => setAdded({ ...added, ...value })} /></div>
          <label className={label}>Ne yapacak<textarea required rows={3} maxLength={4000} aria-label="Yeni adımın yönergesi" className={textBox} value={added.instruction} onChange={event => setAdded({ ...added, instruction: event.target.value })} /></label>
          <div className="flex gap-2"><button type="submit" className={cn(small, buttonPrimary)}>Ekle</button><button type="button" className={small} onClick={() => setAdding(false)}>Vazgeç</button></div>
        </form>
        : <div className="mt-2"><button type="button" className={linkButton} aria-label={`Adım ekle: ${step.title} adımından sonra`} disabled={unsaved} onClick={openAdd}><Plus aria-hidden="true" />Adım ekle</button></div>)}
    </div>
  </li>
}

// modelOf aileye (haiku, sonnet) göre listedeki modeli bulur.
const modelOf = (models: FlowModel[], family: string) => (models.find(model => model.id.includes(family)) ?? models[0])?.id ?? ''

interface FormValue { title: string; kind: 'every' | 'at'; every: string; at: string; weekdays: boolean; from: string; to: string; output: NonNullable<Flow['output']>; private: boolean }

const formOf = (flow?: Flow): FormValue => ({
  title: flow?.title ?? '', kind: flow?.at?.length ? 'at' : 'every', every: String(flow?.every_minutes || 30), at: flow?.at?.join(', ') ?? '',
  weekdays: flow?.weekdays ?? false, from: flow?.from ?? '', to: flow?.to ?? '', output: flow?.output ?? 'lounge', private: flow?.private ?? false,
})

// patchOf formu kayda çevirir: iki zaman biçiminden seçilmeyeni boşaltılır.
const patchOf = (value: FormValue): FlowPatch => ({
  title: value.title.trim(), output: value.output, private: value.private, weekdays: value.weekdays,
  ...(value.kind === 'every'
    ? { every_minutes: Number(value.every), at: [], from: value.from, to: value.to }
    : { every_minutes: 0, at: value.at.split(/[\s,]+/).filter(Boolean).map(time => time.replace(/^(\d):/, '0$1:')), from: '', to: '' }),
})

function ScheduleFields({ value, onChange }: { value: FormValue; onChange: (value: FormValue) => void }) {
  const set = (patch: Partial<FormValue>) => onChange({ ...value, ...patch })
  return <>
    <label className={label}>Ad<input autoFocus required maxLength={40} aria-label="Akışın adı" className={cn(control, 'w-full')} value={value.title} onChange={event => set({ title: event.target.value })} /></label>
    <div role="radiogroup" aria-label="Ne zaman baksın" className="flex flex-wrap gap-4">
      {([['every', 'Aralıkla'], ['at', 'Belirli saatlerde']] as const).map(([kind, name]) => <label key={kind} className={check}><input type="radio" className="accent-[var(--accent)]" checked={value.kind === kind} onChange={() => set({ kind })} />{name}</label>)}
    </div>
    {value.kind === 'every'
      ? <div className="flex flex-wrap items-end gap-3">
        <label className={label}>Kaç dakikada bir<input type="number" required min={3} max={1440} className={cn(control, 'w-32')} value={value.every} onChange={event => set({ every: event.target.value })} /></label>
        <label className={label}>Başlangıç<input type="time" className={cn(control, 'w-32')} value={value.from} onChange={event => set({ from: event.target.value })} /></label>
        <label className={label}>Bitiş<input type="time" className={cn(control, 'w-32')} value={value.to} onChange={event => set({ to: event.target.value })} /></label>
      </div>
      : <label className={label}>Saatler<input required placeholder="09:00, 17:30" className={cn(control, 'w-full')} value={value.at} onChange={event => set({ at: event.target.value })} /></label>}
    <label className={check}><input type="checkbox" className="size-4 accent-[var(--accent)]" checked={value.weekdays} onChange={event => set({ weekdays: event.target.checked })} />Yalnız hafta içi</label>
    <label className={label}>Sonuç nereye gitsin
      <select className={cn(control, 'w-full')} value={value.output} onChange={event => set({ output: event.target.value as FormValue['output'] })}>{Object.entries(OUTPUTS).map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select>
    </label>
    <label className={check}><input type="checkbox" role="switch" className="size-4 shrink-0 accent-[var(--accent)]" checked={value.private} onChange={event => set({ private: event.target.checked })} />Özel Slack yazışmalarımı da okuyabilir</label>
  </>
}

function FormFoot({ error, clash, busy, submit, onCancel }: { error: string; clash?: boolean; busy: boolean; submit: string; onCancel: () => void }) {
  return <>
    {clash && <p role="alert" className="m-0 text-[14px] leading-5 text-amber-text">{CLASH}</p>}
    {error && <p role="alert" className="m-0 text-[14px] leading-5 text-red-text [overflow-wrap:anywhere]">{error}</p>}
    <div className="flex gap-2"><button type="submit" className={cn(small, buttonPrimary)} disabled={busy}>{submit}</button><button type="button" className={small} onClick={onCancel}>Vazgeç</button></div>
  </>
}

function NewFlow({ models, efforts, taken, actions, onClose }: { models: FlowModel[]; efforts: string[]; taken: string[]; actions: Actions; onClose: () => void }) {
  const [value, setValue] = useState(() => formOf())
  const [first, setFirst] = useState(() => ({ title: 'Bakar ve listeler', model: modelOf(models, 'haiku'), effort: 'low', instruction: '' }))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true); setError('')
    try {
      await actions.create(flowName(value.title, taken), { ...patchOf(value), steps: [{ ...first, id: '', instruction: first.instruction.trim() }] })
      onClose()
    } catch (reason) { setError(message(reason)); setBusy(false) }
  }
  return <form className={cn(card, 'mb-4 flex max-w-[720px] flex-col gap-3 p-4')} aria-label="Yeni akış" data-testid="flow-new" onSubmit={event => void submit(event)}>
    <h3 className="m-0 text-[18px] leading-7 font-bold">Yeni akış</h3>
    <ScheduleFields value={value} onChange={setValue} />
    <label className={label}>İlk adım neye baksın, neyi listelesin<textarea required rows={3} maxLength={4000} className={textBox} value={first.instruction} onChange={event => setFirst({ ...first, instruction: event.target.value })} /></label>
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2"><Picker step={first} models={models} efforts={efforts} onPick={patch => setFirst({ ...first, ...patch })} /></div>
    <p className="m-0 text-[14px] leading-5 text-muted">Gölgede başlar: bakar, kimseye bir şey göndermez.</p>
    <FormFoot error={error} busy={busy} submit="Kur" onCancel={onClose} />
  </form>
}

function Trial({ trial }: { trial: FlowTrial }) {
  return <div className="rounded-lg bg-inset p-3 text-[14px] leading-5 [overflow-wrap:anywhere]" data-testid="flow-trial" aria-live="polite">
    {!trial.at
      ? <p className="m-0 flex items-center gap-2"><LoaderCircle className="size-4 shrink-0 animate-spin text-muted motion-reduce:animate-none" aria-hidden="true" />Deneniyor, sonuç burada görünecek.</p>
      : <>
        <p className="m-0"><strong>Deneme</strong> <span className="text-muted">{new Date(trial.at).toLocaleString('tr-TR', { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' })}. Hiçbir şey gönderilmedi.</span></p>
        {trial.error && <p className="mt-2 mb-0 text-red-text">{trial.error}</p>}
        {!trial.error && !trial.items?.length && <p className="mt-2 mb-0 text-muted">Bir şey bulmadı.</p>}
        {!!trial.items?.length && <ul className="m-0 list-none p-0">{trial.items.map((item, index) => <li key={index} className="mt-2 border-t border-line-soft pt-2">
          <strong className="text-strong">{item.title}</strong>
          {item.url && <> <a href={item.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-semibold text-blue-text [&_svg]:size-3.5"><ExternalLink aria-hidden="true" />Aç</a></>}
          {item.text && <div className="mt-0.5 whitespace-pre-line text-secondary">{item.text}</div>}
          <div className={cn('mt-0.5 font-semibold', item.send ? 'text-green-strong' : 'text-muted')}>{item.send ? 'Canlıda gönderilirdi' : 'Canlıda gönderilmezdi'}{item.why && <span className="font-normal text-muted">: {item.why}</span>}</div>
        </li>)}</ul>}
      </>}
  </div>
}

interface Difference { title: string; before?: string; after?: string }

// proposalDiff öneri uygulanınca değişecek her şeydir: gösterilmeyen fark da onaylanmış olurdu, hiçbiri atlanmaz ve kırpılmaz.
function proposalDiff(flow: Flow, proposal: FlowProposal, models: FlowModel[]): Difference[] {
  const setting = (step: FlowStep) => `${models.find(model => model.id === step.model)?.name ?? step.model}, düşünme ${effortName(step.effort).toLocaleLowerCase('tr')}`
  const out: Difference[] = []
  const compare = (title: string, before: string, after: string) => { if (before !== after) out.push({ title, before, after }) }
  compare('Akışın adı', flow.title, proposal.title)
  if (!flow.builtin) compare('Sonucun gideceği yer', OUTPUTS[flow.output ?? 'lounge'], OUTPUTS[proposal.output || flow.output || 'lounge'])
  proposal.steps.forEach((step, index) => {
    const old = flow.steps.find(item => item.id === step.id)
    if (!old) return void out.push({ title: `Eklenen adım: ${step.title} (${index + 1}. sırada; ${setting(step)})`, after: step.instruction ?? '' })
    compare(`${old.title}: adımın başlığı`, old.title, step.title)
    compare(`${step.title}: model ve düşünme düzeyi`, setting(old), setting(step))
    compare(`${step.title}: ${old.fixed ? 'ek not' : 'yönerge'}`, old.instruction ?? '', step.instruction ?? '')
  })
  for (const old of flow.steps) if (!proposal.steps.some(step => step.id === old.id)) out.push({ title: `Silinen adım: ${old.title} (${setting(old)})`, before: old.instruction ?? '' })
  const shared = (list: FlowStep[], other: FlowStep[]) => list.filter(step => other.some(item => item.id === step.id))
  const before = shared(flow.steps, proposal.steps), after = shared(proposal.steps, flow.steps)
  if (before.some((step, index) => step.id !== after[index]?.id)) out.push({ title: 'Adımların sırası', before: before.map(step => step.title).join(', '), after: after.map(step => step.title).join(', ') })
  return out
}

function Passage({ name, value }: { name?: string; value: string }) {
  return <div className="mt-1 rounded-md border border-line bg-surface px-2.5 py-1.5 whitespace-pre-wrap text-strong [overflow-wrap:anywhere]">{name && <span className="font-semibold text-muted">{name}: </span>}{value || <span className="text-muted">boş</span>}</div>
}

function Proposal({ flow, proposal, models, busy, onDecide }: { flow: Flow; proposal: FlowProposal; models: FlowModel[]; busy: boolean; onDecide: (accept: boolean) => void }) {
  const differences = proposalDiff(flow, proposal, models)
  return <div role="region" aria-label={`${flow.title}: ajanın önerisi`} className="rounded-lg border border-amber-border bg-amber-soft p-3 text-[14px] leading-5 text-secondary" data-testid="flow-proposal">
    <p className="m-0 text-[15px] leading-6 font-bold text-strong">Bir ajan bu akışta değişiklik önerdi.</p>
    <p className="mt-0.5 mb-0">Bu akış özel Slack yazışmalarını okuyor, görevini yalnız sen değiştirebilirsin.</p>
    {differences.length ? <ul className="m-0 list-none p-0">{differences.map((item, index) => <li key={index} className="mt-3">
      <strong className="text-strong [overflow-wrap:anywhere]">{item.title}</strong>
      {item.before !== undefined && item.after !== undefined
        ? <><Passage name="Eski" value={item.before} /><Passage name="Yeni" value={item.after} /></>
        : <Passage value={item.after ?? item.before!} />}
    </li>)}</ul> : <p className="mt-2 mb-0">Şu anki akıştan farkı kalmadı.</p>}
    <div className="mt-3 flex gap-2"><button type="button" className={cn(small, buttonPrimary)} disabled={busy} onClick={() => onDecide(true)}>Uygula</button><button type="button" className={small} disabled={busy} onClick={() => onDecide(false)}>Vazgeç</button></div>
  </div>
}

function FlowCard({ flow, models, efforts, actions }: { flow: Flow; models: FlowModel[]; efforts: string[]; actions: Actions }) {
  const [outcome, report] = useOutcome()
  const editor = useDraft(formOf(flow))
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  // Öneri reddedilince kutu kaybolabilir; sebebi kartta kalır.
  const [refusal, setRefusal] = useState('')
  const decide = async (accept: boolean) => {
    setBusy('decide'); setRefusal('')
    try { await actions.decide(flow.name, accept, flow.proposal!.at) } catch (reason) { setRefusal(message(reason, 'İşlem yapılamadı')) } finally { setBusy('') }
  }
  const save = (change: Change) => actions.save(flow.name, change)
  const run = async (what: string, work: () => Promise<unknown>) => {
    setBusy(what); setError('')
    try { await work(); return true } catch (reason) { setError(message(reason, 'İşlem yapılamadı')); return false } finally { setBusy('') }
  }
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!editor.take()) return
    const patch = patchOf(editor.draft!)
    if (await run('save', () => save(() => patch))) editor.close()
  }
  const remove = (question: string) => { if (window.confirm(question)) void run('remove', () => actions.remove(flow.name)) }
  const titleID = `flow-title-${flow.name}`
  return <section id={`flow-${flow.name}`} className={cn(card, 'flex min-w-0 scroll-mt-4 flex-col gap-3 p-4')} aria-labelledby={titleID} data-testid={`flow-${flow.name}`}>
    <header className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h3 id={titleID} className="m-0 min-w-0 flex-1 text-[18px] leading-7 font-bold [overflow-wrap:anywhere]">{flow.title}</h3>
        {flow.builtin && flow.private && <span className="rounded-full bg-chip px-2.5 text-[14px] leading-6 font-semibold text-secondary">Özel yazışma okur</span>}
        {flow.builtin
          ? <details className="relative">
            <summary className={cn(iconButtonGhost, 'list-none [&::-webkit-details-marker]:hidden')} aria-label={`${flow.title}: diğer işlemler`} title="Diğer işlemler"><MoreHorizontal /></summary>
            <div className="absolute top-9 right-0 z-10 rounded-lg border border-line bg-surface p-1 shadow-float">
              <button type="button" className={cn(small, 'border-0')} disabled={!!busy} onClick={event => { event.currentTarget.closest('details')!.open = false; remove(`${flow.title} adımları varsayılana dönsün mü? Seçtiğin modeller, notlar ve eklediğin adımlar silinir.`) }}>Varsayılana döndür</button>
            </div>
          </details>
          : <div role="radiogroup" aria-label={`${flow.title}: kip`} className={segmented}>{MODES.map(([mode, name]) => <button key={mode} type="button" role="radio" aria-checked={flow.mode === mode} className={cn(segmentItem, 'px-3 text-[14px]', flow.mode === mode && segmentItemActive)} onClick={() => { if (flow.mode !== mode) void report(save(() => ({ mode }))) }}>{name}</button>)}</div>}
      </div>
      {!flow.builtin && <>
        <p className="m-0 text-[14px] leading-5 text-secondary">{scheduleText(flow)} · {OUTPUTS[flow.output ?? 'lounge']}{flow.private && ' · Özel yazışmalarını da okur'}</p>
        {MODE_HINT[flow.mode ?? ''] && <p className="m-0 text-[14px] leading-5 text-muted">{MODE_HINT[flow.mode ?? '']}</p>}
        {outcome && <div className="flex"><Outcome value={outcome} /></div>}
      </>}
    </header>
    {flow.proposal && <Proposal flow={flow} proposal={flow.proposal} models={models} busy={busy === 'decide'} onDecide={accept => void decide(accept)} />}
    {refusal && <p role="alert" className="m-0 text-[14px] leading-5 text-red-text [overflow-wrap:anywhere]">{refusal}</p>}
    <ol className="m-0 list-none p-0">{flow.steps.map((step, index) => <StepRow key={step.id || `new-${index}`} flow={flow} index={index} models={models} efforts={efforts} save={save} />)}</ol>
    {editor.draft && <form className="flex flex-col gap-3 rounded-lg bg-inset p-3" aria-label={`${flow.title}: ayarlar`} onSubmit={event => void submit(event)}>
      <ScheduleFields value={editor.draft} onChange={editor.change} />
      <FormFoot error={error} clash={editor.clash} busy={busy === 'save'} submit="Kaydet" onCancel={() => { editor.close(); setError('') }} />
    </form>}
    {!flow.builtin && <div className="flex flex-wrap gap-2 border-t border-line-soft pt-3">
      <button type="button" className={small} disabled={busy === 'try'} onClick={() => void run('try', () => actions.tryOnce(flow.name))}><Play />Dene</button>
      {!editor.draft && <button type="button" className={small} onClick={() => { setError(''); editor.open() }}><Pencil />Düzenle</button>}
      <button type="button" className={cn(small, buttonDanger, 'ml-auto')} disabled={!!busy} onClick={() => remove(`“${flow.title}” akışı silinsin mi?`)}><Trash2 />Sil</button>
    </div>}
    {!editor.draft && error && <p role="alert" className="m-0 text-[14px] leading-5 text-red-text [overflow-wrap:anywhere]">{error}</p>}
    {flow.trial && <Trial trial={flow.trial} />}
  </section>
}

const grid = 'grid grid-cols-[repeat(auto-fill,minmax(min(460px,100%),1fr))] items-start gap-4'
const heading = 'm-0 text-[20px] leading-7 font-bold'
const empty = cn(card, 'm-0 p-4 text-[14px] leading-5 text-muted')

// FlowsPage nöbetçilerin ve kullanıcının akışlarının adımlarını gösterir. refreshToken "flows" olayında artar.
export function FlowsPage({ api, refreshToken, onTell }: { api: FlowApi; refreshToken: number; onTell: () => void }) {
  const { data, flows, error, actions } = useFlows(api, refreshToken)
  const [creating, setCreating] = useState(false)
  const ready = !!data
  useEffect(() => {
    const name = ready && new URLSearchParams(window.location.search).get('flow')
    if (!name) return
    // Sayfa geçişinin başa kaydırması bittikten sonra.
    const timer = window.setTimeout(() => document.getElementById(`flow-${name}`)?.scrollIntoView?.({ block: 'start' }), 120)
    return () => window.clearTimeout(timer)
  }, [ready])
  const cards = (list: Flow[]) => <div className={grid}>{list.map(flow => <FlowCard key={flow.name} flow={flow} models={data!.models} efforts={data!.efforts} actions={actions} />)}</div>
  const builtin = flows?.filter(flow => flow.builtin) ?? [], own = flows?.filter(flow => !flow.builtin) ?? []
  const servicesHref = buildPath(parseLocation(window.location.pathname).workspaceSlug, 'services')
  return <>
    <PageActions>
      <button type="button" className={cn(button, buttonPrimary)} onClick={onTell}><Sparkles />Ajana anlat</button>
      <button type="button" className={button} disabled={!ready} onClick={() => setCreating(true)}><Plus />Yeni akış</button>
    </PageActions>
    {error && <div role="alert" className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-red-border bg-red-soft px-4 py-2.5 text-[14px] text-red-text">{error}<button type="button" className={small} onClick={() => void actions.load()}>Tekrar dene</button></div>}
    {!ready ? !error && <p className={empty}>Yükleniyor…</p> : <div className="flex flex-col gap-8">
      <section aria-labelledby="flows-builtin" className="flex flex-col gap-3">
        <div><h2 id="flows-builtin" className={heading}>Nöbetçiler</h2><p className="m-0 text-[14px] leading-5 text-muted">Adımların modeli ve düşünme düzeyi bir sonraki bakışta geçerli olur. Zaman ve kip nöbetçinin kendi ayarında durur.</p></div>
        {builtin.length ? cards(builtin) : <p className={empty}>Nöbetçiler çalışınca adımları burada görünür.</p>}
      </section>
      <section aria-labelledby="flows-own" className="flex flex-col gap-3">
        <h2 id="flows-own" className={heading}>Senin akışların</h2>
        {!data.runner && own.some(flow => flow.mode !== 'off') && <p role="status" className="m-0 text-[14px] leading-5 text-amber-text">Akışları çalıştıran servis kapalı. <a href={servicesHref} className="font-semibold text-blue-text" onClick={event => plainClick(event, () => openPlace(servicesHref))}>Servisler</a> sayfasından "Akışlar" servisini başlat.</p>}
        {creating && <NewFlow models={data.models} efforts={data.efforts} taken={data.flows.map(flow => flow.name)} actions={actions} onClose={() => setCreating(false)} />}
        {own.length ? cards(own) : !creating && <p className={empty}>Henüz kendi akışın yok. İstediğini Ajana anlat ile söyleyebilir ya da Yeni akış ile kendin kurabilirsin.</p>}
      </section>
    </div>}
  </>
}
