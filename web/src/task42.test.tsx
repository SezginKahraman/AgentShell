import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DemoApi } from './api/demo'
import { GraphCanvas, layoutGraph } from './graph'
import { COLOR_STYLES, REF_COLORS, REF_ICONS, refAppearance, refTypeName } from './palette'
import type { WorkItemPatch, WorkRef, WorkStep } from './types'
import { RecordRefs } from './workitems'
import { buildItemNetwork } from './workNetwork'

afterEach(cleanup)

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const ref = (id: string, patch: Partial<WorkRef> = {}): WorkRef => ({ ref_id: id, key: 'HOT-40093', url: `https://jira.example.com/browse/${id}`, label: id, kind: 'jira', relation: 'related', added_at: minutesAgo(100), ...patch })
const item = { key: 'HOT-40093', title: 'Alt bölge vitrin sıralaması', status: 'In Development', parent_key: undefined as string | undefined }
const build = (refs: WorkRef[], steps: WorkStep[] = []) => buildItemNetwork({ item, refs, conversations: [], children: [], siblings: [], steps, now })
const nodeOf = (model: ReturnType<typeof build>, id: string) => model.nodes.find(node => node.id === `ref:${id}`)
const edgeOf = (model: ReturnType<typeof build>, from: string, to: string) => model.edges.find(candidate => candidate.from === from && candidate.to === to)

// Kullanıcının ekran görüntüsündeki zincir: SQL Request 1 → Deployment → SQL Request 2.
const chain = () => [
  ref('DEV-22072', { type: 'SQL Request' }),
  ref('DEPLOY', { kind: 'external', url: '', label: 'Deployment', type: 'Deployment', depends_on: ['DEV-22072'] }),
  ref('DEV-22078', { type: 'SQL Request', depends_on: ['DEPLOY'] }),
]
const steps = (statuses: [WorkStep['status'], WorkStep['status'], WorkStep['status']]): WorkStep[] => [
  { id: '1', position: 1, title: 'SQL Request 1', status: statuses[0], ref: 'DEV-22072' },
  { id: '2', position: 2, title: 'Deployment', status: statuses[1], ref: 'DEPLOY' },
  { id: '3', position: 3, title: 'SQL Request 2', status: statuses[2], ref: 'DEV-22078' },
]

