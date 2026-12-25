import { afterEach, expect, it, vi } from 'vitest'
import { HttpApi } from './client'

afterEach(() => vi.unstubAllGlobals())

it('passes every part of the lounge on to the page', async () => {
  const sent = { messages: [{ id: 1 }], members: [{ session_id: 'a' }], closed: [{ session_id: 'c' }], open_chats: [{ id: 'b' }], questions: [{ id: 2 }], replies: [{ id: 3 }], mac_notifications: true, has_notifier: true, follow_ups: [{ id: 4 }], follow_ups_paused: true, reminders: [{ id: 6 }], page_count: 5 }
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(sent), { headers: { 'Content-Type': 'application/json' } })))
  expect(await new HttpApi().lounge()).toEqual(sent)
})
