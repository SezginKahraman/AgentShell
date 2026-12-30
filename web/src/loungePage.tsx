import { useContext, Fragment, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { CheckCheck, ChevronRight, ClipboardPen, GitPullRequest, MessageSquareText, Pencil, Reply, Rocket, Trash2, X, Send, SquareKanban, Tag } from 'lucide-react'
import { AgentBot, AsksContext, botLabel, botStateOf } from './agentBot'
import type { AgentShellApi } from './api/client'
import { AddChats } from './addChats'
import { AttachButton, AttachmentTray, DropHint, MessageFiles, quoteText, splitFiles, useAttachments, withFiles } from './attachments'
import type { Attachment } from './attachments'
import { ClosedChats } from './closedChats'
import { shortDuration } from './agents'
import { awaited, buildFeed, GROUP_MS, groupMessages, loungeColors, replyTree, rootOf, stepDigest } from './loungeFeed'
import type { LoungeColor, ReplyNode } from './loungeFeed'
import { Markdown } from './markdown'
import { needsLook } from './followUps'
import { LoungeReminders } from './reminders'
import { needsUser, priorityOf, RepliesDialog, ReplyInbox } from './loungeReplies'
import type { RepliesView } from './loungeReplies'
import { PageCard, PagesDialog } from './loungePages'
import { StarButton } from './favorites'
import { DoneDialog } from './loungeDone'
import type { PageView } from './loungePages'
import { QuestionActions, QuestionInbox } from './loungeQuestions'
import { readAgentRequest } from './agentRequest'
import type { AgentRequest } from './agentRequest'
import { NewChatDialog } from './chat'
import { OpenInAppButton } from './chatApp'
import { ChatLink, MentionButton, rowAction } from './chatLink'
import { DigestCard } from './digest'
import { ApprovalInbox, BlockedNote } from './loungeApprovals'
import { ReviewInbox } from './loungeReviews'
import { watcherName, Watchers } from './watchers'
import { BoxResizer, MentionBox, useBoxHeight } from './mentionBox'
import type { LoungeTarget } from './notices'
import { keep, recall, useKept } from './places'
import { midWork } from './versionBanner'
import { WorkingTag } from './workingTag'
import type { ChatApp, FollowUp, LoungeMember, LoungeMessage, LoungeReply, LoungeSeen, LoungeSnapshot } from './types'
import { button, buttonPrimary, buttonSmall, card, chip, cn, field, iconButtonGhost, segmented, segmentItem, segmentItemActive } from './ui'

// TRIED deneme bildirimini kimin gösterdiğine göre kullanıcıya söylenen cümledir.
const TRIED: Record<string, string> = { app: 'Deneme bildirimi Mac uygulamasından gönderildi.', web: 'Deneme bildirimi tarayıcıdan gönderildi.', system: 'Deneme bildirimi eski sistem yolundan gönderildi, tıklayınca bir şey açmaz. Mac uygulamasını aç ya da tarayıcıda izin ver.' }
// Sunucudan bir seferde istenen mesaj sayısı (client.ts lounge).
const PAGE_SIZE = 100
// Cevap beklenen ajan çalışırken ne yaptığı bu aralıkla yeniden okunur: aracın başlaması tek başına olay üretmez.
const LIVE_MS = 3000
const SEEN_KEY = 'agentshell.lounge.seen'

// readLoungeSeen bu tarayıcının kendi kaydıdır; sunucununki gelene kadar az önce görülen yine yeni sayılmasın. Eski kayıt tek sayıydı (upTo).
export const readLoungeSeen = (): LoungeSeen => {
  try {
    const saved = JSON.parse(localStorage.getItem(SEEN_KEY) ?? '0') as number | LoungeSeen
    return typeof saved === 'number' ? { upTo: saved, missed: [] } : saved
  } catch { return { upTo: 0, missed: [] } }
}
export const writeLoungeSeen = (seen: LoungeSeen) => { try { localStorage.setItem(SEEN_KEY, JSON.stringify(seen)) } catch { /* özel kip */ } }

// isUnseen mesajın bilinen kayıtların hiçbirinde görülmediğini söyler. Hiç kayıt yoksa Meydan ilk kez açılıyordur: hiçbir mesaj yeni sayılmaz.
const isUnseen = (id: number, ...records: (LoungeSeen | undefined)[]) => {
  const known = records.filter(seen => seen !== undefined && seen.upTo > 0) as LoungeSeen[]
  return known.length > 0 && known.every(seen => id > seen.upTo || seen.missed.includes(id))
}

// loungeUnread kullanıcının mesajlarına gelen, daha görmediği cevapların sayısıdır. Ajanların bilgi satırları ve kendi aralarındaki konuşma sayılmaz.
export const loungeUnread = (snapshot: LoungeSnapshot | null, own: LoungeSeen) => (snapshot?.answers ?? []).filter(id => isUnseen(id, own, snapshot?.seen)).length

// newAgentPosts görülmemiş ajan mesajlarıdır; cevaplar son sayfadan eski olsa da kaçmaz.
const newAgentPosts = ({ messages, answers = [], seen }: LoungeSnapshot, own: LoungeSeen) => [...new Set([...messages.filter(item => item.kind === 'agent').map(item => item.id), ...answers])].filter(id => isUnseen(id, own, seen))

type ColorOf = ReturnType<typeof loungeColors>

const EVENT_ICONS: Record<string, ReactNode> = { mr: <GitPullRequest />, tag: <Tag />, deploy: <Rocket />, jira_transition: <SquareKanban />, item_update: <ClipboardPen /> }

// mergeMessages yeni sayfayı eldekilerle birleştirir: eski sayfalar korunur, aynı kimlikte sunucunun son hâli kazanır (ad sonradan kesinleşebilir).
// latest, next'in akışın son sayfası olduğunu söyler: ondan yeni görünen satır akıştan alınmıştır, ekranda kalmaz.
export function mergeMessages(current: LoungeMessage[], next: LoungeMessage[], latest = false): LoungeMessage[] {
  if (latest && !next.length) return next
  // Uzun bir kopukluktan sonra son sayfa eldekilere değmiyorsa arada görünmeyen boşluk kalmasın: yeniden son sayfadan başlanır.
  if (current.length && next.length >= PAGE_SIZE && next[0].id > current[current.length - 1].id + 1) return next
  // Son sayfanın kapsadığı aralıkta artık olmayan satır (yinelenen mesaj silindi) ekranda kalmaz.
  const from = next[0]?.id ?? Infinity, kept = new Set(next.map(item => item.id))
  const byID = new Map(current.filter(item => item.id < from || kept.has(item.id) || !latest && item.id > next[next.length - 1].id).map(item => [item.id, item]))
  next.forEach(item => byID.set(item.id, item))
  return [...byID.values()].sort((a, b) => a.id - b.id)
}

// ALL bütün ajanlara seslenen etikettir (domain.MentionsAll ile aynı kural); kişi etiketlerinden ayrı renktedir.
const ALL = /(?:^|[\s(])@(?:all|herkes)(?![\p{L}\p{N}_])/iu
const ALL_LABEL = 'rounded-md bg-purple-soft shadow-[inset_0_0_0_1px_var(--purple-border)]'

// anyCase harfin büyük/küçük ve Türkçe karşılıklarını da kabul eder (domain.FoldNickname ile aynı kural): "@freya" da "Freya"ya gider.
const SAME_LETTERS = ['iıİI', 'sşSŞ', 'gğGĞ', 'uüUÜ', 'oöOÖ', 'cçCÇ']
const anyCase = (name: string) => [...name].map(letter => /\p{L}/u.test(letter) ? `[${SAME_LETTERS.find(group => group.includes(letter)) ?? letter.toLowerCase() + letter.toUpperCase()}]` : letter.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('')

// tokenPattern adresleri, @adları ve madde anahtarlarını yakalar. Adlar boşluk içerebildiği için bilinen adlardan kurulur; uzun ad önce denenir.
function tokenPattern(names: string[]): RegExp {
  const known = [...new Set(names)].filter(Boolean).sort((a, b) => b.length - a.length).map(anyCase)
  const mention = `(?<![\\p{L}\\p{N}_])@(?:[aA][lL][lL]|[hH][eE][rR][kK][eE][sS])(?![\\p{L}\\p{N}_])|${known.length ? `@(?:${known.join('|')})(?![\\p{L}\\p{N}])|` : ''}`
  return new RegExp(`(https?:\\/\\/[^\\s<>"']+|${mention}\\b(?!(?:UTF|SHA|ISO|RFC|AES|HTTP)-)[A-Z][A-Z0-9]+-\\d+\\b)`, 'u')
}

// LoungeText düz metindeki adresleri, @adları ve madde anahtarlarını bağlar. HTML yorumlanmaz.
export function LoungeText({ text, names = [], onOpenItem }: { text: string; names?: string[]; onOpenItem: (key: string) => void }) {
  return <>{text.split(tokenPattern(names)).map((part, index) => {
    if (index % 2 === 0) return <Fragment key={index}>{part}</Fragment>
    if (ALL.test(part)) return <strong key={index} data-testid="tag-all" className={cn(ALL_LABEL, 'px-1.5 py-0.5 font-bold text-purple-text')}>{part}</strong>
    if (part.startsWith('@')) return <strong key={index} className="rounded bg-blue-soft px-1 font-semibold text-blue-text">{part}</strong>
    if (part.startsWith('http')) return <a key={index} href={part} target="_blank" rel="noreferrer noopener" className="text-blue-text underline">{part}</a>
    return <button key={index} type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => onOpenItem(part)}>{part}</button>
  })}</>
}

const clock = (at: string) => new Date(at).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })
const shortDay = (at: string) => new Date(at).toLocaleDateString('tr-TR', { day: 'numeric', month: 'short' })
const day = (at: string) => new Date(at).toLocaleDateString('tr-TR', { day: 'numeric', month: 'long', weekday: 'long' })

