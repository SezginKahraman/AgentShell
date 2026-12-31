import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HttpApi } from './api/client'
import { markParts } from './plain'
import type { Usage } from './types'
import { resetText, UsagePage } from './usage'

// 31 Aralık 2026 perşembedir.
const NOW = new Date('2026-12-31T10:00:00')
const local = (value: string) => new Date(value).toISOString()

const usage = (patch: Partial<Usage> = {}): Usage => ({
  since: local('2026-12-25T00:00:00'), scanning: false,
  limits: [{ account: 'ana', at: local('2026-12-31T07:00:00'), five_hour: { used: .96, resets_at: local('2026-12-31T12:30:00') }, seven_day: { used: .8, resets_at: local('2027-01-02T16:00:00') } }],
  models: [{ id: 'claude-opus-5-6', name: 'Opus 5.6', share: .75 }, { id: 'claude-haiku-5-5', name: 'Haiku 5.5', share: .25 }],
  days: [{ day: '2026-12-30', cost: 0, models: {} }, { day: '2026-12-31', cost: 2, models: { 'claude-opus-5-6': .75, 'claude-haiku-5-5': .25 } }],
  sources: [
    { source: 'other', id: 'other', title: 'Diğer', share: .5, calls: 3, models: { 'claude-haiku-5-5': 1 } },
    { source: 'chat', id: 'sess-1', title: 'Küçük sohbet', share: .1, calls: 4, models: { 'claude-haiku-5-5': 1 } },
    { source: 'flow', id: 'slack', title: 'Slack', share: .4, calls: 1200, models: { 'claude-opus-5-6': .9, 'claude-haiku-5-5': .1 }, steps: [{ id: 'draft', title: 'Taslağı yazar', model: 'claude-opus-5-6', share: .36, calls: 40 }] },
  ],
  ...patch,
})

const page = async (read: (days: number) => Usage = () => usage()) => {
  const api = { usage: vi.fn(async (days: number) => read(days)) }, onOpenChat = vi.fn()
  render(<UsagePage api={api} onOpenChat={onOpenChat} />)
  await act(async () => {})
  return { api, onOpenChat }
}

