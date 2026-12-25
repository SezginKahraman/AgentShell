import { BOT_COLORS } from './agentBot'
import type { LoungeMember, LoungeMessage } from './types'

// Aynı ajanın bu süre içindeki art arda satırları tek başlık altında toplanır.
export const GROUP_MS = 5 * 60_000

// EventGroup art arda gelen benzer olay satırlarıdır: aynı ajanın Jira geçişleri ya da birebir aynı satırı tek satırda toplanır.
export interface EventGroup { item: LoungeMessage; ids: number[]; text: string }
export function groupMessages(messages: LoungeMessage[]): EventGroup[] {
  const out: (EventGroup & { items: LoungeMessage[] })[] = []
  for (const item of messages) {
    const last = out.at(-1)
    const same = last && item.kind === 'event' && last.item.kind === 'event' && last.item.session_id === item.session_id && last.item.event_kind === item.event_kind && Date.parse(item.at) - Date.parse(last.items[last.items.length - 1].at) < GROUP_MS
      && (item.event_kind === 'jira_transition' || last.items.every(other => other.text === item.text && other.work_item === item.work_item))
    if (same) { last.items.push(item); last.ids.push(item.id) } else out.push({ item, ids: [item.id], text: '', items: [item] })
  }
  return out.map(({ item, ids, items }) => {
    if (items.length === 1) return { item, ids, text: item.work_item && !item.text.includes(item.work_item) ? `${item.text} · ${item.work_item}` : item.text }
    const texts = [...new Set(items.map(other => other.text))], keys = [...new Set(items.map(other => other.work_item).filter(Boolean))].join(', ')
    const head = texts.length === 1 ? `${texts[0]} (${items.length} kez)` : `${items.length} Jira geçişi`
    return { item, ids, text: keys && !head.includes(keys) ? `${head} · ${keys}` : head }
  })
}

// Talk bir konuşmadır: soru ve altındaki cevaplar. Steps iki konuşma arasında ajanların kendiliğinden düşen adımlarıdır.
export interface Talk { kind: 'talk'; id: number; at: string; root: LoungeMessage; replies: LoungeMessage[] }
export interface Steps { kind: 'steps'; id: number; at: string; items: LoungeMessage[] }
export type FeedBlock = Talk | Steps

const dayKey = (at: string) => new Date(at).toDateString()

// rootOf mesajın bağlı olduğu konuşmanın ilk mesajıdır; cevap değilse ya da sorusu yüklü değilse kendisidir.
export function rootOf(item: LoungeMessage, byID: Map<number, LoungeMessage>): LoungeMessage {
  let root = item
  for (let up = item.reply_to; up && up < root.id;) { // yanıt hep kendinden eskisine verilir: döngü kurulamaz
    const parent = byID.get(up)
    if (!parent || parent.kind === 'event') break
    root = parent
    up = parent.reply_to
  }
  return root
}

// AWAIT_MS mesajın altında ajanın durumunun izlendiği süredir; daha eskisinde ajan çoktan başka işe geçmiştir.
const AWAIT_MS = 3600_000

// awaited adıyla seslenilen ajanların cevap beklenen son mesajlarıdır: mesajı almış ama o konuşmaya henüz yazmamış ajanlar, mesajın kimliğiyle.
export function awaited(messages: LoungeMessage[], members: LoungeMember[], now = Date.now()): Map<number, LoungeMember[]> {
  const byID = new Map(messages.map(item => [item.id, item])), out = new Map<number, LoungeMember[]>()
  for (const member of members) {
    const asked = messages.filter(item => item.kind === 'user' && item.to?.includes(member.nickname) && item.seen_by?.includes(member.nickname)).at(-1)
    if (!asked || now - Date.parse(asked.at) > AWAIT_MS) continue
    const talk = rootOf(asked, byID)
    if (messages.some(item => item.id > asked.id && item.kind === 'agent' && item.session_id === member.session_id && rootOf(item, byID) === talk)) continue
    out.set(asked.id, [...out.get(asked.id) ?? [], member])
  }
  return out
}

// buildFeed akışı konuşmalara ve adım özetlerine ayırır. Konuşma başladığı yerde durur: yeni cevap onu taşımaz, kullanıcı okuduğu yeri kaybetmez.
// flat (arama) her satırı olduğu yerde tek başına bırakır ve madde kaydı satırlarını da gösterir; normalde onlar ajanın kartındadır.
export function buildFeed(messages: LoungeMessage[], { steps = true, flat = false }: { steps?: boolean; flat?: boolean } = {}): FeedBlock[] {
  const byID = new Map(messages.map(item => [item.id, item]))
  const talks = new Map<number, Talk>(), out: FeedBlock[] = []
  for (const item of messages) {
    if (item.kind === 'event') {
      if (steps && (flat || item.event_kind !== 'item_update')) out.push({ kind: 'steps', id: item.id, at: item.at, items: [item] })
      continue
    }
    const root = flat ? item : rootOf(item, byID)
    const talk = talks.get(root.id)
    if (talk && root !== item) talk.replies.push(item); else {
      const fresh: Talk = { kind: 'talk', id: item.id, at: item.at, root: item, replies: [] }
      talks.set(item.id, fresh)
      out.push(fresh)
    }
  }
  if (flat) return out
  return out.reduce<FeedBlock[]>((merged, block) => {
    const last = merged.at(-1)
    if (block.kind === 'steps' && last?.kind === 'steps' && dayKey(last.at) === dayKey(block.at)) { last.items.push(...block.items); last.at = block.at } else merged.push(block)
    return merged
  }, [])
}

