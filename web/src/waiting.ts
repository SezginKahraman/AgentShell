import { quoteText } from './attachments'
import { needsLook } from './followUps'
import { needsUser } from './loungeReplies'
import type { LoungeTarget } from './notices'
import type { LoungeMember, LoungeReply, LoungeSnapshot } from './types'

// Ask kullanıcının sırasıdır: izin, soru, onaylanacak Slack cevabı sonucu ona kalan takip ya da çalmış kendi hatırlatması.
export interface Ask { id: string; kind: 'approval' | 'question' | 'reply' | 'follow_up' | 'reminder' | 'review'; text: string; who?: string; sessionID?: string; key?: string; at: string; target?: LoungeTarget; followUp?: number; reminder?: number; question?: NonNullable<LoungeSnapshot['questions']>[number]; member?: LoungeMember; reply?: LoungeReply }

// askingChats kullanıcının cevaplayacağı bir sorusu ya da izni olan sohbetlerdir. İşi biten sohbet boştadır, kimseyi beklemez.
export const askingChats = (asks: Ask[]): string[] => asks.flatMap(ask => ask.sessionID ?? [])

// approvalsToOpen izin penceresinin göstereceği sohbetlerdir. openChat ekrandaki sohbettir: izni panelde veriliyorsa düğmeleri zaten önündedir, üstüne pencere açılmaz.
export const approvalsToOpen = (asks: Ask[], openChat = ''): LoungeMember[] => asks.flatMap(ask => ask.kind === 'approval' && ask.member && !(ask.member.approval?.place === 'web' && ask.sessionID === openChat) ? [ask.member] : [])

// asksOf bekleyen her şeyi tek listede toplar; en uzun bekleyen üstte, işi durduran izinler en önde.
export function asksOf(lounge: LoungeSnapshot | null, now: number): Ask[] {
  if (!lounge) return []
  const byAge = (a: Ask, b: Ask) => Date.parse(a.at) - Date.parse(b.at)
  const approvals = lounge.members.filter(member => member.state === 'needs_approval').map((member): Ask => ({ id: `approval-${member.session_id}`, kind: 'approval', text: member.approval?.detail ? `İzin istiyor: ${member.approval.detail}` : 'Bir araç için izin istiyor', who: member.nickname, sessionID: member.session_id, key: member.work_item, at: member.state_since ?? member.last_event_at, member }))
  const questions = (lounge.questions ?? []).filter(item => item.question?.status === 'open').map((item): Ask => ({ id: `question-${item.id}`, kind: 'question', text: quoteText(item.text), who: item.nickname, sessionID: item.session_id, key: item.work_item, at: item.at, target: { kind: 'message', id: item.id }, question: item }))
  const replies = (lounge.replies ?? []).filter(reply => needsUser(reply, now)).map((reply): Ask => ({ id: `reply-${reply.id}`, kind: 'reply', text: reply.message, who: reply.person || 'Slack', key: reply.work_item, at: reply.created_at, target: { kind: 'reply', id: reply.id }, reply }))
  const followUps = needsLook(lounge.follow_ups ?? []).map((item): Ask => ({ id: `follow-up-${item.id}`, kind: 'follow_up', text: item.result || item.question, who: 'Takip saati', key: item.key, at: item.checked_at ?? item.next_at, followUp: item.id }))
  const reminders = (lounge.reminders ?? []).filter(item => item.status === 'due').map((item): Ask => ({ id: `reminder-${item.id}`, kind: 'reminder', text: item.text, who: 'Kendi hatırlatman', key: item.work_item, at: item.at, reminder: item.id }))
  // MR'lar tek iş sayılır ve sonda durur: sayıları öbür bekleyenleri gölgede bırakır.
  const list = lounge.reviews ?? []
  const reviews: Ask[] = list.length ? [{ id: 'reviews', kind: 'review', text: `${list.length} MR onayını bekliyor`, who: 'Review', at: list[0].at, target: { kind: 'reviews', id: 1 } }] : []
  return [...approvals.sort(byAge), ...[...questions, ...replies, ...followUps, ...reminders].sort(byAge), ...reviews]
}
