import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ShortcutsDialog } from './shortcuts'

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
  it('lists a few favorites first and searches all of them', () => {
    const favorites = Array.from({ length: 9 }, (_, at) => ({ id: `chat/${at}`, label: `Sohbet ${at}`, where: 'sohbet', open: vi.fn() }))
    const page = vi.fn()
    render(<ShortcutsDialog open onOpen={vi.fn()} onTheme={vi.fn()} pages={[{ label: 'Sohbet 8 sayfası', open: page }]} favorites={favorites} />)
    expect(screen.getAllByRole('option', { name: /^Sohbet \dsohbet|^Sohbet \d sohbet/ })).toHaveLength(6)
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'sohbet 8' } })
    expect(screen.getAllByRole('option').map(row => row.textContent)).toEqual(['Sohbet 8 sayfası', 'Sohbet 8sohbet'])
    press('ArrowDown')
    press('Enter')
    expect(page).not.toHaveBeenCalled()
    expect(favorites[8].open).toHaveBeenCalled()
  })

  it('opens with Cmd+K, filters and opens the chosen page', () => {
    const { meydan, done } = setup()
    press('k', { metaKey: true })
    const box = screen.getByRole('textbox', { name: 'Kısayol, sayfa ya da favori ara' })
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