type Side = 'agents' | 'approvals' | 'questions' | 'slack' | 'reviews'

export interface WaitingItem { key: string; title: string; reason: string }

// silentText çalışıyor görünen ama bir süredir adım atmayan ajan için ek yazıdır (uzun komut, takılma ya da kapanan pencere olabilir).
const SILENT_MS = 10 * 60_000
export const silentText = (member: Pick<LoungeMember, 'state' | 'last_event_at'>, now: number): string => {
  const quiet = now - Date.parse(member.last_event_at)
  return member.state === 'working' && quiet >= SILENT_MS ? ` · ${shortDuration(quiet, true)}'dır ses yok` : ''
}

export interface LoungePageProps {
  api: Pick<AgentShellApi, 'seeReview' | 'decidePermission' | 'permissionText' | 'chatFolders' | 'startChat' | 'addLoungeMember' | 'loungeChats' | 'untrackAgent' | 'answerQuestion' | 'lounge' | 'postLounge' | 'renameLounge' | 'deleteLoungeMessage' | 'loungeDone' | 'markLoungeDone' | 'decideLoungeReply' | 'setReplyPriority' | 'tryNotice' | 'setLoungeNotifications' | 'workDay' | 'actFollowUp' | 'pauseFollowUps' | 'addReminder' | 'closeReminder' | 'snoozeReminder' | 'loungePage' | 'loungePages' | 'deleteLoungePage' | 'loungePagePDF' | 'uploadFile'>
  snapshot: LoungeSnapshot | null
  // waitingItems tahtada kullanıcıdan bir şey bekleyen ya da engelli maddelerdir.
  waitingItems?: WaitingItem[]
  onOpenItem: (key: string) => void
  onOpenChat: (sessionID: string) => void
  // calendar Meydan'ın üstünde açılan takvim penceresidir, calendarHref tam sayfa adresi.
  calendar: (onClose: () => void) => ReactNode
  calendarHref: string
  // kept yarım kalan mesajdır: bir ajanın sohbetine gidip dönünce yazı kutusu bıraktığın gibi durur.
  kept?: RefObject<LoungeDraft>
  // onRefresh Meydan'ı sunucudan yeniden okur: gönderilen mesaj olay beklemeden görünür, reddedilen kararda kartın son hâli gelir.
  onRefresh?: () => void
  // onSeen neyin görüldüğünü bildirir (kenar çubuğundaki sayı ona göre düşer).
  onSeen: (seen: LoungeSeen) => void
  // target bildirimden gelen karttır ya da mesajdır; gösterilince onTargetShown çağrılır.
  target?: LoungeTarget | null
  onTargetShown?: () => void
  // onAskNotices tarayıcının bildirim iznini ister; izin yalnız kullanıcı tıklayınca istenebilir.
  onAskNotices?: () => void
}

// LoungeDraft yazı kutusunun hâlidir: metin, yanıtlanan mesaj, adına seslenilen sohbetler ve eklenen dosyalar.
export interface LoungeDraft { text: string; replyTo: LoungeMessage | null; picked: Map<string, string>; files?: Attachment[] }

