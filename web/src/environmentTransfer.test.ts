import { describe, expect, it } from 'vitest'
import { environmentLibraryJSON, importPostmanEnvironmentDocument, parseEnvironmentLibraryImport, postmanEnvironmentDocument, redactEnvironmentLibrary } from './environmentTransfer'
import type { EnvironmentLibrary } from './types'

const library: EnvironmentLibrary = {
  names: ['local', 'prod'],
  keys: ['API_URL', 'EXPEDIA_API_KEY'],
  secret_keys: ['EXPEDIA_API_KEY'],
  values: {
    API_URL: { local: 'http://127.0.0.1:8080' },
    EXPEDIA_API_KEY: { prod: 'secret-value', local: '' },
  },
}

describe('environment library transfer', () => {
  it('hides non-empty secret cells and keeps ordinary values', () => {
    const redacted = redactEnvironmentLibrary(library)
    expect(redacted.values?.EXPEDIA_API_KEY?.prod).toBe('***')
    expect(redacted.values?.EXPEDIA_API_KEY?.local).toBe('')
    expect(redacted.values?.API_URL?.local).toBe('http://127.0.0.1:8080')
    expect(environmentLibraryJSON(library, false)).toContain('"prod": "***"')
    expect(environmentLibraryJSON(library, true)).toContain('secret-value')
  })

  it('reads an export and rejects a different file kind', () => {
    const parsed = parseEnvironmentLibraryImport(JSON.parse(environmentLibraryJSON(library, false)))
    expect(parsed.secret_keys).toEqual(['EXPEDIA_API_KEY'])
    expect(parsed.values?.EXPEDIA_API_KEY?.prod).toBe('***')
    expect(() => parseEnvironmentLibraryImport({ kind: 'agentshell.http_collection', names: [], keys: [] })).toThrow(/Desteklenmeyen/)
  })
})

describe('Postman environment transfer', () => {
  const library = {
    names: ['local', 'prod'],
    keys: ['API_URL', 'APP_ACCESS_TOKEN', 'WEBHOOK_SECRET'],
    secret_keys: ['WEBHOOK_SECRET'],
    values: { API_URL: { local: 'http://127.0.0.1:8091' }, APP_ACCESS_TOKEN: { local: 'tok' }, WEBHOOK_SECRET: { local: 's3cret' } },
  }

  it('types secrets and redacts them unless revealed', () => {
    const hidden = postmanEnvironmentDocument(library, 'local', false)
    expect(hidden.name).toBe('local')
    expect(hidden.values.find(item => item.key === 'WEBHOOK_SECRET')).toEqual({ key: 'WEBHOOK_SECRET', value: '', type: 'secret', enabled: true })
    expect(postmanEnvironmentDocument(library, 'local', true).values.find(item => item.key === 'WEBHOOK_SECRET')?.value).toBe('s3cret')
  })

  it('round-trips without turning a token-named plain value into a secret', () => {
    const doc = postmanEnvironmentDocument(library, 'local', true)
    const { library: got } = importPostmanEnvironmentDocument({ names: ['local'], keys: [], secret_keys: [], values: {} }, doc)
    expect(got.secret_keys).toEqual(['WEBHOOK_SECRET'])
    expect(got.values?.WEBHOOK_SECRET?.local).toBe('s3cret')
    expect(got.values?.APP_ACCESS_TOKEN?.local).toBe('tok')
  })
})
