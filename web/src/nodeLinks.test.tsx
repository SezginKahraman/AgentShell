import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NODE_STYLES, PaletteLegend, boxClass, typeOfEvent, typeOfRef } from './palette'
import { buildItemNetwork, jiraUrlFor, NetworkSection, refAction } from './workNetwork'
import { WorkItemPage } from './workitems'
import type { WorkAgent, WorkItemConversation, WorkItemDetail, WorkItemPatch, WorkRef } from './types'

afterEach(cleanup)

const now = new Date(2026, 11, 9, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const agent = (id: string): WorkAgent => ({ id, short_id: id.slice(0, 8), client: 'claude-code', title: `Sohbet ${id}`, worktree: false, state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(300), last_event_at: minutesAgo(2), effective_state: 'working', color: 0, tracked: true })
const conversation = (a: WorkAgent): WorkItemConversation => ({ agent: a, links: [{ id: 1, session_id: a.id, key: 'HOT-5', source: 'branch', from: a.started_at }] })
const ref = (patch: Partial<WorkRef>): WorkRef => ({ ref_id: patch.label ?? patch.url ?? 'x', key: 'HOT-5', url: 'https://x', kind: 'other', relation: 'related', added_at: minutesAgo(100), ...patch })
const item = { key: 'HOT-5', title: 'WhatsApp bildirimleri', status: 'In Development', parent_key: undefined as string | undefined, url: 'https://jira.example.test/browse/HOT-5' }
const build = (patch: Partial<Parameters<typeof buildItemNetwork>[0]> = {}) => buildItemNetwork({ item, refs: [], conversations: [], children: [], siblings: [], now, ...patch })
const node = (model: ReturnType<typeof build>, id: string) => model.nodes.find(candidate => candidate.id === id)!

describe('node click targets', () => {
  it('opens http(s) urls of every kind in a new tab and copies local paths; others are not clickable', () => {
    expect(refAction({ url: 'https://jira.example.test/browse/HOT-9' })).toEqual({ kind: 'open', href: 'https://jira.example.test/browse/HOT-9' })
    expect(refAction({ url: 'http://git.example.test/hotel/-/merge_requests/7840' })).toMatchObject({ kind: 'open' })
    expect(refAction({ url: '/Users/x/sms.tr.yaml' })).toEqual({ kind: 'copy', text: '/Users/x/sms.tr.yaml' })
    expect(refAction({ url: '~/notes/takip/HOT-5.md' })).toEqual({ kind: 'copy', text: '~/notes/takip/HOT-5.md' })
    for (const url of ['', '   ', 'javascript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', 'ssh://git@host/x', 'relative/path.md']) expect(refAction({ url }), url).toEqual({ kind: 'none' })
  })

  it('draws jira, mr, build and http doc nodes as links that open a new tab safely', () => {
    const refs = [
      ref({ label: 'HOT-9', url: 'https://jira.example.test/browse/HOT-9', kind: 'jira' }),
      ref({ label: 'MR !7840', url: 'https://git.example.test/hotel/-/merge_requests/7840', kind: 'mr' }),
      ref({ label: 'stage-deployer #12', url: 'https://jenkins.example.test/job/stage-deployer/12/', kind: 'build' }),
      ref({ label: 'Runbook', url: 'https://wiki.example.test/runbook', kind: 'doc' }),
      ref({ label: 'AIHOT-912', url: 'https://analysis.example.test/AIHOT-912', kind: 'analysis' }),
    ]
    render(<NetworkSection network={build({ refs })} />)
    for (const [label, href] of [['HOT-9', refs[0].url], ['MR !7840', refs[1].url], ['stage-deployer #12', refs[2].url], ['Runbook', refs[3].url], ['AIHOT-912', refs[4].url]]) {
      const element = screen.getByTestId(`network-node-ref:${label}`)
      expect(element.tagName, label).toBe('A')
      expect(element).toHaveAttribute('href', href)
      expect(element).toHaveAttribute('target', '_blank')
      expect(element).toHaveAttribute('rel', 'noopener noreferrer')
    }
  })

  it('copies a local path on click (button, no href) and stays inert without a copy handler', () => {
    const onCopy = vi.fn()
    const refs = [ref({ label: 'sms.tr.yaml', url: '/Users/x/sms.tr.yaml', kind: 'doc', relation: 'source' })]
    const withCopy = build({ refs, onCopy })
    expect(node(withCopy, 'ref:sms.tr.yaml').href).toBeUndefined()
    const { unmount } = render(<NetworkSection network={withCopy} />)
    const element = screen.getByTestId('network-node-ref:sms.tr.yaml')
    expect(element.tagName).toBe('BUTTON')
    fireEvent.click(element)
    expect(onCopy).toHaveBeenCalledWith('/Users/x/sms.tr.yaml')
    unmount()
    const inert = build({ refs })
    expect(node(inert, 'ref:sms.tr.yaml').onSelect).toBeUndefined()
  })

  it('does not navigate for non-http urls or url-less external nodes', () => {
    const refs = [
      ref({ label: 'tuzak', url: 'javascript:alert(1)', kind: 'doc' }),
      ref({ label: 'ssh', url: 'ssh://git@host/x', kind: 'other' }),
      ref({ label: 'Meta onay ekibi', url: '', kind: 'external', relation: 'blocked_by' }),
    ]
    const model = build({ refs, onCopy: vi.fn() })
    for (const id of ['ref:tuzak', 'ref:ssh', 'ref:Meta onay ekibi']) {
      expect(node(model, id).href, id).toBeUndefined()
      expect(node(model, id).onSelect, id).toBeUndefined()
    }
    render(<NetworkSection network={model} />)
    for (const label of ['tuzak', 'ssh', 'Meta onay ekibi']) {
      const element = screen.getByTestId(`network-node-ref:${label}`)
      expect(element.tagName, label).toBe('DIV')
      expect(element).not.toHaveAttribute('href')
    }
  })

  it('opens the chat page from a chat node', () => {
    const onOpenChat = vi.fn()
    render(<NetworkSection network={build({ conversations: [conversation(agent('chat-a'))], onOpenChat })} />)
    const element = screen.getByTestId('network-node-chat:chat-a')
    expect(element.tagName).toBe('BUTTON')
    fireEvent.click(element)
    expect(onOpenChat).toHaveBeenCalledWith('chat-a')
  })

  it('derives the Jira url of parent, children and siblings from the item url and adds our item page as the secondary action only for board items', () => {
    expect(jiraUrlFor('HOT-9', item)).toBe('https://jira.example.test/browse/HOT-9')
    expect(jiraUrlFor('HOT-9', { key: 'HOT-5' })).toBeUndefined()
    expect(jiraUrlFor('HOT-9', { key: 'HOT-5', url: 'javascript:HOT-5' })).toBeUndefined()
    const onOpenItem = vi.fn()
    const model = build({ item: { ...item, parent_key: 'HOT-1' }, children: ['HOT-6'], siblings: ['HOT-7'], titleOf: key => (key === 'HOT-7' ? 'Wingie WhatsApp' : undefined), onOpenItem })
    expect(node(model, 'parent').href).toBe('https://jira.example.test/browse/HOT-1')
    expect(node(model, 'child:HOT-6').href).toBe('https://jira.example.test/browse/HOT-6')
    expect(node(model, 'parent').secondary).toBeUndefined()
    expect(node(model, 'sibling:HOT-7').secondary?.label).toBe('HOT-7 madde sayfasını aç')
    render(<NetworkSection network={model} />)
    expect(screen.getByTestId('network-node-sibling:HOT-7')).toHaveAttribute('href', 'https://jira.example.test/browse/HOT-7')
    fireEvent.click(screen.getByTestId('network-node-sibling:HOT-7-secondary'))
    expect(onOpenItem).toHaveBeenCalledWith('HOT-7')
    expect(screen.queryByTestId('network-node-parent-secondary')).not.toBeInTheDocument()
  })

  it('falls back to our item page when the Jira url cannot be derived but the key is on the board', () => {
    const onOpenItem = vi.fn()
    const model = build({ item: { ...item, url: undefined, parent_key: 'HOT-1' }, titleOf: key => (key === 'HOT-1' ? 'Üst' : undefined), onOpenItem })
    expect(node(model, 'parent').href).toBeUndefined()
    node(model, 'parent').onSelect?.()
    expect(onOpenItem).toHaveBeenCalledWith('HOT-1')
  })

  it('adds our item page as secondary for a jira ref that is a board item', () => {
    const onOpenItem = vi.fn()
    const model = build({ refs: [ref({ label: 'HOT-9', url: 'https://jira.example.test/browse/HOT-9', kind: 'jira' })], titleOf: key => (key === 'HOT-9' ? 'Dokuz' : undefined), onOpenItem })
    expect(node(model, 'ref:HOT-9').href).toBe('https://jira.example.test/browse/HOT-9')
    node(model, 'ref:HOT-9').secondary?.onSelect?.()
    expect(onOpenItem).toHaveBeenCalledWith('HOT-9')
  })
})

describe('node colours', () => {
  it('maps ref and event kinds to one palette', () => {
    expect(['jira', 'mr', 'build', 'env', 'analysis', 'external', 'doc', 'snippet', 'other'].map(typeOfRef)).toEqual(['jira', 'git', 'build', 'build', 'analysis', 'external', 'doc', 'doc', 'doc'])
    expect(['commit', 'mr', 'deploy', 'jira_transition', 'item_update', 'test_run', 'browser_test', 'activity'].map(typeOfEvent)).toEqual(['git', 'git', 'build', 'jira', 'chat', 'test', 'test', 'neutral'])
  })

  it('paints each node type with its colour: jira blue, git green, chat orange, build indigo, doc grey, analysis purple, item navy, blockers red border', () => {
    expect(boxClass('jira')).toContain('bg-blue-soft')
    expect(boxClass('git')).toContain('bg-green-soft')
    expect(boxClass('chat')).toContain('bg-orange-soft')
    expect(boxClass('build')).toContain('bg-indigo-soft')
    expect(boxClass('doc')).toContain('bg-raised')
    expect(boxClass('analysis')).toContain('bg-purple-soft')
    expect(boxClass('item')).toContain('bg-navy')
    expect(boxClass('external')).toContain('border-red')
    // Bloklayan her türde kırmızı kalın çerçeve taşır, türün zemini kalır.
    expect(boxClass('jira', true)).toContain('bg-blue-soft')
    expect(boxClass('jira', true)).toContain('border-red')
    expect(boxClass('jira', true)).not.toContain('border-blue-border')
    const model = build({
      conversations: [conversation(agent('chat-a'))],
      refs: [ref({ label: 'MR', url: 'https://g/mr', kind: 'mr' }), ref({ label: 'Blokaj', url: 'https://j/B-1', kind: 'jira', relation: 'blocked_by' }), ref({ label: 'Deploy', url: 'https://j/d', kind: 'build' })],
    })
    expect(node(model, 'item').className).toContain('bg-navy')
    expect(node(model, 'chat:chat-a').className).toContain('bg-orange-soft')
    expect(node(model, 'ref:MR').className).toContain('bg-green-soft')
    expect(node(model, 'ref:Blokaj').className).toContain('border-red')
    expect(node(model, 'ref:Deploy').className).toContain('bg-indigo-soft')
  })

  it('draws the Claude starburst inline on chat nodes and a legend chip per type', () => {
    render(<NetworkSection network={build({ conversations: [conversation(agent('chat-a'))] })} />)
    expect(within(screen.getByTestId('network-node-chat:chat-a')).getByTestId('claude-mark').tagName.toLowerCase()).toBe('svg')
    const legend = screen.getByTestId('palette-legend')
    for (const type of ['jira', 'git', 'chat', 'build', 'doc', 'analysis', 'external'] as const) expect(within(legend).getByTestId(`palette-${type}`)).toHaveTextContent(NODE_STYLES[type].label)
  })

  it('renders the legend alone with the same colours', () => {
    render(<PaletteLegend types={['jira', 'chat']} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
  })
})

describe('Aktivite placement', () => {
  const detail: WorkItemDetail = {
    item: { key: 'HOT-5', title: 'WhatsApp bildirimleri', status: 'In Development', blocked: false, hidden: false, in_notes: true, source: 'note', updated_at: minutesAgo(1), phase: 'development', phase_label: 'Geliştirme', url: 'https://jira.example.test/browse/HOT-5' },
    children: [], conversations: [conversation(agent('chat-a'))], phase_durations: [], refs: [], updates: [],
    record: { status_note: '', next_step: '', blocked_by: '', open_points: '', details: '' },
  }
  const api = () => ({
    getWorkItem: vi.fn(async () => detail),
    workItemTimeline: vi.fn(async () => ({ entries: [{ type: 'transition' as const, id: 't1', at: minutesAgo(5), transition: { id: 1, key: 'HOT-5', at: minutesAgo(5), from_status: 'Code Review', to_status: 'Testing', source: 'jira' } }], next_cursor: '' })),
    updateWorkItem: vi.fn(async (_key: string, _patch: WorkItemPatch) => detail),
  })

  it('sits directly under the graph, above the record sections, and not in the right column', async () => {
    render(<WorkItemPage api={api()} itemKey="HOT-5" onBack={() => undefined} now={now} />)
    const activity = await screen.findByTestId('work-activity')
    const graph = screen.getByTestId('work-network')
    expect(graph.compareDocumentPosition(activity) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    for (const id of ['record-status', 'record-next', 'record-open', 'record-details', 'record-refs', 'work-conversations']) {
      expect(activity.compareDocumentPosition(screen.getByTestId(id)) & Node.DOCUMENT_POSITION_FOLLOWING, id).toBeTruthy()
    }
    expect(activity.closest('aside')).toBeNull()
    expect(screen.getAllByRole('heading', { name: 'Aktivite' })).toHaveLength(1)
    await waitFor(() => expect(within(activity).getByTestId('timeline-transition')).toHaveTextContent('Jira: Code Review → Testing'))
    expect(within(activity).getByTestId('timeline-icon-jira')).toBeInTheDocument()
  })

  it('filters the activity by conversation with the chips', async () => {
    const value = api()
    render(<WorkItemPage api={value} itemKey="HOT-5" onBack={() => undefined} now={now} />)
    const chip = await screen.findByTestId('activity-filter-chat-a')
    fireEvent.click(chip)
    await waitFor(() => expect(value.workItemTimeline).toHaveBeenLastCalledWith('HOT-5', expect.objectContaining({ session: 'chat-a' })))
    expect(chip).toHaveAttribute('aria-pressed', 'true')
  })
})
