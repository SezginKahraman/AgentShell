import { cleanup, render } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import { ClientChips } from './clientChips'

afterEach(cleanup)

it('shows clients with the same name once, with their number', () => {
  const client = (id: string, name: string, pid: number) => ({ id, name, pid, connected_at: '', last_seen_at: '' })
  const { container } = render(<ClientChips clients={[client('a', 'Claude Code', 1), client('b', 'Cursor', 2), client('c', 'Claude Code', 3)]} />)
  expect([...container.children].map(chip => chip.textContent)).toEqual(['Claude Code+2', 'Cursor'])
  expect(container.firstElementChild).toHaveAttribute('title', 'Bridge PID 1, 3')
})