describe('palette names', () => {
  it('lists the same closed colour and icon names as the server, each with a style', () => {
    // Sunucudaki domain.RefColors ve domain.RefIcons ile aynı sıra; biri değişirse bu test kırılır.
    expect([...REF_COLORS]).toEqual(['blue', 'green', 'orange', 'purple', 'red', 'grey', 'teal', 'amber', 'pink', 'indigo'])
    expect([...REF_ICONS]).toEqual(['db', 'rocket', 'test', 'bug', 'doc', 'link', 'flag', 'lock', 'clock'])
    REF_COLORS.forEach(name => expect(COLOR_STYLES[name].box).toContain('bg-'))
    expect(COLOR_STYLES.pink.box).toBe('border-pink-border bg-pink-soft text-strong')
  })

  it('paints by type default, lets an explicit colour win and keeps the blocked border', () => {
    expect(refAppearance({ kind: 'jira', type: 'SQL Request' }).className).toContain('bg-amber-soft')
    expect(refAppearance({ kind: 'external', type: ' deployment ' }).className).toContain('bg-indigo-soft')
    expect(refAppearance({ kind: 'jira', type: 'Test' }).className).toContain('bg-teal-soft')
    expect(refAppearance({ kind: 'jira', type: 'Bug' }).className).toContain('bg-red-soft')
    expect(refAppearance({ kind: 'jira', type: 'SQL Request', color: 'pink' }).className).toContain('bg-pink-soft')
    // Tanınmayan tür ve renksiz: kind'ın paleti (Jira mavi).
    expect(refAppearance({ kind: 'jira', type: 'Özel' }).className).toContain('bg-blue-soft')
    // Geçersiz renk adı (eski kayıt) sessizce yok sayılır.
    expect(refAppearance({ kind: 'jira', color: '#ff0000' }).className).toContain('bg-blue-soft')
    const blocked = refAppearance({ kind: 'jira', color: 'pink' }, true).className
    expect(blocked).toContain('border-2 border-red')
    expect(blocked).not.toContain('border-pink-border')
  })

  it("tells Jira's own types apart, and a comment on an epic is not an epic", () => {
    const soft = (issue_type: string) => refAppearance({ kind: 'jira', issue_type }).edge
    expect(soft('Epic')).toBe('border-l-purple')
    for (const task of ['Task', 'BE Technical Task', 'FE Technical Task', 'Support Task']) expect(soft(task)).toBe('border-l-blue')
    for (const test of ['Sub Test Execution', 'Manuel Test Sub-Task']) expect(soft(test)).toBe('border-l-teal')
    for (const bug of ['Bug', 'Problem']) expect(soft(bug)).toBe('border-l-red')
    for (const security of ['Security Vulnerability', 'Security Test']) expect(soft(security)).toBe('border-l-pink')
    expect(soft('SQL Request')).toBe('border-l-amber')
    expect(soft('Devops Support Task')).toBe('border-l-indigo')
    const comment = { kind: 'jira', url: 'https://jira.example.com/browse/HOT-1?focusedCommentId=5', issue_type: 'Epic' }
    expect(refTypeName(comment)).toBe('Yorum')
    expect(refAppearance(comment).edge).toBe('border-l-line-strong')
    // Elle yazılan tür Jira'dakinin önüne geçer; türü bilinmeyen link eskisi gibi kalır.
    expect(refTypeName({ kind: 'jira', type: 'Test', issue_type: 'Task' })).toBe('Test')
    expect(refAppearance({ kind: 'jira', type: 'Test', issue_type: 'Task' }).edge).toBe('border-l-teal')
    expect(refTypeName({ kind: 'jira' })).toBeUndefined()
    expect(refAppearance({ kind: 'jira' }).edge).toBeUndefined()
  })
})

