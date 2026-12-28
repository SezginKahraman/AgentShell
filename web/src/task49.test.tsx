import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { RefDetailsPanel } from './workRefPanel'
import { buildItemNetwork, journeyLanes, JourneyPanel, NetworkSection } from './workNetwork'
import { WorkItemPage } from './workitems'
import type { WorkAgent, WorkItemConversation, WorkItemDetail, WorkItemPatch, WorkRef } from './types'

afterEach(cleanup)

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const item = { key: 'HOT-100', title: 'Yatak tipi', status: 'Testing', parent_key: undefined as string | undefined, url: 'https://jira.example.com/browse/HOT-100' }
const ref = (id: string, patch: Partial<WorkRef> = {}): WorkRef => ({ ref_id: id, key: 'HOT-100', url: `https://git.example.com/${id}`, label: id, kind: 'mr', relation: 'related', added_at: minutesAgo(100), ...patch })
const mrs = (count: number, patch: (index: number) => Partial<WorkRef> = () => ({})) => Array.from({ length: count }, (_, index) => ref(`m${index + 1}`, { label: `repo-${index + 1} !${index + 1}`, ...patch(index) }))
const build = (refs: WorkRef[], extra: Partial<Parameters<typeof buildItemNetwork>[0]> = {}) => buildItemNetwork({ item, refs, conversations: [], children: [], siblings: [], now, ...extra })
const edgeTo = (model: ReturnType<typeof build>, to: string) => model.edges.find(edge => edge.to === to || (edge.from === to && edge.arrow === false))
const has = (model: ReturnType<typeof build>, id: string) => model.nodes.some(node => node.id === id)

