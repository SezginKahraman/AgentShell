import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QuestionActions } from './loungeQuestions'
import { openedApps } from './test/openedApps'
import type { LoungeMessage } from './types'

const item: LoungeMessage = { id: 5, at: '', kind: 'agent', session_id: 's1', nickname: 'Üstü Çizili', verified: true, text: 'Push edeyim mi?', color: 1, question: { options: ['Evet', 'Bekle'], status: 'open', say_in_chat: 'stage dalına push et' } }
const clipboard = (writeText: () => Promise<void>) => Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
let opened: () => string[]
beforeEach(() => { opened = openedApps() })
afterEach(() => { cleanup(); vi.restoreAllMocks() })

it('copies the sentence and opens the chat instead of answering from Meydan', async () => {
  const writeText = vi.fn(async () => undefined), answerQuestion = vi.fn(async () => undefined)
  clipboard(writeText)
  render(<QuestionActions item={item} app="desktop" api={{ answerQuestion }} lastAnswer={{ current: 0 }} />)
  expect(screen.getByText('stage dalına push et')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Evet' }))
  await waitFor(() => expect(opened()).toEqual(['claude://resume?session=s1']))
  expect(writeText).toHaveBeenCalledWith('stage dalına push et')
  expect(screen.getByRole('status')).toHaveTextContent('Kopyalandı.')
  expect(answerQuestion).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Bekle' }))
  await waitFor(() => expect(answerQuestion).toHaveBeenCalledWith(5, 'Bekle'))
})

it('says so when the sentence could not be copied', async () => {
  clipboard(async () => { throw new Error('yok') })
  render(<QuestionActions item={item} api={{ answerQuestion: vi.fn() }} lastAnswer={{ current: 0 }} />)
  fireEvent.click(screen.getByRole('button', { name: 'Evet' }))
  expect(await screen.findByRole('status')).toHaveTextContent('Kopyalanamadı.')
})