describe('dependency chain in the network', () => {
  it('shows the type as the badge instead of the kind and colours the node by type', () => {
    const model = build(chain())
    expect(nodeOf(model, 'DEV-22072')?.badge).toBe('SQL Request')
    expect(nodeOf(model, 'DEPLOY')?.badge).toBe('Deployment')
    expect(nodeOf(model, 'DEV-22072')?.className).toContain('bg-amber-soft')
    expect(nodeOf(model, 'DEPLOY')?.className).toContain('bg-indigo-soft')
    // Türü olmayan link kind rozetini korur.
    expect(nodeOf(build([ref('A')]), 'A')?.badge).toBe('Jira')
  })

  it('lays the chain out in successive columns, left to right', () => {
    const model = build(chain())
    expect([nodeOf(model, 'DEV-22072')?.layer, nodeOf(model, 'DEPLOY')?.layer, nodeOf(model, 'DEV-22078')?.layer]).toEqual([2, 3, 4])
    const layout = layoutGraph(model.nodes, model.edges, { direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 190 })
    expect(layout.nodes['ref:DEPLOY'].x).toBeGreaterThan(layout.nodes['ref:DEV-22072'].x)
    expect(layout.nodes['ref:DEV-22078'].x).toBeGreaterThan(layout.nodes['ref:DEPLOY'].x)
  })

  it('draws solid "sonra" arrows prerequisite to dependent and a faint, unlabelled link from the centre to each dependent', () => {
    const model = build(chain())
    expect(edgeOf(model, 'ref:DEV-22072', 'ref:DEPLOY')).toMatchObject({ label: 'sonra', line: 'solid', tone: 'prereq' })
    expect(edgeOf(model, 'ref:DEPLOY', 'ref:DEV-22078')).toMatchObject({ label: 'sonra', line: 'solid' })
    expect(edgeOf(model, 'ref:DEPLOY', 'ref:DEV-22078')?.description).toContain('bittikten sonra')
    // Zincirin başı maddeye normal bağlanır; bağımlılar soluk ve etiketsiz.
    expect(edgeOf(model, 'item', 'ref:DEV-22072')?.faint).toBeUndefined()
    expect(edgeOf(model, 'item', 'ref:DEV-22072')?.label).toBeTruthy()
    expect(edgeOf(model, 'item', 'ref:DEPLOY')).toMatchObject({ faint: true, label: undefined })
    expect(edgeOf(model, 'item', 'ref:DEV-22078')).toMatchObject({ faint: true, label: undefined })
  })

  it('renders the faint edge at low opacity and the arrows in the accessible edge list', () => {
    const model = build(chain())
    render(<GraphCanvas testId="g" ariaLabel="ağ" nodes={model.nodes} edges={model.edges} options={{ direction: 'right', nodeWidth: 232, nodeHeight: 84, gapMain: 190 }} />)
    expect(screen.getByTestId('g-edge-item-ref:DEPLOY')).toHaveAttribute('data-faint', 'true')
    expect(screen.getByTestId('g-edge-item-ref:DEPLOY').getAttribute('class')).toContain('opacity-30')
    expect(screen.getByTestId('g-edge-ref:DEV-22072-ref:DEPLOY')).not.toHaveAttribute('data-faint')
    expect(screen.getByTestId('g-label-ref:DEV-22072-ref:DEPLOY')).toHaveTextContent('sonra')
    expect(within(screen.getByTestId('g-edges')).getByText(/Deployment, DEV-22072 bittikten sonra başlar/)).toBeInTheDocument()
  })

  it('puts a dependent after its prerequisite even when the prerequisite is nested and the list is out of order', () => {
    const model = build([ref('C', { depends_on: ['B'] }), ref('B', { parent: 'A' }), ref('A')])
    expect([nodeOf(model, 'A')?.layer, nodeOf(model, 'B')?.layer, nodeOf(model, 'C')?.layer]).toEqual([2, 3, 4])
  })

  it('ignores unknown and self dependencies and survives a stale cycle', () => {
    const model = build([ref('A', { depends_on: ['A', 'yok'] }), ref('B', { depends_on: ['C'] }), ref('C', { depends_on: ['B'] })])
    expect(model.edges.filter(edge => edge.label === 'sonra').map(edge => `${edge.from}>${edge.to}`).sort()).toEqual(['ref:B>ref:C', 'ref:C>ref:B'])
    expect(nodeOf(model, 'A')?.layer).toBe(2)
    expect(model.nodes.filter(node => node.id.startsWith('ref:'))).toHaveLength(3)
  })

  it('keeps blocker edges red and labelled even when the blocker depends on another link', () => {
    const model = build([ref('X'), ref('BLK', { relation: 'blocked_by', depends_on: ['X'] })])
    expect(edgeOf(model, 'item', 'ref:BLK')).toMatchObject({ label: 'bloklayan', tone: 'danger' })
    expect(edgeOf(model, 'item', 'ref:BLK')?.faint).toBeUndefined()
  })
})

describe('step badges on nodes', () => {
  it('numbers each node by its step and marks done, current and todo', () => {
    const model = build(chain(), steps(['done', 'current', 'todo']))
    const badge = (id: string) => { cleanup(); render(<>{nodeOf(model, id)?.extra}</>); return screen.getByTestId('network-step-badge') }
    expect(badge('DEV-22072')).toHaveTextContent('Adım 1 · ✓ tamam')
    expect(badge('DEPLOY')).toHaveTextContent('Adım 2 · şu an')
    expect(badge('DEPLOY')).toHaveAttribute('data-status', 'current')
    expect(badge('DEV-22078')).toHaveTextContent('Adım 3 · sırada')
    // Şu anki adım turuncu halka taşır, sıradaki soluk, biten sade.
    expect(nodeOf(model, 'DEPLOY')?.className).toContain('ring-orange')
    expect(nodeOf(model, 'DEV-22078')?.className).toContain('opacity-80')
    expect(nodeOf(model, 'DEV-22072')?.className).not.toContain('ring-orange')
    expect(nodeOf(model, 'DEV-22072')?.className).not.toContain('opacity-80')
  })

  it('draws a blocked step with the red border and no badge for links without a step', () => {
    const model = build(chain(), steps(['done', 'blocked', 'todo']))
    expect(nodeOf(model, 'DEPLOY')?.className).toContain('border-2 border-red')
    cleanup()
    const plain = build([ref('A')], steps(['done', 'current', 'todo']))
    expect(nodeOf(plain, 'A')?.extra).toBeUndefined()
  })

  it('keeps the child chip next to the step badge', () => {
    const model = build([ref('P'), ref('K', { parent: 'P' })], [{ id: '1', position: 1, title: 'x', status: 'current', ref: 'K' }])
    render(<>{nodeOf(model, 'K')?.extra}</>)
    expect(screen.getByTestId('network-child-chip')).toBeInTheDocument()
    expect(screen.getByTestId('network-step-badge')).toHaveTextContent('Adım 1 · şu an')
  })
})

