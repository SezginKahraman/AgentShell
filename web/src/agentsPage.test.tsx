import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AsksProvider, AgentBot, BOT_COLORS, botColors, botLabel, botStateOf, SLEEP_AFTER_MS } from './agentBot'
import { accusative, AgentsPage, pickHero, waitingRank } from './agentsPage'
import { DemoApi } from './api/demo'
import { openedApps } from './test/openedApps'
import type { AgentSession } from './types'

afterEach(() => { cleanup(); Reflect.deleteProperty(window, 'matchMedia') })

const now = new Date(2026, 11, 10, 12, 0, 0)
const minutesAgo = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()
const agent = (id: string, patch: Partial<AgentSession> = {}): AgentSession => ({
  id: `${id}-0000-4000-8000-000000000001`, client: 'claude-code', title: `Başlık ${id}`, worktree: false, state: 'working', state_since: minutesAgo(30), started_at: minutesAgo(300), last_event_at: minutesAgo(2),
  effective_state: 'working', color: 0, repos: [{ repo_root: '/work/hotel', branch: 'main', worktree: false, last_seen_at: minutesAgo(2) }], repo_root: '/work/hotel', work_item: `HOT-${id.length}${id.charCodeAt(0)}`, tracked: true, ...patch,
})

describe('character state mapping', () => {
  it('maps real states: working, approval and your turn directly; quiet ones by silence (idle under 12 h, sleeping from 12 h); dormant sleeps; ended is done', () => {
    const at = (state: AgentSession['effective_state'], hours: number) => botStateOf({ effective_state: state, last_event_at: new Date(now.getTime() - hours * 3600_000).toISOString() }, now)
    expect(at('working', 0)).toBe('working')
    expect(at('needs_approval', 30)).toBe('approval')
    expect(at('your_turn', 1)).toBe('idle')
    expect(at('your_turn', 30)).toBe('sleeping')
    expect(botStateOf({ effective_state: 'your_turn', last_event_at: now.toISOString() }, now, true)).toBe('waiting')
    expect(botStateOf({ effective_state: 'working', last_event_at: now.toISOString() }, now, true)).toBe('working')
    expect(at('stale', 1)).toBe('idle')
    expect(at('stale', 11.9)).toBe('idle')
    expect(at('stale', 12)).toBe('sleeping')
    expect(at('dormant', 0)).toBe('sleeping')
    expect(at('ended', 100)).toBe('done')
    expect(SLEEP_AFTER_MS).toBe(12 * 3600_000)
  })

  it('writes the state line with the elapsed time', () => {
    const base = agent('a1', { state_since: minutesAgo(19), last_event_at: minutesAgo(21 * 60) })
    expect(botLabel({ ...base, effective_state: 'your_turn' }, now, true)).toBe('Seni bekliyor · 19 dk')
    expect(botLabel({ ...base, effective_state: 'needs_approval' }, now)).toBe('Onay bekliyor · 19 dk')
    expect(botLabel({ ...base, effective_state: 'working' }, now)).toBe('Çalışıyor')
    expect(botLabel({ ...base, effective_state: 'stale', last_event_at: minutesAgo(125) }, now)).toBe('Boşta · 2 sa')
    expect(botLabel({ ...base, effective_state: 'stale' }, now)).toBe('Uyuyor · 21 sa')
    expect(botLabel({ ...base, effective_state: 'ended' }, now)).toBe('Bitti')
  })
})

describe('colour mapping', () => {
  it('maps the 8 colour indexes to the design pairs plus blue and lime, wrapping around', () => {
    expect(BOT_COLORS).toHaveLength(8)
    expect(BOT_COLORS.slice(0, 6)).toEqual([['#a6f2d3', '#17a57a'], ['#ffd9a3', '#ff7a59'], ['#dcc2ff', '#7b4dff'], ['#fff0a6', '#efa01e'], ['#ffbccd', '#e3466d'], ['#aef4ff', '#178fb8']])
    expect(botColors(6)).toEqual(['#9fd6ff', '#2f6bff'])
    expect(botColors(7)[0]).toBe('#d9f58a')
    expect(botColors(8)).toEqual(botColors(0))
    expect(botColors(-1)).toEqual(botColors(7))
    expect(new Set(BOT_COLORS.map(pair => pair.join())).size).toBe(8)
  })

  it('paints the gradient of the agent colour in the svg', () => {
    const { container } = render(<AgentBot color={3} state="idle" />)
    const stops = [...container.querySelectorAll('stop')].map(stop => stop.getAttribute('stop-color'))
    expect(stops).toEqual(['#fff0a6', '#efa01e'])
  })
})