// LoungePage ortak sohbet ekranıdır: solda akış ve yazı kutusu, sağda etkin ajanlar.
export function LoungePage({ api, snapshot, waitingItems = [], onOpenItem, onOpenChat, calendar, calendarHref, kept, onRefresh, onSeen, target, onTargetShown, onAskNotices }: LoungePageProps) {
  const [messages, setMessages] = useState<LoungeMessage[]>(snapshot?.messages ?? [])
  const [older, setOlder] = useState<'idle' | 'loading' | 'done'>('idle')
  const [showEvents, setShowEvents] = useKept('lounge-events', true)
  const [query, setQuery] = useKept('lounge-query', '')
  const own = useRef<LoungeDraft>({ text: '', replyTo: null, picked: new Map() })
  const store = kept ?? own
  const attachments = useAttachments(file => api.uploadFile(file), { kept: store })
  const [replyTo, setReplyTo] = useState(store.current.replyTo)
  const [draft, setDraft] = useState(store.current.text)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => { const timer = window.setInterval(() => setNow(Date.now()), 30_000); return () => window.clearInterval(timer) }, [])
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  // unseen ekrana henüz girmemiş ajan mesajlarıdır: konuşmalar yerinde durduğu için yeni cevap yukarıda da olabilir.
  const [unseen, setUnseen] = useState(() => snapshot ? newAgentPosts(snapshot, readLoungeSeen()) : [])
  const [tried, setTried] = useState('')
  useEffect(() => {
    if (!tried) return
    const timer = window.setTimeout(() => setTried(''), 15_000)
    return () => window.clearTimeout(timer)
  }, [tried])
  const stream = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLTextAreaElement>(null)
  const lastID = useRef(snapshot?.messages.at(-1)?.id ?? 0)
  // anchor ekrandaki ilk satırdır: yukarıya cevap ya da eski sayfa eklenince o satır yerinde tutulur.
  const anchor = useRef(recall<{ id: string; top: number } | null>('lounge-line', null))
  // Geri dönünce akış bırakılan satırda açılır; o satır artık listede yoksa en altta.
  const atBottom = useRef(!snapshot?.messages.some(item => String(item.id) === anchor.current?.id))
  // answering cevap yazılırken akıştaki son mesajdır: kullanıcının ondan sonraki cevabı akışa düşünce ekrana getirilir.
  const answering = useRef(0)

  useEffect(() => {
    if (!snapshot) return
    const incoming = newAgentPosts(snapshot, lastID.current ? { upTo: lastID.current, missed: [] } : readLoungeSeen())
    if (lastID.current && (snapshot.messages[0]?.id ?? 0) > lastID.current + 1) setOlder('idle') // mergeMessages son sayfadan yeniden başlar: arada kalanlar yine yüklenebilir
    lastID.current = Math.max(lastID.current, snapshot.messages.at(-1)?.id ?? 0)
    setMessages(current => mergeMessages(current, snapshot.messages, true))
    // Başka pencerede görülen burada da görülmüştür.
    setUnseen(current => { const left = snapshot.seen ? current.filter(id => isUnseen(id, snapshot.seen)) : current; return incoming.length || left.length < current.length ? [...left, ...incoming] : current })
  }, [snapshot])

  const newest = messages.at(-1)?.id ?? 0
  const lines = () => [...stream.current?.querySelectorAll<HTMLElement>('[data-message]') ?? []]
  // look ekrana giren mesajları görülmüş sayar ve ekrandaki ilk satırı hatırlar.
  const look = useCallback(() => {
    const box = stream.current?.getBoundingClientRect()
    if (!box) return
    const shown = new Set<number>()
    anchor.current = null
    for (const line of lines()) {
      const { top, bottom } = line.getBoundingClientRect()
      if (bottom <= box.top) continue
      if (top >= box.bottom) break
      anchor.current ??= { id: line.dataset.message!, top: top - box.top }
      if (bottom <= box.bottom || top <= box.top + box.height / 2) shown.add(Number(line.dataset.message))
    }
    keep('lounge-line', atBottom.current ? null : anchor.current)
    // Başka ekranda açık duran, bakılmayan pencere görmüş sayılmaz: görülen her yerde görülmüş olur.
    if (!document.hidden && document.hasFocus()) setUnseen(current => current.some(id => shown.has(id)) ? current.filter(id => !shown.has(id)) : current)
  }, [])
  const jump = (id: number) => {
    atBottom.current = false
    setMarked(id)
    setUnseen(current => current.filter(other => other !== id))
    // Yalnız akış kayar: scrollIntoView sayfanın kendisini de kaydırırdı.
    const box = stream.current, line = box?.querySelector(`[data-message="${id}"]`)?.getBoundingClientRect()
    if (box && line) box.scrollTop += line.top - box.getBoundingClientRect().top - Math.max(0, (box.clientHeight - line.height) / 2)
  }
  useLayoutEffect(() => {
    const element = stream.current
    if (!element) return
    const mine = answering.current ? messages.find(item => item.id > answering.current && item.kind === 'user' && item.reply_to) : undefined
    if (mine) { answering.current = 0; jump(mine.id) } else if (atBottom.current) element.scrollTop = element.scrollHeight
    else if (anchor.current) {
      const line = element.querySelector(`[data-message="${anchor.current.id}"]`)
      if (line) element.scrollTop += line.getBoundingClientRect().top - element.getBoundingClientRect().top - anchor.current.top
    }
    look()
  }, [messages, newest, look])
  useEffect(() => {
    document.addEventListener('visibilitychange', look); window.addEventListener('focus', look)
    return () => { document.removeEventListener('visibilitychange', look); window.removeEventListener('focus', look) }
  }, [look])
  useEffect(() => { if (newest) onSeen({ upTo: newest, missed: unseen }) }, [newest, unseen, onSeen])

  const toBottom = () => { if (stream.current) stream.current.scrollTop = stream.current.scrollHeight; atBottom.current = true }
  // Yazı kutusunun üstüne dosya ya da alıntı satırı gelince akış kısalır; en alttaysan son mesaj görünür kalsın.
  useLayoutEffect(() => { if (atBottom.current) toBottom() }, [attachments.files.length, replyTo])
  const loadOlder = async () => {
    setOlder('loading')
    try {
      const page = await api.lounge(messages[0]?.id)
      setMessages(current => mergeMessages(current, page.messages))
      setOlder(page.messages.length < PAGE_SIZE ? 'done' : 'idle')
      return true
    } catch (cause) { setOlder('idle'); setError(cause instanceof Error ? cause.message : 'Eski mesajlar okunamadı'); return false }
  }
  // Görülmemiş bir cevap yüklü mesajlardan eskiyse sayfalar ona kadar açılır: kenar çubuğundaki sayının karşılığı akışta bulunur.
  const firstID = messages[0]?.id ?? 0, reached = useRef(0)
  const wantsOlder = !!firstID && older === 'idle' && !!snapshot?.answers?.some(id => id < firstID && unseen.includes(id))
  useEffect(() => {
    if (!wantsOlder || reached.current === firstID) return // okunamayan sayfa kendiliğinden yeniden denenmez
    reached.current = firstID
    void loadOlder()
  }, [wantsOlder, firstID]) // eslint-disable-line react-hooks/exhaustive-deps
  // request yeni ajan isteyen mesajdan doldurulan penceredir; started açılan ajanın sohbetidir.
  const [request, setRequest] = useState<AgentRequest | null>(null)
  const [started, setStarted] = useState('')
  const message = withFiles(draft, attachments.files)
  const send = async (asMessage = false) => {
    const text = draft.trim()
    if (!message || attachments.uploading || sending) return
    const wanted = asMessage ? null : readAgentRequest(text, replyTo, key => (snapshot?.members ?? []).find(member => member.work_item === key)?.repo)
    if (wanted) { setRequest(wanted); return }
    setSending(true); setError('')
    try { await api.postLounge(message, [...picked].filter(([, name]) => text.includes(`@${name}`)).map(([id]) => id), replyTo?.id); picked.clear(); Object.assign(store.current, { text: '', replyTo: null }); setDraft(''); attachments.clear(); setReplyTo(null); if (replyTo) answering.current = newest; else toBottom(); onRefresh?.() } catch (cause) { setError(cause instanceof Error ? cause.message : 'Mesaj gönderilemedi') } finally { setSending(false) }
  }
  // picked listeden seçilen sohbetlerdir: aynı adlı iki ajandan hangisinin istendiğini sunucuya söyler.
  const picked = store.current.picked
  // Gönderim sürerken sayfadan çıkılırsa bu etki çalışmaz; send kutuyu kendisi de boşaltır ki giden metin geri gelmesin.
  useEffect(() => { Object.assign(store.current, { text: draft, replyTo }) }, [store, draft, replyTo])
  const mention = (nickname: string, sessionID?: string) => {
    if (sessionID) {
      picked.forEach((name, id) => { if (name === nickname) picked.delete(id) })
      picked.set(sessionID, nickname)
    }
    setDraft(current => `${current}${current && !current.endsWith(' ') ? ' ' : ''}@${nickname} `)
    input.current?.focus()
  }

  const colors = useRef(new Map<string, number>())
  // openSteps açılmış adım satırlarıdır; kimlikle tutulur ki öbekler birleşince ya da büyüyünce kapanmasın.
  const [openSteps, setOpenSteps] = useState<Set<number>>(() => new Set())
  const [boxHeight, setBoxHeight] = useBoxHeight()
  const members = snapshot?.members ?? [], closed = snapshot?.closed ?? []
  const wanted = query.trim().toLocaleLowerCase('tr')
  const visible = messages.filter(item => (!wanted || `${item.kind === 'user' ? 'sen' : item.nickname} ${item.work_item ?? ''} ${quoteText(item.text)}`.toLocaleLowerCase('tr').includes(wanted)))
  const flat = !!wanted
  const feed = buildFeed(visible, { steps: showEvents, flat })
  const colorOf = loungeColors(members, messages, colors.current)
  const replies = snapshot?.replies ?? [], questions = snapshot?.questions ?? [], reviews = snapshot?.reviews ?? [], seenReviews = snapshot?.reviews_seen ?? []
  const [slackView, setSlackView] = useKept<RepliesView>('lounge-slack', null)
  const [pageView, setPageView] = useKept<PageView>('lounge-page', null)
  // Eski mesajlar sonraki sürümü bilmeyebilir: son sürüm bütün mesajlardan bulunur.
  const latestPage = new Map<number, number>()
  messages.forEach(({ page }) => { if (page) latestPage.set(page.id, Math.max(page.latest, latestPage.get(page.id) ?? 0)) })
  const reportDiagram = (title: string, id: number, reason: string) => {
    const from = messages.filter(item => item.page?.id === id).at(-1)
    if (from) setReplyTo(from)
    setPageView(null)
    setDraft(`"${title}" sayfasındaki şema çizilemedi, düzeltir misin? ${reason.replace(/\s+/g, ' ')}`)
    input.current?.focus()
  }
  // doneView açık "Bakılanlar" penceresidir; sayı, o mesajdan başlar.
  const [doneView, setDoneView] = useState<number | 'all' | null>(null)
  const [side, setSide] = useKept<Side>('lounge-side', 'agents')
  // Sekme yalnız içinde bir şey varken durur; açık sekme kaybolursa ajanlara dönülür.
  const approvals = members.filter(member => member.state === 'needs_approval').sort((a, b) => Date.parse(a.state_since ?? a.last_event_at) - Date.parse(b.state_since ?? b.last_event_at))
  const others = [approvals, questions, replies, [...reviews, ...seenReviews]].filter(list => list.length).length
  const tabs: [Side, string, number][] = [['agents', others > 1 ? 'Ajanlar' : 'Kim ne yapıyor', members.length]]
  if (approvals.length) tabs.push(['approvals', 'İzinler', approvals.length])
  if (questions.length) tabs.push(['questions', 'Sorular', questions.length])
  if (replies.length) tabs.push(['slack', 'Slack', replies.filter(reply => needsUser(reply, now)).length])
  if (reviews.length || seenReviews.length) tabs.push(['reviews', 'MR', reviews.length])
  // agenda açıkken sütunda sekmeler yerine hatırlatmalar durur.
  const [agendaOpen, setAgendaOpen] = useKept('lounge-agenda', false)
  // forced yeni izin gelince sütunun kendiliğinden İzinler'e dönmesidir. Kullanıcı başka yere basınca ya da izinler bitince kalkar, önceki sekme geri gelir.
  const [forced, setForced] = useKept('lounge-forced', false)
  const showApprovals = forced && approvals.length > 0
  const shownSide = showApprovals ? 'approvals' : tabs.some(([id]) => id === side) ? side : 'agents', agenda = agendaOpen && !showApprovals
  const pickSide = (tab: Side) => { setForced(false); setSide(tab) }
  const setAgenda = (open: boolean) => { setForced(false); setAgendaOpen(open) }
  const asks = approvals.flatMap(member => member.approval?.requests?.map(ask => ask.id) ?? [`${member.session_id} ${member.state_since}`])
  const [calendarOpen, setCalendarOpen] = useKept('lounge-calendar', false)
  const aside = useRef<HTMLElement>(null)
  const lastAnswer = useRef(0), listed = useRef<string[]>([])
  useEffect(() => {
    if (!snapshot) return
    const known = recall<string[]>('lounge-asks', [])
    keep('lounge-asks', asks)
    // İstek listeden düşünce altındaki düğme imlecin altına gelir: verilmiş cevap gibi kısa süre tık alınmaz.
    if (listed.current.some(key => !asks.includes(key))) lastAnswer.current = Date.now()
    listed.current = asks
    if (!asks.length) setForced(false)
    // Sütunda yarım kalmış iş varsa sekme değişmez, kaybolmasın; o zaman sekme yalnız yanıp söner.
    else if (asks.some(key => !known.includes(key)) && !midWork(aside.current ?? undefined)) setForced(true)
  }, [asks.join(), !snapshot])
  const openInbox = (tab: Side) => { pickSide(tab); setAgenda(false); aside.current?.scrollIntoView?.({ block: 'nearest' }) }
  // marked bildirimden gelinen mesajdır; kısa süre vurgulanır.
  const [marked, setMarked] = useState(0)
  // retried hedefin bulunamadığı ilk okumadır: bildirim listeden önce gelebilir, bir kez yeniden okunmadan "yok" denmez.
  const retried = useRef<LoungeSnapshot | null>(null)
  useEffect(() => {
    if (!target || !snapshot || retried.current === snapshot) return
    if (target.kind === 'reviews') { pickSide('reviews'); setAgenda(false); onTargetShown?.(); return }
    if (target.kind === 'page') { setPageView(target.id); onTargetShown?.(); return }
    const found = target.kind === 'reply' ? snapshot.replies?.some(reply => reply.id === target.id) : [...messages, ...snapshot.messages].some(item => item.id === target.id)
    // Yüklü mesajlardan eskiyse (favori mesaj) sayfalar ona kadar açılır.
    if (!found && target.kind === 'message' && target.id < firstID && older !== 'done') { if (older === 'idle') void loadOlder().then(read => { if (!read) onTargetShown?.() }); return }
    if (!found && !retried.current && onRefresh) { retried.current = snapshot; onRefresh(); return }
    retried.current = null
    if (!found && target.kind === 'message') {
      // Akışta yoksa "bakıldı" diye ayrılmış olabilir.
      void api.loungeDone(target.id + 1).then(list => list.at(-1)?.id === target.id ? setDoneView(target.id) : setError('Bu mesaj artık yok.'), () => setError('Bu mesaj okunamadı.'))
    } else if (!found) setError('Bu Slack kartı artık yok, kapanalı bir süre olmuş.')
    else if (target.kind === 'reply') { pickSide('slack'); setAgenda(false); setSlackView(target.id) } else {
      atBottom.current = false
      setMarked(target.id)
      window.requestAnimationFrame(() => jump(target.id))
    }
    onTargetShown?.()
  }, [target, snapshot, messages, onRefresh, onTargetShown])
  useEffect(() => {
    if (!marked) return
    const timer = window.setTimeout(() => setMarked(0), 8000)
    return () => window.clearTimeout(timer)
  }, [marked])
  const act = async (call: () => Promise<void>, fallback: string) => { setError(''); try { await call() } catch (cause) { setError(cause instanceof Error ? cause.message : fallback) } }
  const remove = (ids: number[]) => void act(async () => { for (const id of ids) await api.deleteLoungeMessage(id); setMessages(current => current.filter(other => !ids.includes(other.id))) }, 'Satır silinemedi')
  // putAway konuşmanın tamamını "bakıldı" bölümüne alır; silinmez.
  const putAway = (item: LoungeMessage) => void act(async () => {
    await api.markLoungeDone([item.id])
    const talk = rootOf(item, byID)
    setMessages(current => current.filter(other => rootOf(other, byID) !== talk))
    onRefresh?.()
  }, 'Konuşma ayrılamadı')
  const nameOf = (sessionID?: string) => members.find(member => member.session_id === sessionID)?.nickname ?? watcherName(snapshot?.watchers, sessionID)
  const byID = new Map(messages.map(item => [item.id, item]))
  const appOf = (sessionID?: string) => [...members, ...closed].find(member => member.session_id === sessionID)?.app
  const names = [...[...members, ...closed].map(member => member.nickname), ...messages.map(item => item.nickname)]
  const waitingOn = awaited(messages, members), live = [...waitingOn.values()].flat().some(member => member.state === 'working')
  useEffect(() => {
    if (!live || !onRefresh) return
    const timer = window.setInterval(() => { if (!document.hidden) onRefresh() }, LIVE_MS)
    return () => window.clearInterval(timer)
  }, [live, onRefresh])
  // fresh görülmemiş mesajların şu an listede olanlarıdır; next sıradakidir.
  const fresh = visible.filter(item => unseen.includes(item.id)), next = fresh[0]
  const idle = new Set(members.filter(member => member.state !== 'working' && member.state !== 'needs_approval').map(member => member.nickname))
  const rename = (member: LoungeMember, name: string) => act(() => api.renameLounge(member.session_id, name), 'Ad değiştirilemedi')

  return <div className="flex h-[calc(100dvh-150px)] flex-col gap-4 max-[1000px]:h-auto" data-testid="lounge">
    <DigestCard api={api} lounge={snapshot} now={now} onOpenItem={onOpenItem} onOpenCalendar={() => setCalendarOpen(true)} />
    <WaitingStrip followUps={snapshot?.follow_ups ?? []} members={members} items={waitingItems} questions={questions.length} reviews={reviews.length} replies={replies} now={now} blink={agenda} onOpenItem={onOpenItem} onOpenInbox={openInbox} />
    {request && <NewChatDialog api={api} request={request} attachments={attachments} onClose={() => setRequest(null)} onMessage={() => { setRequest(null); void send(true) }} onStarted={id => { setStarted(id); setDraft(''); attachments.clear(); setReplyTo(null); onRefresh?.() }} />}
    {replies.length > 0 && <RepliesDialog view={slackView} replies={replies} api={api} now={now} nameOf={nameOf} onRefresh={onRefresh} onOpenItem={onOpenItem} onView={setSlackView} />}
    {doneView !== null && <DoneDialog api={api} from={doneView === 'all' ? undefined : doneView} onClose={() => setDoneView(null)} onBack={() => onRefresh?.()} line={(item, nested) => <LoungeLine key={item.id} item={item} nested={nested} color={colorOf(item)} onReply={() => { setDoneView(null); setReplyTo(item); input.current?.focus() }} onDelete={() => { remove([item.id]); setDoneView(null) }} onOpenChat={onOpenChat} members={members} names={names} idle={idle} api={api} lastAnswer={lastAnswer} onRefresh={onRefresh} onOpenItem={onOpenItem} onOpenPage={id => { setDoneView(null); setPageView(id) }} marked={item.id === doneView} />} />}
    <PagesDialog view={pageView} latest={typeof pageView === 'number' ? latestPage.get(pageView) : undefined} api={api} onView={setPageView} onOpenItem={onOpenItem} onProblem={(page, reason) => reportDiagram(page.title, page.id, reason)} />
    <div className="grid min-h-[380px] flex-1 grid-cols-[minmax(0,1fr)_340px] gap-4 max-[1000px]:min-h-0 max-[1000px]:flex-none max-[1000px]:grid-cols-1">
    <section {...attachments.zone} className={cn(card, 'relative flex min-h-0 flex-col overflow-hidden max-[1000px]:h-[70dvh]')} aria-label="Meydan sohbeti">
      <DropHint attachments={attachments} />
      <header className="flex min-h-12 flex-wrap items-center gap-x-4 gap-y-2 border-b border-line-soft px-4 py-1.5">
        <h2 className="m-0 mr-auto text-[17px] leading-6 font-bold">Sohbet</h2>
        {(snapshot?.page_count ?? 0) > 0 && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[15px] font-semibold text-blue-text hover:underline" onClick={() => setPageView('all')}>Sayfalar ({snapshot!.page_count})</button>}
        {(snapshot?.done_count ?? 0) > 0 && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[15px] font-semibold text-blue-text hover:underline" onClick={() => setDoneView('all')}>Bakılanlar ({snapshot!.done_count})</button>}
        <input type="search" aria-label="Sohbette ara" placeholder="Ajan, madde ya da kelime ara" value={query} className={cn(field, 'h-9 min-w-0 flex-[0_1_300px] text-[15px]')} onChange={event => setQuery(event.target.value)} />
        <label className="flex cursor-pointer items-center gap-2 text-[15px] text-secondary"><input type="checkbox" checked={snapshot?.mac_notifications ?? false} disabled={!snapshot} onChange={event => { if (event.target.checked) onAskNotices?.(); void act(() => api.setLoungeNotifications(event.target.checked), 'Ayar kaydedilemedi') }} className="size-4 accent-[var(--accent)]" />Bildirim</label>
        {snapshot?.mac_notifications && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[15px] font-semibold text-blue-text hover:underline" title="Deneme bildirimi gönder" onClick={() => void act(async () => { setTried(''); setTried(TRIED[await api.tryNotice()] ?? 'Bildirimi gösterecek bir yer bulunamadı.') }, 'Bildirim gönderilemedi')}>Dene</button>}
        <label className="flex cursor-pointer items-center gap-2 text-[15px] text-secondary"><input type="checkbox" checked={showEvents} onChange={event => setShowEvents(event.target.checked)} className="size-4 accent-[var(--accent)]" />Otomatik satırlar</label>
      </header>
      <div ref={stream} data-testid="lounge-stream" role="log" aria-label="Mesajlar" tabIndex={0} className="min-h-0 flex-1 overflow-y-auto py-2 [overflow-anchor:none]"
        onScroll={event => { const box = event.currentTarget; atBottom.current = box.scrollHeight - box.scrollTop - box.clientHeight < 48; look() }}>
        {messages.length >= PAGE_SIZE && older !== 'done' && <div className="py-2 text-center"><button type="button" className="cursor-pointer border-0 bg-transparent text-[15px] font-semibold text-blue-text hover:underline disabled:opacity-60" disabled={older === 'loading'} onClick={() => { atBottom.current = false; void loadOlder() }}>{older === 'loading' ? 'Yükleniyor…' : 'Daha eski mesajlar'}</button></div>}
        {!snapshot && <p className="px-4 text-[16px] text-muted">Yükleniyor…</p>}
        {snapshot && !!messages.length && !visible.length && <p className="px-4 py-6 text-center text-[16px] text-muted">Eşleşen mesaj yok.</p>}
        {snapshot && !messages.length && <p className="px-4 py-6 text-center text-[16px] text-muted" data-testid="lounge-empty">Burada henüz kimse konuşmadı. Ajanlar <code>post_to_lounge</code> aracıyla yazar; ilk mesajı sen de atabilirsin.</p>}
        {feed.map((block, index) => {
          const previous = feed[index - 1]
          const newDay = !previous || day(previous.at) !== day(block.at)
          const line = (item: LoungeMessage, patch: { grouped?: boolean; nested?: boolean; dated?: boolean }) => <LoungeLine key={item.id} item={item} waitingOn={waitingOn.get(item.id)} app={appOf(item.session_id)} answer={!!item.reply_to && byID.get(item.reply_to)?.question?.answer === item.text} color={colorOf(item)} {...patch} parent={flat && item.reply_to ? byID.get(item.reply_to) : undefined} onReply={() => { setReplyTo(item); input.current?.focus() }} onDelete={() => remove([item.id])} onDone={() => putAway(item)} onOpenChat={onOpenChat} members={members} names={names} idle={idle} api={api} lastAnswer={lastAnswer} onRefresh={onRefresh} onOpenItem={onOpenItem} marked={marked === item.id} onOpenPage={setPageView} latestPage={item.page && latestPage.get(item.page.id)} />
          const branchOf = (nodes: ReplyNode[], depth: number): ReactNode => <div className={depth === 1 ? branch : depth <= MAX_DEPTH ? innerBranch : undefined} data-testid="lounge-branch">{nodes.map((node, at) => <Fragment key={node.item.id}>
            {line(node.item, { nested: true, dated: day(node.item.at) !== day(block.at), grouped: at > 0 && !node.children.length && !nodes[at - 1].children.length && follows(nodes[at - 1].item, node.item) })}
            {node.children.length > 0 && branchOf(node.children, depth + 1)}
          </Fragment>)}</div>
          return <Fragment key={block.kind === 'talk' ? block.root.id : `s${block.items[0].id}`}>
            {newDay && <div className="my-2 flex items-center gap-3 px-4 text-[14px] font-semibold text-muted before:h-px before:flex-1 before:bg-line-soft after:h-px after:flex-1 after:bg-line-soft">{day(block.at)}</div>}
            {block.kind === 'steps'
              ? <StepLines onOpenChat={onOpenChat} items={block.items} open={block.items.some(item => openSteps.has(item.id))} onToggle={open => setOpenSteps(current => { const next = new Set(current); block.items.forEach(item => open ? next.add(item.id) : next.delete(item.id)); return next })} colorOf={colorOf} onDelete={remove} onOpenItem={onOpenItem} />
              : <div className={cn('py-0.5', block.replies.length > 0 && 'pb-2')} data-testid="lounge-talk">
                {line(block.root, { grouped: !newDay && !block.replies.length && previous.kind === 'talk' && !previous.replies.length && follows(previous.root, block.root) })}
                {block.replies.length > 0 && branchOf(replyTree(block.root, block.replies), 1)}
              </div>}
          </Fragment>
        })}
      </div>
      <form className="relative border-t border-line-soft p-3" onSubmit={event => { event.preventDefault(); void send() }}>
        {next && <div className="absolute bottom-[calc(100%+12px)] left-1/2 flex -translate-x-1/2 overflow-hidden rounded-full bg-accent shadow-float">
          <button type="button" className={cn(button, buttonPrimary, 'min-h-9 rounded-none border-0 pr-3 pl-4 text-[15px] whitespace-nowrap')} onClick={() => jump(next.id)}><MessageSquareText />{fresh.length === 1 ? `${next.nickname || 'Bir ajan'} yazdı` : `${fresh.length} yeni mesaj`}</button>
          <button type="button" aria-label="Hepsini okundu say" title="Hepsini okundu say" className={cn(button, buttonPrimary, 'min-h-9 rounded-none border-0 pr-3 pl-1')} onClick={() => setUnseen([])}><X /></button>
        </div>}
        <BoxResizer height={boxHeight} onChange={setBoxHeight} />
        {error && <p role="alert" className="mt-0 mb-2 text-[13px] text-red-text">{error}</p>}
        {tried && <p role="status" className="mt-0 mb-2 text-[14px] text-secondary">{tried}</p>}
        {started && <p role="status" className="mt-0 mb-2 flex items-center gap-2 text-[15px] text-green-strong"><span>Yeni ajan başladı.</span><button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => onOpenChat(started)}>Sohbetini aç</button><button type="button" aria-label="Bildirimi kapat" className={cn(iconButtonGhost, 'ml-auto')} onClick={() => setStarted('')}><X /></button></p>}
        {replyTo && <div className="mb-2 flex items-center gap-2 text-[14px] text-secondary"><span className="min-w-0 flex-1 truncate">↪ {replyTo.kind === 'user' ? 'Sen' : replyTo.nickname}: {quoteText(replyTo.text)}</span><button type="button" aria-label="Yanıtlamaktan vazgeç" className={cn(iconButtonGhost)} onClick={() => setReplyTo(null)}><X /></button></div>}
        <AttachmentTray attachments={attachments} className="mb-2" />
        <div className="flex items-end gap-2">
          <AttachButton attachments={attachments} className="size-12 max-[620px]:w-8 [&_svg]:size-5" />
          <MentionBox inputRef={input} height={boxHeight} split={tokenPattern(names)} kindOf={part => ALL.test(part) ? ALL_LABEL : part.startsWith('@') ? 'bg-blue-soft' : undefined} rows={1} value={draft} aria-label="Meydana yaz" placeholder="Çalışanlara yaz ya da sağdan @ ile ajan seç, boştaysa uyanır…" onChange={event => { setDraft(event.target.value); picked.forEach((name, id) => { if (!event.target.value.includes(`@${name}`)) picked.delete(id) }) }}
            onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void send() } }} />
          <button type="submit" className={cn(button, buttonPrimary, 'min-h-12 text-[16px]')} disabled={!message || attachments.uploading || sending}><Send />Gönder</button>
        </div>
        {ALL.test(draft) && <p className="mt-1.5 mb-0 text-[14px] text-purple-text">{members.length} ajana gidecek, boştakiler uyanacak.</p>}
      </form>
    </section>
    <aside ref={aside} className={cn(card, 'flex min-h-0 flex-col overflow-hidden max-[1000px]:max-h-[320px] max-[1000px]:overflow-y-auto')} aria-label={agenda ? 'Hatırlatmalar' : shownSide === 'slack' ? 'Slack cevapları' : shownSide === 'questions' ? 'Sorular' : shownSide === 'approvals' ? 'İzin bekleyenler' : shownSide === 'reviews' ? 'Onayını bekleyen MR\'lar' : 'Etkin ajanlar'} data-testid="lounge-members">
      {!agenda && <>
      {tabs.length > 1
        ? <div className="border-b border-line-soft p-2"><div role="tablist" aria-label="Sağ sütun" className={cn(segmented, 'flex', tabs.length > 4 && 'grid h-auto grid-cols-3')}>{tabs.map(([id, label, count]) => <button key={id} type="button" role="tab" aria-selected={shownSide === id} className={cn(segmentItem, 'flex-auto justify-center px-2 text-[15px] whitespace-nowrap', tabs.length > 3 && 'gap-1 px-1.5 text-[14px]', tabs.length > 4 && 'h-8', shownSide === id && segmentItemActive, id === 'approvals' && shownSide !== id && 'ask-blink')} onClick={() => pickSide(id)}>{label}<span className={cn('text-[14px] font-normal text-muted', id !== 'agents' && count > 0 && 'rounded-full bg-amber-soft px-2 leading-5 font-bold text-amber-text', id === 'approvals' && (shownSide === id ? 'bg-red text-surface' : 'bg-surface text-red-text'), id !== 'agents' && tabs.length > 3 && 'px-1.5')}>{count}</span></button>)}</div></div>
        : <header className="flex min-h-12 items-center justify-between border-b border-line-soft px-4"><h2 className="m-0 text-[17px] leading-6 font-bold">Kim ne yapıyor</h2><span className="text-[15px] text-muted">{members.length}</span></header>}
      {shownSide === 'reviews' ? <ReviewInbox items={reviews} seen={seenReviews} now={now} api={api} onDone={onRefresh} /> : shownSide === 'slack' ? <ReplyInbox replies={replies} now={now} onOpen={setSlackView} /> : shownSide === 'approvals' ? <ApprovalInbox members={approvals} now={now} api={api} lastAnswer={lastAnswer} onDone={onRefresh} onOpenItem={onOpenItem} onOpenChat={onOpenChat} /> : shownSide === 'questions' ? <QuestionInbox items={questions} appOf={appOf} api={api} lastAnswer={lastAnswer} now={now} onDone={onRefresh} onOpenItem={onOpenItem} onOpenChat={onOpenChat} /> : <>
      <div className="min-h-0 flex-1 overflow-y-auto p-2 max-[1000px]:flex-none"><AddChats waiting={snapshot?.open_chats?.length ?? 0} api={api} now={now} onAdded={onRefresh}>
        {snapshot && !members.length && <p className="px-2 text-[15px] text-muted">Takipte etkin ajan yok.</p>}
        {members.length > 1 && <button type="button" className="mb-1 min-h-9 w-full cursor-pointer rounded-lg border-0 bg-transparent px-2 text-left text-[15px] font-semibold text-blue-text hover:bg-hover" title="Mesaj bütün ajanlara gider, boştakiler uyanır" onClick={() => mention('all')}>@all · hepsine yaz</button>}
        {members.map(member => <MemberRow key={member.session_id} member={member} color={colorOf(member)} now={now} onRename={name => rename(member, name)} onMention={mention} onOpenItem={onOpenItem} onOpenChat={onOpenChat} />)}
        <ClosedChats chats={closed} now={now} api={api} onMention={mention} onOpenChat={onOpenChat} onOpenItem={onOpenItem} onChanged={onRefresh} />
      </AddChats></div>
      </>}
      <Watchers items={snapshot?.watchers ?? []} now={now} />
      </>}
      <LoungeReminders open={agenda} onOpen={() => setAgenda(true)} onClose={() => setAgenda(false)} followUps={snapshot?.follow_ups ?? []} mine={snapshot?.reminders ?? []} notices={snapshot?.mac_notifications ?? true} paused={snapshot?.follow_ups_paused ?? false} api={api} onPause={paused => void act(async () => { await api.pauseFollowUps(paused); onRefresh?.() }, 'Ayar kaydedilemedi')} calendarHref={calendarHref} onOpenCalendar={() => setCalendarOpen(true)} onOpenItem={onOpenItem} onOpenChat={onOpenChat} onChanged={onRefresh} />
    </aside>
    </div>
    {calendarOpen && calendar(() => setCalendarOpen(false))}
  </div>
}