describe('Linkler editing', () => {
  it('sends type, colour, icon and the predecessor from the add form', async () => {
    const save = vi.fn(async (_patch: WorkItemPatch) => undefined)
    render(<RecordRefs refs={chain()} save={save} />)
    fireEvent.click(screen.getByTestId('record-refs-add'))
    fireEvent.change(screen.getByTestId('ref-url-input'), { target: { value: 'https://jira.example.com/browse/DEV-1' } })
    fireEvent.change(screen.getByTestId('ref-label-input'), { target: { value: 'DEV-1' } })
    fireEvent.change(screen.getByTestId('ref-type-input'), { target: { value: ' Test ' } })
    fireEvent.change(screen.getByTestId('ref-color-select'), { target: { value: 'pink' } })
    fireEvent.change(screen.getByTestId('ref-icon-select'), { target: { value: 'flag' } })
    fireEvent.change(screen.getByTestId('ref-depends-select'), { target: { value: 'DEV-22078' } })
    fireEvent.click(screen.getByTestId('ref-save'))
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1))
    expect(save.mock.calls[0][0].add_refs?.[0]).toMatchObject({ label: 'DEV-1', type: 'Test', color: 'pink', icon: 'flag', depends_on: ['DEV-22078'] })
  })

  it('omits empty style fields from a plain add', async () => {
    const save = vi.fn(async (_patch: WorkItemPatch) => undefined)
    render(<RecordRefs refs={[]} save={save} />)
    fireEvent.click(screen.getByTestId('record-refs-add'))
    fireEvent.change(screen.getByTestId('ref-url-input'), { target: { value: 'https://x.example.com/1' } })
    fireEvent.click(screen.getByTestId('ref-save'))
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1))
    const input = save.mock.calls[0][0].add_refs?.[0] as unknown as Record<string, unknown>
    for (const field of ['type', 'color', 'icon', 'depends_on']) expect(input).not.toHaveProperty(field)
  })

  it('shows the type chip and the predecessor in the list', () => {
    render(<RecordRefs refs={chain()} save={async () => undefined} />)
    const rows = screen.getAllByTestId('record-ref-row')
    expect(within(rows[1]).getByTestId('ref-type')).toHaveTextContent('Deployment')
    expect(within(rows[1]).getByTestId('ref-depends')).toHaveTextContent('Şundan sonra: DEV-22072')
    expect(within(rows[2]).getByTestId('ref-depends')).toHaveTextContent('Şundan sonra: Deployment')
    expect(within(rows[0]).queryByTestId('ref-depends')).toBeNull()
  })

  it('edits a row: only the changed style fields go out, emptying a stored one sends "none"', async () => {
    const save = vi.fn(async (_patch: WorkItemPatch) => undefined)
    render(<RecordRefs refs={[ref('A', { type: 'SQL Request', color: 'amber', icon: 'db' }), ref('B')]} save={save} />)
    const row = screen.getAllByTestId('record-ref-row')[0]
    fireEvent.click(within(row).getByTestId('ref-edit'))
    expect(within(row).getByTestId('ref-edit-type-input')).toHaveValue('SQL Request')
    fireEvent.change(within(row).getByTestId('ref-edit-color-select'), { target: { value: 'teal' } })
    fireEvent.change(within(row).getByTestId('ref-edit-icon-select'), { target: { value: '' } })
    fireEvent.click(within(row).getByTestId('ref-edit-save'))
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1))
    const input = save.mock.calls[0][0].add_refs?.[0] as unknown as Record<string, unknown>
    expect(input).toMatchObject({ url: 'https://jira.example.com/browse/A', label: 'A', kind: 'jira', color: 'teal', icon: 'none' })
    expect(input).not.toHaveProperty('type')
    expect(input).not.toHaveProperty('depends_on')
  })

  it('sets and clears the predecessor from a row and closes without a request when nothing changed', async () => {
    const save = vi.fn(async (_patch: WorkItemPatch) => undefined)
    render(<RecordRefs refs={[ref('A'), ref('B', { depends_on: ['A'] })]} save={save} />)
    const rows = screen.getAllByTestId('record-ref-row')
    fireEvent.click(within(rows[1]).getByTestId('ref-edit'))
    fireEvent.click(within(rows[1]).getByTestId('ref-edit-save'))
    expect(save).not.toHaveBeenCalled()
    expect(screen.queryByTestId('ref-edit-form')).toBeNull()
    fireEvent.click(within(rows[1]).getByTestId('ref-edit'))
    fireEvent.change(within(rows[1]).getByTestId('ref-edit-depends-select'), { target: { value: '' } })
    fireEvent.click(within(rows[1]).getByTestId('ref-edit-save'))
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1))
    expect(save.mock.calls[0][0].add_refs?.[0]).toMatchObject({ label: 'B', depends_on: [] })
    fireEvent.click(within(rows[0]).getByTestId('ref-edit'))
    fireEvent.change(within(rows[0]).getByTestId('ref-edit-depends-select'), { target: { value: 'B' } })
    save.mockRejectedValueOnce(new Error('geçersiz bağımlılık: döngü (A)'))
    fireEvent.click(within(rows[0]).getByTestId('ref-edit-save'))
    expect(await within(rows[0]).findByTestId('ref-edit-error')).toHaveTextContent('döngü')
  })
})

