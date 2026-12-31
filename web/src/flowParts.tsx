// Akışlar sayfasının tuvalde ve listede ortak parçaları: veri, seçimler, adım ve akış düzenleyicileri, ajanın önerisi.
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ExternalLink, LoaderCircle, Pencil, Play, Plus, Sparkles, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import type { AgentShellApi } from './api/client'
import { effortName } from './labels'
import { openPlace, useKept } from './places'
import { plainClick } from './plainClick'
import type { Flow, FlowList, FlowModel, FlowPatch, FlowProposal, FlowStep, FlowTrial } from './types'
import { button, buttonDanger, buttonPrimary, cn, field, iconButtonGhost, segmented, segmentItem, segmentItemActive } from './ui'
import { buildPath, parseLocation } from './workspace'

export type FlowApi = Pick<AgentShellApi, 'flows' | 'saveFlow' | 'deleteFlow' | 'tryFlow' | 'decideFlowProposal'>

const MODES = [['off', 'Kapalı'], ['shadow', 'Gölge'], ['live', 'Canlı']] as const
export const MODE_HINT: Record<string, string> = { off: 'Kapalı: çalışmaz.', shadow: 'Gölge: bakar, kimseye bir şey göndermez.' }
export const OUTPUTS = { lounge: "Meydan'a yazar", notify: 'Bildirim gönderir', reply: 'Onayına Slack cevabı koyar', chat: 'İşi yapan sohbet açar' }
export const STEPS_MAX = 12
export const BUILTIN_HINT = 'Değiştirdiğin bir sonraki bakışta geçerli olur.'
export const EMPTY_OWN = 'Henüz kendi akışın yok. İstediğini Ajana anlat ile söyleyebilir ya da Yeni akış ile kendin kurabilirsin.'

export const small = cn(button, 'min-h-9 px-3 text-[14px] [&_svg]:size-4')
const control = cn(field, 'h-9 min-w-0 px-2 text-[14px]')
const textBox = cn(field, 'h-auto w-full resize-y py-2 text-[14px] leading-5')
export const linkButton = 'inline-flex min-h-6 cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[14px] leading-5 font-semibold text-blue-text hover:underline disabled:cursor-not-allowed disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0'
const label = 'flex flex-col gap-1 text-[14px] font-semibold text-secondary'
const check = 'flex cursor-pointer items-center gap-2 text-[14px] text-strong'
const errorText = 'm-0 text-[14px] leading-5 text-red-text [overflow-wrap:anywhere]'

export const message = (reason: unknown, fallback = 'Kaydedilemedi') => reason instanceof Error ? reason.message : fallback

// scheduleText akışın ne zaman baktığını tek cümlede söyler.
export function scheduleText(flow: Pick<Flow, 'every_minutes' | 'at' | 'weekdays' | 'from' | 'to'>): string {
  const days = flow.weekdays ? 'Hafta içi' : 'Her gün'
  const times = flow.at ?? []
  if (times.length) return `${days} ${times.length > 1 ? `${times.slice(0, -1).join(', ')} ve ${times[times.length - 1]}` : times[0]}`
  return `${days}${flow.from ? ` ${flow.from}-${flow.to} arası,` : ''} ${minutesText(flow.every_minutes ?? 0)}`
}

const minutesText = (minutes: number) => minutes % 60 ? `${minutes} dakikada bir` : minutes === 60 ? 'saatte bir' : `${minutes / 60} saatte bir`

// whenText ve resultText akışın iki ucudur; yerleşik nöbetçide betik bildirir, boşsa o uç yoktur.
export const whenText = (flow: Flow) => !flow.builtin ? scheduleText(flow) : flow.every_minutes ? minutesText(flow.every_minutes) : flow.when ?? ''
export const resultText = (flow: Flow) => flow.builtin ? flow.result ?? '' : OUTPUTS[flow.output ?? 'lounge']