describe('cluster grouping', () => {
  it('keeps up to three same-kind same-relation links as separate nodes and groups four or more into one cluster', () => {
    const three = build(mrs(3))
    expect(three.nodes.filter(node => node.id.startsWith('ref:'))).toHaveLength(3)
    expect(three.nodes.some(node => node.id.startsWith('cluster:'))).toBe(false)
    const four = build(mrs(4))
    expect(four.nodes.filter(node => node.id.startsWith('ref:'))).toHaveLength(0)
    const cluster = four.nodes.find(node => node.id === 'cluster:mr:related')
    expect(cluster).toMatchObject({ title: '4 MR', layer: 2, badge: 'Küme' })
    expect(cluster?.subtitle).toBe('repo-1 !1 · repo-2 !2 · repo-3 !3 · +1')
    expect(four.edges).toHaveLength(1)
    expect(four.edges[0]).toMatchObject({ from: 'item', to: 'cluster:mr:related', label: 'ilişkili', line: 'dashed' })
  })

  it('groups per kind and relation: eight MR and six Jira links become two clusters, one snippet stays', () => {
    const model = build([...mrs(8), ...Array.from({ length: 6 }, (_, i) => ref(`j${i}`, { kind: 'jira', label: `WSU-${i}` })), ref('s1', { kind: 'snippet', label: 'snippet 9511' })])
    expect(model.nodes.filter(node => node.id.startsWith('cluster:')).map(node => node.title).sort()).toEqual(['6 Jira', '8 MR'])
    expect(has(model, 'ref:s1')).toBe(true)
    expect(model.nodes).toHaveLength(4)
    expect(model.edges).toHaveLength(3)
  })

  it('keeps links with depends_on, a parent, children or a dependent as separate nodes so those edges keep an endpoint', () => {
    const refs = mrs(8, index => ({
      m1: { depends_on: ['m2'] }, // başka linke bağlı
      m3: { parent: 'm4' }, // üst linki var
    } as Record<string, Partial<WorkRef>>)[`m${index + 1}`] ?? {})
    const model = build(refs)
    for (const id of ['m1', 'm2', 'm3', 'm4']) expect(has(model, `ref:${id}`), id).toBe(true)
    const cluster = model.nodes.find(node => node.id === 'cluster:mr:related')
    expect(cluster?.title).toBe('4 MR')
    expect(cluster?.subtitle).toContain('repo-5 !5')
    expect(model.edges.some(edge => edge.from === 'ref:m2' && edge.to === 'ref:m1' && edge.label === 'sonra')).toBe(true)
    expect(model.edges.some(edge => edge.from === 'ref:m4' && edge.to === 'ref:m3')).toBe(true)
  })

  it('keeps step links and links of a child, parent or sibling Jira key separate', () => {
    const refs = [...Array.from({ length: 5 }, (_, i) => ref(`j${i}`, { kind: 'jira', label: `WSU-${i}` })), ref('HOT-41695', { kind: 'jira', label: 'HOT-41695' }), ref('p', { kind: 'jira', label: 'HOT-1' })]
    const model = build(refs, { children: ['HOT-41695'], item: { ...item, parent_key: 'HOT-1' }, steps: [{ id: '1', position: 1, title: 'Adım', status: 'current', ref: 'j0' }] })
    expect(model.nodes.find(node => node.id.startsWith('cluster:'))?.title).toBe('4 Jira')
    for (const id of ['ref:j0', 'ref:HOT-41695', 'ref:p']) expect(has(model, id), id).toBe(true)
  })

  it('never clusters blockers', () => {
    const blockers = build(mrs(5, () => ({ relation: 'blocked_by', owner: 'DevOps' })))
    expect(blockers.nodes.some(node => node.id.startsWith('cluster:'))).toBe(false)
  })

  it('clusters by kind and relation only: eight MRs typed 3+3+2 still form one cluster that keeps each member type', () => {
    const types = ['Hotel MR', 'Hotel MR', 'Hotel MR', 'Frontend MR', 'Frontend MR', 'Frontend MR', 'MR', 'MR']
    const refs = mrs(8, index => ({ type: types[index], color: index < 3 ? 'green' : undefined }))
    const model = build(refs)
    const clusters = model.nodes.filter(node => node.id.startsWith('cluster:'))
    expect(clusters).toHaveLength(1)
    expect(clusters[0].title).toBe('8 MR')
    expect(model.nodes.filter(node => node.id.startsWith('ref:'))).toHaveLength(0)
    const onOpenRefs = vi.fn()
    build(refs, { onOpenRefs }).nodes.find(node => node.id.startsWith('cluster:'))?.onSelect?.()
    expect((onOpenRefs.mock.calls[0][1] as WorkRef[]).map(member => member.type)).toEqual(types)
  })

  it('opens the member list with the cluster title and every member when the node is selected', () => {
    const onOpenRefs = vi.fn()
    const model = build(mrs(5), { onOpenRefs })
    const cluster = model.nodes.find(node => node.id === 'cluster:mr:related')!
    expect(cluster.hint).toBe('Tüm bağlantıları göster')
    cluster.onSelect?.()
    expect(onOpenRefs).toHaveBeenCalledTimes(1)
    expect(onOpenRefs.mock.calls[0][0]).toBe('5 MR')
    expect((onOpenRefs.mock.calls[0][1] as WorkRef[]).map(member => member.ref_id)).toEqual(['m1', 'm2', 'm3', 'm4', 'm5'])
    expect(build(mrs(5)).nodes.find(node => node.id === 'cluster:mr:related')?.onSelect).toBeUndefined()
  })
})

describe('short edge labels', () => {
  it('labels every edge with a short relation word and moves the long note to the node description', () => {
    const note = 'Epik, UAT; Done\'u PM çeker ve bu açıklama bir kenar etiketine sığmayacak kadar uzundur.'
    const model = build([ref('a', { kind: 'jira', label: 'HOT-9', note }), ref('b', { relation: 'blocks', note }), ref('c', { kind: 'doc', relation: 'source', note, url: '/a/c.md' }), ref('d', { relation: 'blocked_by', note, owner: 'DevOps' })])
    const labels = model.edges.map(edge => edge.label)
    expect(labels).toEqual(expect.arrayContaining(['ilişkili', 'blokluyor', 'kaynak', 'bloklayan']))
    for (const edge of model.edges) { expect(edge.label?.length ?? 0).toBeLessThanOrEqual(12); expect(edge.title).toBeUndefined() }
    expect(model.nodes.find(node => node.id === 'ref:a')?.description).toBe(note)
    expect(model.nodes.find(node => node.id === 'ref:d')?.description).toBe(note)
  })

  it('uses "alt madde" for a link nested under another link', () => {
    const model = build([ref('P', { kind: 'jira' }), ref('C', { kind: 'jira', parent: 'P', note: 'Aynı kod yolu: ortak sınıf' })])
    expect(edgeTo(model, 'ref:C')).toMatchObject({ from: 'ref:P', label: 'alt madde', thin: true })
  })
})