beforeEach(() => { vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval', 'setTimeout', 'clearTimeout'] }); vi.setSystemTime(NOW); localStorage.clear() })
afterEach(() => { cleanup(); vi.useRealTimers(); vi.restoreAllMocks() })

describe('usage page', () => {
  it('says when a limit resets, with the suffix of the spoken time', () => {
    const at = (value: string) => resetText(local(value), NOW.getTime())
    expect(at('2027-01-02T16:00:00')).toBe("Cumartesi 16:00'da yenilenir")
    expect(at('2026-12-31T14:00:00')).toBe("Bugün 14:00'te yenilenir")
    expect(at('2026-12-31T12:30:00')).toBe("Bugün 12:30'da yenilenir")
    expect(at('2027-01-01T11:45:00')).toBe("Yarın 11:45'te yenilenir")
    expect(at('2027-01-09T17:00:00')).toBe("9 Ocak 17:00'de yenilenir")
    expect(at('2026-12-31T09:00:00')).toBe('Süresi doldu, yeni ölçüm bekleniyor')
  })

  it('shows the limits of each account, amber from 80 and red from 95', async () => {
    await page()
    const account = screen.getByRole('region', { name: 'ana hesabının sınırları' })
    expect(account).toHaveTextContent('Son ölçüm 3 saat önce')
    expect(account).toHaveTextContent("Cumartesi 16:00'da yenilenir")
    const fill = (name: string) => screen.getByRole('meter', { name }).firstElementChild as HTMLElement
    expect(fill('ana: 5 saatlik sınır').className).toContain('bg-red')
    expect(fill('ana: haftalık sınır').className).toContain('bg-amber')
    expect(screen.getByRole('meter', { name: 'ana: haftalık sınır' })).toHaveAttribute('aria-valuenow', '80')
  })

  it('says so when there is no account and nothing was used', async () => {
    await page(() => usage({ limits: [], sources: [], days: [{ day: '2026-12-31', cost: 0, models: {} }], scanning: true }))
    expect(screen.getByText('Henüz sınır bilgisi yok; ilk ölçümden sonra burada görünür.')).toBeInTheDocument()
    expect(screen.getByText('Bu dönemde kullanım yok.')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Eski kayıtlar hâlâ okunuyor')
  })

  it('remembers the period and reads again every minute while visible', async () => {
    const { api } = await page()
    expect(api.usage).toHaveBeenLastCalledWith(7)
    await act(async () => { fireEvent.click(screen.getByRole('tab', { name: 'Bugün' })) })
    expect(api.usage).toHaveBeenLastCalledWith(1)
    expect(localStorage.getItem('agentshell.usage.days')).toBe('1')
    await act(async () => { vi.advanceTimersByTime(60_000) })
    expect(api.usage).toHaveBeenCalledTimes(3)
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    await act(async () => { vi.advanceTimersByTime(60_000) })
    expect(api.usage).toHaveBeenCalledTimes(3)
    cleanup()
    expect((await page()).api.usage).not.toHaveBeenCalled()
    vi.mocked(Object.getOwnPropertyDescriptor(document, 'hidden')!.get!).mockReturnValue(false)
    await act(async () => { document.dispatchEvent(new Event('visibilitychange')) })
    expect(screen.getByRole('tab', { name: 'Bugün' })).toHaveAttribute('aria-selected', 'true')
  })

  it('shows the model shares of a day on hover and focus', async () => {
    await page()
    const bars = screen.getAllByTestId('usage-bar')
    expect(bars[0]).toHaveAccessibleName('30 Aralık Çarşamba: kullanım yok')
    expect(bars[1]).toHaveAccessibleName('31 Aralık Perşembe: Opus 5.6 %75, Haiku 5.5 %25')
    fireEvent.focus(bars[1])
    expect(screen.getByTestId('usage-day-detail')).toHaveTextContent('31 Aralık Perşembedönem payı %100Opus 5.6 %75Haiku 5.5 %25')
    fireEvent.blur(bars[1])
    fireEvent.mouseEnter(bars[0])
    expect(screen.getByTestId('usage-day-detail')).toHaveTextContent('kullanım yok')
  })

  it('lists what used it largest first, opens a flow into its steps and a chat', async () => {
    const { onOpenChat } = await page()
    const rows = screen.getAllByTestId('usage-source')
    expect(rows.map(row => row.textContent?.includes('Diğer'))).toEqual([false, false, true])
    expect(rows[0]).toHaveTextContent('Nöbetçi/Akış')
    expect(rows[0]).toHaveTextContent('1.200 çağrı')
    expect(within(rows[0]).getByRole('link', { name: 'Slack: Akışlar sayfasında aç' })).toHaveAttribute('href', '/flows?flow=slack')
    expect(screen.queryByTestId('usage-step')).toBeNull()
    fireEvent.click(within(rows[0]).getByRole('button', { name: 'Slack' }))
    expect(screen.getByTestId('usage-step')).toHaveTextContent('Taslağı yazar%36Opus 5.640 çağrı')
    fireEvent.click(within(rows[1]).getByRole('link', { name: 'Küçük sohbet' }))
    expect(onOpenChat).toHaveBeenCalledWith('sess-1')
    fireEvent.click(within(rows[0]).getByRole('link', { name: /Akışlar/ }))
    expect(window.location.pathname + window.location.search).toBe('/flows?flow=slack')
  })

  it('says when it cannot be read and tries again', async () => {
    let fail = true
    await page(() => { if (fail) throw new Error('500 hata'); return usage() })
    expect(screen.getByRole('alert')).toHaveTextContent('Kullanım okunamadı: 500 hata')
    fail = false
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Tekrar dene' })) })
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getAllByTestId('usage-source')).toHaveLength(3)
  })

  it('reads the endpoints of the server, with empty lists for null', async () => {
    const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(JSON.stringify({ limits: null, sources: null, groups: null })))
    expect((await new HttpApi().usage(30)).sources).toEqual([])
    expect((await new HttpApi().search('ödeme a&b')).groups).toEqual([])
    expect(fetch.mock.calls.map(([url]) => url)).toEqual(['/api/usage?days=30', '/api/search?q=%C3%B6deme%20a%26b'])
  })
})

describe('markParts', () => {
  const marked = (text: string, query: string) => markParts(text, query).filter(part => part.hit).map(part => part.text)
  it('marks word starts, folding case and Turkish letters', () => {
    expect(marked('Ödeme ve ÖDEMELER, ön ödeme', 'odeme')).toEqual(['Ödeme', 'ÖDEME', 'ödeme'])
    expect(marked('İnternal ağ', 'internal')).toEqual(['İnternal'])
    expect(marked('Sodemeler', 'odeme')).toEqual([])
    const parts = markParts('<b>stage tag</b>', 'stage tag')
    expect(parts.map(part => part.text).join('')).toBe('<b>stage tag</b>')
    expect(marked('<b>stage tag</b>', 'stage tag')).toEqual(['stage', 'tag'])
  })
})
