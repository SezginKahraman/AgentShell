// Kullanım sayfasının ve ⌘K aramasının tarayıcıda duran örnek verisi.
import { plain } from '../plain'
import { dateKey } from '../sprints'
import type { SearchHit, SearchKind, SearchResult, Usage } from '../types'

const HAIKU = 'claude-haiku-5-5', SONNET = 'claude-sonnet-5-6', OPUS = 'claude-opus-5-6', FABLE = 'claude-fable-5-2'
const HOUR = 3_600_000
const fromNow = (hours: number) => new Date(Date.now() + hours * HOUR).toISOString()
const BED = '3f9c21ab-5d7e-4c1a-9b0e-0a1b2c3d4e5f', OTS = 'b71e04d2-8a31-4f6b-a2c4-1d2e3f405162'
const WEIGHTS = [6, 9, 4, 12, 7, 2, 3, 10, 8, 11]

export function demoUsage(days: number): Usage {
  const now = new Date()
  const list = Array.from({ length: days === 1 ? now.getHours() + 1 : days }, (_, index) => {
    const at = new Date(now)
    if (days === 1) at.setHours(index, 0, 0, 0); else at.setDate(at.getDate() - (days - 1 - index))
    // Gece saatleri boştur.
    const cost = days === 1 && index < 8 && index < now.getHours() ? 0 : WEIGHTS[index % WEIGHTS.length]
    const haiku = .05 + (index % 3) * .02, sonnet = .2 + (index % 4) * .08, fable = index % 5 === 2 ? .1 : 0
    const models: Record<string, number> = cost ? { [OPUS]: 1 - haiku - sonnet - fable, [SONNET]: sonnet, [HAIKU]: haiku, ...(fable ? { [FABLE]: fable } : {}) } : {}
    return { day: days === 1 ? `${dateKey(at)}T${String(index).padStart(2, '0')}` : dateKey(at), cost, models }
  })
  return {
    since: fromNow(-24 * days), scanning: days === 30,
    limits: [
      { account: 'demo', at: fromNow(-.1), five_hour: { used: .16, resets_at: fromNow(2.5) }, seven_day: { used: .86, resets_at: fromNow(58) } },
      { account: 'demo-ekip', at: fromNow(-3), five_hour: { used: .97, resets_at: fromNow(1) }, seven_day: { used: .42, resets_at: fromNow(110) } },
    ],
    models: [{ id: OPUS, name: 'Opus 5.6', share: .66 }, { id: SONNET, name: 'Sonnet 5.6', share: .25 }, { id: HAIKU, name: 'Haiku 5.5', share: .06 }, { id: FABLE, name: 'Fable 5.2', share: .03 }],
    days: list,
    sources: [
      { source: 'chat', id: BED, title: 'HOT-38017 yatak tipi ve adedi', share: .34, calls: 182, models: { [OPUS]: .92, [HAIKU]: .08 } },
      { source: 'flow', id: 'slack', title: 'Slack', share: .27, calls: 640, models: { [OPUS]: .7, [SONNET]: .22, [HAIKU]: .08 }, steps: [
        { id: 'draft', title: 'Taslağı yazar', model: OPUS, share: .19, calls: 41 },
        { id: 'adim-1', title: 'Kontrol', model: SONNET, share: .06, calls: 41 },
        { id: 'look', title: 'Mesajlara bakar', model: HAIKU, share: .02, calls: 558 },
      ] },
      { source: 'flow', id: 'review', title: 'MR', share: .18, calls: 96, models: { [OPUS]: .96, [HAIKU]: .04 }, steps: [
        { id: 'review', title: "MR'ı inceler", model: OPUS, share: .17, calls: 12 },
        { id: 'look', title: "Kanaldaki MR'lara bakar", model: HAIKU, share: .01, calls: 84 },
      ] },
      { source: 'chat', id: OTS, title: 'OTS booking_room migration', share: .1, calls: 58, models: { [SONNET]: 1 } },
      { source: 'check', id: 'HOT-38017', title: 'HOT-38017 yatak tipi ve adedi', share: .07, calls: 9, models: { [SONNET]: .6, [FABLE]: .4 } },
      { source: 'other', id: 'other', title: 'Diğer', share: .04, calls: 37, models: { [SONNET]: .5, [HAIKU]: .5 } },
    ],
  }
}

const found = (): [SearchKind, SearchHit][] => [
  ['work_item', { id: 'HOT-38017', title: 'Yatak tipi ve adedi', text: 'Stage testinde: yatak tipi ve adedi rezervasyona yazılıyor.', at: fromNow(-3) }],
  ['work_item', { id: 'HOT-39734', title: 'NEXO webhook', text: 'DevOps SQL Request bekliyor; ödeme mutabakatı günde bir çalışacak.', at: fromNow(-26) }],
  ['lounge', { id: '1', message_id: 1, title: 'Yatak tipi seçimi', text: 'Günaydın. Yatak tipi seçimine başladım, önce booking tarafındaki kolonlara bakıyorum.', at: fromNow(-1.2) }],
  ['lounge', { id: '6', message_id: 6, title: 'Sen', text: '@OTS migration işin bitince haber ver, stage tag ondan sonra.', at: fromNow(-.5) }],
  ['page', { id: '1', title: 'Yatak tipi seçimi nasıl akıyor', text: 'Seçilen yatak tipi rezervasyon isteğine eklenir ve ödeme adımına taşınır.', at: fromNow(-20) }],
  ['chat', { id: BED, session_id: BED, title: 'HOT-38017 yatak tipi ve adedi', text: 'Yatak tipi seçimi rezervasyona yazılıyor; ödeme adımını da denedim.', at: fromNow(-5) }],
]

// demoSearch sunucu gibi arar: bütün kelimeler geçmeli, kelime başı da sayılır.
export function demoSearch(query: string): SearchResult {
  const words = plain(query).split(/\s+/).filter(Boolean)
  const hits = found().filter(([, hit]) => {
    const tokens = plain(`${hit.id} ${hit.title} ${hit.text}`).split(/[^a-z0-9]+/)
    return words.every(word => tokens.some(token => token.startsWith(word.split(/[^a-z0-9]+/)[0])))
  })
  const groups = (['work_item', 'lounge', 'page', 'chat'] as SearchKind[]).map(kind => ({ kind, hits: hits.filter(([of]) => of === kind).map(([, hit]) => hit) }))
  return { scanning: false, groups: groups.filter(group => group.hits.length).map(group => ({ ...group, total: group.hits.length })) }
}
