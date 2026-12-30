import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { buildItemNetwork, codeLine, ItemNetworkPanel, journeyLanes, NetworkSection, reminderDraft } from './workNetwork'
import { WorkItemPage } from './workitems'
import type { WorkAgent, WorkItemConversation, WorkItemDetail, WorkItemPatch, WorkRef } from './types'

afterEach(cleanup)

const now = new Date(2026, 11, 9, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()

const agent = (id: string, patch: Partial<WorkAgent> = {}): WorkAgent => ({
  id, short_id: id.slice(0, 8), client: 'claude-code', title: `Sohbet ${id}`, worktree: false, state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(300),
  last_event_at: minutesAgo(2), effective_state: 'working', color: 0, tracked: true, ...patch,
})
const conversation = (a: WorkAgent): WorkItemConversation => ({ agent: a, links: [{ id: 1, session_id: a.id, key: 'HOT-5', source: 'branch', from: a.started_at }] })
const ref = (patch: Partial<WorkRef>): WorkRef => ({ ref_id: patch.label ?? patch.url ?? 'x', key: 'HOT-5', url: 'https://x', kind: 'other', relation: 'related', added_at: minutesAgo(100), ...patch })
const item = { key: 'HOT-5', title: 'WhatsApp bildirimleri', status: 'In Development', parent_key: undefined as string | undefined }

const network = (patch: Partial<Parameters<typeof buildItemNetwork>[0]> = {}) => buildItemNetwork({ item, refs: [], conversations: [], children: [], siblings: [], now, ...patch })
const byId = (model: ReturnType<typeof network>) => Object.fromEntries(model.nodes.map(node => [node.id, node]))

describe('buildItemNetwork', () => {
  it('puts conversations and sources left, the item in the middle and blockers, related and family right', () => {
    const model = network({
      conversations: [conversation(agent('chat-a'))],
      refs: [
        ref({ label: 'sms.tr.yaml', url: '/Users/x/sms.tr.yaml', kind: 'doc', relation: 'source', note: 'Bugünkü metinler' }),
        ref({ label: 'WhatsApp şablonları', url: '', kind: 'external', relation: 'blocked_by', owner: 'Meta onay ekibi', since: '2026-12-02', note: "Slack'ten soruldu" }),
        ref({ label: 'AIHOT-912', url: 'https://jira/AIHOT-912', kind: 'analysis', relation: 'related', status: 'in_review', note: 'AIDLC analiz kartı onayda' }),
        ref({ label: 'HOT-9', url: 'https://jira/HOT-9', kind: 'jira', relation: 'blocks', note: 'Bu iş bitmeden başlayamaz' }),
      ],
      children: ['HOT-6'], siblings: ['HOT-7'], item: { ...item, parent_key: 'HOT-1' }, titleOf: key => (key === 'HOT-7' ? 'Wingie WhatsApp' : undefined),
    })
    const nodes = byId(model)
    expect(nodes.item.layer).toBe(1)
    expect(nodes['chat:chat-a'].layer).toBe(0)
    expect(nodes['ref:sms.tr.yaml'].layer).toBe(0)
    for (const id of ['ref:WhatsApp şablonları', 'ref:AIHOT-912', 'ref:HOT-9', 'parent', 'child:HOT-6', 'sibling:HOT-7']) expect(nodes[id]?.layer, id).toBe(2)
    expect(nodes['sibling:HOT-7'].subtitle).toBe('Wingie WhatsApp')
    expect(model.hasRelations).toBe(true)
    const edge = (from: string, to: string) => model.edges.find(candidate => candidate.from === from && candidate.to === to)
    // Bloklayan: kırmızı düz ok; ilişkili: gri kesikli, etiket kısa ilişki sözcüğü (uzun not düğüm açıklamasında); kaynak ve chat: oksuz.
    expect(edge('item', 'ref:WhatsApp şablonları')).toMatchObject({ tone: 'danger', line: 'solid', label: 'bloklayan' })
    expect(edge('item', 'ref:AIHOT-912')).toMatchObject({ tone: 'neutral', line: 'dashed', label: 'ilişkili' })
    expect(nodes['ref:AIHOT-912'].description).toBe('AIDLC analiz kartı onayda')
    expect(edge('item', 'ref:HOT-9')).toMatchObject({ tone: 'danger', line: 'dashed', label: 'blokluyor' })
    expect(edge('ref:sms.tr.yaml', 'item')).toMatchObject({ arrow: false, label: 'kaynak' })
    expect(edge('chat:chat-a', 'item')).toMatchObject({ arrow: false, label: 'chat' })
    expect(edge('item', 'parent')?.label).toBe('üst madde')
    expect(edge('item', 'child:HOT-6')?.label).toBe('alt madde')
    expect(edge('item', 'sibling:HOT-7')?.label).toBe('kardeş')
    expect(nodes['ref:WhatsApp şablonları'].subtitle).toBe("Meta onay ekibi · 2026-12-02'den beri")
  })

  it('shows every conversation, working first', () => {
    const model = network({ conversations: [
      conversation(agent('old', { effective_state: 'your_turn', last_event_at: minutesAgo(500) })), conversation(agent('mid', { effective_state: 'your_turn', last_event_at: minutesAgo(50) })),
      conversation(agent('live', { last_event_at: minutesAgo(9) })), conversation(agent('new', { effective_state: 'your_turn', last_event_at: minutesAgo(3) })), conversation(agent('older', { effective_state: 'ended', last_event_at: minutesAgo(900) })),
    ] })
    const chats = model.nodes.filter(node => node.id.startsWith('chat:'))
    expect(chats.map(node => node.id)).toEqual(['chat:live', 'chat:new', 'chat:mid', 'chat:old', 'chat:older'])
    expect(chats[0].tone).toBe('running')
    expect(model.nodes.some(node => node.id.endsWith(':more'))).toBe(false)
  })

  it('has no relations (and invents none) without refs, family or conversations', () => {
    const model = network()
    expect(model.hasRelations).toBe(false)
    expect(model.nodes).toHaveLength(1)
    expect(model.nodes[0].id).toBe('item')
    expect(model.edges).toEqual([])
  })

  it('shows every related link (up to the cluster threshold) and family member, with no +N collapse', () => {
    const refs = Array.from({ length: 3 }, (_, i) => ref({ label: `R${i}`, url: `https://r/${i}` }))
    const model = network({ refs, children: ['A-1', 'A-2', 'A-3', 'A-4', 'A-5'], siblings: ['B-1', 'B-2', 'B-3', 'B-4'] })
    expect(model.nodes.filter(node => node.id.startsWith('ref:R'))).toHaveLength(3)
    expect(model.nodes.filter(node => node.id.startsWith('child:'))).toHaveLength(5)
    expect(model.nodes.filter(node => node.id.startsWith('sibling:'))).toHaveLength(4)
    expect(model.nodes.some(node => node.id.endsWith(':more') || node.title.startsWith('+'))).toBe(false)
  })

  it('treats refs without a relation as related with the short relation word on the edge', () => {
    const model = network({ refs: [{ key: 'HOT-5', url: 'https://old', label: 'eski', kind: 'mr', added_at: minutesAgo(1) }] })
    expect(model.edges.find(edge => edge.to === 'ref:https://old')).toMatchObject({ line: 'dashed', label: 'ilişkili' })
  })

  it('shows the latest code line from the journey: prod, then stage, then MR, else "kod yok"', () => {
    expect(codeLine()).toBe('kod yok')
    const mr = { at: minutesAgo(5), summary: 'MR açtı: hotel !7840', ok: true }
    expect(codeLine({ mr })).toBe('MR açtı: hotel !7840')
    expect(codeLine({ mr, deploy_stage: { at: minutesAgo(4), summary: 's', ok: true, version: 'v1-stage' } })).toBe('stage: v1-stage')
    expect(codeLine({ mr, deploy_stage: { at: minutesAgo(4), summary: 's', ok: true }, deploy_prod: { at: minutesAgo(3), summary: 'p', ok: true, version: 'v1' } })).toBe('prod: v1')
  })
})

describe('NetworkSection', () => {
  it('draws the graph with the legend, or a one-line empty state with a hint', () => {
    const full = network({ refs: [ref({ label: 'B', url: 'https://b', relation: 'blocked_by', kind: 'jira' })] })
    const { unmount } = render(<NetworkSection network={full} />)
    expect(screen.getByTestId('work-network-graph')).toBeInTheDocument()
    expect(screen.getByTestId('work-network-legend')).toHaveTextContent('Bloklayan')
    expect(screen.getByTestId('work-network-legend')).toHaveTextContent('İlişkili')
    expect(screen.getByTestId('work-network-legend')).toHaveTextContent('Kaynak · sohbet')
    expect(screen.getByTestId('work-network-graph-edges')).toHaveTextContent('HOT-5, B tarafından bloklanıyor')
    unmount()
    render(<NetworkSection network={network()} />)
    expect(screen.queryByTestId('work-network-graph')).not.toBeInTheDocument()
    expect(screen.getByTestId('work-network-empty')).toHaveTextContent('Henüz bağlantı yok')
    expect(screen.getByTestId('work-network-hint')).toHaveTextContent('relation=blocked_by')
  })
})

describe('ItemNetworkPanel', () => {
  it('starts closed, opens and closes the diagram, and has nothing to open without a link', () => {
    const { unmount } = render(<ItemNetworkPanel network={network({ refs: [ref({ label: 'B', url: 'https://b', relation: 'blocked_by', kind: 'jira' })] })} />)
    expect(screen.queryByTestId('work-network-graph')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Şemayı göster' }))
    expect(screen.getByTestId('work-network-graph')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Gizle' }))
    expect(screen.queryByTestId('work-network-graph')).not.toBeInTheDocument()
    unmount()
    render(<ItemNetworkPanel network={network()} />)
    expect(screen.getByTestId('work-network-empty')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Gizle' })).toBeNull()
  })
})

describe('journeyLanes', () => {
  const base = { item: { status: 'In Development', blocked: false, blocked_reason: undefined as string | undefined }, refs: [] as WorkRef[], blockedBy: '', now }

  it('says "bilinmiyor" or "görülmedi" for what is unknown and never invents a state', () => {
    const lanes = journeyLanes({ ...base, item: { ...base.item, status: '' } })
    const lane = Object.fromEntries(lanes.map(entry => [entry.id, entry]))
    expect(lane.analysis).toMatchObject({ mark: '–', title: 'bilinmiyor' })
    expect(lane.jira).toMatchObject({ mark: '–', title: 'bilinmiyor' })
    expect(lane.blocker).toMatchObject({ mark: '–', title: 'Blokaj yok' })
    expect(lane.code.title).toBe('MR görülmedi')
    expect(lane.stage.title).toBe('Deploy görülmedi')
    expect(lane.prod.title).toBe('Deploy görülmedi')
  })

  it('fills lanes from the analysis ref, the Jira status, the blocker and the journey events', () => {
    const lanes = journeyLanes({
      item: { status: 'In Development', blocked: true, blocked_reason: undefined }, blockedBy: 'DEV-1', now,
      refs: [ref({ label: 'AIHOT-912', kind: 'analysis', status: 'in_review', title: 'AIDLC analiz kartı' }), ref({ label: 'WhatsApp şablonları', url: '', kind: 'external', relation: 'blocked_by', owner: 'Meta ekibi', since: '2026-12-02', note: 'Slack' })],
      journey: { mr: { at: minutesAgo(60), summary: 'MR açtı: hotel !7840', ok: true }, deploy_stage: { at: minutesAgo(20), summary: 'Stage deploy düştü', ok: false, version: 'v16.3.42-stage' } },
    })
    const lane = Object.fromEntries(lanes.map(entry => [entry.id, entry]))
    expect(lane.analysis).toMatchObject({ mark: '…', title: 'AIHOT-912 · in_review', meta: 'AIDLC analiz kartı' })
    expect(lane.jira).toMatchObject({ mark: '✓', title: 'In Development' })
    expect(lane.blocker).toMatchObject({ mark: '!', title: 'WhatsApp şablonları' })
    expect(lane.blocker.meta).toContain('Meta ekibi')
    expect(lane.blocker.meta).toContain("2026-12-02'den beri")
    expect(lane.code).toMatchObject({ mark: '✓', title: 'MR açtı: hotel !7840' })
    expect(lane.stage).toMatchObject({ mark: '!', title: 'Stage deploy düştü · v16.3.42-stage' })
    expect(lane.prod.mark).toBe('–')
  })
})

describe('reminderDraft', () => {
  it('writes a short Turkish draft with who, what waits, since when and what is needed', () => {
    const text = reminderDraft({ key: 'HOT-5', title: 'WhatsApp bildirimleri', waitingFor: 'WhatsApp şablonları', owner: 'Meta onay ekibi', since: '2026-12-02', note: "Slack'ten soruldu.", reason: 'Şablon adları gerekli' })
    expect(text).toBe("Merhaba Meta onay ekibi, HOT-5 (WhatsApp bildirimleri) işi WhatsApp şablonları bekliyor, 2 Aralık tarihinden beri. Slack'ten soruldu. Gereken: Şablon adları gerekli. Durumu ve tahmini tarihi paylaşabilir misiniz? Teşekkürler.")
    expect(reminderDraft({ key: 'HOT-5', title: '', waitingFor: 'DevOps' })).toBe('Merhaba, HOT-5 işi DevOps bekliyor. Durumu ve tahmini tarihi paylaşabilir misiniz? Teşekkürler.')
  })
})

describe('item page: network, journey and the blocked banner', () => {
  const detail = (patch: Partial<WorkItemDetail> = {}): WorkItemDetail => ({
    item: { key: 'HOT-5', title: 'WhatsApp bildirimleri', status: 'In Development', blocked: true, blocked_reason: 'Şablon adları gelmeden kod yazılamaz', hidden: false, in_notes: true, source: 'note', updated_at: minutesAgo(1), phase: 'development', phase_label: 'Geliştirme', parent_key: 'HOT-1' },
    children: [], conversations: [conversation(agent('chat-a', { title: 'WhatsApp şablonları' }))], phase_durations: [],
    record: { status_note: '', next_step: '', blocked_by: 'WhatsApp şablonları', open_points: '', details: '' },
    refs: [
      ref({ label: 'WhatsApp şablonları', url: '', kind: 'external', relation: 'blocked_by', owner: 'Meta onay ekibi', since: '2026-12-02', note: "Slack'ten soruldu 02.12" }),
      ref({ label: 'AIHOT-912', url: 'https://jira/AIHOT-912', kind: 'analysis', status: 'in_review' }),
    ], updates: [], journey: { mr: { at: minutesAgo(90), summary: 'MR açtı: hotel !7840', ok: true } }, ...patch,
  })
  const apiFor = (value: WorkItemDetail, parentChildren = ['HOT-5', 'HOT-7']) => ({
    getWorkItem: vi.fn(async (key: string) => (key === 'HOT-1' ? { ...value, children: parentChildren } : value)),
    workItemTimeline: vi.fn(async () => ({ entries: [], next_cursor: '' })),
    updateWorkItem: vi.fn(async (_key: string, _patch: WorkItemPatch) => value),
  })

  it('draws the network with the blocker, the analysis card, the chat and the family, and the Yolculuk panel', async () => {
    const api = apiFor(detail())
    render(<WorkItemPage api={api} itemKey="HOT-5" onOpenChat={() => undefined} titleOf={key => (key === 'HOT-7' ? 'Wingie WhatsApp' : undefined)} now={now} />)
    fireEvent.click(await screen.findByTestId('work-network-show'))
    expect(screen.getByTestId('network-node-item')).toHaveTextContent('Jira: In Development')
    expect(screen.getByTestId('network-node-item')).toHaveTextContent('MR açtı: hotel !7840')
    expect(screen.getByTestId('network-node-chat:chat-a')).toHaveTextContent('WhatsApp şablonları')
    expect(screen.getByTestId('network-node-ref:WhatsApp şablonları')).toHaveTextContent('Meta onay ekibi')
    expect(screen.getByTestId('network-node-ref:AIHOT-912')).toHaveTextContent('in_review')
    expect(screen.getByTestId('network-node-parent')).toHaveTextContent('HOT-1')
    await waitFor(() => expect(screen.getByTestId('network-node-sibling:HOT-7')).toHaveTextContent('Wingie WhatsApp'))
    expect(screen.queryByTestId('network-node-sibling:HOT-5')).not.toBeInTheDocument()
    const journey = screen.getByTestId('work-journey')
    expect(within(journey).getByTestId('journey-analysis')).toHaveTextContent('AIHOT-912 · in_review')
    expect(within(journey).getByTestId('journey-code')).toHaveTextContent('MR açtı: hotel !7840')
    expect(within(journey).getByTestId('journey-stage')).toHaveTextContent('Deploy görülmedi')
    expect(within(journey).getByTestId('work-journey-summary')).toHaveTextContent('MR var · deploy görülmedi')
  })

  it('shows owner and since in the blocked banner and copies a reminder draft without calling any API', async () => {
    const writeText = vi.fn(async () => undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const api = apiFor(detail())
    render(<WorkItemPage api={api} itemKey="HOT-5" now={now} />)
    const banner = await screen.findByTestId('record-blocked')
    expect(within(banner).getByTestId('record-blocked-waiting')).toHaveTextContent("Bekleniyor: WhatsApp şablonları · Meta onay ekibi · 2026-12-02'den beri · Slack'ten soruldu 02.12")
    const calls = api.updateWorkItem.mock.calls.length
    fireEvent.click(within(banner).getByTestId('record-blocked-remind'))
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1))
    const draft = (writeText.mock.calls as unknown as string[][])[0][0]
    expect(draft).toContain('Merhaba Meta onay ekibi')
    expect(draft).toContain('HOT-5 (WhatsApp bildirimleri)')
    expect(draft).toContain('2 Aralık tarihinden beri')
    expect(draft).toContain('Şablon adları gelmeden kod yazılamaz')
    expect(await within(banner).findByTestId('record-blocked-toast')).toHaveTextContent('panoya kopyalandı')
    expect(api.updateWorkItem.mock.calls.length).toBe(calls)
  })

  it('shows the empty network state for an item without relations and no banner when it is not blocked', async () => {
    const free = detail({ item: { ...detail().item, blocked: false, blocked_reason: undefined, parent_key: undefined }, conversations: [], refs: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' }, journey: undefined })
    render(<WorkItemPage api={apiFor(free)} itemKey="HOT-5" now={now} />)
    expect(await screen.findByTestId('work-network-empty')).toBeInTheDocument()
    expect(screen.queryByTestId('record-blocked')).not.toBeInTheDocument()
    expect(screen.getByTestId('journey-analysis')).toHaveTextContent('bilinmiyor')
  })

  it('adds a url-less blocker with owner and since from the Linkler form, validating the date, and removes it by ref_id', async () => {
    const value = detail({ refs: [ref({ ref_id: 'abc123def456', label: 'Ekip', url: '', kind: 'external', relation: 'blocked_by' })], conversations: [] })
    const api = apiFor(value)
    render(<WorkItemPage api={api} itemKey="HOT-5" now={now} />)
    const refs = await screen.findByTestId('record-refs')
    fireEvent.click(within(refs).getByTestId('record-refs-add'))
    fireEvent.change(within(refs).getByTestId('ref-kind-select'), { target: { value: 'external' } })
    fireEvent.change(within(refs).getByTestId('ref-relation-select'), { target: { value: 'blocked_by' } })
    fireEvent.change(within(refs).getByTestId('ref-label-input'), { target: { value: 'WhatsApp şablonları' } })
    fireEvent.change(within(refs).getByTestId('ref-owner-input'), { target: { value: 'Meta ekibi' } })
    fireEvent.change(within(refs).getByTestId('ref-since-input'), { target: { value: 'dün' } })
    fireEvent.click(within(refs).getByTestId('ref-save'))
    expect(await within(refs).findByTestId('ref-error')).toHaveTextContent('2026-12-02')
    fireEvent.change(within(refs).getByTestId('ref-since-input'), { target: { value: '2026-12-02' } })
    fireEvent.click(within(refs).getByTestId('ref-save'))
    await waitFor(() => expect(api.updateWorkItem).toHaveBeenLastCalledWith('HOT-5', { add_refs: [{ url: '', label: 'WhatsApp şablonları', kind: 'external', note: '', relation: 'blocked_by', owner: 'Meta ekibi', since: '2026-12-02' }] }))
    fireEvent.click(within(refs).getByTestId('ref-remove'))
    await waitFor(() => expect(api.updateWorkItem).toHaveBeenLastCalledWith('HOT-5', { remove_refs: ['abc123def456'] }))
  })
})
