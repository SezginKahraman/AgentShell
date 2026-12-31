import type { Flow, FlowList, FlowPatch } from '../types'

const HAIKU = 'claude-haiku-5-5', SONNET = 'claude-sonnet-5-6', OPUS = 'claude-opus-5-6'
const MODELS = [{ id: HAIKU, name: 'Haiku 5.5' }, { id: SONNET, name: 'Sonnet 5.6' }, { id: OPUS, name: 'Opus 5.6' }, { id: 'claude-fable-5-2', name: 'Fable 5.2' }]
const EFFORTS = ['low', 'medium', 'high', 'xhigh', 'max']

const seed = (): Flow[] => {
  const updated_at = new Date().toISOString()
  return [
    { name: 'slack', title: 'Slack', builtin: true, private: true, when: '3 dakikada bir, gece 15 dakikada bir', result: 'Onayına taslak koyar', updated_at, proposal: { at: updated_at, title: 'Slack', steps: [
      { id: 'look', title: 'Mesajlara bakar', model: HAIKU, effort: 'low', fixed: true },
      { id: 'draft', title: 'Taslağı yazar', model: OPUS, effort: 'high', fixed: true, open: true },
      { id: 'adim-1', title: 'Kontrol', model: SONNET, effort: 'medium', instruction: 'Taslakta yanlış ya da eksik bilgi var mı bak, varsa düzelt.\nTarih ve sayı geçiyorsa kaynağıyla karşılaştır; doğrulayamadığını taslaktan çıkar.' },
      { id: 'adim-2', title: 'Üslup', model: HAIKU, effort: 'low', instruction: 'Taslağı kısalt: en çok üç cümle, sade ve samimi.' },
    ] }, steps: [
      { id: 'look', title: 'Mesajlara bakar', model: HAIKU, effort: 'low', fixed: true },
      { id: 'draft', title: 'Taslağı yazar', model: OPUS, effort: 'high', fixed: true, open: true },
      { id: 'adim-1', title: 'Kontrol', model: SONNET, effort: 'medium', instruction: 'Taslakta yanlış ya da eksik bilgi var mı bak, varsa düzelt.' },
    ] },
    { name: 'parny', title: 'Parny', builtin: true, when: '3 dakikada bir', result: "Meydan'a araştırmayı yazar", updated_at, steps: [
      { id: 'look', title: 'Kanala bakar', model: HAIKU, effort: 'low', fixed: true },
      { id: 'research', title: 'Alarmı araştırır', model: SONNET, effort: 'high', fixed: true, open: true },
    ] },
    { name: 'review', title: 'MR', builtin: true, when: '5 dakikada bir, hafta içi', result: "Meydan'a inceleme yazar", updated_at, steps: [
      { id: 'look', title: "Kanaldaki MR'lara bakar", model: HAIKU, effort: 'low', fixed: true },
      { id: 'review', title: "MR'ı inceler", model: OPUS, effort: 'high', fixed: true, open: true },
    ] },
    { name: 'takip', title: 'Takip saati', builtin: true, when: 'Takibin zamanı gelince', updated_at, steps: [
      { id: 'check', title: 'Zamanı gelen takibe bakar', model: SONNET, effort: 'high', fixed: true },
      { id: 'conditions', title: 'Beklenen koşulları yoklar', model: SONNET, effort: 'high', fixed: true },
    ] },
    { name: 'sabah-ozeti', title: 'Sabah MR özeti', mode: 'shadow', at: ['09:00', '17:30'], weekdays: true, output: 'notify', updated_at, updated_by: 'agent', steps: [
      { id: 'adim-1', title: 'Bakar ve listeler', model: HAIKU, effort: 'low', instruction: "Onay bekleyen MR'ları listele." },
      { id: 'adim-2', title: 'Özetler', model: SONNET, effort: 'medium', instruction: 'Her MR için tek cümle yaz: ne değişiyor, ne bekliyor.' },
    ] },
    { name: 'haftalik-rapor', title: 'Haftalık entegrasyon ve tedarikçi raporu', mode: 'off', every_minutes: 120, weekdays: true, from: '09:00', to: '18:00', output: 'lounge', updated_at, updated_by: 'user', steps: [
      { id: 'adim-1', title: 'Açık maddeleri ve bekleyen incelemeleri toplar', model: HAIKU, effort: 'low', instruction: 'Açık maddeleri listele.' },
      { id: 'adim-2', title: 'Tedarikçi hata oranlarını karşılaştırır', model: SONNET, effort: 'medium', instruction: 'Geçen haftaya göre değişimi yaz.' },
      { id: 'adim-3', title: 'Kök sebep araştırır', model: OPUS, effort: 'high', instruction: 'Artışın sebebini bul.' },
      { id: 'adim-4', title: 'Riskleri sıralar', model: 'claude-fable-5-2', effort: 'xhigh', instruction: 'En riskli üç konuyu yaz.' },
      { id: 'adim-5', title: 'Raporu yazar', model: SONNET, effort: 'high', instruction: 'Kısa bir rapor yaz.' },
      { id: 'adim-6', title: 'Sayıları denetler', model: SONNET, effort: 'medium', instruction: 'Sayıları kaynağıyla karşılaştır.' },
    ] },
  ]
}

