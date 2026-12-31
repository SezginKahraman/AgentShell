import { useState } from 'react'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ShortcutsDialog, type Find } from './shortcuts'
import type { SearchHit, SearchResult } from './types'

afterEach(cleanup)

function setup() {
  const calls = { meydan: vi.fn(), theme: vi.fn(), reload: vi.fn(), below: vi.fn() }
  document.addEventListener('keydown', calls.below)
  function Host() {
    const [open, setOpen] = useState(false)
    return <><input aria-label="mesaj" /><ShortcutsDialog open={open} onOpen={setOpen} reload={calls.reload} onTheme={calls.theme} pages={[{ label: 'Meydan', open: calls.meydan }, { label: 'Ports', open: vi.fn() }]} /></>
  }
  render(<Host />)
  return { ...calls, done: () => document.removeEventListener('keydown', calls.below) }
}
const press = (key: string, more = {}) => fireEvent.keyDown(document.activeElement ?? document.body, { key, ...more })

describe('ShortcutsDialog', () => {
  it('shows a few favorites at once, and finds every record while typing', () => {
    const page = vi.fn(), opened = vi.fn()
    const finds: Find[] = [
      ...Array.from({ length: 9 }, (_, at) => ({ id: `chat/${at}`, label: `Sohbet ${at}`, where: 'sohbet', group: 'Sohbetler', starred: at !== 3, open: vi.fn() })),
      { id: 'item/HOT-1', label: 'HOT-1 · Ödeme Sayfası', where: 'madde', group: 'Maddeler', open: opened },
    ]
    render(<ShortcutsDialog open onOpen={vi.fn()} onTheme={vi.fn()} pages={[{ label: 'Sohbet sayfası', open: page }]} finds={finds} />)
    const rows = () => screen.getAllByRole('option').map(row => row.textContent)
    expect(rows().filter(text => text?.endsWith('sohbet'))).toHaveLength(6)
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'sohbet' } })
    // Sayfa üstte, sonra yıldızlılar; her başlıktan en çok sekiz satır.
    expect(rows()[1 + rows().indexOf('Sohbet sayfası')]).toBe('Sohbet 0sohbet')
    expect(screen.getByText('Sohbetler (9 sonuç, ilk 8)')).toBeInTheDocument()
    expect(rows()).not.toContain('Sohbet 3sohbet')
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'sayfasi odeme' } })
    expect(rows()).toEqual(['HOT-1 · Ödeme Sayfasımadde'])
    press('Enter')
    expect(opened).toHaveBeenCalled()
    expect(page).not.toHaveBeenCalled()
  })

  it('opens with Cmd+K, filters and opens the chosen page', () => {
    const { meydan, done } = setup()
    press('k', { metaKey: true })
    const box = screen.getByRole('textbox', { name: 'Her yerde ara: madde, sohbet, Meydan, servis, istek' })
    expect(box).toHaveFocus()
    fireEvent.change(box, { target: { value: 'mey' } })
    press('Enter')
    expect(meydan).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).toBeNull()
    done()
  })

  it('reloads with Cmd+Shift+R, open or closed, once per press', () => {
    const { reload, done } = setup()
    press('R', { metaKey: true, shiftKey: true })
    press('R', { metaKey: true, shiftKey: true, repeat: true })
    expect(reload).toHaveBeenCalledTimes(1)
    press('r', { metaKey: true })
    expect(reload).toHaveBeenCalledTimes(1)
    press('k', { metaKey: true })
    press('R', { ctrlKey: true, shiftKey: true })
    expect(reload).toHaveBeenCalledTimes(2)
    done()
  })

  it('keeps keys from the window below, and gives the focus back', () => {
    const { below, done } = setup()
    screen.getByLabelText('mesaj').focus()
    press('k', { metaKey: true })
    below.mockClear()
    press('Enter', { metaKey: true })
    press('Escape')
    expect(below).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByLabelText('mesaj')).toHaveFocus()
    done()
  })

  it('moves with the arrows over the rows that do something', () => {
    const { theme, done } = setup()
    press('k', { metaKey: true })
    press('Enter') // seçim yokken hiçbir şey olmaz
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    press('ArrowDown')
    press('ArrowDown')
    expect(screen.getByRole('option', { selected: true })).toHaveTextContent('Açık / koyu tema')
    fireEvent.click(screen.getByRole('option', { name: /Sohbetlerde ara/ }))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    press('Enter')
    expect(theme).toHaveBeenCalledTimes(1)
    done()
  })
})