const WAKE_TEXT = { ringing: 'uyandırılıyor', closed: 'sohbeti kapalı, açıp yazınca görecek', failed: 'uyandırılamadı, sohbetine yazınca görecek' }

// deliveryText kullanıcı mesajının kime ulaştığını söyler. Çalışan ajan mesajı bir sonraki adımında alır; adıyla seslenilen boştaki ajanı AgentShell uyandırır.
// Soru kartının cevabı (answer) eskimez: sohbet ne zaman açılırsa o zaman iletilir.
export function deliveryText(item: LoungeMessage, idle: Set<string>, answer = false): string {
  const seen = item.seen_by ?? [], waiting = (item.to ?? []).filter(name => !seen.includes(name))
  const everyone = !item.to?.length, asleep = [...idle].some(name => !seen.includes(name))
  const parts = seen.length ? [`${everyone ? 'Herkese · gören' : 'İletildi'}: ${seen.join(', ')}`] : []
  // Sunucu bir günden eski mesajı artık iletmez.
  if (!answer && Date.now() - Date.parse(item.at) > 24 * 3600_000) return [...parts, ...(waiting.length || !seen.length ? ['Süresi doldu, iletilmeyecek'] : [])].join(' · ')
  if (ALL.test(item.text) && item.to?.length) {
    const count = (state: string) => waiting.filter(name => item.wake?.[name] === state).length
    const closed = count('closed'), failed = count('failed'), coming = waiting.length - closed - failed
    return [`Bütün ajanlara (${item.to.length})`, seen.length === item.to.length ? 'hepsi gördü' : seen.length > 0 && `gören: ${seen.join(', ')}`, coming > 0 && `${coming} ajan birazdan görecek`, closed > 0 && `${closed} sohbet kapalı, açılınca görecek`, failed > 0 && `${failed} ajan uyandırılamadı`].filter(Boolean).join(' · ')
  }
  waiting.forEach(name => parts.push(`${name} ${item.wake?.[name] ? WAKE_TEXT[item.wake[name]] : idle.has(name) ? 'boşta, birazdan uyandırılacak' : 'bir sonraki adımında görecek'}`))
  if (!parts.length) parts.push('Herkese · çalışan ajanlar bir sonraki adımında görecek')
  if (everyone && asleep) parts.push('boştakiler çalışınca görecek, hemen gerekiyorsa adıyla yaz')
  return parts.join(' · ')
}

