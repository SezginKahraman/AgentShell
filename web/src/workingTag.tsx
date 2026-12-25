import { useEffect, useState } from 'react'
import { Check } from 'lucide-react'
import { shortDuration } from './agents'
import { toolApp } from './chat'
import { ChatLink } from './chatLink'
import type { LoungeMember } from './types'
import { cn } from './ui'

const VERBS: Record<string, string> = { Bash: 'komut çalıştırıyor', Read: 'dosya okuyor', Grep: 'kodda arıyor', Glob: 'dosya arıyor', Edit: 'dosya düzenliyor', Write: 'dosya yazıyor', NotebookEdit: 'dosya düzenliyor', Agent: 'alt ajanı bekliyor', Task: 'alt ajanı bekliyor', WebFetch: 'web sayfası okuyor', WebSearch: 'internette arıyor', Skill: 'bir beceriyi okuyor' }

// activityText ajanın o an ne yaptığıdır. Araç koşmuyorsa model düşünüyor ya da yazıyordur.
export function activityText(activity: LoungeMember['activity']): string {
  const tool = activity?.tool
  if (!tool) return 'düşünüyor'
  return VERBS[tool] ?? `${toolApp(tool) || tool} kullanıyor`
}

const elapsed = (ms: number) => ms < 60_000 ? `${Math.max(0, Math.floor(ms / 1000))} sn` : shortDuration(ms, true)

// WorkingTag kullanıcının mesajını almış ama henüz cevap yazmamış ajanın canlı durumudur: ne yapıyor ve kaç saniyedir. İşi biten ajan "işini
// bitirdi" diye görünür ki cevap gelmeyecekse beklenmesin.
export function WorkingTag({ member, since, onOpenChat }: { member: LoungeMember; since: string; onOpenChat: (id: string) => void }) {
  const [now, setNow] = useState(() => Date.now())
  const working = member.state === 'working', approval = member.state === 'needs_approval'
  useEffect(() => {
    if (!working) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [working])
  const name = <ChatLink id={member.session_id} name={member.nickname} onOpenChat={onOpenChat} className="max-w-[40%] shrink-0 truncate font-semibold">{member.nickname}</ChatLink>
  const line = 'mt-0.5 flex min-w-0 items-center gap-1.5 text-[14px] leading-5'
  if (approval) return <div className={cn(line, 'text-red-text')} data-testid="working-tag" data-state="approval">{name} izin bekliyor</div>
  if (!working) {
    if (!member.state_since || member.state_since < since) return null
    return <div className={cn(line, 'text-muted [&_svg]:size-4')} data-testid="working-tag" data-state="done"><Check aria-hidden="true" />{name} işini bitirdi, buraya yazmadı</div>
  }
  return <div role="status" className={cn(line, 'text-orange-text')} data-testid="working-tag" data-state="working">
    <span className="working-dots" aria-hidden="true"><i /><i /><i /></span>{name}
    <span className="working-text shrink-0">{activityText(member.activity)}…</span>
    <span className="shrink-0 text-muted tabular-nums" aria-hidden="true">{elapsed(now - Date.parse(since))}</span>
    {member.activity?.detail && <span className="min-w-0 truncate text-muted" title={member.activity.detail}>{member.activity.detail}</span>}
  </div>
}
