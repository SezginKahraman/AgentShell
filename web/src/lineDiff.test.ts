import { describe, expect, it } from 'vitest'
import { bodyLines, diffLines, sideBySideRows, sortedPrettyJSON } from './lineDiff'

const render = (left: string[], right: string[]) => diffLines(left, right).map(op => `${op.kind === 'same' ? ' ' : op.kind === 'removed' ? '-' : '+'}${op.text}`)

describe('diffLines', () => {
  it('returns only same lines for identical input and handles empty sides', () => {
    expect(render(['a', 'b'], ['a', 'b'])).toEqual([' a', ' b'])
    expect(render([], [])).toEqual([])
    expect(render([], ['x'])).toEqual(['+x'])
    expect(render(['x'], [])).toEqual(['-x'])
  })
  it('finds the shortest edit for a changed middle line', () => {
    expect(render(['{', '  "a": 1,', '  "b": 2', '}'], ['{', '  "a": 1,', '  "b": 3', '}'])).toEqual([' {', '   "a": 1,', '-  "b": 2', '+  "b": 3', ' }'])
  })
  it('keeps common lines around an insertion and a deletion', () => {
    expect(render(['a', 'b', 'c', 'd'], ['a', 'x', 'b', 'd'])).toEqual([' a', '+x', ' b', '-c', ' d'])
  })
  it('rebuilds both inputs from the ops', () => {
    const left = ['1', '2', '3', '4', '5', '6']
    const right = ['2', '3', '9', '5', '6', '7']
    const ops = diffLines(left, right)
    expect(ops.filter(op => op.kind !== 'added').map(op => op.text)).toEqual(left)
    expect(ops.filter(op => op.kind !== 'removed').map(op => op.text)).toEqual(right)
  })
  it('falls back to remove-all and add-all for huge middles instead of building the table', () => {
    const left = Array.from({ length: 2500 }, (_, index) => `l${index}`)
    const right = Array.from({ length: 2500 }, (_, index) => `r${index}`)
    const ops = diffLines(left, right)
    expect(ops).toHaveLength(5000)
    expect(ops.slice(0, 2500).every(op => op.kind === 'removed')).toBe(true)
  })
})

describe('sideBySideRows', () => {
  it('pairs replaced lines on one row and numbers each side', () => {
    const rows = sideBySideRows(['a', 'b', 'c'], ['a', 'B', 'c', 'd'])
    expect(rows.map(row => [row.kind, row.left?.no, row.left?.text, row.right?.no, row.right?.text])).toEqual([
      ['same', 1, 'a', 1, 'a'],
      ['changed', 2, 'b', 2, 'B'],
      ['same', 3, 'c', 3, 'c'],
      ['added', undefined, undefined, 4, 'd'],
    ])
  })
  it('keeps one-sided rows when a block only removes lines', () => {
    const rows = sideBySideRows(['a', 'x', 'y', 'b'], ['a', 'b'])
    expect(rows.map(row => row.kind)).toEqual(['same', 'removed', 'removed', 'same'])
    expect(rows[1].right).toBeUndefined()
  })
})

describe('sortedPrettyJSON', () => {
  it('sorts keys recursively and pretty prints with two spaces', () => {
    expect(sortedPrettyJSON('{"b":1,"a":{"z":true,"c":[{"y":1,"x":2}]}}')).toBe('{\n  "a": {\n    "c": [\n      {\n        "x": 2,\n        "y": 1\n      }\n    ],\n    "z": true\n  },\n  "b": 1\n}')
  })
  it('returns null for bodies that are not JSON', () => {
    expect(sortedPrettyJSON('<html>')).toBeNull()
    expect(sortedPrettyJSON('')).toBeNull()
  })
  it('splits text into lines and treats empty text as no lines', () => {
    expect(bodyLines('a\nb')).toEqual(['a', 'b'])
    expect(bodyLines('')).toEqual([])
  })
})
