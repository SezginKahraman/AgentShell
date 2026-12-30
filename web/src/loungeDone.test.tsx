import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { DoneDialog } from './loungeDone'
import type { LoungeMessage } from './types'

afterEach(cleanup)

const message = (id: number, patch: Partial<LoungeMessage> = {}): LoungeMessage => ({ id, at: '2026-12-30T10:00:00Z', kind: 'agent', color: 1, nickname: 'MR_nöbetçisi', verified: true, text: `mesaj ${id}`, done_at: '2026-12-30T11:00:00Z', done_by: 'Freya', ...patch })
const show = (loungeDone: (before?: number, search?: string) => Promise<LoungeMessage[]>, props: { from?: number; markLoungeDone?: () => Promise<void> } = {}) => {
  const markLoungeDone = vi.fn(props.markLoungeDone ?? (async () => undefined)), onBack = vi.fn()
  render(<DoneDialog api={{ loungeDone, markLoungeDone }} from={props.from} line={item => <p key={item.id}>{item.text}</p>} onClose={vi.fn()} onBack={onBack} />)
  return { markLoungeDone, onBack }
}

it('shows talks newest first with who put them away, and searches in them', async () => {
  const read = vi.fn(async (_before?: number, search?: string) => search ? [message(3)] : [message(1), message(2, { reply_to: 1 }), message(3, { done_by: undefined, text: 'başka' })])
  show(read)
  const talks = await screen.findAllByTestId('lounge-done-talk')
  expect(talks.map(talk => talk.textContent)).toEqual([expect.stringContaining('bakıldı: Sen'), expect.stringMatching(/bakıldı: Freya.*mesaj 1mesaj 2/)])
  fireEvent.change(screen.getByLabelText('Bakılanlarda ara'), { target: { value: 'BAŞKA' } })
  await waitFor(() => expect(screen.getAllByTestId('lounge-done-talk')).toHaveLength(1))
  expect(read).toHaveBeenLastCalledWith(undefined, 'BAŞKA')
})

it('puts a talk back into the chat', async () => {
  const { markLoungeDone, onBack } = show(async () => [message(1), message(2, { reply_to: 1 })])
  fireEvent.click(await screen.findByRole('button', { name: 'Akışa geri al' }))
  await waitFor(() => expect(onBack).toHaveBeenCalled())
  expect(markLoungeDone).toHaveBeenCalledWith([1], true)
  expect(screen.queryByTestId('lounge-done-talk')).toBeNull()
})

it('loads older ones', async () => {
  const pages = vi.fn(async (before?: number) => before ? [message(7)] : Array.from({ length: 100 }, (_, at) => message(401 + at)))
  show(pages)
  fireEvent.click(await screen.findByRole('button', { name: 'Daha eskiler' }))
  expect(await screen.findByText('mesaj 7')).toBeInTheDocument()
  expect(pages.mock.calls.map(call => call[0])).toEqual([undefined, 401])
})

it('opens a wanted message with everything newer, so its answers show too', async () => {
  const pages = vi.fn(async (before?: number) => before ? [message(7), message(8)] : Array.from({ length: 100 }, (_, at) => message(401 + at, at ? {} : { reply_to: 7, text: 'cevabı' })))
  show(pages, { from: 7 })
  expect((await screen.findByText('mesaj 7')).parentElement).toHaveTextContent('cevabı')
  expect(screen.queryByRole('button', { name: 'Daha eskiler' })).toBeNull()
})
