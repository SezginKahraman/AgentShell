import { describe, expect, it } from 'vitest'
import { defaultCompareEnvironments, diffCounts, diffJSONBodies, hostOfURL, isIgnoredPath, isReadOnlyMethod, visibleDiffEntries } from './compareDiff'
import type { HTTPDiffEntry } from './types'

const entries: HTTPDiffEntry[] = [
  { path: 'request_id', kind: 'changed', left: '"a"', right: '"b"' },
  { path: 'meta.generated_at', kind: 'changed', left: '"1"', right: '"2"' },
  { path: 'hotels[0].final_rate', kind: 'changed', left: '100', right: '120' },
  { path: 'only_prod', kind: 'added', right: '1' },
  { path: 'only_local', kind: 'removed', left: 'true' },
]

describe('ignored paths', () => {
  it('matches the path itself and everything below it, but not look-alike siblings', () => {
    const ignored = new Set(['meta', 'hotels[0]'])
    expect(isIgnoredPath('meta', ignored)).toBe(true)
    expect(isIgnoredPath('meta.generated_at', ignored)).toBe(true)
    expect(isIgnoredPath('hotels[0].final_rate', ignored)).toBe(true)
    expect(isIgnoredPath('metadata', ignored)).toBe(false)
    expect(isIgnoredPath('hotels[1].final_rate', ignored)).toBe(false)
  })
  it('hides ignored entries from the list and the counters', () => {
    const ignored = new Set(['request_id', 'meta'])
    expect(visibleDiffEntries(entries, 'all', ignored).map(entry => entry.path)).toEqual(['hotels[0].final_rate', 'only_prod', 'only_local'])
    expect(diffCounts(entries, ignored)).toEqual({ all: 3, added: 1, removed: 1, changed: 1 })
    expect(diffCounts(entries, new Set())).toEqual({ all: 5, added: 1, removed: 1, changed: 3 })
  })
})

describe('kind filter', () => {
  it('keeps only the chosen kind', () => {
    expect(visibleDiffEntries(entries, 'added', new Set()).map(entry => entry.path)).toEqual(['only_prod'])
    expect(visibleDiffEntries(entries, 'changed', new Set(['request_id'])).map(entry => entry.path)).toEqual(['meta.generated_at', 'hotels[0].final_rate'])
  })
})

describe('diffJSONBodies (demo mirror of the server diff)', () => {
  it('reports changed, added and removed paths in sorted order', () => {
    expect(diffJSONBodies('{"a":1,"gone":true,"h":[{"r":100}]}', '{"a":1,"new":"x","h":[{"r":120}]}')).toEqual({
      entries: [
        { path: 'gone', kind: 'removed', left: 'true' },
        { path: 'h[0].r', kind: 'changed', left: '100', right: '120' },
        { path: 'new', kind: 'added', right: '"x"' },
      ],
    })
  })
  it('handles array length differences, root changes and identical bodies', () => {
    expect(diffJSONBodies('[1]', '[1,2]')).toEqual({ entries: [{ path: '[1]', kind: 'added', right: '2' }] })
    expect(diffJSONBodies('1', '2')).toEqual({ entries: [{ path: '$', kind: 'changed', left: '1', right: '2' }] })
    expect(diffJSONBodies('{"a":[1]}', '{"a":[1]}')).toEqual({ entries: [] })
  })
  it('names the side that is not JSON and caps the list', () => {
    expect(diffJSONBodies('<html>', '{}')).toEqual({ error: 'left body is not JSON' })
    expect(diffJSONBodies('{}', 'nope')).toEqual({ error: 'right body is not JSON' })
    const result = diffJSONBodies(JSON.stringify([0, 1, 2, 3]), JSON.stringify([9, 9, 9, 9]), 2)
    expect(result).toMatchObject({ truncated: true })
    expect('entries' in result && result.entries).toHaveLength(2)
  })
})

describe('compare defaults', () => {
  it('prefers local and prod and falls back to the first names', () => {
    expect(defaultCompareEnvironments(['stage', 'prod', 'local'])).toEqual(['local', 'prod'])
    expect(defaultCompareEnvironments(['test', 'stage', 'qa'])).toEqual(['test', 'stage'])
    expect(defaultCompareEnvironments(['local'])).toEqual(['local', ''])
    expect(defaultCompareEnvironments(['dev', 'prod'])).toEqual(['dev', 'prod'])
  })
  it('treats only GET, HEAD and OPTIONS as read-only', () => {
    for (const method of ['GET', 'head', 'OPTIONS', undefined]) expect(isReadOnlyMethod(method)).toBe(true)
    for (const method of ['POST', 'PUT', 'PATCH', 'DELETE']) expect(isReadOnlyMethod(method)).toBe(false)
  })
  it('extracts the host and tolerates unresolved URLs', () => {
    expect(hostOfURL('https://api.example.com:8443/x')).toBe('api.example.com:8443')
    expect(hostOfURL('{{API_URL}}/x')).toBe('')
  })
})
