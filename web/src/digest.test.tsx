import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DigestCard, digestSlot } from './digest'
import type { LoungeSnapshot, WorkDay } from './types'

const at = (hour: number, day = 25) => new Date(2026, 11, day, hour, 5)
const lounge = { messages: [], members: [], questions: [{ id: 7, at: at(8).toISOString(), kind: 'agent', nickname: 'Freya', verified: true, text: 'Tag alayım mı?', work_item: 'HOT-3', color: 0, question: { options: ['Evet'], status: 'open' } }] } as unknown as LoungeSnapshot
const day = (patch: Partial<WorkDay> = {}): WorkDay => ({ date: '2026-12-25', lanes: [], week: [], alarms: [{ id: 'a', open: true, title: 'faturayı sor', text: '', times: [at(15).toISOString()], next: at(15).toISOString() }], done: [{ key: 'HOT-1', title: 'Yatak', at: at(11).toISOString(), what: 'Jira Done' }], ...patch })
const show = (hour: number, value = day(), snapshot: LoungeSnapshot | null = lounge) => {
  const props = { api: { workDay: vi.fn(async () => value) }, onOpenItem: vi.fn(), onOpenCalendar: vi.fn() }
  render(<DigestCard {...props} lounge={snapshot} now={at(hour).getTime()} />)
  return props
}

beforeEach(() => localStorage.clear())
afterEach(cleanup)

describe('day digest', () => {
  it('shows only on weekday mornings and evenings', () => {
    expect([at(8), at(9), at(12), at(18), at(22), at(9, 26)].map(digestSlot)).toEqual(['', 'morning', '', 'evening', '', ''])
  })

  it('says in the evening what is done and what is left, and stays closed', async () => {
    const props = show(18)
    const card = await screen.findByTestId('digest')
    expect(card).toHaveTextContent('Bugün biten 1: HOT-1')
    expect(card).toHaveTextContent('Kalan 1: HOT-3 Tag alayım mı?')
    expect(card).not.toHaveTextContent('Çalacak')
    fireEvent.click(screen.getByRole('button', { name: 'HOT-1' }))
    expect(props.onOpenItem).toHaveBeenCalledWith('HOT-1')
    fireEvent.click(screen.getByRole('button', { name: 'Özeti kapat' }))
    expect(screen.queryByTestId('digest')).toBeNull()
    cleanup()
    const again = show(19)
    expect(screen.queryByTestId('digest')).toBeNull()
    expect(again.api.workDay).not.toHaveBeenCalled()
  })

  it('stays away when there is nothing to say', async () => {
    const props = show(18, day({ done: [] }), null)
    await vi.waitFor(() => expect(props.api.workDay).toHaveBeenCalled())
    expect(screen.queryByTestId('digest')).toBeNull()
  })
})