// DemoFlows akışların tarayıcıda duran örneğidir; kayıt, silme ve deneme gerçek sunucu gibi davranır.
export class DemoFlows {
  private flows = seed()
  private nextStep = 100
  constructor(private changed: () => void) {}
  list(): FlowList { return structuredClone({ flows: this.flows, models: MODELS, efforts: EFFORTS, runner: true }) }
  save(name: string, patch: FlowPatch): Flow {
    const current = this.flows.find(flow => flow.name === name)
    const { seen, ...changes } = patch
    if (current && seen && seen !== current.updated_at) throw Object.assign(new Error('akış bu arada başka yerden değişti'), { status: 409 })
    const next: Flow = { ...current ?? { name, title: name, mode: 'shadow', output: 'lounge', steps: [] }, ...structuredClone(changes), updated_at: new Date().toISOString(), updated_by: 'user' }
    next.steps = next.steps.map(step => ({ ...step, id: step.id || `adim-${this.nextStep++}` }))
    return this.put(next)
  }
  remove(name: string) {
    const original = seed().find(flow => flow.name === name && flow.builtin)
    this.flows = original ? this.flows.map(flow => flow.name === name ? { ...original, proposal: undefined } : flow) : this.flows.filter(flow => flow.name !== name)
    this.changed()
  }
  decide(name: string, accept: boolean, seen: string): Flow {
    const flow = this.flows.find(item => item.name === name)
    if (!flow?.proposal || flow.proposal.at !== seen) throw Object.assign(new Error('akış bu arada başka yerden değişti'), { status: 409 })
    const { proposal, ...rest } = flow
    return this.put(accept ? { ...rest, steps: structuredClone(proposal.steps), updated_at: new Date().toISOString(), updated_by: 'user' } : rest)
  }
  tryOnce(name: string): Flow {
    const flow = this.flows.find(item => item.name === name)
    if (!flow) throw new Error('akış bulunamadı')
    const requested_at = new Date().toISOString()
    setTimeout(() => {
      const latest = this.flows.find(item => item.name === name)
      if (latest) this.put({ ...latest, trial: { requested_at, at: new Date().toISOString(), items: [
        { title: 'hotel !8501 Oda listesinde sıralama', text: 'Bir onay bekliyor, testler yeşil.', url: 'https://git.example.com/hotel/-/merge_requests/8501', send: true, why: 'iki gündür bekliyor' },
        { title: 'hotel !8490 Log düzeltmesi', send: false, why: 'henüz taslak' },
      ] } })
    }, 1500)
    return this.put({ ...flow, trial: { requested_at } })
  }
  private put(next: Flow): Flow {
    this.flows = this.flows.some(flow => flow.name === next.name) ? this.flows.map(flow => flow.name === next.name ? next : flow) : [...this.flows, next]
    this.changed()
    return structuredClone(next)
  }
}
