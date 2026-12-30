import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import type { Watcher } from './types'
import { Watchers } from './watchers'

const now = Date.parse('2026-12-30T12:00:00Z')
const watcher = (patch: Partial<Watcher> = {}): Watcher => ({ name: 'parny', title: 'Parny', live: true, every_seconds: 180, notes: [], looked_at: '2026-12-30T11:58:00Z', checked_at: '2026-12-30T11:58:00Z', ...patch })
afterEach(cleanup)

it('gives every watcher its own row and is not there without watchers', () => {
  const { rerender } = render(<Watchers items={[]} now={now} />)
  expect(screen.queryByTestId('watcher-strip')).toBeNull()
  rerender(<Watchers now={now} items={[
    watcher({ notes: [{ at: '2026-12-30T09:07:00Z', text: 'BFF 5xx: gerçek sorun', tone: 'bad' }] }),
    watcher({ name: 'review', title: 'MR', working: ['hotel!1'] }),
    watcher({ name: 'slack', title: 'Slack', notes: [{ at: '2026-12-28T09:07:00Z', text: 'eski' }] }),
  ]} />)
  expect(screen.getByTestId('watcher-parny')).toHaveTextContent('BFF 5xx: gerçek sorun')
  expect(screen.getByTestId('watcher-review')).toHaveTextContent('1 iş sürüyor')
  expect(screen.getByTestId('watcher-slack')).toHaveTextContent('2 dk önce baktı') // dünkü bulgu satırda durmaz
})

it('says which watcher cannot look and which one is silent for too long', () => {
  const { rerender } = render(<Watchers items={[watcher({ error: 'Slack okunamadı' }), watcher({ name: 'slack', title: 'Slack' })]} now={now} />)
  expect(screen.getByTestId('watcher-parny')).toHaveTextContent('son turda bakamadı')
  expect(screen.getByTestId('watcher-slack')).toHaveTextContent('2 dk önce baktı')
  rerender(<Watchers items={[watcher({ checked_at: '2026-12-30T11:51:30Z' })]} now={now} />) // 3 dk aralık + 5 dk pay geçti
  expect(screen.getByTestId('watcher-parny')).toHaveTextContent('durmuş olabilir')
  rerender(<Watchers items={[watcher({ checked_at: '2026-12-30T11:53:00Z' })]} now={now} />)
  expect(screen.getByTestId('watcher-parny')).not.toHaveTextContent('durmuş')
})

it('opens what one watcher found, with its state and link', () => {
  render(<Watchers now={now} items={[
    watcher({ live: false, working: ['BFF araştırılıyor'], notes: [{ at: '2026-12-30T09:07:00Z', text: 'BFF 5xx: gerçek sorun', detail: 'İki pod düştü.', tone: 'bad', url: 'https://example.com/a' }] }),
    watcher({ name: 'slack', title: 'Slack' }),
  ]} />)
  fireEvent.click(screen.getByTestId('watcher-parny'))
  const dialog = within(screen.getByRole('dialog', { name: 'Parny nöbetçisi' }))
  expect(dialog.getByText('gölgede')).toBeInTheDocument()
  expect(dialog.getByText('BFF araştırılıyor')).toBeInTheDocument()
  expect(dialog.getByRole('img', { name: 'gerçek sorun' })).toBeInTheDocument()
  expect(dialog.getByText('İki pod düştü.')).toBeInTheDocument()
  expect(dialog.getByText('Aç').closest('a')).toHaveAttribute('href', 'https://example.com/a')
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByTestId('watcher')).toBeNull()
})