describe('child, parent and sibling nodes', () => {
  it('draws a child that is also a Jira link once: the link node carries the "alt madde" edge', () => {
    const refs = [ref('HOT-41695', { kind: 'jira', label: 'HOT-41695', url: 'https://jira.example.com/browse/HOT-41695', type: 'BE Task', note: 'Backend işi, Done.' }), ref('HOT-41708', { kind: 'jira', label: 'HOT-41708', url: 'https://jira.example.com/browse/HOT-41708', type: 'Test' })]
    const model = build(refs, { children: ['HOT-41695', 'HOT-41708'] })
    expect(has(model, 'child:HOT-41695')).toBe(false)
    expect(has(model, 'child:HOT-41708')).toBe(false)
    expect(model.nodes).toHaveLength(3)
    expect(model.edges).toHaveLength(2)
    expect(model.edges.find(edge => edge.to === 'ref:HOT-41695')).toMatchObject({ from: 'item', label: 'alt madde', tone: 'info', line: 'dotted' })
    expect(model.edges.find(edge => edge.to === 'ref:HOT-41695')?.description).toContain('alt maddesi')
  })

  it('recognises the link by a browse url when the label is a description, but not a comment link', () => {
    const model = build([ref('x', { kind: 'jira', label: 'Backend işi', url: 'https://jira.example.com/browse/HOT-41695' }), ref('y', { kind: 'jira', label: 'Yorum', url: 'https://jira.example.com/browse/HOT-41712?focusedCommentId=1' })], { children: ['HOT-41695', 'HOT-41712'] })
    expect(has(model, 'child:HOT-41695')).toBe(false)
    expect(has(model, 'child:HOT-41712')).toBe(true)
  })

  it('draws a child that is not a link with its key, "Alt madde" as subtitle and the Jira link', () => {
    const model = build([], { children: ['HOT-41709'] })
    const node = model.nodes.find(candidate => candidate.id === 'child:HOT-41709')
    expect(node).toMatchObject({ title: 'HOT-41709', subtitle: 'Alt madde', href: 'https://jira.example.com/browse/HOT-41709', badge: 'Jira' })
    expect(model.edges.find(edge => edge.to === 'child:HOT-41709')?.label).toBe('alt madde')
  })

  it('uses the board title when known and the same fallback rule for parent and siblings', () => {
    const model = build([], { children: ['A-1'], siblings: ['B-1'], item: { ...item, parent_key: 'P-1' }, titleOf: key => (key === 'A-1' ? 'Bilinen başlık' : undefined) })
    const sub = (id: string) => model.nodes.find(node => node.id === id)?.subtitle
    expect(sub('child:A-1')).toBe('Bilinen başlık')
    expect(sub('parent')).toBe('Üst madde')
    expect(sub('sibling:B-1')).toBe('Kardeş madde')
  })

  it('draws a parent and a sibling that are Jira links once, with the matching edge word', () => {
    const model = build([ref('P', { kind: 'jira', label: 'HOT-1' }), ref('S', { kind: 'jira', label: 'HOT-7' })], { item: { ...item, parent_key: 'HOT-1' }, siblings: ['HOT-7'] })
    expect(has(model, 'parent')).toBe(false)
    expect(has(model, 'sibling:HOT-7')).toBe(false)
    expect(model.edges.find(edge => edge.to === 'ref:P')?.label).toBe('üst madde')
    expect(model.edges.find(edge => edge.to === 'ref:S')?.label).toBe('kardeş')
  })
})

describe('family link nested under another link', () => {
  it('keeps the family edge to the item even when the link also hangs under another link', () => {
    const refs = [ref('P', { kind: 'jira', label: 'HOT-50' }), ref('C', { kind: 'jira', label: 'HOT-101', parent: 'P' })]
    const model = build(refs, { children: ['HOT-101'] })
    expect(model.edges.find(edge => edge.from === 'ref:P' && edge.to === 'ref:C')).toMatchObject({ thin: true })
    expect(model.edges.find(edge => edge.from === 'item' && edge.to === 'ref:C')).toMatchObject({ label: 'alt madde', tone: 'info', line: 'dotted' })
    expect(model.nodes.some(node => node.id === 'child:HOT-101')).toBe(false)
  })
})

