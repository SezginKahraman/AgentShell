import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { demoLoungeMembers } from './api/demoLounge'
import { ApprovalDialog } from './loungeApprovals'
import { approvalsToOpen, asksOf } from './waiting'

const member = (name: string, ...ids: string[]) => ({ ...demoLoungeMembers()[0], session_id: name, nickname: name, work_item: 'HOT-1', state: 'needs_approval' as const, approval: { tool: 'Bash', place: 'vscode' as const, requests: ids.map(id => ({ id, tool: 'Bash', text: `ls ${id}` })) } })
const props = () => ({ now: Date.now(), api: { decidePermission: vi.fn(async () => undefined), permissionText: vi.fn(async () => '') }, onDone: vi.fn(), onOpenItem: vi.fn(), onOpenChat: vi.fn() })
const dialog = () => screen.queryByTestId('approval-dialog')
const settle = () => new Promise(resolve => setTimeout(resolve, 450))
const allow = () => fireEvent.click(within(dialog()!).getByRole('button', { name: 'İzin ver' }))

it('does not cover the page of the chat that asks', () => {
  const asks = (place: 'web' | 'vscode') => { const one = member('Kod', 'a'); return asksOf({ messages: [], members: [{ ...one, state: 'needs_approval', approval: { ...one.approval, place } }] }, Date.now()) }
  const id = member('Kod', 'a').session_id
  expect(approvalsToOpen(asks('web'), id)).toEqual([])
  expect(approvalsToOpen(asks('web'), 'başka')).toHaveLength(1)
  expect(approvalsToOpen(asks('web'))).toHaveLength(1)
  expect(approvalsToOpen(asks('vscode'), id)).toHaveLength(1) // onun düğmeleri sayfasında yoktur
})

describe('ApprovalDialog', () => {
  beforeEach(() => localStorage.clear())
  afterEach(cleanup)

  it('shows one request, keeps it when another comes before it, and goes on after the answer', async () => {
    const rest = props(), { rerender } = render(<ApprovalDialog {...rest} members={[]} />)
    expect(dialog()).toBeNull()
    rerender(<ApprovalDialog {...rest} members={[member('Kod', 'b')]} />)
    expect(dialog()).toHaveTextContent('Kod izin istiyor')
    allow() // tam açılırken gelen tık başka yere gidiyordu
    expect(rest.api.decidePermission).not.toHaveBeenCalled()
    rerender(<ApprovalDialog {...rest} members={[member('Test', 'a'), member('Kod', 'b')]} />)
    expect(dialog()).toHaveTextContent('ls b')
    expect(dialog()).toHaveTextContent('toplam 2 istek var')
    await settle()
    allow()
    await waitFor(() => expect(rest.onDone).toHaveBeenCalled())
    expect(rest.api.decidePermission).toHaveBeenCalledWith('b', true, expect.any(Function))
    rerender(<ApprovalDialog {...rest} members={[member('Test', 'a')]} />)
    expect(dialog()).toHaveTextContent('Test izin istiyor')
    allow() // çift tık sonrakine izin vermez
    expect(rest.api.decidePermission).toHaveBeenCalledTimes(1)
    rerender(<ApprovalDialog {...rest} members={[]} />)
    expect(dialog()).toBeNull()
  })

  it('goes to another request on demand', () => {
    render(<ApprovalDialog {...props()} members={[member('Kod', 'a'), member('Test', 'b')]} />)
    fireEvent.click(screen.getByRole('button', { name: 'Sıradaki: Test' }))
    expect(dialog()).toHaveTextContent('ls b')
    fireEvent.click(screen.getByRole('button', { name: 'Sıradaki: Kod' }))
    expect(dialog()).toHaveTextContent('ls a')
  })

  it('stays closed for the requests it was closed with and opens again for a new one', () => {
    const rest = props(), { unmount } = render(<ApprovalDialog {...rest} members={[member('Kod', 'a', 'b')]} />)
    fireEvent.click(screen.getByRole('button', { name: 'Pencereyi kapat' })) // arkadaki sayfaya giden tık
    expect(dialog()).not.toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Kapat' }))
    expect(dialog()).toBeNull()
    unmount()
    const again = render(<ApprovalDialog {...rest} members={[member('Kod', 'a', 'b')]} />)
    expect(dialog()).toBeNull()
    again.rerender(<ApprovalDialog {...rest} members={[member('Kod', 'a', 'b', 'c')]} />)
    expect(dialog()).toHaveTextContent('ls c')
  })

  it('makes the page behind inert and gives the cursor back when it closes', () => {
    const behind = vi.fn()
    document.addEventListener('keydown', behind)
    const rest = props(), page = (members: ReturnType<typeof member>[]) => <><textarea aria-label="Mesaj" /><ApprovalDialog {...rest} members={members} /></>
    const { rerender } = render(page([]))
    const box = screen.getByLabelText('Mesaj')
    box.focus()
    rerender(page([member('Kod', 'a')]))
    expect(dialog()).toHaveFocus()
    expect(box.closest('[inert]')).not.toBeNull()
    expect(dialog()!.closest('[inert]')).toBeNull()
    fireEvent.keyDown(dialog()!, { key: 'Enter', metaKey: true })
    expect(rest.api.decidePermission).not.toHaveBeenCalled()
    fireEvent.keyDown(dialog()!, { key: 'Escape' })
    expect(behind).not.toHaveBeenCalled()
    expect(dialog()).toBeNull()
    expect(box.closest('[inert]')).toBeNull()
    expect(box).toHaveFocus()
    document.removeEventListener('keydown', behind)
  })

  it('closes before it leaves for the work item', () => {
    const rest = props()
    render(<ApprovalDialog {...rest} members={[member('Kod', 'a')]} />)
    fireEvent.click(screen.getByRole('button', { name: 'HOT-1' }))
    expect(rest.onOpenItem).toHaveBeenCalledWith('HOT-1')
    expect(dialog()).toBeNull()
  })
})
