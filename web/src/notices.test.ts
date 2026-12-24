import { afterEach, describe, expect, it, vi } from 'vitest'
import { askNoticePermission, loungeTarget, noticePermission, showNotice } from './notices'

afterEach(() => vi.unstubAllGlobals())

describe('notices', () => {
  it('reads the card or message from the address', () => {
    expect(loungeTarget('?reply=34')).toEqual({ kind: 'reply', id: 34 })
    expect(loungeTarget('?message=366')).toEqual({ kind: 'message', id: 366 })
    expect(['', '?reply=x', '?reply=-1', '?reply=1.5'].map(loungeTarget)).toEqual([null, null, null, null])
  })
  it('opens the address on click and shows the whole text', () => {
    const made: { title: string; options: NotificationOptions; onclick?: () => void; close: () => void }[] = []
    vi.stubGlobal('Notification', class { onclick?: () => void; close = vi.fn(); constructor(public title: string, public options: NotificationOptions) { made.push(this) } })
    vi.spyOn(window, 'focus').mockImplementation(() => undefined)
    const open = vi.fn()
    showNotice({ title: 'Onay bekleyen cevap', text: 'taslağın tamamı', url: '/lounge?reply=3' }, open)
    expect(made[0].options).toMatchObject({ body: 'taslağın tamamı', tag: '/lounge?reply=3' })
    made[0].onclick!()
    expect(window.focus).toHaveBeenCalled()
    expect(open).toHaveBeenCalledWith('/lounge?reply=3')
  })
  it('leaves notifications to the Mac app inside its window', () => {
    vi.stubGlobal('Notification', { permission: 'default' })
    expect(noticePermission()).toBe('default')
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 AppleWebKit/605 AgentShellMac' })
    expect(noticePermission()).toBe('unsupported')
  })
  it('asks only when nobody decided yet, and works without browser notifications', async () => {
    vi.stubGlobal('Notification', undefined)
    expect(noticePermission()).toBe('unsupported')
    expect(await askNoticePermission()).toBe('unsupported')
    const requestPermission = vi.fn()
    vi.stubGlobal('Notification', { permission: 'denied', requestPermission })
    expect(await askNoticePermission()).toBe('denied')
    expect(requestPermission).not.toHaveBeenCalled()
  })
})