describe('AgentBot', () => {
  const stateOf = () => screen.getByTestId('agent-bot')
  it('animates by state: working bobs fast with a pulse dot, idle bobs slowly, sleeping breathes with zz and closed eyes, done is still', () => {
    const { container, rerender } = render(<AgentBot color={0} state="working" size={64} />)
    expect(container.querySelector('svg')?.getAttribute('class')).toContain('agbot-bob-fast')
    expect(screen.getByTestId('agent-bot-pulse')).toBeInTheDocument()
    expect(container.querySelectorAll('.agbot-blink')).toHaveLength(2)
    rerender(<AgentBot color={0} state="idle" size={64} />)
    expect(container.querySelector('svg')?.getAttribute('class')).toBe('agbot-bob')
    expect(screen.queryByTestId('agent-bot-pulse')).toBeNull()
    rerender(<AgentBot color={0} state="sleeping" size={64} />)
    expect(container.querySelector('svg')?.getAttribute('class')).toBe('agbot-breathe')
    expect(screen.getByTestId('agent-bot-closed-eyes')).toBeInTheDocument()
    expect(screen.getByTestId('agent-bot-zz')).toBeInTheDocument()
    expect(container.querySelector('svg')?.getAttribute('style')).toContain('saturate(.7)')
    rerender(<AgentBot color={0} state="done" size={64} />)
    expect(container.querySelector('svg')?.getAttribute('class')).toBeFalsy()
    expect(screen.queryByTestId('agent-bot-zz')).toBeNull()
  })

  it('is static when animate is off (chat list avatar) and hides the extras at 24 px', () => {
    const { container } = render(<AgentBot color={1} state="working" size={24} animate={false} />)
    expect(stateOf()).toHaveAttribute('data-animated', 'false')
    expect(container.querySelector('svg')?.getAttribute('class')).toBeFalsy()
    expect(container.querySelector('.agbot-blink')).toBeNull()
    expect(screen.queryByTestId('agent-bot-pulse')).toBeNull()
  })

  it('respects prefers-reduced-motion: no animation classes and no zz float', () => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: (query: string) => ({ matches: query.includes('reduce'), addEventListener: () => undefined, removeEventListener: () => undefined, media: query }) })
    const { container, rerender } = render(<AgentBot color={0} state="working" size={64} />)
    expect(stateOf()).toHaveAttribute('data-animated', 'false')
    expect(container.querySelector('svg')?.getAttribute('class')).toBeFalsy()
    expect(container.querySelector('.agbot-blink')).toBeNull()
    expect(screen.getByTestId('agent-bot-pulse').getAttribute('class')).not.toContain('agbot-pulse')
    rerender(<AgentBot color={0} state="sleeping" size={64} />)
    expect(screen.getByTestId('agent-bot-zz').getAttribute('class')).not.toContain('agbot-zz')
    // Durum yine anlatılır.
    expect(container.querySelector('svg')).toHaveAttribute('aria-label', 'agent, uyuyor')
  })
})

describe('hero selection', () => {
  const fleet = () => [
    agent('w1', { effective_state: 'working' }),
    agent('y1', { effective_state: 'your_turn', state_since: minutesAgo(120) }),
    agent('y2', { effective_state: 'your_turn', state_since: minutesAgo(300) }),
    agent('n1', { effective_state: 'needs_approval', state_since: minutesAgo(5) }),
    agent('n2', { effective_state: 'needs_approval', state_since: minutesAgo(40) }),
    agent('s1', { effective_state: 'stale' }),
  ]
  const asks = new Set(fleet().filter(item => item.id.startsWith('y')).map(item => item.id))
  it('puts approvals first, then open questions, the longest waiting first in each group', () => {
    expect(waitingRank(fleet(), asks).map(item => item.id.slice(0, 2))).toEqual(['n2', 'n1', 'y2', 'y1'])
    expect(pickHero(fleet(), asks).hero?.id.slice(0, 2)).toBe('n2')
    // Onay yoksa sorusu en uzun bekleyen; işi biten agent kimseyi beklemez.
    expect(pickHero(fleet().filter(item => item.effective_state !== 'needs_approval'), new Set()).hero).toBeNull()
    expect(pickHero(fleet().filter(item => item.effective_state !== 'needs_approval'), asks).hero?.id.slice(0, 2)).toBe('y2')
  })
  it('has no hero when nobody waits', () => {
    expect(pickHero([agent('w1'), agent('s1', { effective_state: 'stale' })], asks).hero).toBeNull()
    expect(pickHero([], asks).waiting).toEqual([])
  })
  it('writes Turkish accusative suffixes for the subline', () => {
    expect([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 20, 30].map(accusative)).toEqual(["1'i", "2'yi", "3'ü", "4'ü", "5'i", "6'yı", "7'yi", "8'i", "9'u", "10'u", "20'yi", "30'u"])
  })
})

