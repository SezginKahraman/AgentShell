import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HttpApi } from './api/client'
import { FollowUpPanel, FollowUpSection, followUpState, whenText } from './followUps'
import type { FollowUp } from './types'

const now = new Date(2026, 11, 23, 10, 0)
const iso = (day: number, hour: number) => new Date(2026, 11, day, hour, 15).toISOString()
const item = (patch: Partial<FollowUp> = {}): FollowUp => ({ id: 1, key: 'HOT-1', question: 'logda gönderim var mı', next_at: iso(24, 9), status: 'waiting', source: 'agent', ...patch })
const api = () => ({ addFollowUp: vi.fn(async () => undefined), actFollowUp: vi.fn(async () => undefined) })

afterEach(cleanup)

describe('follow-ups', () => {
  it('says when it will look', () => {
    expect(whenText(iso(23, 14), now)).toBe('bugün 14:15')
    expect(whenText(iso(24, 9), now)).toBe('yarın 09:15')
    expect(whenText(iso(28, 9), now)).toBe('28 Aralık 09:15')
    expect(whenText(iso(23, 9), now)).toBe('zamanı geldi')
    expect(followUpState(item({ condition: 'DOES-1 bitince' }), now)).toBe('koşul bekliyor · sonraki yoklama yarın 09:15')
    expect(followUpState(item({ condition: 'DOES-1 bitince', met: true, next_at: iso(23, 9) }), now)).toBe('zamanı geldi')
  })

  it('sets a follow-up for a time or for a condition', async () => {
    const value = api(), changed = vi.fn()
    render(<FollowUpSection itemKey="HOT-1" items={[]} api={value} now={now} chats={[]} onChanged={changed} />)
    fireEvent.click(screen.getByRole('button', { name: 'Ekle' }))
    fireEvent.change(screen.getByLabelText('Neye bakılacak'), { target: { value: ' log temiz mi ' } })
    expect(screen.getByLabelText('Bakılacak saat')).toHaveValue('2026-12-24T09:30')
    fireEvent.click(screen.getByRole('button', { name: 'Kur' }))
    await waitFor(() => expect(changed).toHaveBeenCalled())
    expect(value.addFollowUp).toHaveBeenLastCalledWith({ key: 'HOT-1', question: 'log temiz mi', due_at: '2026-12-24T09:30' })
    fireEvent.click(screen.getByRole('button', { name: 'Ekle' }))
    fireEvent.change(screen.getByLabelText('Neye bakılacak'), { target: { value: 'devam' } })
    fireEvent.click(screen.getByLabelText('Bir şey olunca'))
    fireEvent.change(screen.getByLabelText('Beklenen koşul'), { target: { value: 'DOES-1 bitince' } })
    fireEvent.click(screen.getByRole('button', { name: 'Kur' }))
    await waitFor(() => expect(value.addFollowUp).toHaveBeenLastCalledWith({ key: 'HOT-1', question: 'devam', condition: 'DOES-1 bitince' }))
  })

  it('shows the result, its evidence and only the actions that fit', async () => {
    const value = api(), open = vi.fn()
    render(<FollowUpSection itemKey="HOT-1" api={value} now={now} chats={['s1']} onOpenChat={open} onChanged={() => undefined}
      items={[item({ status: 'needs_user', result: 'Karar gerekiyor', evidence: '0 kayıt', checked_at: iso(23, 9), run_session: 's1' }), item({ id: 2, status: 'running' }), item({ id: 3, status: 'done', question: 'eski kontrol' })]} />)
    fireEvent.click(screen.getByRole('button', { name: 'Neye baktı?' }))
    expect(screen.getByText('0 kayıt')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Kontrolü oku' }))
    expect(open).toHaveBeenCalledWith('s1')
    expect(screen.queryByRole('button', { name: 'Vazgeç' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Gördüm, kapat' }))
    await waitFor(() => expect(value.actFollowUp).toHaveBeenCalledWith(1, 'done'))
    expect(screen.queryByText('eski kontrol')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Son bir haftada kapananlar (1)' }))
    expect(screen.getByText('eski kontrol')).toBeInTheDocument()
  })

  it('shows a refused action and pauses from the lounge', async () => {
    const value = api(), pause = vi.fn(), openItem = vi.fn()
    value.actFollowUp.mockRejectedValueOnce(new Error('takip bu arada değişti'))
    render(<FollowUpPanel items={[item()]} paused={false} api={value} now={now} onPause={pause} onOpenItem={openItem} onOpenChat={() => undefined} />)
    fireEvent.click(screen.getByRole('button', { name: /Takip saati/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Şimdi bak' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('takip bu arada değişti')
    fireEvent.click(screen.getByRole('button', { name: 'HOT-1' }))
    expect(openItem).toHaveBeenCalledWith('HOT-1')
    fireEvent.click(screen.getByLabelText('Zamanı gelene kendiliğinden bak'))
    expect(pause).toHaveBeenCalledWith(true)
  })
})

describe('lounge client', () => {
  it('keeps the follow-ups of the snapshot', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ messages: [], members: [], follow_ups: [item()], follow_ups_paused: true }), { status: 200, headers: { 'Content-Type': 'application/json' } })))
    try {
      const page = await new HttpApi().lounge()
      expect(page.follow_ups).toHaveLength(1)
      expect(page.follow_ups_paused).toBe(true)
    } finally { vi.unstubAllGlobals() }
  })
})
