import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ReviewInbox } from './loungeReviews'
import type { Review } from './types'
import { asksOf } from './waiting'

const now = Date.parse('2026-12-29T12:00:00Z')
const review = (n: number, patch: Partial<Review> = {}): Review => ({ url: `https://git.example.com/${n}`, ref: `hotel!${n}`, title: `İş ${n}`, author: 'ekip', sha: 'a1', approvals: 1, note: 'Onaylanabilir.', at: '2026-12-29T10:00:00Z', checked_at: '2026-12-29T11:59:00Z', ...patch })
const settle = () => new Promise(resolve => setTimeout(resolve, 450))
afterEach(cleanup)

it('opens a merge request and marks its commit as seen', async () => {
  const api = { seeReview: vi.fn(async () => undefined) }, onDone = vi.fn()
  render(<ReviewInbox items={[review(1), review(2, { conflict: true })]} now={now} api={api} onDone={onDone} />)
  const row = within(screen.getByTestId('review-hotel!2'))
  expect(row.getByRole('link', { name: "MR'ı aç" })).toHaveAttribute('href', 'https://git.example.com/2')
  expect(row.getByText('çakışma var')).toBeInTheDocument()
  expect(screen.queryByText(/takibi durmuş/)).toBeNull()
  fireEvent.click(row.getByRole('button', { name: 'Baktım' })) // liste yeni geldi: üstteki satıra giden tık olabilir
  expect(api.seeReview).not.toHaveBeenCalled()
  await settle()
  fireEvent.click(row.getByRole('button', { name: 'Baktım' }))
  await waitFor(() => expect(onDone).toHaveBeenCalled())
  expect(api.seeReview).toHaveBeenCalledWith('https://git.example.com/2', 'a1')
})

it('says why it failed and when the list is old', async () => {
  render(<ReviewInbox items={[review(1, { checked_at: '2026-12-29T08:00:00Z' })]} now={now} api={{ seeReview: async () => { throw new Error('yeni commit geldi') } }} />)
  expect(screen.getByText(/Liste 4 sa önce yazıldı/)).toBeInTheDocument()
  await settle()
  fireEvent.click(screen.getByRole('button', { name: 'Baktım' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('yeni commit geldi')
})

it('counts all merge requests as one thing that waits, after everything else', () => {
  const asks = asksOf({ messages: [], members: [], reviews: [review(1), review(2)], reminders: [{ id: 1, text: 'Dön', at: '2026-12-29T11:00:00Z', status: 'due' }] }, now)
  expect(asks.map(ask => ask.text)).toEqual(['Dön', '2 MR onayını bekliyor'])
})

it('puts the approvable ones first and keeps the seen ones in their own closed part', () => {
  render(<ReviewInbox items={[review(1), review(2, { ready: true })]} seen={[review(3)]} now={now} api={{ seeReview: vi.fn() }} />)
  const text = screen.getByTestId('review-inbox').textContent ?? ''
  expect([text.indexOf('Onaylanabilir (1)'), text.indexOf('hotel!2'), text.indexOf('Diğerleri (1)'), text.indexOf('hotel!1')]).toEqual([...[text.indexOf('Onaylanabilir (1)'), text.indexOf('hotel!2'), text.indexOf('Diğerleri (1)'), text.indexOf('hotel!1')]].sort((a, b) => a - b))
  expect(screen.getByText(/Baktıkların.*\(1\)/).closest('details')).not.toHaveAttribute('open')
  expect(within(screen.getByTestId('review-hotel!3')).queryByRole('button', { name: 'Baktım' })).toBeNull()
})