// flowName başlıktan adreste kullanılabilen, başka akışta olmayan bir ad türetir.
export function flowName(title: string, taken: string[]): string {
  const base = title.toLocaleLowerCase('tr').replaceAll('ı', 'i').normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[^a-z0-9]+/g, '-').replace(/^-+/, '').slice(0, 27).replace(/-+$/, '') || 'akis'
  let name = base
  for (let next = 2; taken.includes(name); next++) name = `${base}-${next}`
  return name
}

export type Change = (flow: Flow) => FlowPatch

// useFlows listeyi tutar ve yazar. Okuma ve yazma tek sıradadır: her yazma bir öncekinin yanıtından yola çıkar, eski bir liste yeni kaydın üstüne düşmez.
export function useFlows(api: FlowApi, refreshToken: number) {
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
export type Actions = ReturnType<typeof useFlows>['actions']

// useOutcome bir yazmanın sonucudur: "Kaydedildi" kısa süre görünür, hata bir sonraki denemeye kadar kalır.
export function useOutcome() {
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
type Report = ReturnType<typeof useOutcome>[1]

export function Outcome({ value }: { value?: { error?: string } }) {
  if (!value) return null
  return value.error ? <span role="alert" className="basis-full text-[14px] leading-5 text-red-text [overflow-wrap:anywhere]">{value.error}</span> : <span role="status" className="text-[14px] leading-5 font-semibold text-green-strong">Kaydedildi</span>
}

// useDraft açık bir düzenleyicinin yazdığıdır; panel kapansa da kalır. Düzenlenen değer o arada başka yerden değiştiyse ilk Kaydet yazmaz, haber verir.
function useDraft<T>(key: string, current: T) {
  const [state, setState] = useKept<{ draft: T; base: string; clash?: boolean } | null>(key, null)
  return {
    draft: state?.draft,
    clash: !!state?.clash,
    open: () => setState({ draft: current, base: JSON.stringify(current) }),
    close: () => setState(null),
    change: (draft: T) => { if (state) setState({ ...state, draft }) },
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

// Dar ekranda iki seçim alt alta gelir: adları ve kutuları hizalı durur. compact tuvaldeki düğümün içidir.
export function Picker({ step, models, efforts, disabled, compact, onPick }: { step: Pick<FlowStep, 'title' | 'model' | 'effort'>; models: FlowModel[]; efforts: string[]; disabled?: boolean; compact?: boolean; onPick: (patch: Partial<FlowStep>) => void }) {
  const wrap = cn('flex items-center gap-1.5 text-[14px] text-muted', compact && 'w-full text-[13px]')
  const name = compact ? 'w-[60px] shrink-0' : 'max-[520px]:w-[68px]'
  const select = cn(control, compact ? 'h-8 flex-1 text-[13px]' : 'max-[520px]:w-36')
  return <>
    <label className={wrap}><span className={name}>Model</span>
      <select className={select} aria-label={`${step.title}: model`} value={step.model} disabled={disabled} onChange={event => onPick({ model: event.target.value })}>{models.map(model => <option key={model.id} value={model.id}>{model.name}</option>)}</select>
    </label>
    <label className={wrap}><span className={name}>Düşünme</span>
      <select className={select} aria-label={`${step.title}: düşünme düzeyi`} value={step.effort} disabled={disabled} onChange={event => onPick({ effort: event.target.value })}>{efforts.map(effort => <option key={effort} value={effort}>{effortName(effort)}</option>)}</select>
    </label>
  </>
}

// modelOf aileye (haiku, sonnet) göre listedeki modeli bulur.
const modelOf = (models: FlowModel[], family: string) => (models.find(model => model.id.includes(family)) ?? models[0])?.id ?? ''

// canAddAfter: yerleşikte yeni adım yalnız açık adımın ve arkasına eklenenlerin sonuna gelir.
export function canAddAfter(flow: Flow, index: number): boolean {
  if (flow.steps.length >= STEPS_MAX) return false
  if (!flow.builtin) return true
  const anchor = flow.steps.slice(0, index + 1).reverse().find(item => item.fixed)
  return !!anchor?.open && (index === flow.steps.length - 1 || !!flow.steps[index + 1].fixed)
}

// useStepEdit bir adımın yazmalarıdır; sonucu outcome'da görünür.
export function useStepEdit(flow: Flow, stepID: string, save: (change: Change) => Promise<void>) {
  const [outcome, report] = useOutcome()
  const steps = (change: (list: FlowStep[]) => FlowStep[]) => report(save(current => ({ steps: change(current.steps) })))
  const patch = (value: Partial<FlowStep>) => steps(list => list.map(item => item.id === stepID ? { ...item, ...value } : item))
  return { outcome, report, steps, patch }
}
type StepEdit = ReturnType<typeof useStepEdit>

// StepTools adımı taşır ve siler. horizontal tuvaldir: adımlar soldan sağa dizilir.
export function StepTools({ flow, index, edit, horizontal }: { flow: Flow; index: number; edit: StepEdit; horizontal?: boolean }) {
  const step = flow.steps[index], unsaved = !step.id, last = index === flow.steps.length - 1
  const own = !flow.builtin
  const move = (by: -1 | 1) => edit.steps(list => {
    const from = list.findIndex(item => item.id === step.id), to = from + by
    if (from < 1 || to < 1 || to >= list.length) return list
    const next = [...list]
    ;[next[from], next[to]] = [next[to], next[from]]
    return next
  })
  const [back, forward] = horizontal ? [['Sola taşı', 'sola taşı', <ArrowLeft key="l" />], ['Sağa taşı', 'sağa taşı', <ArrowRight key="r" />]] as const : [['Yukarı taşı', 'yukarı taşı', <ArrowUp key="u" />], ['Aşağı taşı', 'aşağı taşı', <ArrowDown key="d" />]] as const
  return <>
    {own && index > 0 && <>
      <button type="button" className={iconButtonGhost} aria-label={`${step.title}: ${back[1]}`} title={back[0]} disabled={unsaved || index === 1} onClick={() => void move(-1)}>{back[2]}</button>
      <button type="button" className={iconButtonGhost} aria-label={`${step.title}: ${forward[1]}`} title={forward[0]} disabled={unsaved || last} onClick={() => void move(1)}>{forward[2]}</button>
    </>}
    {!step.fixed && (flow.builtin || index > 0) && <button type="button" className={iconButtonGhost} aria-label={`${step.title}: adımı sil`} title="Adımı sil" disabled={unsaved} onClick={() => void edit.steps(list => list.filter(item => item.id !== step.id))}><Trash2 /></button>}
  </>
}

// StepNote yönergeyi (yerleşik adımda ek notu), eklenen adımda başlığı da düzenler. full yönergeyi kırpmadan gösterir.
export function StepNote({ flow, step, edit, full }: { flow: Flow; step: FlowStep; edit: StepEdit; full?: boolean }) {
  const noteName = step.fixed ? 'Ek not' : 'Yönerge'
  const editor = useDraft(`flow-note/${flow.name}/${step.id}`, { title: step.title, instruction: step.instruction ?? '' })
  const [saving, setSaving] = useState(false)
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!editor.take()) return
    const { title, instruction } = editor.draft!
    setSaving(true)
    if (await edit.patch({ instruction: instruction.trim(), ...(step.fixed ? {} : { title: title.trim() }) })) editor.close()
    setSaving(false)
  }
  const open = <button type="button" className={linkButton} aria-expanded="false" aria-label={`${step.title}: ${noteName.toLocaleLowerCase('tr')}`} disabled={!step.id} onClick={editor.open}><Pencil aria-hidden="true" />{noteName}</button>
  const draft = editor.draft
  if (!draft) return full
    ? <div className="flex flex-col items-start gap-1.5">{open}<p className={cn('m-0 text-[14px] leading-5 whitespace-pre-wrap [overflow-wrap:anywhere]', step.instruction ? 'text-strong' : 'text-muted')}>{step.instruction || 'Ek not yok.'}</p></div>
    : <div className="flex min-w-0 items-baseline gap-2">{open}{step.instruction && <span className="min-w-0 flex-1 truncate text-[14px] leading-5 text-muted">{step.instruction}</span>}</div>
  return <form className="flex flex-col gap-2 rounded-lg bg-inset p-3" onSubmit={event => void submit(event)}>
    {!step.fixed && <label className={label}>Başlık<input required maxLength={60} aria-label={`${step.title}: başlığı`} className={cn(control, 'w-full')} value={draft.title} onChange={event => editor.change({ ...draft, title: event.target.value })} /></label>}
    <label className={label}>{noteName}
      <textarea autoFocus rows={full ? 10 : 4} maxLength={4000} required={!step.fixed} aria-label={`${step.title}: ${noteName.toLocaleLowerCase('tr')} metni`} className={textBox} value={draft.instruction} onChange={event => editor.change({ ...draft, instruction: event.target.value })} />
    </label>
    {editor.clash && <p role="alert" className="m-0 text-[14px] leading-5 text-amber-text">{CLASH}</p>}
    <div className="flex gap-2"><button type="submit" className={cn(small, buttonPrimary)} disabled={saving}>Kaydet</button><button type="button" className={small} onClick={editor.close}>Vazgeç</button></div>
  </form>
}

type NewStep = Pick<FlowStep, 'title' | 'model' | 'effort'> & { instruction: string }

// Yerleşikte öneri bir denetim adımıdır; kendi akışında boş gelir.
export const newStep = (flow: Flow, models: FlowModel[]): NewStep => ({ model: modelOf(models, 'sonnet'), effort: 'medium', ...(flow.builtin ? { title: 'Kontrol', instruction: 'Önceki sonucu denetle, yanlış ya da eksik yeri düzelt.' } : { title: '', instruction: '' }) })
export const addKey = (flow: Flow, stepID: string) => `flow-add/${flow.name}/${stepID}`

// AddSection adımın arkasına yeni adım ekler: kapalıyken düğme, açıkken form. Yazılan panel kapansa da kalır.
export function AddSection({ flow, step, models, efforts, edit, children }: { flow: Flow; step: FlowStep; models: FlowModel[]; efforts: string[]; edit: StepEdit; children: (open: () => void) => React.ReactNode }) {
  const [draft, setDraft] = useKept<NewStep | null>(addKey(flow, step.id), null)
  if (!draft) return <>{children(() => setDraft(newStep(flow, models)))}</>
  const change = (patch: Partial<NewStep>) => setDraft({ ...draft, ...patch })
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setDraft(null)
    const next: FlowStep = { ...draft, id: '', title: draft.title.trim(), instruction: draft.instruction.trim() }
    // Form kapanır; yazılamazsa yazılanla yeniden açılır.
    const ok = await edit.steps(list => { const at = list.findIndex(item => item.id === step.id), end = at < 0 ? list.length : at + 1; return [...list.slice(0, end), next, ...list.slice(end)] })
    if (!ok) setDraft(draft)
  }
  return <form className="flex flex-col gap-2 rounded-lg border border-dashed border-line-strong p-3" aria-label="Yeni adım" onSubmit={event => void submit(event)}>
    <label className={label}>Başlık<input autoFocus required maxLength={60} aria-label="Yeni adımın başlığı" className={cn(control, 'w-full')} value={draft.title} onChange={event => change({ title: event.target.value })} /></label>
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2"><Picker step={{ ...draft, title: 'Yeni adım' }} models={models} efforts={efforts} onPick={change} /></div>
    <label className={label}>Ne yapacak<textarea required rows={3} maxLength={4000} aria-label="Yeni adımın yönergesi" className={textBox} value={draft.instruction} onChange={event => change({ instruction: event.target.value })} /></label>
    <div className="flex gap-2"><button type="submit" className={cn(small, buttonPrimary)}>Ekle</button><button type="button" className={small} onClick={() => setDraft(null)}>Vazgeç</button></div>
  </form>
}

export const addButton = (flow: Flow, step: FlowStep, open: () => void) => <button type="button" className={linkButton} aria-label={`Adım ekle: ${step.title} adımından sonra`} disabled={!step.id} onClick={open}><Plus aria-hidden="true" />Adım ekle</button>

interface FormValue { title: string; kind: 'every' | 'at'; every: string; at: string; weekdays: boolean; from: string; to: string; output: NonNullable<Flow['output']>; private: boolean; task: string; folder: string; chatModel: string }

const formOf = (flow?: Flow): FormValue => ({
  title: flow?.title ?? '', kind: flow?.at?.length ? 'at' : 'every', every: String(flow?.every_minutes || 30), at: flow?.at?.join(', ') ?? '',
  weekdays: flow?.weekdays ?? false, from: flow?.from ?? '', to: flow?.to ?? '', output: flow?.output ?? 'lounge', private: flow?.private ?? false,
  task: flow?.chat?.task ?? '', folder: flow?.chat?.folder ?? '', chatModel: flow?.chat?.model ?? '',
})

// patchOf formu kayda çevirir: iki zaman biçiminden seçilmeyeni boşaltılır.
const patchOf = (value: FormValue): FlowPatch => ({
  title: value.title.trim(), output: value.output, private: value.private, weekdays: value.weekdays,
  ...(value.output === 'chat' ? { chat: { task: value.task.trim(), folder: value.folder.trim(), ...(value.chatModel ? { model: value.chatModel } : {}) } } : {}),
  ...(value.kind === 'every'
    ? { every_minutes: Number(value.every), at: [], from: value.from, to: value.to }
    : { every_minutes: 0, at: value.at.split(/[\s,]+/).filter(Boolean).map(time => time.replace(/^(\d):/, '0$1:')), from: '', to: '' }),
})

function ScheduleFields({ value, models, onChange }: { value: FormValue; models: FlowModel[]; onChange: (value: FormValue) => void }) {
  const set = (patch: Partial<FormValue>) => onChange({ ...value, ...patch })
  return <>
    <label className={label}>Ad<input autoFocus required maxLength={40} aria-label="Akışın adı" className={cn(control, 'w-full')} value={value.title} onChange={event => set({ title: event.target.value })} /></label>
    <div role="radiogroup" aria-label="Ne zaman baksın" className="flex flex-wrap gap-4">
      {([['every', 'Aralıkla'], ['at', 'Belirli saatlerde']] as const).map(([kind, name]) => <label key={kind} className={check}><input type="radio" className="accent-[var(--accent)]" checked={value.kind === kind} onChange={() => set({ kind })} />{name}</label>)}
    </div>
    {value.kind === 'every'
      ? <div className="grid max-w-[420px] grid-cols-3 items-end gap-2">
        <label className={label}>Kaç dakikada bir<input type="number" required min={3} max={1440} className={cn(control, 'w-full')} value={value.every} onChange={event => set({ every: event.target.value })} /></label>
        <label className={label}>Başlangıç<input type="time" className={cn(control, 'w-full')} value={value.from} onChange={event => set({ from: event.target.value })} /></label>
        <label className={label}>Bitiş<input type="time" className={cn(control, 'w-full')} value={value.to} onChange={event => set({ to: event.target.value })} /></label>
      </div>
      : <label className={label}>Saatler<input required placeholder="09:00, 17:30" className={cn(control, 'w-full')} value={value.at} onChange={event => set({ at: event.target.value })} /></label>}
    <label className={check}><input type="checkbox" className="size-4 accent-[var(--accent)]" checked={value.weekdays} onChange={event => set({ weekdays: event.target.checked })} />Yalnız hafta içi</label>
    <label className={label}>Sonuç nereye gitsin
      <select className={cn(control, 'w-full')} value={value.output} onChange={event => set({ output: event.target.value as FormValue['output'] })}>{Object.entries(OUTPUTS).map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select>
    </label>
    {value.output === 'chat' && <div className="flex flex-col gap-2 rounded-lg border border-line p-3">
      <p className="m-0 text-[14px] leading-5 text-muted">Her sonuç için yeni bir sohbet açılır. Bir şeyi değiştirmeden önce sana izin sorar.</p>
      <label className={label}>Sohbet ne yapsın<textarea required rows={3} maxLength={4000} className={textBox} value={value.task} onChange={event => set({ task: event.target.value })} /></label>
      <label className={label}>Hangi klasörde<input required pattern="/.*" title="Klasörün tam yolu, / ile başlar" placeholder="/Users/ad/projects" className={cn(control, 'w-full')} value={value.folder} onChange={event => set({ folder: event.target.value })} /></label>
      <label className={label}>Modeli<select className={cn(control, 'w-full')} value={value.chatModel} onChange={event => set({ chatModel: event.target.value })}><option value="">Claude Code varsayılanı</option>{models.map(model => <option key={model.id} value={model.id}>{model.name}</option>)}</select></label>
    </div>}
    <label className={check}><input type="checkbox" role="switch" className="size-4 shrink-0 accent-[var(--accent)]" checked={value.private} onChange={event => set({ private: event.target.checked })} />Özel Slack yazışmalarımı da okuyabilir</label>
  </>
}

function FormFoot({ error, clash, busy, submit, onCancel }: { error: string; clash?: boolean; busy: boolean; submit: string; onCancel: () => void }) {
  return <>
    {clash && <p role="alert" className="m-0 text-[14px] leading-5 text-amber-text">{CLASH}</p>}
    {error && <p role="alert" className={errorText}>{error}</p>}
    <div className="flex gap-2"><button type="submit" className={cn(small, buttonPrimary)} disabled={busy}>{submit}</button><button type="button" className={small} onClick={onCancel}>Vazgeç</button></div>
  </>
}

const firstStep = (models: FlowModel[]): NewStep => ({ title: 'Bakar ve listeler', model: modelOf(models, 'haiku'), effort: 'low', instruction: '' })

// NewFlow yeni akış formudur; kapatılıp açılınca yazılan durur, Vazgeç siler.
export function NewFlow({ models, efforts, taken, actions, onClose, className }: { models: FlowModel[]; efforts: string[]; taken: string[]; actions: Actions; onClose: (created?: string) => void; className?: string }) {
  const [draft, setDraft] = useKept<{ value: FormValue; first: NewStep } | null>('flow-new', null)
  const { value, first } = draft ?? { value: formOf(), first: firstStep(models) }
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true); setError('')
    const name = flowName(value.title, taken)
    try {
      await actions.create(name, { ...patchOf(value), steps: [{ ...first, id: '', instruction: first.instruction.trim() }] })
      setDraft(null)
      onClose(name)
    } catch (reason) { setError(message(reason)); setBusy(false) }
  }
  return <form className={cn('flex flex-col gap-3', className)} aria-label="Yeni akış" data-testid="flow-new" onSubmit={event => void submit(event)}>
    <h3 className="m-0 text-[18px] leading-7 font-bold">Yeni akış</h3>
    <ScheduleFields value={value} models={models} onChange={next => setDraft({ value: next, first })} />
    <label className={label}>İlk adım neye baksın, neyi listelesin<textarea required rows={3} maxLength={4000} className={textBox} value={first.instruction} onChange={event => setDraft({ value, first: { ...first, instruction: event.target.value } })} /></label>
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2"><Picker step={first} models={models} efforts={efforts} onPick={patch => setDraft({ value, first: { ...first, ...patch } })} /></div>
    <p className="m-0 text-[14px] leading-5 text-muted">Gölgede başlar: bakar, kimseye bir şey göndermez.</p>
    <FormFoot error={error} busy={busy} submit="Kur" onCancel={() => { setDraft(null); onClose() }} />
  </form>
}

