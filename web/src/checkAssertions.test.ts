import { describe, expect, it } from 'vitest'
import { assertionLine, buildAssertions, defaultExpectedStatus, describeAssertion, evaluateAssertions, parseAssertionPath, suggestAssertionPaths } from './checkAssertions'

const body = JSON.stringify({
  state: 'ok',
  hotels: [{ id: 7, final_rate: 1250.5, name: 'Grand Hotel', tags: [], extra: {}, note: '' }, { id: 8, final_rate: null }],
  data: { slug: 'grand-hotel', active: true },
})

describe('parseAssertionPath', () => {
  it('accepts dot and bracket paths', () => {
    for (const path of ['a', 'a.b', 'a[0]', 'a[0].b', '[0]', '[0].a', 'a[1][2]', 'hotels[0].final_rate']) expect(parseAssertionPath(path), path).not.toBeNull()
  })
  it('rejects malformed paths and wildcards', () => {
    for (const path of ['', '.', '.a', 'a.', 'a..b', 'a[', 'a]', 'a[]', 'a[-1]', 'a[01]', 'a[x]', 'a[0]b', 'a[*]']) expect(parseAssertionPath(path), path).toBeNull()
  })
})

describe('evaluateAssertions', () => {
  const run = (path: string, op: 'exists' | 'not_empty' | 'equals' | 'contains', value?: string) => evaluateAssertions(body, [{ path, op, value }])[0]
  it('exists counts null as present and a missing key as absent', () => {
    expect(run('hotels[1].final_rate', 'exists').passed).toBe(true)
    expect(run('missing', 'exists')).toMatchObject({ passed: false, detail: 'path not found' })
    expect(run('hotels[5]', 'exists').passed).toBe(false)
  })
  it('not_empty rejects null, empty string, array and object', () => {
    expect(run('hotels[0].final_rate', 'not_empty').passed).toBe(true)
    expect(run('hotels', 'not_empty').passed).toBe(true)
    expect(run('hotels[1].final_rate', 'not_empty')).toMatchObject({ passed: false, detail: 'got null' })
    expect(run('hotels[0].note', 'not_empty').detail).toBe('got ""')
    expect(run('hotels[0].tags', 'not_empty').detail).toBe('got []')
    expect(run('hotels[0].extra', 'not_empty').detail).toBe('got {}')
  })
  it('equals compares strings raw and other values by canonical text', () => {
    expect(run('state', 'equals', 'ok').passed).toBe(true)
    expect(run('state', 'equals', 'bad')).toMatchObject({ passed: false, detail: 'got "ok"' })
    expect(run('hotels[0].id', 'equals', '7').passed).toBe(true)
    expect(run('data.active', 'equals', 'true').passed).toBe(true)
  })
  it('contains checks the value text', () => {
    expect(run('hotels[0].name', 'contains', 'Grand').passed).toBe(true)
    expect(run('hotels[0].name', 'contains', 'Palace').passed).toBe(false)
  })
  it('fails every assertion when the body is not JSON', () => {
    const results = evaluateAssertions('<html>', [{ path: 'a', op: 'exists' }, { path: 'b', op: 'not_empty' }])
    expect(results.map(item => item.detail)).toEqual(['response body is not JSON', 'response body is not JSON'])
  })
  it('formats result lines like the server log', () => {
    expect(assertionLine(run('hotels[0].final_rate', 'not_empty'))).toBe('✓ hotels[0].final_rate not_empty')
    expect(assertionLine(run('hotels[1].final_rate', 'not_empty'))).toBe('✗ hotels[1].final_rate not_empty: got null')
    expect(assertionLine(run('state', 'equals', 'bad'))).toBe('✗ state equals bad: got "ok"')
  })
})

describe('suggestAssertionPaths', () => {
  it('lists up to eight top-level keys of an object', () => {
    const wide = JSON.stringify(Object.fromEntries(Array.from({ length: 12 }, (_, index) => [`k${index}`, index])))
    expect(suggestAssertionPaths(wide)).toEqual(['k0', 'k1', 'k2', 'k3', 'k4', 'k5', 'k6', 'k7'])
    expect(suggestAssertionPaths(body)).toEqual(['state', 'hotels', 'data'])
  })
  it('uses the first element keys for a top-level array', () => {
    expect(suggestAssertionPaths('[{"id":1,"name":"x"},{"id":2}]')).toEqual(['[0].id', '[0].name'])
    expect(suggestAssertionPaths('[1,2]')).toEqual(['[0]'])
    expect(suggestAssertionPaths('[]')).toEqual([])
  })
  it('skips keys that cannot be addressed and handles missing or non-JSON bodies', () => {
    expect(suggestAssertionPaths('{"a.b":1,"ok":2}')).toEqual(['ok'])
    expect(suggestAssertionPaths(undefined)).toEqual([])
    expect(suggestAssertionPaths('plain text')).toEqual([])
    expect(suggestAssertionPaths('42')).toEqual([])
  })
})

describe('defaultExpectedStatus', () => {
  it('keeps 2xx, 3xx and 4xx and falls back to 200 otherwise', () => {
    expect(defaultExpectedStatus(201)).toBe(201)
    expect(defaultExpectedStatus(302)).toBe(302)
    expect(defaultExpectedStatus(404)).toBe(404)
    expect(defaultExpectedStatus(500)).toBe(200)
    expect(defaultExpectedStatus(0)).toBe(200)
    expect(defaultExpectedStatus(undefined)).toBe(200)
  })
})

describe('buildAssertions', () => {
  it('drops blank rows, trims paths and omits values for exists and not_empty', () => {
    expect(buildAssertions([{ path: ' ', op: 'exists' }, { path: ' status ', op: 'not_empty', value: 'leftover' }, { path: 'state', op: 'equals', value: 'ok' }])).toEqual([{ path: 'status', op: 'not_empty' }, { path: 'state', op: 'equals', value: 'ok' }])
  })
  it('rejects invalid paths, empty contains and too many rows', () => {
    expect(() => buildAssertions([{ path: 'a[', op: 'exists' }])).toThrow(/not valid/)
    expect(() => buildAssertions([{ path: 'a', op: 'contains', value: '' }])).toThrow(/needs a value/)
    expect(() => buildAssertions(Array.from({ length: 21 }, () => ({ path: 'a', op: 'exists' as const })))).toThrow(/At most 20/)
  })
})

describe('describeAssertion', () => {
  it('reads like a sentence', () => {
    expect(describeAssertion({ path: 'hotels[0].final_rate', op: 'not_empty' })).toBe('hotels[0].final_rate is not empty')
    expect(describeAssertion({ path: 'state', op: 'equals', value: 'ok' })).toBe('state equals ok')
  })
})
