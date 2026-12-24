import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { AddChats } from './addChats'

afterEach(cleanup)
const chat = (id: string, name: string) => ({ id, name, cwd: '/Users/x/projects/hotel', busy: false, started_at: '' })

it('adds one open chat or all of them with a click', async () => {
  const addLoungeMember = vi.fn(async () => undefined), onAdded = vi.fn()
  const { rerender } = render(<AddChats chats={[chat('a', 'VCC'), chat('b', '')]} api={{ addLoungeMember }} onAdded={onAdded} />)
  expect(screen.queryByTestId('open-chats')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /Sohbet ekle/ }))
  fireEvent.click(screen.getByRole('button', { name: 'VCC ekle' }))
  await waitFor(() => expect(onAdded).toHaveBeenCalledTimes(1))
  expect(addLoungeMember.mock.calls).toEqual([['a']])
  fireEvent.click(screen.getByRole('button', { name: 'Hepsini ekle (2)' }))
  await waitFor(() => expect(onAdded).toHaveBeenCalledTimes(2))
  expect(addLoungeMember.mock.calls).toEqual([['a'], ['a'], ['b']])
  rerender(<AddChats chats={[]} api={{ addLoungeMember }} />)
  expect(screen.getByText('Açık sohbetlerin hepsi zaten listede.')).toBeInTheDocument()
})
