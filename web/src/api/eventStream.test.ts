import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { subscribeEvents, whileVisible } from './eventStream'

class FakeSource {
  static open: FakeSource[] = []
  listeners: Record<string, ((event: MessageEvent<string>) => void)[]> = {}
  onopen?: () => void
  constructor(public url: string) { FakeSource.open.push(this) }
  addEventListener(type: string, handler: (event: MessageEvent<string>) => void) { (this.listeners[type] ??= []).push(handler) }
  fire(type: string, data = '{}') { this.listeners[type]?.forEach(handler => handler({ data } as MessageEvent<string>)) }
  close() { FakeSource.open = FakeSource.open.filter(item => item !== this) }
}

// Aynı süreçte birkaç sekme: kanal kendine göndermez, kilit sırayla verilir.
class FakeChannel {
  static all: FakeChannel[] = []
  onmessage?: (event: { data: unknown }) => void
  constructor(public name: string) { FakeChannel.all.push(this) }
  postMessage(data: unknown) { FakeChannel.all.filter(item => item !== this && item.name === this.name).forEach(item => item.onmessage?.({ data })) }
  close() { FakeChannel.all = FakeChannel.all.filter(item => item !== this) }
}

function fakeLocks() {
  const queues: Record<string, Promise<void>> = {}
  return {
    request(name: string, { signal }: { signal: AbortSignal }, run: () => Promise<void>) {
      const turn = (queues[name] ?? Promise.resolve()).then(() => { if (signal.aborted) throw new Error('aborted'); return run() })
      queues[name] = turn.catch(() => undefined)
      return turn
    },
  }
}

const settle = async () => { for (let i = 0; i < 10; i++) await Promise.resolve() }

beforeEach(() => {
  FakeSource.open = []; FakeChannel.all = []
  vi.stubGlobal('EventSource', FakeSource)
  vi.stubGlobal('BroadcastChannel', FakeChannel)
  Object.defineProperty(navigator, 'locks', { value: fakeLocks(), configurable: true })
})
afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); Object.defineProperty(navigator, 'locks', { value: undefined, configurable: true }) })

it('opens one connection for all tabs and passes the events on', async () => {
  const tabs = Array.from({ length: 8 }, () => vi.fn())
  tabs.forEach(tab => subscribeEvents(tab))
  await settle()
  expect(FakeSource.open).toHaveLength(1)
  FakeSource.open[0].fire('lounge')
  tabs.forEach(tab => { expect(tab).toHaveBeenCalledTimes(1); expect(tab).toHaveBeenCalledWith('lounge') })
})

it('hands the connection over when its tab closes, and every tab reloads', async () => {
  vi.useFakeTimers()
  const [first, second, third] = [vi.fn(), vi.fn(), vi.fn()]
  const leave = subscribeEvents(first)
  subscribeEvents(second); subscribeEvents(third)
  await settle()
  vi.advanceTimersByTime(5000)
  leave()
  await settle()
  expect(FakeSource.open).toHaveLength(1)
  FakeSource.open[0].onopen?.()
  expect(second).toHaveBeenCalledWith('reconnect')
  expect(third).toHaveBeenCalledWith('reconnect')
  FakeSource.open[0].fire('run')
  expect(first).not.toHaveBeenCalled()
})

it('a waiting tab that closes never connects', async () => {
  const leave = subscribeEvents(vi.fn())
  subscribeEvents(vi.fn())()
  leave()
  await settle()
  expect(FakeSource.open).toHaveLength(0)
})

it('only the tab that holds the connection shows a notice', async () => {
  const notices = [vi.fn(), vi.fn()]
  notices.forEach(notice => subscribeEvents(vi.fn(), notice))
  await settle()
  FakeSource.open[0].fire('notice', '{"title":"a","text":"b","url":"/"}')
  expect(notices[0]).toHaveBeenCalledWith({ title: 'a', text: 'b', url: '/' })
  expect(notices[1]).not.toHaveBeenCalled()
})

it('connects by itself in a browser without locks', () => {
  Object.defineProperty(navigator, 'locks', { value: undefined, configurable: true })
  const tab = vi.fn()
  const leave = subscribeEvents(tab)
  FakeSource.open[0].onopen?.()
  expect(tab).not.toHaveBeenCalled()
  FakeSource.open[0].onopen?.()
  expect(tab).toHaveBeenCalledWith('reconnect')
  leave()
  expect(FakeSource.open).toHaveLength(0)
})

it('keeps the events of a hidden tab and reports each kind once when it is shown', async () => {
  const tab = vi.fn()
  const leave = subscribeEvents(tab)
  await settle()
  const hide = (hidden: boolean) => { Object.defineProperty(document, 'hidden', { value: hidden, configurable: true }); document.dispatchEvent(new Event('visibilitychange')) }
  hide(true)
  for (const type of ['run', 'run', 'lounge', 'run']) FakeSource.open[0].fire(type)
  expect(tab).not.toHaveBeenCalled()
  hide(false)
  expect(tab.mock.calls).toEqual([['run'], ['lounge']])
  hide(true); hide(false)
  expect(tab).toHaveBeenCalledTimes(2)
  leave()
})

it('lets go of the connection while the page stays hidden', () => {
  vi.useFakeTimers()
  const hide = (hidden: boolean) => { Object.defineProperty(document, 'hidden', { value: hidden, configurable: true }); document.dispatchEvent(new Event('visibilitychange')) }
  const close = vi.fn(), connect = vi.fn(() => close), back = vi.fn()
  const stop = whileVisible(connect, back)
  hide(true); vi.advanceTimersByTime(3000); hide(false); vi.advanceTimersByTime(20000)
  expect(close).not.toHaveBeenCalled()
  hide(true); vi.advanceTimersByTime(20000)
  expect(close).toHaveBeenCalledTimes(1)
  hide(false)
  expect(connect).toHaveBeenCalledTimes(2)
  expect(back).toHaveBeenCalledTimes(1)
  stop()
  expect(close).toHaveBeenCalledTimes(2)
  // Arka planda açılan sekme.
  hide(true); close.mockClear()
  const late = whileVisible(connect, back)
  vi.advanceTimersByTime(20000)
  expect(close).toHaveBeenCalledTimes(1)
  late(); hide(false)
})