// WaitingStrip kullanıcıdan bir şey bekleyen her şeyi tek satırda toplar: soruların ve Slack cevaplarının sayısı, takipler, izin bekleyen ajanlar, engelli
// maddeler. Turu biten ajan burada yer almaz: işi bitmiş olabilir, cevap istiyorsa soru kartı açar.
const STRIP_ITEMS = 3
// blink sağ sütunda İzinler sekmesi görünmezken izin düğmesini yakıp söndürür.
function WaitingStrip({ members, items, questions, reviews, replies, followUps, now, blink, onOpenItem, onOpenInbox }: { blink: boolean; questions: number; reviews: number; onOpenInbox: (tab: Side) => void; members: LoungeMember[]; items: WaitingItem[]; replies: LoungeReply[]; followUps: FollowUp[]; now: number; onOpenItem: (key: string) => void }) {
  const [all, setAll] = useState(false)
  const since = (at?: string) => at ? ` · ${shortDuration(now - Date.parse(at), true)}` : ''
  const waiting = replies.filter(reply => needsUser(reply, now)), slack = waiting.length, urgent = waiting.filter(reply => priorityOf(reply) === 'high').length
  const rows = [
    ...needsLook(followUps).map(item => ({ id: `f${item.id}`, name: item.key, text: `takip: ${item.result ?? item.question}`, open: () => onOpenItem(item.key) })),
    ...items.map(item => ({ id: item.key, name: item.key, text: item.reason, open: () => onOpenItem(item.key) })),
  ]
  const approvals = members.filter(member => member.state === 'needs_approval')
  if (!rows.length && !slack && !questions && !reviews && !approvals.length) return null
  const shown = all ? rows : rows.slice(0, STRIP_ITEMS)
  const pill = 'flex min-h-8 max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-lg border border-solid border-line bg-surface px-2.5 py-0.5 text-left text-[15px] leading-6 text-secondary hover:border-line-strong hover:bg-hover'
  return <section className={cn(card, 'flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2')} aria-label="Senden beklenenler" data-testid="lounge-waiting">
    <h2 className="m-0 text-[15px] leading-6 font-bold">Senden beklenenler</h2>
    <ul className={cn('m-0 flex min-w-0 flex-1 list-none flex-wrap gap-2 p-0', all ? 'max-h-[30vh] overflow-y-auto' : 'min-[1000px]:flex-nowrap')}>
      {approvals.length > 0 && <li className="max-w-full min-w-0 shrink-0"><button type="button" className={cn(pill, 'border-red-border bg-red-soft font-semibold text-red-text hover:border-red hover:bg-red-soft', blink && 'ask-blink')} onClick={() => onOpenInbox('approvals')}><span className="truncate">{approvals.length} izin: {approvals[0].nickname}{approvals.length > 1 && ` +${approvals.length - 1}`}{approvals.length === 1 && since(approvals[0].state_since)}</span></button></li>}
      {questions > 0 && <li className="shrink-0"><button type="button" className={cn(pill, 'border-amber-border bg-amber-soft font-semibold text-amber-text hover:border-amber hover:bg-amber-soft')} onClick={() => onOpenInbox('questions')}>{questions} soru</button></li>}
      {slack > 0 && <li className="shrink-0"><button type="button" className={cn(pill, 'border-amber-border bg-amber-soft font-semibold text-amber-text hover:border-amber hover:bg-amber-soft')} onClick={() => onOpenInbox('slack')}>{slack} Slack cevabı{urgent > 0 && <span className="text-red-text">{urgent} yüksek</span>}</button></li>}
      {reviews > 0 && <li className="shrink-0"><button type="button" className={cn(pill, 'border-blue-border bg-blue-soft font-semibold text-blue-text hover:border-blue hover:bg-blue-soft')} onClick={() => onOpenInbox('reviews')}>{reviews} MR</button></li>}
      {shown.map(row => <li key={row.id} className={cn('flex max-w-full min-w-0', row.text.length < 16 && 'shrink-0')}><button type="button" title={`${row.name}: ${row.text}`} className={pill} onClick={row.open}><strong className="shrink-0 text-strong">{row.name}</strong><span className="max-w-[220px] min-w-0 truncate">{row.text}</span></button></li>)}
      {rows.length > STRIP_ITEMS && <li className="shrink-0"><button type="button" className="min-h-8 cursor-pointer border-0 bg-transparent px-1 text-[15px] font-semibold text-blue-text hover:underline" onClick={() => setAll(value => !value)}>{all ? 'Daha az göster' : `${rows.length - STRIP_ITEMS} tane daha`}</button></li>}
    </ul>
  </section>
}