describe('AgentsPage', () => {
  const fleet = () => [
    agent('w1', { title: 'Çalışan iş', effective_state: 'working', color: 1 }),
    agent('n1', { title: 'Onay bekleyen iş', effective_state: 'needs_approval', state_since: minutesAgo(19), color: 6 }),
    agent('y1', { title: 'Sende iş', effective_state: 'your_turn', state_since: minutesAgo(90), color: 2 }),
    agent('s1', { title: 'Uyuyan iş', effective_state: 'stale', last_event_at: minutesAgo(21 * 60), color: 3 }),
    agent('e1', { title: 'Biten iş', effective_state: 'ended', state: 'ended', color: 4 }),
  ]
  const renderPage = (list: AgentSession[], extra: Partial<Parameters<typeof AgentsPage>[0]> = {}) => render(<AsksProvider ids={list.filter(item => item.effective_state === 'your_turn').map(item => item.id)}><AgentsPage agents={list} onOpen={() => undefined} now={now} {...extra} /></AsksProvider>)
  const cards = () => screen.queryAllByTestId('agents-card')

  it('renders the header, the tabs with counts, the hero and the other agents as cards', () => {
    renderPage(fleet(), { onNewChat: () => undefined })
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Agents')
    expect(screen.getByTestId('agents-subline')).toHaveTextContent("4 agent açık · 2'yi seni bekliyor")
    expect(screen.getAllByRole('tab').map(tab => tab.textContent)).toEqual(['Aktif · 4', 'Onay bekleyen · 1', 'Biten · 1'])
    expect(screen.getByRole('tab', { name: 'Aktif · 4' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByTestId('agents-new-chat')).toHaveTextContent('Yeni sohbet')
    const hero = screen.getByTestId('agents-hero')
    expect(hero).toHaveAttribute('data-agent-id', fleet()[1].id)
    expect(within(hero).getByTestId('agents-hero-state')).toHaveTextContent('Onay bekliyor · 19 dk')
    expect(within(hero).getByTestId('agents-hero-title')).toHaveTextContent('Onay bekleyen iş')
    expect(within(hero).getByTestId('agents-hero-meta')).toHaveTextContent('Claude Code · hotel · main · HOT-')
    expect(within(hero).getByRole('link', { name: /Yanıtla/ })).toHaveAttribute('href', `/agents/${fleet()[1].id}`)
    expect(screen.getByTestId('agents-grid-title')).toHaveTextContent("Diğer agent'lar · 3")
    expect(cards()).toHaveLength(3)
    expect(cards().map(card => card.getAttribute('data-state'))).toEqual(['working', 'waiting', 'sleeping'])
    expect(within(cards()[2]).getByTestId('agents-card-badge')).toHaveTextContent('Uyuyor · 21 sa')
    expect(within(cards()[0]).getByTestId('agent-bot')).toHaveAttribute('data-state', 'working')
  })

  it('shows "Agent\'lar" and no hero when nobody waits, and keeps the old filter semantics on the tabs', () => {
    renderPage(fleet().filter(item => item.effective_state === 'working' || item.effective_state === 'stale' || item.effective_state === 'ended'))
    expect(screen.queryByTestId('agents-hero')).toBeNull()
    expect(screen.getByTestId('agents-grid-title')).toHaveTextContent("Agent'lar · 2")
    expect(screen.getByTestId('agents-subline')).toHaveTextContent('hiçbiri seni beklemiyor')
    fireEvent.click(screen.getByTestId('agents-filter-ended'))
    expect(cards()).toHaveLength(1)
    expect(cards()[0]).toHaveTextContent('Biten iş')
    expect(within(cards()[0]).getByTestId('agents-card-badge')).toHaveTextContent('Bitti')
    fireEvent.click(screen.getByTestId('agents-filter-approval'))
    expect(screen.getByTestId('agents-empty')).toBeInTheDocument()
  })

  it('switches to the approval tab with the hero only, and a card opens its chat in place', () => {
    const onOpen = vi.fn()
    renderPage(fleet(), { onOpen })
    fireEvent.click(screen.getByTestId('agents-filter-approval'))
    expect(screen.getByTestId('agents-hero')).toBeInTheDocument()
    expect(cards()).toHaveLength(0)
    fireEvent.click(screen.getByTestId('agents-filter-active'))
    fireEvent.click(within(cards()[0]).getByRole('link'))
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: fleet()[0].id }))
    // Değiştirici tuşlu tık bağlantıya bırakılır.
    fireEvent.click(within(cards()[0]).getByRole('link'), { ctrlKey: true })
    expect(onOpen).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByTestId('agents-hero-reply'))
    expect(onOpen).toHaveBeenLastCalledWith(expect.objectContaining({ title: 'Onay bekleyen iş' }))
  })

  it('offers "+N daha seni bekliyor" when several wait and filters the list to them', () => {
    renderPage(fleet())
    const more = screen.getByTestId('agents-more-waiting')
    expect(more).toHaveTextContent('+1 daha seni bekliyor')
    fireEvent.click(more)
    expect(cards()).toHaveLength(1)
    expect(cards()[0]).toHaveTextContent('Sende iş')
    expect(screen.getByTestId('agents-waiting-filter')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('agents-waiting-filter'))
    expect(cards()).toHaveLength(3)
    // Tek bekleyen varsa bağlantı yok.
    cleanup()
    renderPage(fleet().filter(item => item.effective_state !== 'your_turn'))
    expect(screen.queryByTestId('agents-more-waiting')).toBeNull()
  })

  it('shows the last message bubble from the transcript excerpt and hides it when there is none', async () => {
    const load = vi.fn(async () => 'İstersen bu üç maddeyi AgentShell oturumuna iş olarak göndereyim.')
    renderPage(fleet(), { loadLastMessage: load })
    expect(await screen.findByTestId('agents-hero-bubble')).toHaveTextContent('İstersen bu üç maddeyi')
    expect(load).toHaveBeenCalledTimes(1)
    expect(load).toHaveBeenCalledWith(fleet()[1].id)
    cleanup()
    renderPage(fleet(), { loadLastMessage: async () => '' })
    await waitFor(() => expect(screen.queryByTestId('agents-hero-bubble')).toBeNull())
    cleanup()
    renderPage(fleet(), { loadLastMessage: async () => { throw new Error('yok') } })
    await act(async () => { await Promise.resolve() })
    expect(screen.queryByTestId('agents-hero-bubble')).toBeNull()
    expect(screen.getByTestId('agents-hero-title')).toBeInTheDocument()
  })

  it('keeps every old per-agent action in the card menu', () => {
    const onDetails = vi.fn(); const onLink = vi.fn(); const onUntrack = vi.fn(); const onOpen = vi.fn()
    renderPage(fleet(), { onDetails, onLink, onUntrack, onOpen })
    const id = fleet()[0].id
    fireEvent.click(screen.getByTestId(`agent-menu-${id}`))
    expect(screen.getByTestId(`agent-menu-${id}`)).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(screen.getByTestId('agent-menu-link'))
    expect(onLink).toHaveBeenCalledWith(expect.objectContaining({ id }))
    fireEvent.click(screen.getByTestId(`agent-menu-${id}`))
    fireEvent.click(screen.getByTestId('agent-menu-details'))
    expect(onDetails).toHaveBeenCalledWith(expect.objectContaining({ id }))
    fireEvent.click(screen.getByTestId(`agent-menu-${id}`))
    fireEvent.click(screen.getByTestId('agent-menu-untrack'))
    // Çalışan agent: önce sorulur (hızlı bırakma ile aynı akış).
    fireEvent.click(screen.getByTestId('untrack-confirm-ok'))
    expect(onUntrack).toHaveBeenCalledWith([expect.objectContaining({ id })], { stop: false })
    // Menü Escape ile kapanır ve kartı açmaz.
    fireEvent.click(screen.getByTestId(`agent-menu-${id}`))
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByTestId(`agent-menu-list-${id}`)).toBeNull()
    expect(onOpen).not.toHaveBeenCalled()
  })

  it('opens the chat in its app, or copies the resume command when it has no window', async () => {
    const writeText = vi.fn(async () => undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const opened = openedApps()
    const { unmount } = renderPage(fleet().map(item => ({ ...item, app: 'desktop' as const })))
    fireEvent.click(screen.getByRole('button', { name: "Claude Desktop'ta aç" }))
    expect(opened()).toEqual([`claude://resume?session=${fleet()[1].id}`])
    unmount()
    renderPage(fleet())
    fireEvent.click(screen.getByRole('button', { name: 'Devam komutunu kopyala' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(`claude --resume ${fleet()[1].id}`))
    expect(await screen.findByTestId('agents-notice')).toHaveTextContent('Panoya kopyalandı')
  })

  it('uses the responsive grid (1 column, 2 from 700 px, 3 from 1100 px) and stacks the hero under 700 px', () => {
    renderPage(fleet())
    const grid = screen.getByTestId('agents-grid').className
    expect(grid).toContain('grid-cols-1')
    expect(grid).toContain('min-[700px]:grid-cols-2')
    expect(grid).toContain('min-[1100px]:grid-cols-3')
    expect(screen.getByTestId('agents-hero').className).toContain('max-[700px]:flex-col')
  })

  it('explains an empty list and how to start tracking', () => {
    renderPage([])
    expect(screen.getByTestId('agents-empty-hint').textContent).toBe('Takip etmek istediğin sohbete /agentshell:track yaz.')
    cleanup()
    renderPage([agent('e1', { effective_state: 'ended', state: 'ended' })])
    expect(screen.getByTestId('agents-empty')).toBeInTheDocument()
    expect(screen.queryByTestId('agents-empty-hint')).toBeNull()
  })

  it('asks for the plugin first when /agentshell:track is not available', async () => {
    const onOpenPluginSettings = vi.fn()
    renderPage([], { pluginUsable: () => Promise.resolve(false), onOpenPluginSettings })
    fireEvent.click(await screen.findByTestId('agents-plugin-settings'))
    expect(onOpenPluginSettings).toHaveBeenCalledOnce()
    expect(screen.getByTestId('agents-empty-hint').textContent).toBe('Önce Claude Code eklentisini kur ya da etkinleştir, sonra yeni bir sohbete /agentshell:track yaz.')
  })

  it.each([['usable', () => Promise.resolve(true)], ['unknown', () => Promise.reject(new Error('503'))]])('keeps the plain hint when the plugin state is %s', async (_, load) => {
    const pluginUsable = vi.fn(load)
    renderPage([], { pluginUsable, onOpenPluginSettings: () => undefined })
    await act(async () => { await pluginUsable.mock.results[0].value.catch(() => undefined) })
    expect(screen.getByTestId('agents-empty-hint').textContent).toBe('Takip etmek istediğin sohbete /agentshell:track yaz.')
    expect(screen.queryByTestId('agents-plugin-settings')).toBeNull()
  })

  it('does not read the plugin state while there are agents', () => {
    const pluginUsable = vi.fn(() => Promise.resolve(false))
    renderPage(fleet(), { pluginUsable })
    expect(pluginUsable).not.toHaveBeenCalled()
  })

  it('shows the approval hero badge in orange and the your-turn badge in blue', () => {
    renderPage(fleet())
    expect(screen.getByTestId('agents-hero-badge').className).toContain('bg-orange')
    cleanup()
    renderPage(fleet().filter(item => item.effective_state !== 'needs_approval'))
    expect(screen.getByTestId('agents-hero-badge').className).toContain('0087ff')
    expect(screen.getByTestId('agents-hero-state')).toHaveTextContent('Seni bekliyor · 1 sa')
  })
})

describe('demo last message', () => {
  it('returns a plain-text excerpt of at most 220 characters', async () => {
    const demo = new DemoApi()
    const text = await demo.agentLastMessage('3f9c21ab-5d7e-4c1a-9b0e-0a1b2c3d4e5f')
    expect(text.length).toBeGreaterThan(0)
    expect(text.length).toBeLessThanOrEqual(220)
    expect(text).not.toMatch(/[`*#]/)
  })
})