// ReplyNode bir cevap ve ona verilen cevaplardır.
export interface ReplyNode { item: LoungeMessage; children: ReplyNode[] }

// replyTree konuşmanın cevaplarını kime verildiğine göre iç içe dizer. replies eskiden yeniye sıralıdır ve hepsi root'a bağlanır (buildFeed).
export function replyTree(root: LoungeMessage, replies: LoungeMessage[]): ReplyNode[] {
  const top: ReplyNode[] = [], nodes = new Map<number, ReplyNode>([[root.id, { item: root, children: top }]])
  for (const item of replies) {
    const node: ReplyNode = { item, children: [] }
    nodes.set(item.id, node);
    (nodes.get(item.reply_to ?? 0)?.children ?? top).push(node)
  }
  return top
}

const STEP_NAMES: Record<string, string> = { mr: 'MR', tag: 'tag', deploy: 'deploy', jira_transition: 'Jira geçişi' }

// stepDigest adımları ajan başına toplar ve sayar: "2 deploy, 4 Jira geçişi".
export function stepDigest(items: LoungeMessage[]): { item: LoungeMessage; items: LoungeMessage[]; text: string }[] {
  const agents = new Map<string, { item: LoungeMessage; items: LoungeMessage[]; counts: Map<string, number> }>()
  for (const item of items) {
    const key = item.session_id ?? item.nickname, name = STEP_NAMES[item.event_kind ?? ''] ?? 'adım'
    const agent = agents.get(key) ?? { item, items: [], counts: new Map<string, number>() }
    agent.items.push(item)
    agent.counts.set(name, (agent.counts.get(name) ?? 0) + 1)
    agents.set(key, agent)
  }
  return [...agents.values()].map(({ item, items: own, counts }) => ({ item, items: own, text: [...counts].map(([name, count]) => `${count} ${name}`).join(', ') }))
}

// Renk çeşnileri: ilk sekizi robotların renkleriyle (BOT_COLORS) aynı sıradadır, sonrakiler yalnız çakışmada kullanılır.
const HUES = [160, 45, 295, 75, 10, 215, 260, 130, 330, 185, 237, 100]
export interface LoungeColor { text: string; bot: readonly [string, string] }
const paint = (index: number): LoungeColor => ({ text: `oklch(var(--nick-l) .13 ${HUES[index]})`, bot: BOT_COLORS[index] ?? [`oklch(.88 .1 ${HUES[index]})`, `oklch(.62 .17 ${HUES[index]})`] })

export const colorKey = (item: Pick<LoungeMessage | LoungeMember, 'session_id' | 'nickname'>) => item.session_id || item.nickname

// loungeColors her ajana ayrı renk verir: kendi rengi boştaysa o, değilse kullanılmayan bir renk. Etkin ajanlar önce seçer; renkler biterse kendi rengi kalır.
// kept önceki çizimde verilen renklerdir: yeni ajan gelince ya da eski sayfa açılınca ekrandakilerin rengi değişmez.
export function loungeColors(members: LoungeMember[], messages: LoungeMessage[], kept = new Map<string, number>()): (item: Pick<LoungeMessage | LoungeMember, 'session_id' | 'nickname' | 'color'>) => LoungeColor {
  const own = (color: number) => ((color % 8) + 8) % 8
  const given = new Map<string, number>(), used = new Set<number>()
  const people = [...[...members].sort((a, b) => colorKey(a).localeCompare(colorKey(b))), ...messages.filter(item => item.kind !== 'user')]
  for (const person of people) {
    const key = colorKey(person), before = kept.get(key)
    if (before == null || given.has(key) || used.has(before)) continue
    given.set(key, before)
    used.add(before)
  }
  // 185 (9. sıra) yeşille turkuazın arasındadır, en son verilir.
  for (const person of people) {
    const key = colorKey(person)
    if (given.has(key)) continue
    let index = own(person.color)
    if (used.has(index)) index = [8, 10, 11, 9, 0, 1, 2, 3, 4, 5, 6, 7].find(free => !used.has(free)) ?? index
    given.set(key, index)
    used.add(index)
  }
  given.forEach((index, key) => kept.set(key, index))
  return item => paint(given.get(colorKey(item)) ?? own(item.color))
}
