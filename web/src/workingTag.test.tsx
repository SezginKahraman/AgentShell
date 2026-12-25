import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { awaited } from './loungeFeed'
import type { LoungeMember, LoungeMessage } from './types'
import { activityText, WorkingTag } from './workingTag'

afterEach(cleanup)
const at = (seconds: number) => new Date(Date.now() - seconds * 1000).toISOString()
const member = (patch: Partial<LoungeMember> = {}): LoungeMember => ({ session_id: 'f', nickname: 'Freya', state: 'working', state_since: at(20), last_event_at: at(1), color: 0, ...patch })
const post = (id: number, patch: Partial<LoungeMessage> = {}): LoungeMessage => ({ id, at: at(100 - id), kind: 'agent', session_id: 'f', nickname: 'Freya', verified: true, text: `m${id}`, color: 0, ...patch })
const ask = (id: number, patch: Partial<LoungeMessage> = {}) => post(id, { kind: 'user', session_id: undefined, nickname: '', to: ['Freya'], seen_by: ['Freya'], ...patch })

it('waits for the agent until it writes in the same talk', () => {
  const ids = (messages: LoungeMessage[]) => [...awaited(messages, [member()]).keys()]
  expect(ids([post(1), ask(2, { reply_to: 1 })])).toEqual([2])
  expect(ids([post(1), ask(2, { reply_to: 1 }), post(3)])).toEqual([2]) // başka konudaki yazısı cevap sayılmaz
  expect(ids([post(1), ask(2, { reply_to: 1 }), post(3, { reply_to: 2 })])).toEqual([])
  expect(ids([ask(1), ask(2)])).toEqual([2])
  expect(ids([ask(1, { seen_by: [] })])).toEqual([])
  expect(ids([ask(1, { at: at(4000) })])).toEqual([])
  expect(ids([ask(1, { to: undefined })])).toEqual([]) // herkese yazılana cevap beklenmez
})

it('names what the agent does, then says that it is done', () => {
  expect([undefined, { tool: 'Bash' }, { tool: 'mcp__weg-jira__jira_search' }, { tool: 'Yeni' }].map(activityText)).toEqual(['düşünüyor', 'komut çalıştırıyor', 'Jira kullanıyor', 'Yeni kullanıyor'])
  const show = (patch: Partial<LoungeMember>) => <WorkingTag member={member(patch)} since={at(38)} onOpenChat={vi.fn()} />
  const { rerender } = render(show({ activity: { tool: 'Bash', detail: 'Logları okur' } }))
  expect(screen.getByRole('status')).toHaveTextContent('Freyakomut çalıştırıyor…38 snLogları okur')
  rerender(show({ state: 'needs_approval' }))
  expect(screen.getByTestId('working-tag')).toHaveTextContent('Freya izin bekliyor')
  rerender(show({ state: 'your_turn', state_since: at(5) }))
  expect(screen.getByTestId('working-tag')).toHaveTextContent('Freya işini bitirdi, buraya yazmadı')
  rerender(show({ state: 'your_turn', state_since: at(60) })) // mesaj daha yeni ulaştı
  expect(screen.queryByTestId('working-tag')).toBeNull()
})
