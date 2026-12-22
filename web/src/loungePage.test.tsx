import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { demoLounge, demoLoungeMembers } from './api/demoLounge'
import { LoungePage, LoungeText, loungeUnread, mergeMessages, readLoungeSeen, writeLoungeSeen } from './loungePage'
import type { LoungePageProps } from './loungePage'
import type { LoungeMessage } from './types'

const message = (id: number, patch: Partial<LoungeMessage> = {}): LoungeMessage => ({ id, at: new Date(2026, 11, 22, 10, id % 60).toISOString(), kind: 'agent', session_id: 's1', nickname: 'HızlıMartı', verified: true, text: `mesaj ${id}`, color: 1, ...patch })
const renderPage = (patch: Partial<LoungePageProps> = {}) => {
  const props: LoungePageProps = { api: { lounge: vi.fn(async () => ({ messages: [], members: [] })), postLounge: vi.fn(async () => undefined) }, snapshot: { messages: demoLounge(), members: demoLoungeMembers() }, onOpenItem: vi.fn(), onOpenChat: vi.fn(), onSeen: vi.fn(), ...patch }
  return { props, ...render(<LoungePage {...props} />) }
}

describe('Meydan', () => {
  beforeEach(() => localStorage.clear())
  afterEach(cleanup)

  it('merges pages by id and lets the newer copy win', () => {
    const merged = mergeMessages([message(1), message(3, { nickname: 'Geçici' })], [message(3), message(2)])
    expect(merged.map(item => item.id)).toEqual([1, 2, 3])
    expect(merged[2].nickname).toBe('HızlıMartı')
  })

  it('starts over from the last page when it no longer touches the loaded one', () => {
    const page = Array.from({ length: 100 }, (_, index) => message(index + 500))
    expect(mergeMessages([message(1)], page)).toEqual(page)
  })

  it('counts only agent messages after the last seen one', () => {
    expect(loungeUnread([message(1), message(2), message(3, { kind: 'user' }), message(4, { kind: 'event' })], 1)).toBe(1)
    writeLoungeSeen(7)
    expect(readLoungeSeen()).toBe(7)
  })

  it('links addresses, names and item keys but never renders HTML', () => {
    const open = vi.fn()
    const { container } = render(<LoungeText text={'<img src=x> @HızlıMartı UTF-8 HOT-12 https://git.example.com/a javascript:alert(1)'} onOpenItem={open} />)
    expect(container.querySelector('img')).toBeNull()
    expect(container.querySelector('strong')?.textContent).toBe('@HızlıMartı')
    expect([...container.querySelectorAll('a')].map(link => link.getAttribute('href'))).toEqual(['https://git.example.com/a'])
    fireEvent.click(screen.getByRole('button', { name: 'HOT-12' }))
    expect(open).toHaveBeenCalledWith('HOT-12')
  })

  it('shows agents, the user, events and unverified names; events can be hidden', () => {
    const { props } = renderPage()
    expect(screen.getAllByTestId('lounge-event')).toHaveLength(2)
    expect(screen.getByText('Sen')).toBeTruthy()
    expect(screen.getAllByText('doğrulanmadı')).toHaveLength(1)
    expect(props.onSeen).toHaveBeenCalledWith(10)
    fireEvent.click(screen.getByLabelText('MR, tag ve deploy satırları'))
    expect(screen.queryAllByTestId('lounge-event')).toHaveLength(0)
  })

  it('lists who works on what and opens the conversation and the item', () => {
    const { props } = renderPage()
    const row = screen.getAllByTestId('lounge-member')[2]
    expect(row.textContent).toContain('HızlıMartı')
    expect(row.textContent).toContain('Onay bekliyor')
    fireEvent.click(within(row).getByTitle('Sohbeti aç'))
    fireEvent.click(within(row).getByRole('button', { name: 'HOT-38017' }))
    expect(props.onOpenChat).toHaveBeenCalledWith(demoLoungeMembers()[2].session_id)
    expect(props.onOpenItem).toHaveBeenCalledWith('HOT-38017')
  })

  it('writes @name from a click, sends with Enter and clears the box', async () => {
    const { props } = renderPage()
    const box = screen.getByLabelText('Meydana yaz') as HTMLTextAreaElement
    fireEvent.click(within(screen.getAllByTestId('lounge-member')[1]).getByTitle('@KabukUstası yaz'))
    expect(box.value).toBe('@KabukUstası ')
    fireEvent.change(box, { target: { value: '@KabukUstası selam' } })
    fireEvent.keyDown(box, { key: 'Enter', shiftKey: true })
    expect(props.api.postLounge).not.toHaveBeenCalled()
    fireEvent.keyDown(box, { key: 'Enter' })
    await waitFor(() => expect(box.value).toBe(''))
    expect(props.api.postLounge).toHaveBeenCalledWith('@KabukUstası selam')
  })

  it('keeps the text and shows the reason when sending fails', async () => {
    renderPage({ api: { lounge: vi.fn(), postLounge: vi.fn(async () => { throw new Error('sunucu kapalı') }) } })
    const box = screen.getByLabelText('Meydana yaz') as HTMLTextAreaElement
    fireEvent.change(box, { target: { value: 'selam' } })
    fireEvent.click(screen.getByRole('button', { name: 'Gönder' }))
    expect((await screen.findByRole('alert')).textContent).toBe('sunucu kapalı')
    expect(box.value).toBe('selam')
  })

  it('loads older messages before the first one', async () => {
    const full = Array.from({ length: 100 }, (_, index) => message(index + 11))
    const lounge = vi.fn(async () => ({ messages: [message(10, { text: 'en eski' })], members: [] }))
    renderPage({ snapshot: { messages: full, members: [] }, api: { lounge, postLounge: vi.fn() } })
    fireEvent.click(screen.getByRole('button', { name: 'Daha eski mesajlar' }))
    expect(await screen.findByText('en eski')).toBeTruthy()
    expect(lounge).toHaveBeenCalledWith(11)
    expect(screen.queryByRole('button', { name: 'Daha eski mesajlar' })).toBeNull()
  })

  it('offers a jump button when new messages arrive while scrolled up', () => {
    const first = [message(1), message(2)]
    const { props, rerender } = renderPage({ snapshot: { messages: first, members: [] } })
    const stream = screen.getByTestId('lounge-stream')
    Object.defineProperties(stream, { scrollHeight: { value: 1000, configurable: true }, clientHeight: { value: 200, configurable: true } })
    stream.scrollTop = 100
    fireEvent.scroll(stream)
    rerender(<LoungePage {...props} snapshot={{ messages: [...first, message(3), message(4)], members: [] }} />)
    expect(props.onSeen).not.toHaveBeenCalledWith(4)
    fireEvent.click(screen.getByRole('button', { name: '2 yeni mesaj' }))
    expect(props.onSeen).toHaveBeenLastCalledWith(4)
    expect(stream.scrollTop).toBe(1000)
    expect(screen.queryByRole('button', { name: /yeni mesaj/ })).toBeNull()
  })
})
