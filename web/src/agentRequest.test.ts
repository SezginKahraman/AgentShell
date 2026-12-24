import { describe, expect, it } from 'vitest'
import { pickFolder, readAgentRequest } from './agentRequest'

describe('readAgentRequest', () => {
  it('recognises the request in the ways it is written', () => {
    for (const text of ['şunun için yeni bir agent lazım', 'Yeni ajan aç, logları incelesin', 'buna ayrı sohbet açalım', 'YENİ AGENT LAZIM', 'yeni ajan açar mısın']) expect(readAgentRequest(text), text).not.toBeNull()
  })

  it('leaves questions, named messages and other talk alone', () => {
    for (const text of ['yeni ajan açıldı mı', 'yeni agent nerede?', '@VCC yeni ajan aç', 'ajanlar ne yapıyor', 'yeni tag al']) expect(readAgentRequest(text), text).toBeNull()
  })

  it('takes the item and the subject from the message it answers', () => {
    const request = readAgentRequest('bunun için yeni agent lazım', { kind: 'agent', nickname: 'VCC', text: 'Mail şablonu eksik', work_item: 'HOT-1' }, key => key === 'HOT-1' ? 'hotel' : undefined)
    expect(request).toMatchObject({ workItem: 'HOT-1', repo: 'hotel' })
    expect(request?.prompt).toContain('VCC): "Mail şablonu eksik"')
  })
})

describe('pickFolder', () => {
  const at = (name: string) => ({ name, path: `/p/${name}` })
  const folders = { recent: [at('hotel')], projects: [at('hotel'), at('hotel-admin')], root: '/p' }

  it('prefers the repo in the text, then the repo of the item, then the parent folder', () => {
    expect(pickFolder(folders, { text: 'hotel-admin için yeni ajan', repo: 'hotel' })).toBe('/p/hotel-admin')
    expect(pickFolder(folders, { text: 'yeni ajan', repo: 'hotel' })).toBe('/p/hotel')
    expect(pickFolder(folders, { text: 'yeni ajan', repo: 'hotel-wt-1' })).toBe('/p')
  })
})