function Trial({ trial }: { trial: FlowTrial }) {
  return <div className="rounded-lg bg-inset p-3 text-[14px] leading-5 [overflow-wrap:anywhere]" data-testid="flow-trial" aria-live="polite">
    {!trial.at
      ? <p className="m-0 flex items-center gap-2"><Spinner />Deneniyor, sonuç burada görünecek.</p>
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

export const Spinner = () => <LoaderCircle className="size-4 shrink-0 animate-spin text-muted motion-reduce:animate-none" aria-hidden="true" />

interface Difference { title: string; before?: string; after?: string }

// proposalDiff öneri uygulanınca değişecek her şeydir: gösterilmeyen fark da onaylanmış olurdu, hiçbiri atlanmaz ve kırpılmaz.
function proposalDiff(flow: Flow, proposal: FlowProposal, models: FlowModel[]): Difference[] {
  const setting = (step: FlowStep) => `${models.find(model => model.id === step.model)?.name ?? step.model}, düşünme ${effortName(step.effort).toLocaleLowerCase('tr')}`
  const out: Difference[] = []
  const compare = (title: string, before: string, after: string) => { if (before !== after) out.push({ title, before, after }) }
  compare('Akışın adı', flow.title, proposal.title)
  if (!flow.builtin) compare('Sonucun gideceği yer', OUTPUTS[flow.output ?? 'lounge'], OUTPUTS[proposal.output || flow.output || 'lounge'])
  const model = (id?: string) => models.find(item => item.id === id)?.name ?? id ?? ''
  compare('Açılan sohbetin işi', flow.chat?.task ?? '', proposal.chat?.task ?? '')
  compare('Açılan sohbetin klasörü', flow.chat?.folder ?? '', proposal.chat?.folder ?? '')
  compare('Açılan sohbetin modeli', model(flow.chat?.model), model(proposal.chat?.model))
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

// FlowDecision bekleyen öneriyi ve reddedilen kararın sebebini gösterir: öneri kaybolsa da sebep kalır.
export function FlowDecision({ flow, models, actions }: { flow: Flow; models: FlowModel[]; actions: Actions }) {
  const [busy, setBusy] = useState(false)
  const [refusal, setRefusal] = useState('')
  const decide = async (accept: boolean) => {
    setBusy(true); setRefusal('')
    try { await actions.decide(flow.name, accept, flow.proposal!.at) } catch (reason) { setRefusal(message(reason, 'İşlem yapılamadı')) } finally { setBusy(false) }
  }
  return <>
    {flow.proposal && <Proposal flow={flow} proposal={flow.proposal} models={models} busy={busy} onDecide={accept => void decide(accept)} />}
    {refusal && <p role="alert" className={errorText}>{refusal}</p>}
  </>
}

const PACES = [3, 5, 10, 15, 30, 60, 120]

// PaceField nöbetçinin gündüz kaç dakikada bir baktığıdır; seçilmezse kendi aralığı geçerlidir.
function PaceField({ flow, actions }: { flow: Flow; actions: Actions }) {
  const [outcome, report] = useOutcome()
  const chosen = flow.every_minutes ?? 0
  return <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
    <label className="flex max-w-full min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[14px] text-muted">Ne sıklıkta baksın
      <select className={cn(control, 'max-w-full')} value={chosen} onChange={event => void report(actions.save(flow.name, () => ({ every_minutes: Number(event.target.value) })))}>
        <option value={0}>Kendi aralığı{flow.when ? ` (${flow.when})` : ''}</option>
        {(chosen && !PACES.includes(chosen) ? [chosen, ...PACES] : PACES).map(minutes => <option key={minutes} value={minutes}>{minutesText(minutes)}</option>)}
      </select></label>
    <Outcome value={outcome} />
  </div>
}

// FlowFooter akışın ayar formu, Dene, deneme sonucu ve Sil (yerleşikte Varsayılana döndür) eylemleridir.
export function FlowFooter({ flow, models, actions }: { flow: Flow; models: FlowModel[]; actions: Actions }) {
  const editor = useDraft(`flow-form/${flow.name}`, formOf(flow))
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const run = async (what: string, work: () => Promise<unknown>) => {
    setBusy(what); setError('')
    try { await work(); return true } catch (reason) { setError(message(reason, 'İşlem yapılamadı')); return false } finally { setBusy('') }
  }
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!editor.take()) return
    const patch = patchOf(editor.draft!)
    if (await run('save', () => actions.save(flow.name, () => patch))) editor.close()
  }
  const remove = (question: string) => { if (window.confirm(question)) void run('remove', () => actions.remove(flow.name)) }
  return <>
    {editor.draft && <form className="flex flex-col gap-3 rounded-lg bg-inset p-3" aria-label={`${flow.title}: ayarlar`} onSubmit={event => void submit(event)}>
      <ScheduleFields value={editor.draft} models={models} onChange={editor.change} />
      <FormFoot error={error} clash={editor.clash} busy={busy === 'save'} submit="Kaydet" onCancel={() => { editor.close(); setError('') }} />
    </form>}
    {flow.builtin && canPause(flow) && <PaceField flow={flow} actions={actions} />}
    <div className="flex flex-wrap gap-2 border-t border-line-soft pt-3">
      {flow.builtin
        ? <button type="button" className={cn(small, 'ml-auto')} disabled={!!busy} onClick={() => remove(`${flow.title} varsayılana dönsün mü? Seçtiğin aralık, modeller, notlar ve eklediğin adımlar silinir.`)}>Varsayılana döndür</button>
        : <>
          <button type="button" className={small} disabled={busy === 'try'} onClick={() => void run('try', () => actions.tryOnce(flow.name))}><Play />Dene</button>
          {!editor.draft && <button type="button" className={small} onClick={() => { setError(''); editor.open() }}><Pencil />Düzenle</button>}
          <button type="button" className={cn(small, buttonDanger, 'ml-auto')} disabled={!!busy} onClick={() => remove(`“${flow.title}” akışı silinsin mi?`)}><Trash2 />Sil</button>
        </>}
    </div>
    {!editor.draft && error && <p role="alert" className={errorText}>{error}</p>}
    {flow.trial && <Trial trial={flow.trial} />}
  </>
}

// canPause: takip saati dışındaki nöbetçi de durdurulur ve aralığı değişir.
export const canPause = (flow: Flow) => flow.name !== 'takip'

// ModeSwitch akışın kipidir; nöbetçide gölge yoktur.
export function ModeSwitch({ flow, actions, compact }: { flow: Flow; actions: Actions; compact?: boolean }) {
  const [outcome, report] = useOutcome()
  const shown = flow.mode || (flow.builtin ? 'live' : '')
  return <>
    <div role="radiogroup" aria-label={`${flow.title}: kip`} className={cn(segmented, compact && 'h-9')}>{(flow.builtin ? MODES.filter(([mode]) => mode !== 'shadow') : MODES).map(([mode, name]) => <button key={mode} type="button" role="radio" aria-checked={shown === mode} className={cn(segmentItem, 'px-3 text-[14px]', shown === mode && segmentItemActive)} onClick={() => { if (shown !== mode) void report(actions.save(flow.name, () => ({ mode }))) }}>{name}</button>)}</div>
    <Outcome value={outcome} />
  </>
}

export const PrivateTag = () => <span className="rounded-full bg-chip px-2.5 text-[14px] leading-6 font-semibold whitespace-nowrap text-secondary">Özel yazışma okur</span>

// RunnerWarning akışları çalıştıran servis kapalıyken kapalı olmayan bir akışın çalışmayacağını söyler.
export function RunnerWarning({ data }: { data: FlowList }) {
  if (data.runner || !data.flows.some(flow => !flow.builtin && flow.mode !== 'off')) return null
  const href = buildPath(parseLocation(window.location.pathname).workspaceSlug, 'services')
  return <p role="status" className="m-0 text-[14px] leading-5 text-amber-text">Akışları çalıştıran servis kapalı. <a href={href} className="font-semibold text-blue-text" onClick={event => plainClick(event, () => openPlace(href))}>Servisler</a> sayfasından "Akışlar" servisini başlat.</p>
}

// EmptyOwn kullanıcının akışı yokken duran taslaktır.
export function EmptyOwn({ onTell, onCreate, className }: { onTell: () => void; onCreate: () => void; className?: string }) {
  return <div className={cn('flex flex-col items-start justify-center gap-3 rounded-xl border-2 border-dashed border-line-strong p-4 text-[14px] leading-5 text-muted', className)} data-testid="flow-empty">
    <p className="m-0">{EMPTY_OWN}</p>
    <div className="flex flex-wrap gap-2"><button type="button" className={cn(small, buttonPrimary)} onClick={onTell}><Sparkles />Ajana anlat</button><button type="button" className={small} onClick={onCreate}><Plus />Yeni akış</button></div>
  </div>
}
