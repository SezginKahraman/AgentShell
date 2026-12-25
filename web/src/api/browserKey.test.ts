// @ts-expect-error testler Node'da koşar; panelin derlemesinde Node türleri yoktur
import { webcrypto } from 'node:crypto'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { signRequest } from './browserKey'

// Deponun deneme hâli: strict anahtar nesnesini, WebKit'in anahtarını alamadığı zamanki gibi reddeder.
function store(strict: boolean) {
  const values = new Map<string, unknown>()
  const answer = (result: unknown) => { const req = { result, onsuccess: () => {}, onupgradeneeded: () => {} }; queueMicrotask(() => req.onsuccess()); return req }
  const put = vi.fn((value: { privateKey?: unknown }, name: string) => { if (strict && value.privateKey) throw new DOMException('The object can not be cloned.', 'DataCloneError'); values.set(name, value); return answer(name) })
  vi.stubGlobal('indexedDB', { open: () => answer({ close: () => {}, transaction: () => ({ objectStore: () => ({ get: (name: string) => answer(values.get(name)), put }) }) }) })
  return { put, saved: () => values.get('permission') as Record<string, unknown> }
}
const bytes = (text: string) => Uint8Array.from(atob(text), char => char.charCodeAt(0))
const verified = async ({ key, signature }: { key: string; signature: string }) => webcrypto.subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, await webcrypto.subtle.importKey('spki', bytes(key), { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']), bytes(signature), new TextEncoder().encode('/p\n{}'))
const app = (name: string) => vi.stubGlobal('navigator', { userAgent: name })

beforeEach(() => vi.stubGlobal('crypto', webcrypto))
afterEach(() => vi.unstubAllGlobals())

it.each([
  ['a browser that holds keys', 'Chrome', false, 1, 'privateKey'],
  ['a browser that cannot save a key', 'Deneme', true, 2, 'jwk'],
  ['the Mac app, which is never asked to hold one', 'AppleWebKit AgentShellMac', false, 1, 'jwk'],
])('signs with one lasting key in %s', async (_, agent, strict, puts, kind) => {
  app(agent)
  const { put, saved } = store(strict)
  const first = await signRequest('/p', '{}'), second = await signRequest('/p', '{}')
  expect(await verified(first)).toBe(true)
  expect(await verified(second)).toBe(true)
  expect(second.key).toBe(first.key)
  expect(put).toHaveBeenCalledTimes(puts)
  expect(Object.keys(saved())).toContain(kind)
})

it('says why when the store fails for another reason', async () => {
  app('Chrome')
  store(false).put.mockImplementation(() => { throw new DOMException('disk dolu', 'QuotaExceededError') })
  await expect(signRequest('/p', '{}')).rejects.toThrow('disk dolu')
})