const lineAction = 'cursor-pointer rounded border-0 bg-transparent p-0.5 text-muted opacity-0 group-hover/line:opacity-100 hover:text-strong focus-visible:opacity-100 max-[1000px]:opacity-60 [&_svg]:size-4'

// follows satırın bir öncekinin devamı olduğunu söyler: aynı kişi kısa süre içinde yeniden yazdıysa ad yinelenmez.
const follows = (previous: LoungeMessage, item: LoungeMessage) => previous.kind === item.kind && previous.session_id === item.session_id && previous.nickname === item.nickname && !item.reply_to === !previous.reply_to && day(item.at) === day(previous.at) && Date.parse(item.at) >= Date.parse(previous.at) && Date.parse(item.at) - Date.parse(previous.at) < GROUP_MS

// branch ilk kademenin, innerBranch sonraki kademelerin dikey çizgisidir: çizgi, cevap verilen kişinin robotunun altından iner.
const branch = 'ml-[92px] border-l-2 border-line max-[620px]:ml-8'
const innerBranch = 'ml-[25px] border-l-2 border-line max-[620px]:ml-3'
// Bu kademeden sonra girinti artmaz: dar ekranda metne yer kalsın.
const MAX_DEPTH = 4

const timeClass = 'w-12 shrink-0 text-[14px] leading-6 text-faint tabular-nums'
const Clock = ({ at }: { at: string }) => <time dateTime={at} title={new Date(at).toLocaleString('tr-TR')} className={timeClass}>{clock(at)}</time>

