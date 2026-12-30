import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ShortcutsDialog, type Find } from './shortcuts'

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
    const box = screen.getByRole('textbox', { name: 'Madde, sohbet, servis, istek ya da sayfa ara' })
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