describe('ShortcutsDialog search', () => {
  const type = (value: string) => fireEvent.change(screen.getByRole('textbox'), { target: { value } })
  const wait = (ms = 250) => act(async () => { vi.advanceTimersByTime(ms) })
  const hit = (id: string, title: string, text: string): SearchHit => ({ id, title, text, at: '2026-01-05T10:00:00' })
  const result: SearchResult = { scanning: false, groups: [
    { kind: 'work_item', total: 2, hits: [hit('HOT-1', 'Ödeme Sayfası', 'ödeme adımı'), hit('HOT-2', 'Kupon', 'kupon <b>ödeme</b> sırasında düşer')] },
    { kind: 'chat', total: 12, hits: [{ ...hit('sess-1', 'Webhook', 'Ödemeyi denedim'), session_id: 'sess-1' }] },
  ] }
  function open(search: (query: string, signal: AbortSignal) => Promise<SearchResult>) {
    const onHit = vi.fn(), local = vi.fn()
    render(<ShortcutsDialog open onOpen={vi.fn()} onTheme={vi.fn()} pages={[]} finds={[{ id: 'item/HOT-1', label: 'HOT-1 · Ödeme Sayfası', where: 'madde', group: 'Maddeler', open: local }]} search={search} onHit={onHit} />)
    return { onHit, local }
  }
  beforeEach(() => { vi.useFakeTimers() })
  afterEach(() => { vi.useRealTimers() })

  it('asks the server from three letters, after a pause, and lists what it finds under the local rows', async () => {
    const search = vi.fn(async (_query: string, _signal: AbortSignal) => result)
    const { onHit } = open(search)
    type('od')
    await wait()
    expect(search).not.toHaveBeenCalled()
    type('ode')
    await wait(200)
    type('odem')
    await wait(249)
    expect(search).not.toHaveBeenCalled()
    await wait(1)
    expect(search).toHaveBeenCalledTimes(1)
    expect(search.mock.calls[0][0]).toBe('odem')
    expect(screen.getAllByRole('group').map(group => group.getAttribute('aria-label'))).toEqual(['Maddeler', 'Maddeler, içinde geçenler', 'Sohbetlerde geçenler (12 sonuç)'])
    // Yerelde duran madde bir daha yazılmaz, seçili satır yerinde kalır.
    const rows = screen.getAllByRole('option')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveAttribute('aria-selected', 'true')
    expect(rows[1]).toHaveTextContent('HOT-2 · Kupon')
    expect(rows[1]).toHaveTextContent('kupon <b>ödeme</b> sırasında düşer')
    expect([...rows[1].querySelectorAll('mark')].map(mark => mark.textContent)).toEqual(['ödem'])
    expect(rows[1].querySelector('b')).toBeNull()
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'ArrowDown' })
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'ArrowDown' })
    screen.getByRole('textbox').focus()
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' })
    expect(onHit).toHaveBeenCalledWith('chat', expect.objectContaining({ session_id: 'sess-1' }))
  })

  it('drops the answer of an older text and shows one quiet line when the search fails', async () => {
    const answers: ((value: SearchResult) => void)[] = [], signals: AbortSignal[] = []
    let fail = false
    open((_query, signal) => { signals.push(signal); return fail ? Promise.reject(new Error('500')) : new Promise(resolve => { answers.push(resolve) }) })
    type('kup')
    await wait()
    type('kupo')
    expect(signals[0].aborted).toBe(true)
    await act(async () => { answers[0](result) })
    expect(screen.queryByText('Sohbetlerde geçenler (12 sonuç)')).toBeNull()
    expect(screen.getByText('Aranıyor…')).toBeInTheDocument()
    fail = true
    type('odeme')
    await wait()
    expect(screen.getByRole('status')).toHaveTextContent('Metinlerde arama şu an yapılamadı.')
    expect(screen.getByRole('option')).toHaveTextContent('HOT-1 · Ödeme Sayfası')
  })
})