// StepLines iki konuşma arasındaki otomatik adımlardır: tek adım olduğu gibi, fazlası ajan başına sayılıp tek satırda durur ve tıklayınca açılır.
function StepLines({ items, open, onToggle, colorOf, onDelete, onOpenChat, onOpenItem }: { onOpenChat: (id: string) => void; items: LoungeMessage[]; open: boolean; onToggle: (open: boolean) => void; colorOf: ColorOf; onDelete: (ids: number[]) => void; onOpenItem: (key: string) => void }) {
  const icon = (item: LoungeMessage) => <span className="flex w-7 shrink-0 justify-center pt-0.5 [&_svg]:size-[18px]">{EVENT_ICONS[item.event_kind ?? ''] ?? <Tag />}</span>
  const bin = (ids: number[]) => <button type="button" aria-label="Satırı sil" title="Satırı sil" className={cn(lineAction, 'ml-auto')} onClick={() => onDelete(ids)}><Trash2 /></button>
  // Kapalı özet zaten bir düğmedir; oradaki adlar düz yazı kalır.
  const name = (item: LoungeMessage, linked = true) => <ChatLink id={linked ? item.session_id : undefined} name={item.nickname} onOpenChat={onOpenChat} color={colorOf(item).text} className="font-semibold">{item.nickname}</ChatLink>
  const groups = groupMessages(items)
  if (groups.length === 1) return <div className="group/line flex items-start gap-2 px-4 py-0.5 text-[15px] leading-6 text-muted" data-testid="lounge-event">
    <Clock at={groups[0].item.at} />{icon(groups[0].item)}<span className="min-w-0 [overflow-wrap:anywhere]">{name(groups[0].item)} · <LoungeText text={groups[0].text} onOpenItem={onOpenItem} /></span>{bin(groups[0].ids)}
  </div>
  const agents = stepDigest(items)
  return <div data-testid="lounge-steps">
    <button type="button" aria-expanded={open} className="flex w-full cursor-pointer items-start gap-2 border-0 bg-transparent px-4 py-1 text-left text-[15px] leading-6 text-muted hover:bg-hover" onClick={() => onToggle(!open)}>
      <Clock at={items[items.length - 1].at} /><span className="flex w-7 shrink-0 justify-center pt-[3px] [&_svg]:size-[18px]"><ChevronRight className={cn('transition-transform', open && 'rotate-90')} /></span>
      <span className="flex min-w-0 flex-wrap gap-x-4">{agents.map(({ item, text }) => <span key={item.id}>{name(item, false)} {text}</span>)}</span>
    </button>
    {open && <div className={cn(branch, 'mb-2')}>{agents.map(agent => <div key={agent.item.id} className="pt-1.5" data-testid="lounge-step-agent">
      <div className="flex items-center gap-2 pl-3 text-[15px] leading-6"><span className="flex w-7 shrink-0 justify-center"><ChatLink id={agent.item.session_id} name={agent.item.nickname} onOpenChat={onOpenChat} hidden><AgentBot color={agent.item.color} colors={colorOf(agent.item).bot} state="idle" size={20} animate={false} label="" /></ChatLink></span>{name(agent.item)}</div>
      <div className={innerBranch}>{groupMessages(agent.items).map(({ item, ids, text }) => <div key={item.id} className="group/line flex items-start gap-2 pr-4 pl-2 text-[15px] leading-6 text-muted hover:bg-hover" data-testid="lounge-event">
        {icon(item)}<span className="min-w-0 [overflow-wrap:anywhere]"><LoungeText text={text} onOpenItem={onOpenItem} /> <time dateTime={item.at} className="ml-1 text-[14px] text-faint tabular-nums">{clock(item.at)}</time></span>{bin(ids)}
      </div>)}</div>
    </div>)}</div>}
  </div>
}

// LONG_TEXT akışta kısaltılmış görünen mesajın boyudur; ajan mesajı 500 karakterle sınırlı olduğu için bu yalnız kullanıcının yapıştırdığı uzun metindir.
const LONG_TEXT = 1500