describe('demo server', () => {
  const api = () => new DemoApi()

  it('ships the HOT-40093 chain with steps tied to their links', async () => {
    const detail = await api().getWorkItem('HOT-40093')
    const byLabel = Object.fromEntries(detail.refs.map(entry => [entry.label, entry]))
    expect(byLabel['DEV-22072'].type).toBe('SQL Request')
    expect(byLabel.Deployment.depends_on).toEqual([byLabel['DEV-22072'].ref_id])
    expect(byLabel['DEV-22078'].depends_on).toEqual([byLabel.Deployment.ref_id])
    expect(detail.steps?.map(step => step.ref)).toEqual([byLabel['DEV-22072'].ref_id, byLabel.Deployment.ref_id, byLabel['DEV-22078'].ref_id])
  })

  it('applies style, dependencies and step refs and rejects bad ones without keeping partial changes', async () => {
    const demo = api()
    const first = await demo.updateWorkItem('HOT-38017', { add_refs: [{ url: '', label: 'Hazırlık', kind: 'external', type: 'Test', color: 'pink', icon: 'flag' }, { url: '', label: 'Yayın', kind: 'external', depends_on: ['Hazırlık'] }], steps: [{ title: 'Hazırlık adımı', ref: 'Hazırlık' }] })
    const prep = first.refs.find(entry => entry.label === 'Hazırlık')
    const release = first.refs.find(entry => entry.label === 'Yayın')
    expect(prep).toMatchObject({ type: 'Test', color: 'pink', icon: 'flag' })
    expect(release?.depends_on).toEqual([prep?.ref_id])
    expect(first.steps?.[0].ref).toBe(prep?.ref_id)
    // Döngü, bilinmeyen bağımlılık, hex renk ve bilinmeyen simge reddedilir; kayıt değişmez.
    await expect(demo.updateWorkItem('HOT-38017', { add_refs: [{ url: '', label: 'Hazırlık', kind: 'external', depends_on: ['Yayın'] }] })).rejects.toThrow(/geçersiz bağımlılık/)
    await expect(demo.updateWorkItem('HOT-38017', { add_refs: [{ url: '', label: 'Yayın', kind: 'external', depends_on: ['yok'] }] })).rejects.toThrow(/geçersiz bağımlılık/)
    await expect(demo.updateWorkItem('HOT-38017', { add_refs: [{ url: '', label: 'Yayın', kind: 'external', color: '#fff' }] })).rejects.toThrow(/hex yok/)
    await expect(demo.updateWorkItem('HOT-38017', { add_refs: [{ url: '', label: 'Yayın', kind: 'external', icon: 'star' }] })).rejects.toThrow(/icon/)
    await expect(demo.updateWorkItem('HOT-38017', { steps: [{ title: 'x', ref: 'HOT-999' }] })).rejects.toThrow(/adımın linki/)
    const after = await demo.getWorkItem('HOT-38017')
    expect(after.refs.find(entry => entry.label === 'Hazırlık')?.depends_on).toBeUndefined()
    expect(after.steps).toHaveLength(1)
    // none stili temizler, boş dizi bağımlılığı temizler, link silinince bağ düşer.
    const cleared = await demo.updateWorkItem('HOT-38017', { add_refs: [{ url: '', label: 'Hazırlık', kind: 'external', color: 'none' }, { url: '', label: 'Yayın', kind: 'external', depends_on: [] }] })
    expect(cleared.refs.find(entry => entry.label === 'Hazırlık')?.color).toBeUndefined()
    expect(cleared.refs.find(entry => entry.label === 'Hazırlık')?.type).toBe('Test')
    expect(cleared.refs.find(entry => entry.label === 'Yayın')?.depends_on).toBeUndefined()
    const removed = await demo.updateWorkItem('HOT-38017', { remove_refs: [prep?.ref_id as string] })
    expect(removed.steps?.[0].ref).toBeUndefined()
  })

  it('keeps omitted fields on an upsert by url, clears only on clear_fields and resolves a Jira key or a same-call label (server parity)', async () => {
    const demo = api()
    const url = 'https://jira.example.com/browse/DEV-22072'
    await demo.updateWorkItem('HOT-38017', { add_refs: [{ url, label: 'DEV-22072', kind: 'jira', note: 'Adım 1', owner: 'DevOps' }] })
    const upserted = await demo.updateWorkItem('HOT-38017', { add_refs: [
      { url, type: 'SQL Request', status: 'Done' },
      { url: '', label: 'Deployment', kind: 'external', depends_on: ['DEV-22072'] },
      { url: 'https://jira.example.com/browse/DEV-22078', depends_on: ['deployment'] },
    ] })
    const head = upserted.refs.find(entry => entry.url === url)
    expect(head).toMatchObject({ label: 'DEV-22072', kind: 'jira', note: 'Adım 1', owner: 'DevOps', type: 'SQL Request', status: 'Done' })
    const deployment = upserted.refs.find(entry => entry.label === 'Deployment')
    expect(deployment?.depends_on).toEqual([head?.ref_id])
    expect(upserted.refs.find(entry => entry.url.endsWith('DEV-22078'))?.depends_on).toEqual([deployment?.ref_id])
    const cleared = await demo.updateWorkItem('HOT-38017', { add_refs: [{ url, clear_fields: ['note', 'owner'] }] })
    expect(cleared.refs.find(entry => entry.url === url)).toMatchObject({ label: 'DEV-22072', type: 'SQL Request' })
    expect(cleared.refs.find(entry => entry.url === url)?.note).toBeFalsy()
    expect(cleared.refs.find(entry => entry.url === url)?.owner).toBeUndefined()
    await expect(demo.updateWorkItem('HOT-38017', { add_refs: [{ url, clear_fields: ['label'] }] })).rejects.toThrow(/clear_fields/)
  })
})
