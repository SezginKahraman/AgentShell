import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { AddChats } from './addChats'
import { openedApps } from './test/openedApps'
import type { OpenChat } from './types'

let opened: () => string[]
beforeEach(() => { opened = openedApps() })
afterEach(() => { cleanup(); vi.restoreAllMocks() })

const chat = (id: string, name: string, patch: Partial<OpenChat> = {}): OpenChat => ({ id, name, cwd: '/Users/x/projects/hotel', busy: false, started_at: '', ...patch })
const show = async () => {
  let list = [chat('a', 'VCC'), chat('b', 'Işık işi'), chat('c', 'Eski iş', { closed: true, app: 'desktop', last_at: new Date().toISOString() })]
  const api = {
    loungeChats: vi.fn(async () => list), renameLounge: vi.fn(async () => undefined),
    addLoungeMember: vi.fn(async (id: string) => { const opened = !list.find(item => item.id === id)?.closed; list = list.filter(item => item.id !== id); return { opened } }),
  }
  render(<AddChats waiting={2} api={api} now={Date.now()}><p>ajanlar</p></AddChats>)
  fireEvent.click(screen.getByRole('button', { name: /Sohbet ekle/ }))
  await screen.findByText('VCC')
  return api
}

it('replaces the list, finds a chat by name and adds it', async () => {
  const api = await show()
  expect(screen.queryByText('ajanlar')).toBeNull()
  fireEvent.change(screen.getByLabelText('Sohbet ara'), { target: { value: 'IŞIK' } })
  expect(screen.getAllByTestId('chat-choice')).toHaveLength(1)
  fireEvent.click(screen.getByRole('button', { name: 'Işık işi ekle' }))
  await waitFor(() => expect(screen.getByText('Bu ada uyan sohbet yok.')).toBeInTheDocument())
  expect(api.addLoungeMember.mock.calls).toEqual([['b']])
  expect(api.renameLounge).not.toHaveBeenCalled()
  expect(opened()).toEqual([])
  fireEvent.click(screen.getByRole('button', { name: 'Listeye dön' }))
  expect(screen.getByText('ajanlar')).toBeInTheDocument()
})

it('adds a chat under the name the user typed', async () => {
  const api = await show()
  fireEvent.click(screen.getByRole('button', { name: 'VCC için ad yaz' }))
  const box = screen.getByLabelText('Listede görünecek ad')
  fireEvent.change(box, { target: { value: 'Sanal kart' } })
  fireEvent.keyDown(box, { key: 'Enter' })
  await waitFor(() => expect(api.renameLounge).toHaveBeenCalledWith('a', 'Sanal kart'))
})

it('opens a closed chat in its app and leaves it out of "add all"', async () => {
  const api = await show()
  fireEvent.click(screen.getByRole('button', { name: 'Hepsini ekle' }))
  await waitFor(() => expect(screen.getAllByTestId('chat-choice')).toHaveLength(1))
  expect(api.addLoungeMember.mock.calls).toEqual([['a'], ['b']])
  fireEvent.click(await screen.findByRole('button', { name: 'Eski iş aç ve ekle' }))
  await waitFor(() => expect(opened()).toEqual(['claude://resume?session=c']))
  expect(await screen.findByRole('status')).toHaveTextContent("Eski iş Claude Desktop'ta açılıyor, açılınca listeye gelir.")
})