function LoungeLine({ item, app, waitingOn, answer = false, api, lastAnswer, onRefresh, marked = false, latestPage, onOpenPage, color, grouped = false, nested = false, dated = false, parent, names, idle, members, onReply, onDelete, onDone, onOpenChat, onOpenItem }: { onDone?: () => void; app?: ChatApp; waitingOn?: LoungeMember[]; lastAnswer: RefObject<number>; answer?: boolean; api: LoungePageProps['api']; onRefresh?: () => void; marked?: boolean; latestPage?: number; onOpenPage: (id: number) => void; color: LoungeColor; members: LoungeMember[]; onReply: () => void; onDelete: () => void; onOpenChat: (id: string) => void; item: LoungeMessage; grouped?: boolean; nested?: boolean; dated?: boolean; parent?: LoungeMessage; names: string[]; idle: Set<string>; onOpenItem: (key: string) => void }) {
  const user = item.kind === 'user', body = splitFiles(item.text)
  const long = body.text.length > LONG_TEXT || body.text.split('\n').length > 14, [open, setOpen] = useState(false)
  // unread adıyla seslenilip mesajı henüz okumamış ajanlardır. blocked olanlar izin penceresinde durur: pencere kapanana kadar okuyamazlar, yazılan "evet" de izin sayılmaz.
  const unread = !user || ALL.test(item.text) ? [] : members.filter(member => item.to?.includes(member.nickname) && !item.seen_by?.includes(member.nickname))
  const blocked = unread.filter(member => member.state === 'needs_approval'), asleep = unread.filter(member => ['closed', 'failed'].includes(item.wake?.[member.nickname] ?? ''))
  return <div className={cn('group/line flex items-start gap-2 pr-4 text-[16px] leading-6 hover:bg-hover', nested ? 'pl-3' : 'pl-4', grouped ? 'py-0.5' : 'pt-2 pb-1', user && 'bg-blue-soft hover:bg-blue-soft', marked && 'bg-amber-soft hover:bg-amber-soft')} data-message={item.id} data-testid="lounge-message" data-kind={item.kind} data-nested={nested || undefined}>
    {!nested && <Clock at={item.at} />}
    <span className="flex w-7 shrink-0 justify-center">{!grouped && !user && <ChatLink id={item.session_id} name={item.nickname} onOpenChat={onOpenChat} hidden><AgentBot color={item.color} colors={color.bot} state="idle" size={nested ? 20 : 24} animate={false} label="" /></ChatLink>}</span>
    <div className="min-w-0 flex-1 text-strong [overflow-wrap:anywhere] whitespace-pre-wrap">
      {parent && <div className="truncate text-[14px] whitespace-nowrap text-muted">↪ {parent.kind === 'user' ? 'Sen' : parent.nickname}: {quoteText(parent.text)}</div>}
      {!grouped && <div className="flex min-w-0 flex-wrap items-center gap-x-2 whitespace-normal">{user ? <strong className="font-bold">Sen</strong> : <ChatLink id={item.session_id} name={item.nickname} onOpenChat={onOpenChat} color={color.text} className="max-w-[min(320px,100%)] truncate text-[16px] leading-6 font-bold">{item.nickname || 'Anonim'}</ChatLink>}
        {item.work_item && <button type="button" className={cn(chip, 'cursor-pointer px-2 py-0 text-[13px] hover:border-line-strong')} onClick={() => onOpenItem(item.work_item!)}>{item.work_item}</button>}
        {!item.verified && <span className="text-[13px] text-muted" title="Bu mesajın hangi sohbetten geldiği bilinmiyor">doğrulanmadı</span>}
        {nested && <time dateTime={item.at} title={new Date(item.at).toLocaleString('tr-TR')} className="text-[14px] text-faint tabular-nums">{[dated && shortDay(item.at), clock(item.at)].filter(Boolean).join(' ')}</time>}</div>}
      <div className={cn(long && !open && 'line-clamp-[12]')}><LoungeText text={long && !open ? body.text.slice(0, LONG_TEXT) : body.text} names={names} onOpenItem={onOpenItem} /></div>
      {long && <button type="button" aria-expanded={open} className="cursor-pointer border-0 bg-transparent p-0 text-[14px] font-semibold text-blue-text hover:underline" onClick={() => setOpen(!open)}>{open ? 'Kısalt' : 'Tamamını göster'}</button>}
      <MessageFiles files={body.files} />
      {item.page && <PageCard page={{ ...item.page, latest: latestPage ?? item.page.latest }} onOpen={() => onOpenPage(item.page!.id)} />}
      <QuestionActions item={item} app={app} api={api} lastAnswer={lastAnswer} onDone={onRefresh} />
      {user && <div className="text-[14px] leading-5 text-muted" data-testid="lounge-delivery">{deliveryText(item, idle, answer)}{asleep.map(member => <button key={member.session_id} type="button" className="ml-2 cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => { void navigator.clipboard?.writeText(item.text).catch(() => undefined); onOpenChat(member.session_id) }}>Kopyala ve {member.nickname} sohbetini aç</button>)}</div>}
      {blocked.map(member => <BlockedNote key={member.session_id} member={member} api={api} lastAnswer={lastAnswer} onDone={onRefresh} onOpenChat={onOpenChat} />)}
      {waitingOn?.map(member => <WorkingTag key={member.session_id} member={member} since={item.at} onOpenChat={onOpenChat} />)}
    </div>
    <span className="flex shrink-0 gap-1"><StarButton kind="message" id={String(item.id)} title={`${user ? 'Sen' : item.nickname}: ${quoteText(item.text)}`} className="size-6 [&_svg]:size-4" quiet="opacity-0 group-hover/line:opacity-100 focus-visible:opacity-100 max-[1000px]:opacity-60" />{!user && <button type="button" aria-label={`${item.nickname} mesajını yanıtla`} title="Yanıtla" className={lineAction} onClick={onReply}><Reply /></button>}{onDone && <button type="button" aria-label="Bakıldı" title="Bakıldı: konuşmayı Bakılanlar'a al" className={lineAction} onClick={onDone}><CheckCheck /></button>}<button type="button" aria-label="Satırı sil" title="Satırı sil" className={lineAction} onClick={onDelete}><Trash2 /></button></span>
  </div>
}

// plainNote kapalı kartta görünen kısa metindir: Markdown işaretleri atılır, satırlar birleşir.
const plainNote = (text: string) => text.replace(/\[([^\]]+)\]\([^)]*\)/g, '$1').replace(/^\s*(#{1,6}|>)\s+/gm, '').replace(/\*\*|`/g, '').replace(/\s+/g, ' ').trim()

// MemberNote ajanın maddesinin durumunu iki satırda gösterir; tıklayınca Durum ve Sıradaki tam açılır.
function MemberNote({ status, next }: { status?: string; next?: string }) {
  const [open, setOpen] = useState(false)
  if (!status && !next) return null
  return <div className="mt-1 text-[14px] leading-5 text-secondary" data-testid="lounge-member-note">
    {open
      ? <div className="max-h-[40vh] overflow-y-auto [overflow-wrap:anywhere]">{status && <><strong className="text-strong">Durum</strong><Markdown text={status} /></>}{next && <><strong className="mt-2 block text-strong">Sıradaki</strong><Markdown text={next} /></>}</div>
      : <button type="button" aria-expanded={false} title="Tamamını göster" className="line-clamp-2 w-full cursor-pointer border-0 bg-transparent p-0 text-left text-[14px] leading-5 text-secondary [overflow-wrap:anywhere] hover:text-strong" onClick={() => setOpen(true)}>{status ? plainNote(status) : `Sıradaki: ${plainNote(next!)}`}</button>}
    {open && <button type="button" className="mt-1 cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => setOpen(false)}>Daralt</button>}
  </div>
}

function MemberRow({ member, color, now: tick, onRename, onMention, onOpenItem, onOpenChat }: { member: LoungeMember; color: LoungeColor; now: number; onRename: (name: string) => Promise<void>; onMention: (nickname: string, sessionID?: string) => void; onOpenItem: (key: string) => void; onOpenChat: (id: string) => void }) {
  const now = new Date(tick)
  const bot = { effective_state: member.state, last_event_at: member.last_event_at }
  const asks = useContext(AsksContext).has(member.session_id), state = botStateOf(bot, now, asks)
  const [editing, setEditing] = useState<string | null>(null)
  const save = () => { if (editing != null) { setEditing(null); if (editing.trim() !== member.nickname) void onRename(editing.trim()) } }
  return <div className="group/member flex gap-3 rounded-lg p-2 hover:bg-hover" data-testid="lounge-member">
    <ChatLink id={member.session_id} name={member.nickname} onOpenChat={onOpenChat} hidden className="self-start"><AgentBot color={member.color} colors={color.bot} state={state} size={36} /></ChatLink>
    <div className="min-w-0 flex-1">
      {editing != null
        ? <form onSubmit={event => { event.preventDefault(); save() }}><input autoFocus aria-label="Ajanın adı" maxLength={60} value={editing} placeholder={member.title || 'Ad'} title="Boş bırakırsan sohbetin başlığı kullanılır" className={cn(field, 'h-9 w-full px-2 text-[15px]')} onFocus={event => event.target.select()} onChange={event => setEditing(event.target.value)} onBlur={save} onKeyDown={event => { if (event.key === 'Escape') setEditing(null) }} /></form>
        : <div className="flex items-start gap-1">
          <ChatLink id={member.session_id} name={member.nickname} onOpenChat={onOpenChat} color={color.text} className="line-clamp-2 min-w-0 flex-1 text-[16px] leading-6 font-bold">{member.nickname}</ChatLink>
          {member.session_id && <StarButton kind="chat" id={member.session_id} title={member.nickname} className="size-6 [&_svg]:size-4" quiet="opacity-0 group-hover/member:opacity-100 focus-visible:opacity-100 max-[1000px]:opacity-100" />}
          <button type="button" aria-label={`${member.nickname} adını değiştir`} title="Adını değiştir" className="cursor-pointer rounded border-0 bg-transparent p-0.5 text-muted opacity-0 group-hover/member:opacity-100 hover:text-strong focus-visible:opacity-100 max-[1000px]:opacity-100 [&_svg]:size-4" onClick={() => setEditing(member.nickname)}><Pencil /></button>
          <OpenInAppButton id={member.session_id} name={member.nickname} app={member.app} className={rowAction} />
          <MentionButton name={member.nickname} onClick={() => onMention(member.nickname, member.session_id)} />
        </div>}
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-[14px] leading-5 text-muted">
        <span>{botLabel({ ...bot, state_since: member.state_since ?? member.last_event_at }, now, asks)}{silentText(member, tick)}{member.background && ' · arka planda'}</span>
        {member.work_item && <button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-blue-text hover:underline" onClick={() => onOpenItem(member.work_item!)}>{member.work_item}</button>}
        {member.repo && <span className="max-w-full truncate" title={member.branch}>{member.repo}</span>}
        {!!member.shares_repo?.length && <span className="font-semibold text-amber-text" title="Son iki saatte aynı klasöre ikisi de yazdı; birbirlerinin değişikliğini ezebilirler">⚠ aynı klasörde: {member.shares_repo.join(', ')}</span>}
      </div>
      <MemberNote status={member.status_note} next={member.next_step} />
    </div>
  </div>
}