describe('legend', () => {
  it('names the family edge and the cluster node', () => {
    render(<NetworkSection network={build(mrs(4))} />)
    const legend = screen.getByTestId('work-network-legend')
    expect(legend).toHaveTextContent('Alt · üst · kardeş madde')
    expect(legend).toHaveTextContent('Küme (tıkla, liste açılır)')
    expect(legend).toHaveTextContent('Bloklayan')
    expect(legend).toHaveTextContent('Blokluyor')
  })
})

describe('Yolculuk Kod lane', () => {
  const base = { item: { status: 'Testing', blocked: false as boolean, blocked_reason: undefined }, blockedBy: '', now }
  const refs = [ref('a', { label: 'hotel !8045', added_at: minutesAgo(20) }), ref('b', { label: 'b2b-frontend !198', added_at: minutesAgo(50) }), ref('c', { label: 'gateway !7', added_at: minutesAgo(80), url: '/yerel/diff.patch' })]

  it('lists every linked MR by name, newest first, with the count and clear Turkish wording', () => {
    const lanes = Object.fromEntries(journeyLanes({ ...base, refs }).map(lane => [lane.id, lane]))
    expect(lanes.code).toMatchObject({ mark: '…', title: '3 MR bağlı', meta: 'MR olayı gelmedi; durum ajanların yazdığı linklerden' })
    expect(lanes.code.refs?.map(entry => entry.label)).toEqual(['hotel !8045', 'b2b-frontend !198', 'gateway !7'])
    expect(lanes.code.link).toBeUndefined()
  })

  it('uses the same wording for the Jenkins lanes', () => {
    const lanes = Object.fromEntries(journeyLanes({ ...base, refs: [ref('d1', { kind: 'build', label: 'stage-deployer #1' }), ref('d2', { kind: 'build', label: 'prod-deployer #2', url: 'https://jenkins.example.com/prod-deployer/2' })] }).map(lane => [lane.id, lane]))
    expect(lanes.stage.meta).toBe('Deploy olayı gelmedi; durum ajanların yazdığı linklerden')
    expect(lanes.prod.meta).toBe('Deploy olayı gelmedi; durum ajanların yazdığı linklerden')
  })

  it('keeps the event title when an MR event was seen, still lists the MRs and carries the event', () => {
    const event = { at: minutesAgo(30), summary: 'MR açtı: hotel !8045', ok: true, version: 'v1', url: 'https://git.example.com/hotel/-/merge_requests/8045' }
    const code = journeyLanes({ ...base, refs, journey: { mr: event } }).find(lane => lane.id === 'code')
    expect(code).toMatchObject({ mark: '✓', title: 'MR açtı: hotel !8045 · v1', event })
    expect(code?.meta).toContain('3 MR bağlı')
    expect(code?.refs).toHaveLength(3)
  })

  it('renders the names as buttons that open the details with the clicked MR in focus', () => {
    const onOpenRefs = vi.fn()
    const lanes = journeyLanes({ ...base, refs })
    render(<JourneyPanel lanes={lanes} summary="MR var" onOpenRefs={onOpenRefs} />)
    const names = screen.getByTestId('journey-code-refs')
    expect(names).toHaveTextContent('hotel !8045 · b2b-frontend !198 · gateway !7')
    fireEvent.click(within(names).getByRole('button', { name: 'b2b-frontend !198' }))
    expect(onOpenRefs).toHaveBeenCalledWith(expect.objectContaining({ id: 'code' }), 'b')
    fireEvent.click(screen.getByTestId('journey-code-details'))
    expect(onOpenRefs.mock.lastCall?.[0]).toMatchObject({ id: 'code' })
    expect(onOpenRefs.mock.lastCall?.[1]).toBeUndefined()
  })

  it('renders plain names without buttons when nothing can open the details', () => {
    render(<JourneyPanel lanes={journeyLanes({ ...base, refs })} summary="MR var" />)
    expect(screen.getByTestId('journey-code-refs')).toHaveTextContent('hotel !8045')
    expect(within(screen.getByTestId('journey-code-refs')).queryByRole('button')).not.toBeInTheDocument()
  })
})

