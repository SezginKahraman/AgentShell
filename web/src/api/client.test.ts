import { afterEach, expect, it, vi } from 'vitest'
import { HttpApi } from './client'

afterEach(() => vi.unstubAllGlobals())

it('passes every part of the lounge on to the page', async () => {
  const sent = { watchers: [{ name: 'slack' }], reviews: [{ ref: 'hotel!1' }], sonradan_eklenen: 1, messages: [{ id: 1 }], members: [{ session_id: 'a' }], closed: [{ session_id: 'c' }], open_chats: [{ id: 'b' }], questions: [{ id: 2 }], replies: [{ id: 3 }], mac_notifications: true, has_notifier: true, follow_ups: [{ id: 4 }], follow_ups_paused: true, reminders: [{ id: 6 }], page_count: 5, answers: [7], seen: { up_to: 9, missed: [8] } }
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(sent), { headers: { 'Content-Type': 'application/json' } })))
  expect(await new HttpApi().lounge()).toEqual({ ...sent, seen: { upTo: 9, missed: [8] } })
})

it('reports what was seen, but not from a browser that an agent drives', async () => {
  const fetch = vi.fn(async (_url: string, _init?: RequestInit) => new Response(null, { status: 204 }))
  vi.stubGlobal('fetch', fetch)
  await new HttpApi().saveLoungeSeen({ upTo: 9, missed: [8] })
  expect(fetch).toHaveBeenCalledTimes(1)
  expect(fetch.mock.calls[0][0]).toContain('/api/lounge/seen')
  expect(JSON.parse(String(fetch.mock.calls[0][1]?.body))).toEqual({ up_to: 9, missed: [8] })
  vi.stubGlobal('navigator', { ...navigator, webdriver: true })
  await new HttpApi().saveLoungeSeen({ upTo: 10, missed: [] })
  expect(fetch).toHaveBeenCalledTimes(1)
})

it('passes every part of the work board on to the page', async () => {
  const sent = { groups: [{ id: 'uat', label: 'UAT', items: [] }], unlinked: [{ id: 'a' }], waiting_count: 2, jira_gaps: [{ key: 'HOT-1', title: 'A', reason: 'Canlıda ama Jira hâlâ Backlog' }], sprint: { id: '2026-12' }, sprints: [{ id: '2026-12' }] }
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(sent), { headers: { 'Content-Type': 'application/json' } })))
  expect(await new HttpApi().listWorkItems()).toEqual(sent)
})
