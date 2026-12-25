import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { BoardItem, LoungeSnapshot, WorkBoard } from './types'
import { WhoView } from './whoView'

const now = new Date(2026, 11, 25, 12).getTime()
const ago = (days: number) => new Date(now - days * 24 * 3600_000).toISOString()
const item = (key: string, holder: BoardItem['holder'], session?: string) => ({ key, title: `İş ${key}`, children: [], blocked: false, last_milestone: null, conversations: session ? [{ id: session }] : [], holder }) as unknown as BoardItem
const board = (items: BoardItem[], patch: Partial<WorkBoard> = {}): WorkBoard => ({ groups: [{ id: 'development', label: '', items }, { id: 'done', label: '', items: [item('HOT-99', undefined)] }], unlinked: [], waiting_count: 0, ...patch })
const lounge = { messages: [], members: [{ session_id: 's1', nickname: 'Freya', state: 'working', last_event_at: ago(0), color: 0 }], questions: [{ id: 7, at: ago(1), kind: 'agent', session_id: 's1', nickname: 'Freya', verified: true, text: 'Tag alayım mı?', work_item: 'HOT-3', color: 0, question: { options: ['Evet'], status: 'open' } }] } as unknown as LoungeSnapshot
const show = (value: WorkBoard) => {
  const api = { postLounge: vi.fn(async (_text: string, _picked?: string[]) => undefined) }, onOpenItem = vi.fn()
  render(<WhoView api={api} board={value} lounge={lounge} now={now} onOpenItem={onOpenItem} />)
  return { api, onOpenItem }
}

beforeEach(() => localStorage.clear())
afterEach(cleanup)

describe('who waits', () => {
  it('groups open items by whose turn it is, the longest wait first, and an open question wins', () => {
    show(board([
      item('HOT-1', { side: 'review', who: 'Review', since: ago(1) }), item('HOT-2', { side: 'review', who: 'Review', since: ago(9) }),
      item('HOT-3', { side: 'test', who: 'Test ekibi', since: ago(3) }), item('HOT-4', { side: 'agent', who: 'Ajanda' }),
    ]))
    expect(screen.getAllByRole('heading').map(node => node.textContent)).toEqual(['Sende1', 'Review2', 'Ajanda1'])
    expect(within(screen.getByTestId('who-user')).getByText('Tag alayım mı?')).toBeInTheDocument()
    expect(within(screen.getByTestId('who-review')).getAllByTestId(/^who-row/).map(row => row.dataset.testid)).toEqual(['who-row-HOT-2', 'who-row-HOT-1'])
    expect(screen.getByTestId('who-row-HOT-2')).toHaveTextContent('9 gün')
  })

  it('asks the agent of the item for a reminder draft, never for an agent or a fresh wait', async () => {
    const { api } = show(board([
      item('HOT-2', { side: 'team', who: 'DevOps', since: ago(9), why: 'SQL bekliyor' }, 's1'), item('HOT-1', { side: 'team', who: 'DevOps', since: ago(1) }, 's1'),
      item('HOT-4', { side: 'agent', who: 'Ajanda', since: ago(20) }, 's1'), item('HOT-5', { side: 'review', who: 'Review', since: ago(20) }), item('HOT-6', { side: 'review', who: 'Review', since: ago(20) }, 'adsız'),
    ]))
    expect(screen.getAllByRole('button', { name: 'Hatırlatma hazırla' })).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: 'Hatırlatma hazırla' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Slack kartı')
    expect(api.postLounge.mock.calls[0][0]).toMatch(/^@Freya HOT-2 9 gündür başkasını bekliyor.*onaylamadan gönderme/)
    expect(api.postLounge.mock.calls[0][0]).not.toContain('SQL bekliyor')
    expect(api.postLounge.mock.calls[0][1]).toEqual(['s1'])
  })

  it('lists Jira gaps and leaves out the ones the user keeps', async () => {
    const { api } = show(board([], { jira_gaps: [{ key: 'HOT-8', title: 'A', reason: 'Canlıda ama Jira hâlâ Backlog', session_id: 's1' }, { key: 'HOT-9', title: 'B', reason: 'Jira Done ama !7 hâlâ açık' }] }))
    const row = (key: string) => within(screen.getByTestId(`who-row-${key}`))
    fireEvent.click(row('HOT-8').getByRole('button', { name: 'Ajana sor' }))
    await waitFor(() => expect(api.postLounge.mock.calls[0][0]).toContain("Ben evet demeden Jira'yı değiştirme"))
    expect(row('HOT-9').queryByRole('button', { name: 'Ajana sor' })).toBeNull()
    fireEvent.click(row('HOT-9').getByRole('button', { name: 'Böyle kalsın' }))
    expect(screen.queryByTestId('who-row-HOT-9')).toBeNull()
    cleanup()
    show(board([], { jira_gaps: [{ key: 'HOT-9', title: 'B', reason: 'Jira Done ama !7 hâlâ açık' }] }))
    expect(screen.queryByTestId('jira-gaps')).toBeNull()
  })
})
