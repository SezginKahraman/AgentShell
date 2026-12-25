import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ClosedChats } from './closedChats'
import { openVSCode } from './loungeApprovals'
import type { LoungeMember } from './types'

vi.mock('./loungeApprovals', () => ({ openVSCode: vi.fn() }))
afterEach(cleanup)

it('mentions, opens and removes a closed chat; the rest is behind a button', async () => {
  const chats: LoungeMember[] = Array.from({ length: 7 }, (_, index) => ({ session_id: `c${index}`, nickname: `Sohbet ${index}`, state: 'ended', last_event_at: new Date().toISOString(), color: 1 }))
  const untrackAgent = vi.fn(async () => ({}) as never), onMention = vi.fn(), onOpenChat = vi.fn(), onChanged = vi.fn()
  render(<ClosedChats chats={chats} now={Date.now()} api={{ untrackAgent }} onMention={onMention} onOpenChat={onOpenChat} onOpenItem={vi.fn()} onChanged={onChanged} />)
  expect(screen.queryByText('Sohbet 6')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Hepsini göster (7)' }))
  fireEvent.click(screen.getByText('Sohbet 6'))
  expect(onOpenChat).toHaveBeenCalledWith('c6')
  expect(onMention).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '@Sohbet 6 yaz' }))
  expect(onMention).toHaveBeenCalledWith('Sohbet 6', 'c6')
  fireEvent.click(screen.getByRole('button', { name: "Sohbet 2 sohbetini VS Code'da aç" }))
  expect(openVSCode).toHaveBeenCalledWith('c2')
  fireEvent.click(screen.getByRole('button', { name: 'Sohbet 1 sohbetini listeden çıkar' }))
  await waitFor(() => expect(onChanged).toHaveBeenCalled())
  expect(untrackAgent).toHaveBeenCalledWith('c1')
})