describe('RefDetailsPanel', () => {
  const agent = (id: string, title: string): WorkAgent => ({ id, short_id: id.slice(0, 8), client: 'claude-code', title, worktree: false, state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(300), last_event_at: minutesAgo(2), effective_state: 'working', color: 0, tracked: true })
  const conversations: WorkItemConversation[] = [{ agent: agent('sess-1', 'Backend sohbeti'), links: [] }]
  const full = ref('full', { label: 'hotel !8045', title: 'Landing vitrini', status: 'Açık', note: 'PHP: landing vitrini.', owner: 'backend ekibi', since: '2026-12-02', session_id: 'sess-1', type: 'MR', color: 'green', depends_on: ['dep'], url: 'https://git.example.com/hotel/-/merge_requests/8045', added_at: minutesAgo(180) })
  const dep = ref('dep', { label: 'DEV-22072', kind: 'jira', url: 'https://jira.example.com/browse/DEV-22072' })
  const bare = ref('bare', { label: 'gateway !7', url: 'https://git.example.com/gateway/-/merge_requests/7', added_at: minutesAgo(10) })
  const show = (node: ReactNode) => render(<>{node}</>)

  it('shows name, title, status, note, owner, added time, conversation, type, color, dependency and the GitLab link', () => {
    show(<RefDetailsPanel state={{ title: 'Merge request\'ler', refs: [full, bare] }} allRefs={[full, bare, dep]} conversations={conversations} now={now} onClose={() => undefined} />)
    const card = screen.getByTestId('ref-detail-full')
    expect(card).toHaveTextContent('hotel !8045')
    expect(card).toHaveTextContent('Landing vitrini')
    expect(card).toHaveTextContent('Açık')
    expect(card).toHaveTextContent('PHP: landing vitrini.')
    expect(card).toHaveTextContent('backend ekibi')
    expect(card).toHaveTextContent("2026-12-02'den beri")
    expect(card).toHaveTextContent('3 sa önce')
    expect(card).toHaveTextContent('Backend sohbeti')
    expect(card).toHaveTextContent('Yeşil')
    expect(card).toHaveTextContent('DEV-22072')
    expect(within(card).getByRole('link', { name: /GitLab'da aç/ })).toHaveAttribute('href', 'https://git.example.com/hotel/-/merge_requests/8045')
    expect(screen.getByTestId('ref-panel')).toHaveTextContent('Bilgiyi ajanlar günceller')
  })

  it('omits empty fields instead of showing blanks', () => {
    show(<RefDetailsPanel state={{ title: 'MR', refs: [bare] }} allRefs={[bare]} conversations={conversations} now={now} onClose={() => undefined} />)
    const card = screen.getByTestId('ref-detail-bare')
    expect(card).toHaveTextContent('gateway !7')
    expect(card).toHaveTextContent('10 dk önce')
    for (const label of ['Not', 'Sahip', 'Durum', 'Sohbet', 'Renk', 'Tür', 'Bağımlı', 'Bekleme']) expect(within(card).queryByText(label)).not.toBeInTheDocument()
    expect(card.textContent).not.toMatch(/undefined|null/)
  })

  it('skips the conversation when the session is unknown and shows no link for a non-http address', () => {
    const odd = ref('odd', { label: 'yerel', url: '/Users/x/diff.patch', session_id: 'gone' })
    show(<RefDetailsPanel state={{ title: 'MR', refs: [odd] }} allRefs={[odd]} conversations={conversations} now={now} onClose={() => undefined} />)
    const card = screen.getByTestId('ref-detail-odd')
    expect(within(card).queryByText('Sohbet')).not.toBeInTheDocument()
    expect(within(card).queryByRole('link')).not.toBeInTheDocument()
  })

  it('shows the seen MR event with its summary, version and time, and marks the focused MR', () => {
    const event = { at: minutesAgo(120), summary: 'MR açtı: hotel !8045', ok: true, version: 'v16.9.22', url: 'https://git.example.com/hotel/-/merge_requests/8045' }
    show(<RefDetailsPanel state={{ title: 'MR', refs: [full, bare], focus: 'bare', event }} allRefs={[full, bare]} conversations={conversations} now={now} onClose={() => undefined} />)
    const section = screen.getByTestId('ref-panel-event')
    expect(section).toHaveTextContent('MR açtı: hotel !8045')
    expect(section).toHaveTextContent('v16.9.22')
    expect(section).toHaveTextContent('2 sa önce')
    expect(screen.getByTestId('ref-detail-bare')).toHaveAttribute('aria-current', 'true')
    expect(screen.getByTestId('ref-detail-full')).not.toHaveAttribute('aria-current')
  })

  it('shows the Eklenme row only for a valid date and never prints NaN', () => {
    const noDate = ref('nodate', { label: 'eski kayıt', added_at: '' })
    const badDate = ref('baddate', { label: 'bozuk kayıt', added_at: 'dün' })
    show(<RefDetailsPanel state={{ title: 'MR', refs: [noDate, badDate, bare] }} allRefs={[noDate, badDate, bare]} conversations={[]} now={now} onClose={() => undefined} />)
    expect(within(screen.getByTestId('ref-detail-nodate')).queryByText('Eklenme')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('ref-detail-baddate')).queryByText('Eklenme')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('ref-detail-bare')).getByText('Eklenme')).toBeInTheDocument()
    expect(screen.getByTestId('ref-panel').textContent).not.toContain('NaN')
  })

  it('has no event section without an event, and closes on the scrim and on Escape', () => {
    const onClose = vi.fn()
    show(<RefDetailsPanel state={{ title: 'MR', refs: [bare] }} allRefs={[bare]} conversations={[]} now={now} onClose={onClose} />)
    expect(screen.queryByTestId('ref-panel-event')).not.toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByLabelText('Kapat'))
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})

describe('item page integration', () => {
  const detail = (): WorkItemDetail => ({
    item: { key: 'HOT-100', title: 'Yatak tipi', status: 'Testing', blocked: false, hidden: false, in_notes: true, source: 'note', updated_at: minutesAgo(1), phase: 'testing', phase_label: 'Testing', url: 'https://jira.example.com/browse/HOT-100' },
    children: ['HOT-101'], conversations: [], phase_durations: [], record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' },
    refs: [...mrs(5, index => ({ added_at: minutesAgo(10 + index) })), ref('HOT-101', { kind: 'jira', label: 'HOT-101' })], updates: [],
  })
  const api = (value: WorkItemDetail) => ({ getWorkItem: vi.fn(async () => value), workItemTimeline: vi.fn(async () => ({ entries: [], next_cursor: '' })), updateWorkItem: vi.fn(async (_key: string, _patch: WorkItemPatch) => value) })

  it('opens the member panel from the cluster node and the MR panel from the Kod lane, one at a time', async () => {
    render(<WorkItemPage api={api(detail())} itemKey="HOT-100" now={now} />)
    fireEvent.click(await screen.findByTestId('work-network-show'))
    fireEvent.click(screen.getByTestId('network-node-cluster:mr:related'))
    const panel = await screen.findByTestId('ref-panel')
    expect(panel).toHaveTextContent('5 MR')
    expect(within(panel).getAllByTestId(/^ref-detail-m\d$/)).toHaveLength(5)
    fireEvent.click(screen.getByLabelText('Kapat'))
    expect(screen.queryByTestId('ref-panel')).not.toBeInTheDocument()
    fireEvent.click(within(screen.getByTestId('journey-code-refs')).getByRole('button', { name: 'repo-2 !2' }))
    expect(await screen.findByTestId('ref-panel')).toBeInTheDocument()
    expect(screen.getByTestId('ref-detail-m2')).toHaveAttribute('aria-current', 'true')
  })
})

describe('network invariant', () => {
  it('has both ends of every edge among the nodes, for every demo item', async () => {
    const { DemoApi } = await import('./api/demo')
    const { demoWorkItems } = await import('./api/demoWork')
    const api = new DemoApi()
    for (const demo of demoWorkItems) {
      const detail = await api.getWorkItem(demo.key)
      const model = buildItemNetwork({ item: detail.item, refs: detail.refs, conversations: detail.conversations, children: detail.children, siblings: ['SIB-1'], journey: detail.journey, steps: detail.steps, titleOf: () => undefined, now })
      const ids = new Set(model.nodes.map(node => node.id))
      expect(ids.size, demo.key).toBe(model.nodes.length)
      for (const edge of model.edges) {
        expect(ids.has(edge.from), `${demo.key}: ${edge.from}`).toBe(true)
        expect(ids.has(edge.to), `${demo.key}: ${edge.to}`).toBe(true)
      }
    }
  })
})
