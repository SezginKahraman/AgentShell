import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CollapsibleList, InfoTip, shortLine } from './pageKit'

afterEach(cleanup)

describe('InfoTip', () => {
  it('is hidden until hover or focus, links the button to the text with aria-describedby, and closes on Esc and blur', () => {
    render(<InfoTip text="Uzun açıklama" label="Açıklama" testId="tip" />)
    const button = screen.getByRole('button', { name: 'Açıklama' })
    const tip = screen.getByTestId('tip')
    expect(tip).toHaveAttribute('role', 'tooltip')
    expect(tip).toBeInTheDocument()
    expect(tip).not.toBeVisible()
    expect(button).toHaveAttribute('aria-describedby', tip.id)
    fireEvent.mouseEnter(button.parentElement as HTMLElement)
    expect(tip).toBeVisible()
    expect(tip).toHaveTextContent('Uzun açıklama')
    fireEvent.mouseLeave(button.parentElement as HTMLElement)
    expect(tip).not.toBeVisible()
    fireEvent.focus(button)
    expect(tip).toBeVisible()
    fireEvent.keyDown(button, { key: 'Escape' })
    expect(tip).not.toBeVisible()
    fireEvent.focus(button)
    fireEvent.blur(button)
    expect(tip).not.toBeVisible()
  })

  it('does not trigger the card around it when clicked', () => {
    const onCard = vi.fn()
    render(<div onClick={onCard}><InfoTip text="x" label="Açıklama" /></div>)
    fireEvent.click(screen.getByRole('button', { name: 'Açıklama' }))
    expect(onCard).not.toHaveBeenCalled()
  })
})

describe('shortLine', () => {
  it('keeps the first sentence up to the limit and flags truncation', () => {
    expect(shortLine('Kısa metin.')).toEqual({ line: 'Kısa metin.', truncated: false })
    expect(shortLine('İlk cümle. İkinci cümle uzun.')).toEqual({ line: 'İlk cümle.', truncated: true })
    const long = shortLine('a'.repeat(200), 50)
    expect(long.line).toHaveLength(50)
    expect(long.line.endsWith('…')).toBe(true)
    expect(shortLine(undefined)).toEqual({ line: '', truncated: false })
  })
})

describe('CollapsibleList', () => {
  const items = Array.from({ length: 7 }, (_, i) => `satır ${i}`)
  it('shows the first five and toggles with the count in the label', () => {
    render(<div><CollapsibleList items={items} testId="list" render={item => <p key={item}>{item}</p>} /></div>)
    expect(screen.getAllByText(/satır/)).toHaveLength(5)
    const toggle = screen.getByTestId('list-toggle')
    expect(toggle).toHaveTextContent('Tümünü göster (7)')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(toggle)
    expect(screen.getAllByText(/satır/)).toHaveLength(7)
    expect(toggle).toHaveTextContent('Daha az göster')
    fireEvent.click(toggle)
    expect(screen.getAllByText(/satır/)).toHaveLength(5)
  })

  it('shows no toggle when the list fits the limit', () => {
    render(<div><CollapsibleList items={items.slice(0, 5)} testId="list" render={item => <p key={item}>{item}</p>} /></div>)
    expect(screen.queryByTestId('list-toggle')).not.toBeInTheDocument()
  })
})
