import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import type { Watcher } from './types'
import { Watchers } from './watchers'

const now = Date.parse('2026-12-30T12:00:00Z')
const watcher = (patch: Partial<Watcher> = {}): Watcher => ({ name: 'parny', title: 'Parny', live: true, every_seconds: 180, notes: [], looked_at: '2026-12-30T11:58:00Z', checked_at: '2026-12-30T11:58:00Z', ...patch })
afterEach(cleanup)

it('is one quiet line and is not there without watchers', () => {
  const { rerender } = render(<Watchers items={[]} now={now} />)
  expect(screen.queryByTestId('watcher-strip')).toBeNull()
  rerender(<Watchers items={[watcher(), watcher({ name: 'slack', title: 'Slack' })]} now={now} />)
  expect(screen.getByTestId('watcher-strip')).toHaveTextContent('Parny, Slack bakıyor')
})

it('says which watcher cannot look and which one is silent for too long', () => {
  const { rerender } = render(<Watchers items={[watcher({ error: 'Slack okunamadı' }), watcher({ name: 'slack', title: 'Slack' })]} now={now} />)
  expect(screen.getByTestId('watcher-strip')).toHaveTextContent('Parny bakamıyor')
  rerender(<Watchers items={[watcher({ checked_at: '2026-12-30T11:51:30Z' })]} now={now} />) // 3 dk aralık + 5 dk pay geçti
  expect(screen.getByTestId('watcher-strip')).toHaveTextContent('Parny bakamıyor')
  rerender(<Watchers items={[watcher({ checked_at: '2026-12-30T11:53:00Z' })]} now={now} />)
  expect(screen.getByTestId('watcher-strip')).toHaveTextContent('Parny bakıyor')
})

it('opens what each one found, with its state and link', () => {
  render(<Watchers now={now} items={[
    watcher({ working: ['BFF 5xx'], notes: [{ at: '2026-12-30T09:07:00Z', text: 'BFF 5xx: gerçek sorun', detail: 'İki pod düştü.', tone: 'bad', url: 'https://example.com/a' }] }),
    watcher({ name: 'slack', title: 'Slack', live: false }),
  ]} />)
  fireEvent.click(screen.getByTestId('watcher-strip'))
  const parny = within(screen.getByRole('region', { name: 'Parny' })), slack = within(screen.getByRole('region', { name: 'Slack' }))
  expect(parny.getByText('canlı')).toBeInTheDocument()
  expect(parny.getByText('1 iş sürüyor')).toBeInTheDocument()
  expect(parny.getByRole('img', { name: 'gerçek sorun' })).toBeInTheDocument()
  expect(parny.getByText('İki pod düştü.')).toBeInTheDocument()
  expect(parny.getByText('Aç').closest('a')).toHaveAttribute('href', 'https://example.com/a')
  expect(slack.getByText('gölgede')).toBeInTheDocument()
  expect(slack.getByText('2 dk önce baktı')).toBeInTheDocument()
  expect(slack.getByText('Henüz bir şey bulmadı.')).toBeInTheDocument()
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByTestId('watchers')).toBeNull()
})
