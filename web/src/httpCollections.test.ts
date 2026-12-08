import { describe, expect, it } from 'vitest'
import { formatHTTPBody } from './httpCollections'

describe('formatHTTPBody', () => {
  it('pretty-prints JSON', () => {
    expect(formatHTTPBody('{"status":"ok"}')).toBe('{\n  "status": "ok"\n}')
  })

  it('leaves non-JSON bodies unchanged', () => {
    expect(formatHTTPBody('not json')).toBe('not json')
  })
})

describe('HTTP selection persistence', () => {
  it('round-trips the selected collection and request', async () => {
    const { readHTTPSelection, writeHTTPSelection } = await import('./httpCollections')
    localStorage.clear()
    expect(readHTTPSelection()).toEqual({ collection: '', request: '' })
    writeHTTPSelection({ collection: 'col-2', request: 'req-5' })
    expect(readHTTPSelection()).toEqual({ collection: 'col-2', request: 'req-5' })
  })

  it('ignores a corrupt stored value', async () => {
    const { readHTTPSelection } = await import('./httpCollections')
    localStorage.setItem('agentshell.http.selection', '{bad json')
    expect(readHTTPSelection()).toEqual({ collection: '', request: '' })
  })
})
