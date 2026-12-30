import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { demoLounge, demoLoungeMembers, demoLoungeReplies, demoPage } from './api/demoLounge'
import { buildFeed, groupMessages, loungeColors, replyTree, stepDigest } from './loungeFeed'
import { deliveryText, LoungePage, LoungeText, loungeUnread, mergeMessages, readLoungeSeen, silentText, writeLoungeSeen } from './loungePage'
import type { LoungePageProps } from './loungePage'
import { ReplyCard, replyStateText } from './loungeReplies'
import { forgetAll, keep } from './places'
import type { LoungeMessage } from './types'

const message = (id: number, patch: Partial<LoungeMessage> = {}): LoungeMessage => ({ id, at: new Date(2026, 11, 22, 10, id % 60).toISOString(), kind: 'agent', session_id: 's1', nickname: 'HızlıMartı', verified: true, text: `mesaj ${id}`, color: 1, ...patch })
const rest = () => ({ loungeDone: vi.fn(async (_before?: number): Promise<LoungeMessage[]> => []), markLoungeDone: vi.fn(async (_ids: number[], _undo?: boolean) => undefined), seeReview: vi.fn(async () => undefined), permissionText: vi.fn(async (_id: string) => 'tam komut'), decidePermission: vi.fn(async (_id: string, _allow: boolean, _onAsk?: (code: string) => void) => undefined), addReminder: vi.fn(async () => undefined), closeReminder: vi.fn(async () => undefined), snoozeReminder: vi.fn(async () => undefined), workDay: vi.fn(async (date: string) => ({ date, lanes: [], alarms: [], week: [] })), uploadFile: vi.fn(async (file: File) => `/data/files/0a1b2c3d/${file.name}`), addLoungeMember: vi.fn(async () => ({ opened: true })), loungeChats: vi.fn(async () => []), untrackAgent: vi.fn(async () => ({}) as never), answerQuestion: vi.fn(async () => undefined), chatFolders: vi.fn(async () => ({ recent: [{ name: 'hotel', path: '/p/hotel' }], projects: [{ name: 'hotel', path: '/p/hotel' }, { name: 'hotel-admin', path: '/p/hotel-admin' }], root: '/p' })), startChat: vi.fn(async () => ({ id: 'yeni-1', session: {} as never })), loungePages: vi.fn(async () => [demoPage()]), loungePage: vi.fn(async (_id: number, version?: number) => demoPage(version)), deleteLoungePage: vi.fn(async () => undefined), loungePagePDF: vi.fn(async () => ''), deleteLoungeMessage: vi.fn(async () => undefined), decideLoungeReply: vi.fn(async () => undefined), setReplyPriority: vi.fn(async () => undefined), tryNotice: vi.fn(async () => 'system' as const), setLoungeNotifications: vi.fn(async () => undefined), actFollowUp: vi.fn(async () => undefined), pauseFollowUps: vi.fn(async () => undefined) })
// settle yeni gelen isteğin tık almadığı kısa sürenin geçmesini bekler.
const settle = () => new Promise(resolve => setTimeout(resolve, 450))
// allow İzin ver'e basar; düğme hemen açıktır.
const allow = async (card: ReturnType<typeof within>) => {
  const button = card.getByRole('button', { name: 'İzin ver' })
  expect(button).toBeEnabled()
  await settle()
  fireEvent.click(button)
}
const renderPage = (patch: Partial<LoungePageProps> = {}) => {
  const props: LoungePageProps = { api: { lounge: vi.fn(async () => ({ messages: [], members: [] })), postLounge: vi.fn(async () => undefined), renameLounge: vi.fn(async () => undefined), ...rest() }, snapshot: { messages: demoLounge(), members: demoLoungeMembers() }, onOpenItem: vi.fn(), onOpenChat: vi.fn(), calendar: close => <button type="button" onClick={close}>takvim penceresi</button>, calendarHref: '/work-items?view=day', onSeen: vi.fn(), ...patch }
  return { props, ...render(<LoungePage {...props} />) }
}

describe('Meydan', () => {
  // Demo verisindeki izin görülmüş sayılır: testler sağ sütunu ajan listesiyle bulur.
  beforeEach(() => { localStorage.clear(); forgetAll(); keep('lounge-asks', ['perm-1']) })
  afterEach(cleanup)

  it('merges pages by id and lets the newer copy win', () => {
    const merged = mergeMessages([message(1), message(3, { nickname: 'Geçici' })], [message(3), message(2)])
    expect(merged.map(item => item.id)).toEqual([1, 2, 3])
    expect(merged[2].nickname).toBe('HızlıMartı')
  })

  it('drops a talk that was put away, also when it was the newest one', () => {
    expect(mergeMessages([message(1), message(2), message(3)], [message(1), message(2)], true).map(item => item.id)).toEqual([1, 2])
    expect(mergeMessages([message(1)], [], true)).toEqual([])
    expect(mergeMessages([message(5)], [message(1)]).map(item => item.id)).toEqual([1, 5])
  })

  it('starts over from the last page when it no longer touches the loaded one', () => {
    const page = Array.from({ length: 100 }, (_, index) => message(index + 500))
    expect(mergeMessages([message(1)], page)).toEqual(page)
  })

  it('counts only the answers to the user that were not on the screen', () => {
    const lounge = { messages: [message(6), message(7)], members: [], answers: [7, 5, 1] }
    expect(loungeUnread(lounge, { upTo: 1, missed: [] })).toBe(2)
    // Görülmemiş eski bir bilgi satırı, sonradan okunan cevapları saydırmaz.
    expect(loungeUnread(lounge, { upTo: 7, missed: [2] })).toBe(0)
    expect(loungeUnread(lounge, { upTo: 7, missed: [2, 5] })).toBe(1)
    expect(loungeUnread(lounge, { upTo: 0, missed: [] })).toBe(0)
    expect(loungeUnread(null, { upTo: 1, missed: [] })).toBe(0)
    // Bir pencerede görülen her yerde görülmüştür; kaydı olmayan yeni tarayıcı sunucununkini kullanır.
    expect(loungeUnread({ ...lounge, seen: { upTo: 7, missed: [7] } }, { upTo: 1, missed: [] })).toBe(1)
    expect(loungeUnread({ ...lounge, seen: { upTo: 1, missed: [] } }, { upTo: 7, missed: [7] })).toBe(1)
    expect(loungeUnread({ ...lounge, seen: { upTo: 5, missed: [5] } }, { upTo: 0, missed: [] })).toBe(2)
  })

  it('keeps what was seen and reads the old record, a single number', () => {
    expect(readLoungeSeen()).toEqual({ upTo: 0, missed: [] })
    localStorage.setItem('agentshell.lounge.seen', '7')
    expect(readLoungeSeen()).toEqual({ upTo: 7, missed: [] })
    writeLoungeSeen({ upTo: 9, missed: [8] })
    expect(readLoungeSeen()).toEqual({ upTo: 9, missed: [8] })
  })

  it('links addresses, names and item keys but never renders HTML', () => {
    const open = vi.fn()
    const { container } = render(<LoungeText text={'<img src=x> @OTS migration UTF-8 HOT-12 https://git.example.com/a javascript:alert(1)'} names={['HızlıMartı', 'OTS migration', 'OTS']} onOpenItem={open} />)
    expect(container.querySelector('img')).toBeNull()
    expect(container.querySelector('strong')?.textContent).toBe('@OTS migration')
    expect([...container.querySelectorAll('a')].map(link => link.getAttribute('href'))).toEqual(['https://git.example.com/a'])
    fireEvent.click(screen.getByRole('button', { name: 'HOT-12' }))
    expect(open).toHaveBeenCalledWith('HOT-12')
  })

  it('shows agents, the user, events and unverified names; events can be hidden', () => {
    const { props } = renderPage()
    expect(screen.getAllByTestId('lounge-event')).toHaveLength(2)
    expect(screen.getByText('Sen')).toBeTruthy()
    expect(screen.getAllByText('doğrulanmadı')).toHaveLength(1)
    expect(props.onSeen).toHaveBeenCalledWith({ upTo: 14, missed: [] })
    fireEvent.click(screen.getByLabelText('Otomatik satırlar'))
    expect(screen.queryAllByTestId('lounge-event')).toHaveLength(0)
  })

  it('lists who works on what and opens the conversation and the item', () => {
    const { props } = renderPage()
    const row = screen.getAllByTestId('lounge-member')[2]
    expect(row.textContent).toContain('OTS migration')
    expect(row.textContent).toContain('Onay bekliyor')
    fireEvent.click(within(row).getByRole('button', { name: 'OTS migration' }))
    fireEvent.click(within(row).getByRole('button', { name: 'HOT-38017' }))
    expect(props.onOpenChat).toHaveBeenCalledWith(demoLoungeMembers()[2].session_id)
    expect(props.onOpenItem).toHaveBeenCalledWith('HOT-38017')
  })

  it('opens the conversation from a name in the stream, leaves an unknown author as plain text', () => {
    const { props } = renderPage()
    const lines = screen.getAllByTestId('lounge-message').filter(line => line.dataset.kind !== 'user')
    const known = demoLounge().find(item => item.kind === 'agent' && item.session_id)!
    fireEvent.click(within(lines.find(line => line.dataset.message === String(known.id))!).getByRole('button', { name: known.nickname }))
    expect(props.onOpenChat).toHaveBeenCalledWith(known.session_id)
    const unknown = screen.getByText('doğrulanmadı').closest('[data-testid="lounge-message"]') as HTMLElement
    expect(within(unknown).queryByTitle(/sohbetini aç/)).toBeNull()
  })

  it('writes @name from a click, sends with Enter and clears the box', async () => {
    const { props } = renderPage()
    const box = screen.getByLabelText('Meydana yaz') as HTMLTextAreaElement
    fireEvent.click(within(screen.getAllByTestId('lounge-member')[1]).getByTitle('@AgentShell yaz'))
    expect(box.value).toBe('@AgentShell ')
    fireEvent.change(box, { target: { value: '@AgentShell selam' } })
    fireEvent.keyDown(box, { key: 'Enter', shiftKey: true })
    expect(props.api.postLounge).not.toHaveBeenCalled()
    fireEvent.keyDown(box, { key: 'Enter' })
    await waitFor(() => expect(box.value).toBe(''))
    expect(props.api.postLounge).toHaveBeenCalledWith('@AgentShell selam', [demoLoungeMembers()[1].session_id], undefined)
  })

  it('keeps an unfinished message for the way back, but not one that was sent meanwhile', async () => {
    const kept = { current: { text: '', replyTo: null, picked: new Map<string, string>() } }
    const { props } = renderPage({ kept })
    fireEvent.change(screen.getByLabelText('Meydana yaz'), { target: { value: 'yarım' } })
    cleanup()
    let sent = () => undefined as void
    props.api.postLounge = vi.fn(() => new Promise<never>(resolve => { sent = () => resolve(undefined as never) }))
    render(<LoungePage {...props} />)
    const box = screen.getByLabelText('Meydana yaz') as HTMLTextAreaElement
    expect(box.value).toBe('yarım')
    fireEvent.keyDown(box, { key: 'Enter' })
    cleanup()
    sent()
    await waitFor(() => expect(kept.current.text).toBe(''))
  })

  it('sends a long pasted text whole and folds it in the chat', async () => {
    const long = `@AgentShell ${'uzun inceleme notu '.repeat(400)}son`
    const { props } = renderPage({ snapshot: { messages: [{ id: 1, at: '2026-12-28T09:00:00Z', kind: 'user', nickname: '', verified: true, color: 0, text: long }], members: demoLoungeMembers() } })
    const box = screen.getByLabelText('Meydana yaz') as HTMLTextAreaElement
    expect(box.maxLength).toBe(-1)
    fireEvent.change(box, { target: { value: long } })
    expect(screen.queryByText(/karakter kaldı/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Gönder' }))
    await waitFor(() => expect(props.api.postLounge).toHaveBeenCalledWith(long, [], undefined))
    fireEvent.click(screen.getByRole('button', { name: 'Tamamını göster' }))
    expect(screen.getByRole('button', { name: 'Kısalt' })).toBeTruthy()
  })

  it('reads the chat again right after sending', async () => {
    const onRefresh = vi.fn()
    renderPage({ onRefresh })
    fireEvent.change(screen.getByLabelText('Meydana yaz'), { target: { value: 'selam' } })
    fireEvent.click(screen.getByRole('button', { name: 'Gönder' }))
    await waitFor(() => expect(onRefresh).toHaveBeenCalledTimes(1))
  })

  it('keeps the text and shows the reason when sending fails', async () => {
    renderPage({ api: { lounge: vi.fn(), postLounge: vi.fn(async () => { throw new Error('sunucu kapalı') }), renameLounge: vi.fn(), ...rest() } })
    const box = screen.getByLabelText('Meydana yaz') as HTMLTextAreaElement
    fireEvent.change(box, { target: { value: 'selam' } })
    fireEvent.click(screen.getByRole('button', { name: 'Gönder' }))
    expect((await screen.findByRole('alert')).textContent).toBe('sunucu kapalı')
    expect(box.value).toBe('selam')
  })

  it('says that a message is not a permission while the agent waits in its permission dialog', () => {
    const members = [{ ...demoLoungeMembers()[0], session_id: 's9', nickname: 'Freya', state: 'needs_approval' as const, approval: { tool: 'Bash', place: 'web' as const } }]
    const { props } = renderPage({ snapshot: { messages: [message(1, { kind: 'user', text: '@Freya evet', to: ['Freya'], seen_by: [] }), message(2, { kind: 'user', text: '@Freya gördün', to: ['Freya'], seen_by: ['Freya'] })], members } })
    expect(screen.getAllByTestId('blocked-note')).toHaveLength(1)
    expect(screen.getByTestId('blocked-note')).toHaveTextContent('Buraya yazdığın izin sayılmaz')
    fireEvent.click(within(screen.getByTestId('blocked-note')).getByRole('button', { name: 'Sohbeti aç' }))
    expect(props.onOpenChat).toHaveBeenCalledWith('s9')
  })

  it('loads older messages before the first one', async () => {
    const full = Array.from({ length: 100 }, (_, index) => message(index + 11))
    const lounge = vi.fn(async () => ({ messages: [message(10, { text: 'en eski' })], members: [] }))
    renderPage({ snapshot: { messages: full, members: [] }, api: { lounge, postLounge: vi.fn(), renameLounge: vi.fn(), ...rest() } })
    fireEvent.click(screen.getByRole('button', { name: 'Daha eski mesajlar' }))
    expect(await screen.findByText('en eski')).toBeTruthy()
    expect(lounge).toHaveBeenCalledWith(11)
    expect(screen.queryByRole('button', { name: 'Daha eski mesajlar' })).toBeNull()
  })

  // Yüz satırlık ekranda rolle aramak yavaştır: düğme metninden bulunur.
  const missedAnswer = (lounge: () => Promise<{ messages: LoungeMessage[]; members: [] }>) => {
    writeLoungeSeen({ upTo: 110, missed: [5] })
    return renderPage({ snapshot: { messages: Array.from({ length: 100 }, (_, index) => message(index + 11)), members: [], answers: [5] }, api: { lounge: vi.fn(lounge), postLounge: vi.fn(), renameLounge: vi.fn(), ...rest() } })
  }

  it('opens older pages until an unseen answer is there', async () => {
    const { props } = missedAnswer(async () => ({ messages: [message(4), message(5)], members: [] }))
    expect(await screen.findByText('mesaj 5')).toBeTruthy()
    expect(props.api.lounge).toHaveBeenCalledTimes(1)
    expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 110, missed: [5] })
    fireEvent.click(screen.getByText('HızlıMartı yazdı'))
    expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 110, missed: [] })
  })

  it('does not repeat an older page that could not be read', async () => {
    const { props } = missedAnswer(async () => { throw new Error('okunamadı') })
    expect(await screen.findByText('okunamadı')).toBeTruthy()
    expect(props.api.lounge).toHaveBeenCalledTimes(1)
  })

  it('does not count a window as seen while the user is in another one', () => {
    const focus = vi.spyOn(document, 'hasFocus').mockReturnValue(false)
    try {
      const first = [message(1)]
      const { props, rerender } = renderPage({ snapshot: { messages: first, members: [] } })
      const stream = screen.getByTestId('lounge-stream')
      const box = (top: number, bottom: number) => () => ({ top, bottom, height: bottom - top }) as DOMRect
      stream.getBoundingClientRect = box(0, 200)
      rerender(<LoungePage {...props} snapshot={{ messages: [...first, message(2)], members: [] }} />)
      screen.getAllByTestId('lounge-message').forEach(line => { line.getBoundingClientRect = box(10, 50) })
      fireEvent.scroll(stream)
      expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 2, missed: [2] })
      focus.mockReturnValue(true)
      fireEvent.focus(window)
      expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 2, missed: [] })
    } finally { focus.mockRestore() }
  })

  it('drops the button of a message that was seen in another window', () => {
    const first = [message(1), message(2)]
    const { props, rerender } = renderPage({ snapshot: { messages: first, members: [] } })
    const stream = screen.getByTestId('lounge-stream')
    Object.defineProperties(stream, { scrollHeight: { value: 1000, configurable: true }, clientHeight: { value: 200, configurable: true } })
    stream.scrollTop = 100
    fireEvent.scroll(stream)
    const messages = [...first, message(3), message(4)]
    rerender(<LoungePage {...props} snapshot={{ messages, members: [] }} />)
    expect(screen.getByRole('button', { name: '2 yeni mesaj' })).toBeTruthy()
    rerender(<LoungePage {...props} snapshot={{ messages, members: [], seen: { upTo: 4, missed: [4] } }} />)
    expect(screen.getByRole('button', { name: 'HızlıMartı yazdı' })).toBeTruthy()
    expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 4, missed: [4] })
    rerender(<LoungePage {...props} snapshot={{ messages, members: [], seen: { upTo: 4, missed: [] } }} />)
    expect(screen.queryByRole('button', { name: /yazdı|yeni mesaj/ })).toBeNull()
  })

  it('can load older pages again after a gap longer than a page', async () => {
    const page = (from: number) => Array.from({ length: 100 }, (_, index) => message(index + from))
    const lounge = vi.fn(async () => ({ messages: [message(10)], members: [] }))
    const { props, rerender } = renderPage({ snapshot: { messages: page(11), members: [] }, api: { lounge, postLounge: vi.fn(), renameLounge: vi.fn(), ...rest() } })
    fireEvent.click(screen.getByText('Daha eski mesajlar'))
    await waitFor(() => expect(screen.queryByText('Daha eski mesajlar')).toBeNull())
    rerender(<LoungePage {...props} snapshot={{ messages: page(300), members: [], answers: [250] }} />)
    await waitFor(() => expect(lounge).toHaveBeenLastCalledWith(300))
  })

  it('leads through the messages that were not on the screen, one by one', () => {
    const first = [message(1), message(2)]
    const { props, rerender } = renderPage({ snapshot: { messages: first, members: [] } })
    const stream = screen.getByTestId('lounge-stream')
    Object.defineProperties(stream, { scrollHeight: { value: 1000, configurable: true }, clientHeight: { value: 200, configurable: true } })
    stream.scrollTop = 100
    fireEvent.scroll(stream)
    rerender(<LoungePage {...props} snapshot={{ messages: [...first, message(3), message(4), message(5, { kind: 'user', session_id: undefined })], members: [] }} />)
    expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 5, missed: [3, 4] })
    const marked = () => screen.getAllByTestId('lounge-message').filter(line => line.className.includes('bg-amber-soft')).map(line => line.dataset.message)
    fireEvent.click(screen.getByRole('button', { name: '2 yeni mesaj' }))
    expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 5, missed: [4] })
    expect(marked()).toEqual(['3'])
    fireEvent.click(screen.getByRole('button', { name: 'HızlıMartı yazdı' }))
    expect(marked()).toEqual(['4'])
    expect(props.onSeen).toHaveBeenLastCalledWith({ upTo: 5, missed: [] })
    expect(screen.queryByRole('button', { name: /yazdı|yeni mesaj/ })).toBeNull()
  })

  it('says who got the message and who has to be woken', () => {
    const to = (patch: Partial<LoungeMessage>) => deliveryText(message(1, { kind: 'user', at: new Date().toISOString(), ...patch }), new Set(['Boşta']))
    expect(to({})).toContain('çalışan ajanlar bir sonraki adımında görecek')
    expect(to({ seen_by: ['VCC'] })).toBe('Herkese · gören: VCC · boştakiler çalışınca görecek, hemen gerekiyorsa adıyla yaz')
    expect(to({ seen_by: ['VCC', 'Boşta'] })).toBe('Herkese · gören: VCC, Boşta')
    expect(to({ to: ['VCC', 'Boşta'], seen_by: ['VCC'] })).toBe('İletildi: VCC · Boşta boşta, birazdan uyandırılacak')
    expect(to({ to: ['Boşta'], wake: { Boşta: 'ringing' } })).toBe('Boşta uyandırılıyor')
    expect(to({ to: ['Boşta'], wake: { Boşta: 'closed' } })).toBe('Boşta sohbeti kapalı, açıp yazınca görecek')
    expect(to({ to: ['Boşta'], wake: { Boşta: 'failed' } })).toContain('uyandırılamadı')
    expect(to({ to: ['VCC'], at: new Date(Date.now() - 25 * 3600_000).toISOString() })).toBe('Süresi doldu, iletilmeyecek')
    expect(to({ to: ['VCC'] })).toBe('VCC bir sonraki adımında görecek')
  })

  it('marks only the name in the box, also in lower case', () => {
    renderPage({ snapshot: { messages: [], members: demoLoungeMembers().slice(0, 2).map((member, index) => ({ ...member, nickname: ['Freya', 'Işık'][index] })), questions: [] } })
    const box = screen.getByLabelText('Meydana yaz')
    const marks = () => [...box.parentElement!.querySelectorAll('mark')].map(mark => mark.textContent)
    fireEvent.change(box, { target: { value: '@freya vcc yeni token girdim' } })
    expect(marks()).toEqual(['@freya'])
    fireEvent.change(box, { target: { value: '@isik bak' } })
    expect(marks()).toEqual(['@isik'])
    fireEvent.change(box, { target: { value: '@yok böyle biri' } })
    expect(marks()).toEqual([])
  })

  it('shows both texts of a stopped message', () => {
    const question = message(5, { text: 'Yine de gönderilsin mi?', question: { options: ['Gönderme', 'Yine de gönder'], status: 'open' }, block: { earlier: 'ilk metin', now: 'ikinci metin' } })
    renderPage({ snapshot: { messages: [], members: [], questions: [question] } })
    fireEvent.click(screen.getByRole('button', { name: '1 soru' }))
    expect(screen.getByTestId('question-actions-5')).toHaveTextContent('Giden mesajilk metinDurdurulan mesajikinci metin')
  })

  it('answers a question once, from the list or in the chat', async () => {
    const question = message(5, { text: 'Base master mı?', question: { options: ['Evet', 'Hayır'], status: 'open' } })
    const { props, rerender } = renderPage({ onRefresh: vi.fn(), snapshot: { messages: [question], members: [], questions: [question] } })
    fireEvent.click(screen.getByRole('button', { name: '1 soru' }))
    const card = within(screen.getByTestId('question-5'))
    fireEvent.click(card.getByRole('button', { name: 'Evet' }))
    expect(props.api.answerQuestion).toHaveBeenCalledWith(5, 'Evet')
    expect(card.getByText('Cevabın: Evet')).toBeInTheDocument()
    expect(card.queryByRole('button', { name: 'Evet' })).toBeNull()
    await waitFor(() => expect(props.onRefresh).toHaveBeenCalled())
    rerender(<LoungePage {...props} snapshot={{ messages: [{ ...question, question: { options: ['Evet', 'Hayır'], status: 'answered', answer: 'Evet' } }], members: [], questions: [] }} />)
    expect(screen.queryByRole('tab', { name: /Sorular/ })).toBeNull()
    expect(within(screen.getByTestId('lounge-message')).getByText('Cevabın: Evet')).toBeInTheDocument()
  })

  it('does not let a double click answer the next question', () => {
    const ask = (id: number) => message(id, { question: { options: ['Evet'], status: 'open' } })
    const { props, rerender } = renderPage({ snapshot: { messages: [], members: [], questions: [ask(5), ask(6)] } })
    fireEvent.click(screen.getByRole('button', { name: '2 soru' }))
    fireEvent.click(within(screen.getByTestId('question-5')).getByRole('button', { name: 'Evet' }))
    rerender(<LoungePage {...props} snapshot={{ messages: [], members: [], questions: [ask(6)] }} />)
    fireEvent.click(within(screen.getByTestId('question-6')).getByRole('button', { name: 'Evet' }))
    expect(props.api.answerQuestion).toHaveBeenCalledTimes(1)
  })

  it('takes a written answer and gives the buttons back when it is refused', async () => {
    const question = message(5, { question: { options: ['Evet'], status: 'open' } })
    const { props } = renderPage({ snapshot: { messages: [question], members: [] } })
    vi.mocked(props.api.answerQuestion).mockRejectedValueOnce(new Error('bu soru artık açık değil'))
    fireEvent.click(screen.getByRole('button', { name: 'Yaz' }))
    fireEvent.change(screen.getByLabelText('Cevabın'), { target: { value: 'Yarın bakarız' } })
    fireEvent.click(screen.getByRole('button', { name: 'Cevabı gönder' }))
    expect(props.api.answerQuestion).toHaveBeenCalledWith(5, 'Yarın bakarız')
    expect(await screen.findByRole('alert')).toHaveTextContent('artık açık değil')
    expect(screen.getByLabelText('Cevabın')).toHaveValue('Yarın bakarız')
  })

  it('addresses every agent with @all and sums up who has seen it', () => {
    const { props } = renderPage()
    fireEvent.click(screen.getByRole('button', { name: '@all · hepsine yaz' }))
    const box = screen.getByLabelText('Meydana yaz')
    expect(box).toHaveValue('@all ')
    fireEvent.change(box, { target: { value: '@all durum ne?' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    expect(props.api.postLounge).toHaveBeenCalledWith('@all durum ne?', [], undefined)
    const to = (patch: Partial<LoungeMessage>) => deliveryText(message(1, { kind: 'user', text: '@all durum ne?', at: new Date().toISOString(), to: ['A', 'B', 'C'], ...patch }), new Set(['B', 'C']))
    expect(to({ seen_by: ['A'], wake: { B: 'ringing', C: 'closed' } })).toBe('Bütün ajanlara (3) · gören: A · 1 ajan birazdan görecek · 1 sohbet kapalı, açılınca görecek')
    expect(to({ seen_by: ['A', 'B', 'C'] })).toBe('Bütün ajanlara (3) · hepsi gördü')
  })

  it('lists who waits for a permission, for what, and where to give it', () => {
    const base = { ...demoLoungeMembers()[0], state: 'needs_approval' as const, state_since: new Date().toISOString() }
    const { props } = renderPage({ snapshot: { messages: [message(1)], members: [
      { ...base, session_id: 'kod', nickname: 'Kod', approval: { tool: 'Bash', detail: 'Servisi başlat', place: 'vscode' } },
      { ...base, session_id: 'panel', nickname: 'Panel', approval: { tool: 'mcp__weg-jira__jira_search', place: 'web' } },
      { ...base, session_id: 'diger', nickname: 'Diğer', approval: {} },
      { ...base, session_id: 'soru', nickname: 'Soru', approval: { tool: 'AskUserQuestion', place: 'vscode' } },
      { ...base, session_id: 'masaustu', nickname: 'Masaüstü', approval: { tool: 'Edit', place: 'desktop' } },
    ] } })
    const tab = screen.getByRole('tab', { name: /İzinler/ })
    expect(tab).toHaveAttribute('aria-selected', 'true') // yeni izin gelince bölme kendiliğinden açılır
    fireEvent.click(screen.getByRole('tab', { name: /Kim ne yapıyor/ }))
    expect(tab).toHaveClass('ask-blink') // başka sekmedeyken yanıp söner
    fireEvent.click(screen.getByRole('button', { name: /5 izin: Kod \+4/ }))
    expect(tab).toHaveAttribute('aria-selected', 'true')
    expect(tab).not.toHaveClass('ask-blink')
    const row = (id: string) => within(screen.getByTestId(`approval-${id}`))
    expect(screen.getByTestId('approval-kod')).toHaveTextContent('Bash için izin istiyor')
    expect(row('kod').getByText('Servisi başlat')).toBeInTheDocument()
    expect(row('kod').getByText(/panele ulaşmadı/)).toBeInTheDocument()
    expect(screen.getByTestId('approval-soru')).toHaveTextContent('Sana soru sordu')
    expect(row('kod').getByRole('button', { name: "VS Code'da gör" })).toBeInTheDocument()
    expect(row('masaustu').getByRole('button', { name: "Claude Desktop'ta gör" })).toBeInTheDocument()
    expect(screen.getByTestId('approval-panel')).toHaveTextContent('jira_search için izin istiyor')
    fireEvent.click(row('panel').getByRole('button', { name: 'Sohbeti aç' }))
    expect(props.onOpenChat).toHaveBeenCalledWith('panel')
    expect(row('diger').queryByRole('button', { name: /izin ver/i })).toBeNull()
  })

  it('opens the permissions for a new request, returns to the old tab and never hides a half written text', () => {
    const base = { ...demoLoungeMembers()[0], state: 'needs_approval' as const }
    const snapshot = (...ids: string[]) => ({ messages: [message(1)], members: [ids.length ? { ...base, approval: { tool: 'Bash', place: 'vscode' as const, requests: ids.map(id => ({ id, tool: 'Bash', text: `ls ${id}` })) } } : { ...base, state: 'working' as const }] })
    const { props, rerender } = renderPage({ snapshot: snapshot() })
    const show = (...ids: string[]) => rerender(<LoungePage {...props} snapshot={snapshot(...ids)} />)
    expect(screen.queryByTestId('approval-inbox')).toBeNull()
    show('a')
    expect(screen.getByTestId('approval-inbox')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('tab', { name: /Kim ne yapıyor/ }))
    show('a')
    expect(screen.queryByTestId('approval-inbox')).toBeNull() // aynı istek yeniden açmaz
    show('a', 'b')
    expect(screen.getByTestId('approval-inbox')).toBeInTheDocument()
    show()
    expect(screen.queryByTestId('approval-inbox')).toBeNull()
    expect(screen.getByTestId('lounge-member')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('reminder-strip'))
    const box = screen.getByLabelText('Bana hatırlat')
    fireEvent.change(box, { target: { value: '15:00 ekibe dön' } })
    show('c')
    expect(screen.queryByTestId('approval-inbox')).toBeNull()
    expect(screen.getByLabelText('Bana hatırlat')).toHaveValue('15:00 ekibe dön')
    expect(screen.getByRole('button', { name: /1 izin/ })).toHaveClass('ask-blink')
  })

  it('ignores a click that lands on the next request because the one above was answered elsewhere', async () => {
    const base = { ...demoLoungeMembers()[0], state: 'needs_approval' as const }
    const snapshot = (...ids: string[]) => ({ messages: [message(1)], members: [{ ...base, approval: { tool: 'Bash', place: 'vscode' as const, requests: ids.map(id => ({ id, tool: 'Bash', text: `ls ${id}` })) } }] })
    const { props, rerender } = renderPage({ snapshot: snapshot('a', 'b') })
    await settle()
    rerender(<LoungePage {...props} snapshot={snapshot('b')} />)
    fireEvent.click(screen.getByRole('button', { name: 'İzin ver' }))
    expect(props.api.decidePermission).not.toHaveBeenCalled()
    await allow(within(screen.getByTestId('permission-request')))
    expect(props.api.decidePermission).toHaveBeenCalledWith('b', true, expect.any(Function))
  })

  it('gives the turn to the next request after an answer and leaves the one being read alone', async () => {
    const base = { ...demoLoungeMembers()[0], state: 'needs_approval' as const }
    const snapshot = (...ids: string[]) => ({ messages: [message(1)], members: [{ ...base, approval: { tool: 'Bash', place: 'vscode' as const, requests: ids.map(id => ({ id, tool: 'Bash', text: `ls ${id}` })) } }] })
    const { props, rerender } = renderPage({ snapshot: snapshot('a', 'b', 'c') })
    const show = (...ids: string[]) => rerender(<LoungePage {...props} snapshot={snapshot(...ids)} />)
    const cards = () => screen.getAllByTestId('permission-request'), turn = () => cards().filter(card => card.hasAttribute('aria-current')).map(card => card.querySelector('pre')!.textContent)
    expect(turn()).toEqual(['ls a'])
    show('b', 'c')
    expect(turn()).toEqual(['ls b'])
    expect(within(cards()[0]).getByRole('button', { name: 'İzin ver' })).toHaveClass('ask-ready')
    show('b', 'd') // başka yerden cevaplanan istek sırayı değiştirmez, ama liste kaydığı için hemen ardından gelen tık sayılmaz
    expect(turn()).toEqual(['ls b'])
    fireEvent.click(within(cards()[0]).getByRole('button', { name: 'Reddet' }))
    expect(props.api.decidePermission).not.toHaveBeenCalled()
    show('b', 'd', 'e')
    await allow(within(cards()[1])) // sırası gelmeyen buradan cevaplandı: onun yerine gelen sırada
    show('b', 'e')
    expect(turn()).toEqual(['ls e'])
    show('b')
    expect(turn()).toEqual(['ls b'])
  })

  it('answers a permission dialog of VS Code from the page', async () => {
    const ask = (id: string, patch = {}) => ({ id, tool: 'Bash', note: 'Testleri koşar', text: `go test ./${id}`, ...patch })
    const members = [{ ...demoLoungeMembers()[0], session_id: 'kod', nickname: 'Kod', state: 'needs_approval' as const, approval: { tool: 'Bash', detail: 'Testleri koşar', place: 'vscode' as const, requests: [ask('p1', { stopped: true, dir: '/Users/dev/projects/hotel' }), ask('p2'), ask('p3', { hidden: 'Tamamı buraya sığmadı.' }), ask('p4', { text: Array.from({ length: 30 }, (_, i) => `satır ${i}`).join('\n') })] } }]
    const { props } = renderPage({ onRefresh: vi.fn(), snapshot: { messages: [message(1, { kind: 'user', text: '@Kod evet', to: ['Kod'], seen_by: [] })], members } })
    expect(within(screen.getByTestId('blocked-note')).getAllByTestId('permission-request')).toHaveLength(4)
    fireEvent.click(screen.getByRole('button', { name: /1 izin: Kod/ }))
    const cards = within(screen.getByTestId('approval-kod')).getAllByTestId('permission-request').map(card => within(card))
    expect(cards[0].getByText('go test ./p1')).toBeInTheDocument()
    expect(cards[0].getByText(/otomatik kontrolü bunu durdurdu/)).toBeInTheDocument()
    expect(cards[1].queryByText(/otomatik kontrolü/)).toBeNull()
    expect(cards[0].getByText('Klasör: ~/projects/hotel')).toBeInTheDocument()
    await allow(cards[0])
    await waitFor(() => expect(props.onRefresh).toHaveBeenCalled())
    await settle()
    fireEvent.click(cards[1].getByRole('button', { name: 'Reddet' }))
    expect(vi.mocked(props.api.decidePermission).mock.calls.map(call => call.slice(0, 2))).toEqual([['p1', true], ['p2', false]])
    // Üç düğme her istekte vardır; kısaltılan ya da maskelenen komut istenince tam görünür.
    for (const card of cards) for (const name of ['İzin ver', 'Reddet', "VS Code'da gör"]) expect(card.getByRole('button', { name })).toBeInTheDocument()
    expect(cards[0].queryByRole('button', { name: 'Tamamını göster' })).toBeNull()
    fireEvent.click(cards[2].getByRole('button', { name: 'Tamamını göster' }))
    expect(await cards[2].findByText('tam komut')).toBeInTheDocument()
    expect(vi.mocked(props.api.permissionText).mock.calls.map(call => call[0])).toEqual(['p3'])
    expect(cards[3].queryByText(/satır 29/)).toBeNull()
    fireEvent.click(cards[3].getByRole('button', { name: 'Tamamını göster' }))
    expect(cards[3].getByText(/satır 29/)).toBeInTheDocument()
    fireEvent.click(cards[3].getByRole('button', { name: 'Kısalt' }))
    expect(cards[3].queryByText(/satır 29/)).toBeNull()
  })

  it('shows the code to compare while the Mac asks about this browser', async () => {
    let finish = () => undefined as void
    const members = [{ ...demoLoungeMembers()[0], session_id: 'kod', nickname: 'Kod', state: 'needs_approval' as const, approval: { tool: 'Bash', place: 'vscode' as const, requests: [{ id: 'p1', tool: 'Bash', text: 'ls' }] } }]
    renderPage({ api: { lounge: vi.fn(), postLounge: vi.fn(), renameLounge: vi.fn(), ...rest(), decidePermission: vi.fn((_id: string, _allow: boolean, onAsk?: (code: string) => void) => { onAsk?.('4F2A91'); return new Promise<undefined>(resolve => { finish = () => resolve(undefined) }) }) }, snapshot: { messages: [message(1)], members } })
    fireEvent.click(screen.getByRole('button', { name: /1 izin: Kod/ }))
    const card = within(screen.getByTestId('permission-request'))
    await allow(card)
    expect(await card.findByRole('status')).toHaveTextContent('Orada 4F2A91 yazıyorsa')
    finish()
    await waitFor(() => expect(card.queryByRole('status')).toBeNull())
  })

  it('shows why a permission could not be given', async () => {
    const members = [{ ...demoLoungeMembers()[0], session_id: 'kod', nickname: 'Kod', state: 'needs_approval' as const, approval: { tool: 'Bash', place: 'vscode' as const, requests: [{ id: 'p1', tool: 'Bash', text: 'ls' }] } }]
    renderPage({ api: { lounge: vi.fn(), postLounge: vi.fn(), renameLounge: vi.fn(), ...rest(), decidePermission: vi.fn(async () => { throw new Error('bu izin isteği kapanmış') }) }, snapshot: { messages: [message(1)], members } })
    fireEvent.click(screen.getByRole('button', { name: /1 izin: Kod/ }))
    await allow(within(screen.getByTestId('permission-request')))
    expect(await screen.findByRole('alert')).toHaveTextContent('bu izin isteği kapanmış')
  })

  it('shows @all as its own label while writing and in the chat', () => {
    renderPage({ snapshot: { messages: [message(1, { text: '@all toplanalım, @allah değil, a@all.com değil' })], members: demoLoungeMembers() } })
    expect(screen.getAllByTestId('tag-all').map(tag => tag.textContent)).toEqual(['@all'])
    fireEvent.change(screen.getByLabelText('Meydana yaz'), { target: { value: 'selam @herkes ve @AgentShell' } })
    expect([...document.querySelectorAll('mark')].map(mark => mark.textContent)).toEqual(['@herkes', '@AgentShell'])
    expect(screen.getByText('3 ajana gidecek, boştakiler uyanacak.')).toBeInTheDocument()
  })

  it('does not list an agent that only finished its turn as waiting for the user', () => {
    renderPage({ snapshot: { messages: [message(1)], members: demoLoungeMembers().map(member => ({ ...member, state: 'your_turn' })) } })
    expect(screen.queryByTestId('lounge-waiting')).toBeNull()
  })

  it('opens a filled window when the message asks for a new agent, and starts it only on the click', async () => {
    const { props } = renderPage()
    const box = screen.getByLabelText('Meydana yaz')
    fireEvent.change(box, { target: { value: 'HOT-38017 testleri için yeni bir agent lazım' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    const dialog = within(await screen.findByRole('dialog', { name: 'Yeni ajan açılsın mı?' }))
    await waitFor(() => expect(dialog.getByTestId('new-chat-folder')).toHaveValue('/p'))
    expect((dialog.getByTestId('new-chat-prompt') as HTMLTextAreaElement).value).toContain('HOT-38017 testleri için yeni bir agent lazım')
    expect(props.api.postLounge).not.toHaveBeenCalled()
    expect(props.api.startChat).not.toHaveBeenCalled()
    fireEvent.click(dialog.getByRole('button', { name: 'Başlat' }))
    await waitFor(() => expect(props.api.startChat).toHaveBeenCalledWith(expect.objectContaining({ cwd: '/p', work_item: 'HOT-38017' })))
    fireEvent.click(await screen.findByRole('button', { name: 'Sohbetini aç' }))
    expect(props.onOpenChat).toHaveBeenCalledWith('yeni-1')
    expect(box).toHaveValue('')
  })

  it('can still send that text as a plain message', async () => {
    const { props } = renderPage()
    const box = screen.getByLabelText('Meydana yaz')
    fireEvent.change(box, { target: { value: 'yarın yeni ajan açarız' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    fireEvent.click(await screen.findByRole('button', { name: 'Yalnız mesaj gönder' }))
    await waitFor(() => expect(props.api.postLounge).toHaveBeenCalledWith('yarın yeni ajan açarız', [], undefined))
    expect(props.api.startChat).not.toHaveBeenCalled()
  })

  it('renames an agent, resets with an empty name and leaves it alone on Escape', () => {
    const { props } = renderPage()
    const edit = (value: string, key: string) => {
      fireEvent.click(screen.getByRole('button', { name: 'AgentShell adını değiştir' }))
      const box = screen.getByLabelText('Ajanın adı')
      fireEvent.change(box, { target: { value } })
      if (key === 'Enter') fireEvent.submit(box); else fireEvent.keyDown(box, { key })
    }
    edit('Kabuk', 'Escape')
    expect(props.api.renameLounge).not.toHaveBeenCalled()
    edit('Kabuk', 'Enter')
    edit('  ', 'Enter')
    expect(vi.mocked(props.api.renameLounge).mock.calls.map(call => call[1])).toEqual(['Kabuk', ''])
  })

  it('folds repeated steps of one agent into one line and leaves the rest alone', () => {
    const step = (id: number, patch: Partial<LoungeMessage>) => message(id, { kind: 'event', event_kind: 'jira_transition', text: 'Jira geçişi yapıldı', ...patch })
    const groups = groupMessages([step(1, { work_item: 'HOT-1' }), step(2, { work_item: 'HOT-2' }), step(3, { event_kind: 'deploy', text: 'Deploy', work_item: 'HOT-9' }), step(4, { event_kind: 'deploy', text: 'Deploy', work_item: 'HOT-9' }), step(5, { event_kind: 'tag', text: 'Tag v1' }), step(6, { event_kind: 'tag', text: 'Tag v2' }), message(7)])
    expect(groups.map(group => group.ids)).toEqual([[1, 2], [3, 4], [5], [6], [7]])
    expect(groups[0].text).toBe('Jira geçişi yapıldı (2 kez) · HOT-1, HOT-2')
    expect(groups[1].text).toBe('Deploy (2 kez) · HOT-9')
  })

  it('puts answers under their question, keeps the talk where it started and gathers the steps between talks', () => {
    const step = (id: number, patch: Partial<LoungeMessage> = {}) => message(id, { kind: 'event', event_kind: 'deploy', text: 'Deploy', ...patch })
    const list = [message(1, { kind: 'user', session_id: undefined }), step(2), step(3, { event_kind: 'jira_transition' }), step(4, { event_kind: 'item_update' }), step(5), message(6, { reply_to: 1, session_id: 's2' }), message(7), message(8, { reply_to: 6 })]
    const shape = (blocks: ReturnType<typeof buildFeed>) => blocks.map(block => block.kind === 'talk' ? [block.root.id, ...block.replies.map(item => item.id)] : block.items.map(item => `s${item.id}`))
    expect(shape(buildFeed(list))).toEqual([[1, 6, 8], ['s2', 's3', 's5'], [7]])
    expect(shape(buildFeed(list, { steps: false }))).toEqual([[1, 6, 8], [7]])
    expect(shape(buildFeed(list, { flat: true }))).toEqual([[1], ['s2'], ['s3'], ['s4'], ['s5'], [6], [7], [8]])
    expect(stepDigest(list.filter(item => item.kind === 'event' && item.event_kind !== 'item_update')).map(row => row.text)).toEqual(['2 deploy, 1 Jira geçişi'])
  })

  it('nests an answer to an answer one level deeper', () => {
    const list = [message(1, { kind: 'user', session_id: undefined, text: 'soru' }), message(2, { reply_to: 1, session_id: 's2', text: 'cevap' }), message(3, { reply_to: 1, session_id: 's3', text: 'öteki' }), message(4, { reply_to: 2, text: 'cevaba cevap' }), message(5, { reply_to: 4, session_id: 's2', text: 'üçüncü' })]
    const shape = (nodes: ReturnType<typeof replyTree>): unknown[] => nodes.map(node => [node.item.id, ...shape(node.children)])
    expect(shape(replyTree(list[0], list.slice(1)))).toEqual([[2, [4, [5]]], [3]])
    renderPage({ snapshot: { messages: list, members: [] } })
    const depth = (text: string) => { let count = 0; for (let node = screen.getByText(text).parentElement; node; node = node.parentElement) if (node.dataset.testid === 'lounge-branch') count++; return count }
    expect(['soru', 'cevap', 'öteki', 'cevaba cevap', 'üçüncü'].map(depth)).toEqual([0, 1, 1, 2, 3])
  })

  it('keeps an answer whose question is not loaded as its own talk', () => {
    expect(buildFeed([message(9, { reply_to: 3 })])).toMatchObject([{ kind: 'talk', root: { id: 9 }, replies: [] }])
  })

  it('gives agents with the same colour different ones, and the same agent one colour everywhere', () => {
    const members = demoLoungeMembers().map((member, index) => ({ ...member, color: 1, session_id: `m${index}` }))
    const colorOf = loungeColors(members, [message(1, { session_id: 'x', color: 1 })])
    const colors = [...members, message(1, { session_id: 'x', color: 1 })].map(item => colorOf(item).text)
    expect(new Set(colors).size).toBe(4)
    expect(colorOf(message(5, { session_id: 'm0', color: 1 })).text).toBe(colors[0])
  })

  it('keeps the colour of agents on screen when a new one with the same colour joins', () => {
    const kept = new Map<string, number>(), old = message(1, { session_id: 'm5', color: 0 }), fresh = message(2, { session_id: 'm1', color: 0 })
    const before = loungeColors([], [old], kept)(old).text
    const colorOf = loungeColors([], [fresh, old], kept)
    expect(colorOf(old).text).toBe(before)
    expect(colorOf(fresh).text).not.toBe(before)
  })

  it('leaves an old question in its day and dates the answer that came later', () => {
    const at = (date: number, minute: number) => new Date(2026, 11, date, 10, minute).toISOString()
    renderPage({ snapshot: { messages: [message(1, { at: at(20, 0), text: 'eski soru' }), message(2, { at: at(22, 1), text: 'ayrı not' }), message(3, { at: at(22, 2), reply_to: 1, session_id: 's2', nickname: 'VCC', text: 'yeni cevap' })], members: [] } })
    const lines = screen.getAllByTestId('lounge-message')
    expect(lines.map(line => line.textContent?.match(/eski soru|ayrı not|yeni cevap/)?.[0])).toEqual(['eski soru', 'yeni cevap', 'ayrı not'])
    expect(lines[1].textContent).toContain('22 Ara')
  })

  it('keeps an opened step line open when older steps join it', () => {
    const steps = [3, 4].map(id => message(id, { kind: 'event', event_kind: 'tag', text: `adım ${id}` }))
    const { props, rerender } = renderPage({ snapshot: { messages: steps, members: [] } })
    fireEvent.click(within(screen.getByTestId('lounge-steps')).getByRole('button'))
    rerender(<LoungePage {...props} snapshot={{ messages: [message(2, { kind: 'event', event_kind: 'deploy', text: 'adım 2' }), ...steps], members: [] }} />)
    expect(screen.getAllByTestId('lounge-event')).toHaveLength(3)
  })

  it('folds many steps into one line that opens, and shows the item record on the agent card', () => {
    const steps = [1, 2, 3].map(id => message(id, { kind: 'event', event_kind: id === 3 ? 'tag' : 'deploy', text: `adım ${id}` }))
    renderPage({ snapshot: { messages: steps, members: demoLoungeMembers() } })
    expect(screen.queryAllByTestId('lounge-event')).toHaveLength(0)
    fireEvent.click(within(screen.getByTestId('lounge-steps')).getByRole('button'))
    expect(screen.getAllByTestId('lounge-event')).toHaveLength(3)
    const note = screen.getByTestId('lounge-member-note')
    expect(note.textContent).toContain('Stage testinde.')
    expect(note.textContent).not.toContain('prod tag')
    fireEvent.click(within(note).getByRole('button'))
    expect(note.textContent).toContain('prod tag')
  })

  it('finds a record line by search although the chat does not show it', () => {
    renderPage()
    expect(screen.getByTestId('lounge-stream').textContent).not.toContain('Migration hazır, onay bekliyor')
    fireEvent.change(screen.getByLabelText('Sohbette ara'), { target: { value: 'migration hazır, onay' } })
    expect(screen.getByTestId('lounge-event').textContent).toContain('Migration hazır, onay bekliyor')
  })

  it('tells how long a working agent has been silent', () => {
    const now = Date.parse('2026-12-22T12:00:00Z')
    expect(silentText({ state: 'working', last_event_at: '2026-12-22T11:55:00Z' }, now)).toBe('')
    expect(silentText({ state: 'working', last_event_at: '2026-12-22T11:32:00Z' }, now)).toContain('28 dk')
    expect(silentText({ state: 'your_turn', last_event_at: '2026-12-22T09:00:00Z' }, now)).toBe('')
  })

  it('searches, replies to the clicked message and deletes a line', async () => {
    const { props } = renderPage()
    fireEvent.change(screen.getByLabelText('Sohbette ara'), { target: { value: 'KENAR ÇUBUĞU' } })
    expect(screen.getAllByTestId('lounge-message')).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: 'AgentShell mesajını yanıtla' }))
    const box = screen.getByLabelText('Meydana yaz')
    fireEvent.change(box, { target: { value: 'süper' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    await waitFor(() => expect(props.api.postLounge).toHaveBeenCalledWith('süper', [], 4))
    fireEvent.click(screen.getByRole('button', { name: 'Satırı sil' }))
    await waitFor(() => expect(props.api.deleteLoungeMessage).toHaveBeenCalledWith(4))
  })

  it('collects everything that waits for the user in one row, Slack as a count', () => {
    const { props } = renderPage({ snapshot: { messages: demoLounge(), members: demoLoungeMembers(), replies: demoLoungeReplies() }, waitingItems: [{ key: 'HOT-9', title: 'Başlık', reason: 'İki onay gerekiyor' }] })
    const rows = within(screen.getByTestId('lounge-waiting')).getAllByRole('listitem').map(row => row.textContent)
    expect(rows[0]).toContain('1 izin: OTS migration')
    expect(rows[1]).toBe('1 Slack cevabı')
    expect(rows[2]).toBe('HOT-9İki onay gerekiyor')
    fireEvent.click(screen.getByText('HOT-9'))
    expect(props.onOpenItem).toHaveBeenCalledWith('HOT-9')
  })

  it('opens a Slack answer in a window from the inbox, and keeps the edit when the window closes', () => {
    const [ready] = demoLoungeReplies()
    const other = { ...ready, id: 9, person: 'Başka biri' }
    renderPage({ snapshot: { messages: demoLounge(), members: [], replies: [ready, other] } })
    const dialog = screen.getByTestId('lounge-replies'), shown = (id: number) => !screen.getByTestId(`reply-card-${id}`).closest('.hidden')
    const row = () => screen.getByTestId('inbox-1')
    expect(shown(1)).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: '2 Slack cevabı' }))
    expect(within(screen.getByTestId('reply-inbox')).getAllByRole('listitem').map(item => item.querySelector('strong')?.textContent)).toEqual(['Başka biri', 'Ürün ekibi'])
    expect(row()).toHaveTextContent('Yatak tipi seçimi ne zaman canlıda olur?')
    fireEvent.click(row())
    expect([shown(1), shown(9)]).toEqual([true, false])
    const box = () => within(screen.getByTestId('reply-card-1')).getByLabelText(/için cevap/) as HTMLTextAreaElement
    fireEvent.change(box(), { target: { value: 'yarım kalan düzeltme' } })
    fireEvent.click(within(screen.getByTestId('reply-card-1')).getByRole('button', { name: 'Düzelttir' }))
    fireEvent.keyDown(screen.getByLabelText('Ne değişsin?'), { key: 'Escape' })
    expect(shown(1)).toBe(true) // ilk Esc yalnız not kutusunu kapatır
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(shown(1)).toBe(false)
    fireEvent.click(row())
    expect(box().value).toBe('yarım kalan düzeltme')
  })

  it('keeps moving and closed answers in the inbox without asking the user for them', () => {
    const [ready] = demoLoungeReplies()
    const at = new Date().toISOString()
    renderPage({ snapshot: { messages: demoLounge(), members: [], replies: [{ ...ready, id: 2, status: 'drafting', draft: '', updated_at: at }, { ...ready, id: 3, status: 'sending', updated_at: at }, { ...ready, id: 4, status: 'sent' }] } })
    expect(screen.queryByTestId('lounge-waiting')).toBeNull()
    fireEvent.click(screen.getByRole('tab', { name: /Slack/ }))
    expect(screen.getByTestId('inbox-3')).toHaveTextContent('gönderiliyor')
    expect(screen.getByTestId('inbox-2')).toHaveTextContent('taslak hazırlanıyor')
    expect(screen.queryByTestId('inbox-4')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Kapananlar (1)' }))
    const shown = (id: number) => !screen.getByTestId(`reply-card-${id}`).closest('.hidden')
    expect([shown(2), shown(3), shown(4)]).toEqual([false, false, true])
  })

  it('goes from one waiting answer to the next inside the window', () => {
    const [ready] = demoLoungeReplies()
    renderPage({ snapshot: { messages: demoLounge(), members: [], replies: [{ ...ready, id: 5, person: 'Beş' }, { ...ready, id: 7, person: 'Yedi' }, { ...ready, id: 6, status: 'drafting' }] } })
    fireEvent.click(screen.getByRole('tab', { name: /Slack/ }))
    fireEvent.click(screen.getByTestId('inbox-7'))
    fireEvent.click(screen.getByRole('button', { name: 'Sıradaki: Beş' }))
    expect(screen.getByRole('button', { name: 'Sıradaki: Yedi' })).toBeInTheDocument()
  })

  it('sorts the inbox by priority, then newest first', () => {
    const [ready] = demoLoungeReplies()
    renderPage({ snapshot: { messages: demoLounge(), members: [], replies: [{ ...ready, id: 1, priority: 'low' }, { ...ready, id: 2 }, { ...ready, id: 3, priority: 'high' }, { ...ready, id: 4, priority: 'medium' }, { ...ready, id: 5, status: 'drafting', priority: 'high' }] } })
    fireEvent.click(screen.getByRole('button', { name: /4 Slack cevabı\s*1 yüksek/ }))
    expect(screen.getAllByTestId(/^inbox-\d/).map(row => row.dataset.testid)).toEqual(['inbox-3', 'inbox-4', 'inbox-2', 'inbox-1', 'inbox-5'])
    expect(screen.getAllByTestId('inbox-group').map(row => row.textContent)).toEqual(['Yüksek1', 'Orta2', 'Düşük1', 'Ajanda1'])
  })

  it('opens the next card after a decision, closed for a moment', async () => {
    const [ready] = demoLoungeReplies()
    const refresh = vi.fn()
    const { props, rerender } = renderPage({ onRefresh: refresh, snapshot: { messages: demoLounge(), members: [], replies: [{ ...ready, id: 1, person: 'Bir', priority: 'low' }, { ...ready, id: 2, person: 'İki', priority: 'high' }] } })
    fireEvent.click(screen.getByRole('tab', { name: /Slack/ }))
    fireEvent.click(screen.getByTestId('inbox-2'))
    const approve = (id: number) => within(screen.getByTestId(`reply-card-${id}`)).getByRole('button', { name: /Onayla ve gönder|önce oku/ })
    fireEvent.click(approve(2))
    await waitFor(() => expect(screen.getByTestId('reply-card-1').closest('.hidden')).toBeNull())
    expect(screen.getByRole('status')).toHaveTextContent('İki: onaylandı, gönderiliyor')
    expect(screen.getByRole('heading', { name: 'Sıradaki cevap: Bir' })).toBeInTheDocument()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(approve(1)).toHaveTextContent('Yeni cevap, önce oku')
    // Çift tık, okunmamış kartı onaylamaz.
    fireEvent.click(approve(1))
    expect(props.api.decideLoungeReply).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(approve(1)).toBeEnabled(), { timeout: 2500 })
    // Önceki kartın sonucu gelince şerit de değişir.
    const replies = (status: 'sent' | 'failed') => [{ ...ready, id: 1, person: 'Bir' }, { ...ready, id: 2, person: 'İki', status }]
    rerender(<LoungePage {...props} snapshot={{ messages: demoLounge(), members: [], replies: replies('sent') }} />)
    expect(screen.getByRole('status')).toHaveTextContent("İki: Slack'e gönderildi")
    rerender(<LoungePage {...props} snapshot={{ messages: demoLounge(), members: [], replies: replies('failed') }} />)
    expect(screen.getByRole('status')).toHaveTextContent('İki: gönderilemedi')
  })

  it('approves the open card with Cmd+Enter, but not while the key is held', async () => {
    const [ready] = demoLoungeReplies()
    const { props } = renderPage({ snapshot: { messages: demoLounge(), members: [], replies: [ready] } })
    fireEvent.keyDown(document.body, { key: 'Enter', metaKey: true }) // pencere kapalı
    fireEvent.click(screen.getByRole('tab', { name: /Slack/ }))
    fireEvent.click(screen.getByTestId('inbox-1'))
    fireEvent.keyDown(document.body, { key: 'Enter', metaKey: true, repeat: true })
    expect(props.api.decideLoungeReply).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, { key: 'Enter', metaKey: true })
    await waitFor(() => expect(props.api.decideLoungeReply).toHaveBeenCalledTimes(1))
  })

  it('stays on the card when the decision is refused', async () => {
    const [ready] = demoLoungeReplies()
    const { props } = renderPage({ snapshot: { messages: demoLounge(), members: [], replies: [ready, { ...ready, id: 9 }] } })
    vi.mocked(props.api.decideLoungeReply).mockRejectedValueOnce(new Error('kart bu arada değişti'))
    fireEvent.click(screen.getByRole('tab', { name: /Slack/ }))
    fireEvent.click(screen.getByTestId('inbox-1'))
    fireEvent.click(within(screen.getByTestId('reply-card-1')).getByRole('button', { name: 'Onayla ve gönder' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('değişti')
    expect(screen.getByTestId('reply-card-1').closest('.hidden')).toBeNull()
  })

  it('closes the window after the last decision', async () => {
    const [ready] = demoLoungeReplies()
    renderPage({ snapshot: { messages: demoLounge(), members: [], replies: [ready] } })
    fireEvent.click(screen.getByRole('tab', { name: /Slack/ }))
    fireEvent.click(screen.getByTestId('inbox-1'))
    fireEvent.click(within(screen.getByTestId('reply-card-1')).getByRole('button', { name: 'Cevap verme' }))
    await waitFor(() => expect(screen.getByTestId('reply-card-1').closest('.hidden')).not.toBeNull())
  })

  it('opens the card or marks the message that a notification points to', () => {
    const shownTarget = vi.fn()
    const [ready] = demoLoungeReplies()
    const { props, rerender } = renderPage({ target: { kind: 'reply', id: 1 }, onTargetShown: shownTarget, snapshot: { messages: demoLounge(), members: [], replies: [ready] } })
    expect(screen.getByTestId('reply-card-1').closest('.hidden')).toBeNull()
    expect(shownTarget).toHaveBeenCalled()
    rerender(<LoungePage {...props} target={{ kind: 'message', id: 9 }} />)
    expect(document.querySelector('[data-message="9"]')).toHaveClass('bg-amber-soft')
  })

  it('opens older pages until the wanted message is there', async () => {
    const [base] = demoLounge(), at = (id: number) => ({ ...base, id, text: `mesaj ${id}`, reply_to: undefined })
    const span = (from: number) => Array.from({ length: 100 }, (_, index) => at(from + index))
    const lounge = vi.fn(async (before?: number) => ({ messages: span(before! - 100), members: [], mac_notifications: false }))
    const shownTarget = vi.fn()
    renderPage({ api: { ...rest(), lounge } as never, target: { kind: 'message', id: 150 }, onTargetShown: shownTarget, snapshot: { messages: span(301), members: [] } })
    await waitFor(() => expect(document.querySelector('[data-message="150"]')).toHaveClass('bg-amber-soft'))
    expect(lounge.mock.calls.map(([before]) => before)).toEqual([301, 201])
    expect(shownTarget).toHaveBeenCalledTimes(1)
  })

  it('gives up the wanted message when an older page cannot be read', async () => {
    const [base] = demoLounge(), messages = Array.from({ length: 100 }, (_, index) => ({ ...base, id: 301 + index, reply_to: undefined }))
    const lounge = vi.fn(async () => { throw new Error('Sunucuya ulaşılamadı') }), shownTarget = vi.fn()
    renderPage({ api: { ...rest(), lounge } as never, target: { kind: 'message', id: 150 }, onTargetShown: shownTarget, snapshot: { messages, members: [] } })
    await waitFor(() => expect(shownTarget).toHaveBeenCalledTimes(1))
    expect(lounge).toHaveBeenCalledTimes(1)
    expect(screen.getByText('Sunucuya ulaşılamadı')).toBeInTheDocument()
  })

  it('reads the list again before saying that the card of a notification is gone', () => {
    const refresh = vi.fn(), [ready] = demoLoungeReplies()
    const empty = () => ({ messages: [], members: [], replies: [] })
    const { props, rerender } = renderPage({ target: { kind: 'reply', id: 1 }, onRefresh: refresh, snapshot: empty() })
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('alert')).toBeNull()
    rerender(<LoungePage {...props} snapshot={{ ...empty(), replies: [ready] }} />)
    expect(screen.getByTestId('reply-card-1').closest('.hidden')).toBeNull() // hiç mesaj yokken de açılır
    rerender(<LoungePage {...props} target={{ kind: 'reply', id: 99 }} snapshot={empty()} />)
    rerender(<LoungePage {...props} target={{ kind: 'reply', id: 99 }} snapshot={empty()} />)
    expect(screen.getByRole('alert')).toHaveTextContent('artık yok')
  })

  it('sends a test notification and says who showed it', async () => {
    renderPage({ snapshot: { messages: demoLounge(), members: [], mac_notifications: true } })
    fireEvent.click(screen.getByRole('button', { name: 'Dene' }))
    expect(await screen.findByRole('status')).toHaveTextContent('tıklayınca bir şey açmaz')
  })

  it('sends a pasted image as a file line and shows it in the message', async () => {
    const { props } = renderPage()
    const box = screen.getByLabelText('Meydana yaz')
    fireEvent.change(box, { target: { value: 'şuna bak' } })
    fireEvent.paste(box, { clipboardData: { files: [new File(['x'], 'image.png', { type: 'image/png' })], getData: () => '' } })
    expect(screen.getByRole('button', { name: 'Gönder' })).toBeDisabled() // yükleme bitmeden gitmez
    await waitFor(() => expect(screen.getByRole('button', { name: 'Gönder' })).toBeEnabled())
    fireEvent.keyDown(box, { key: 'Enter' })
    await waitFor(() => expect(props.api.postLounge).toHaveBeenCalledWith('şuna bak\nEkli dosya: /data/files/0a1b2c3d/image.png', [], undefined))
    await waitFor(() => expect(screen.queryByTestId('attachment')).toBeNull())
  })

  it('keeps an attached file while the user visits another page', async () => {
    const kept = { current: { text: '', replyTo: null, picked: new Map() } }
    const first = renderPage({ kept })
    fireEvent.change(screen.getByTestId('attach-input'), { target: { files: [new File(['x'], 'rapor.pdf')] } })
    await waitFor(() => expect(screen.getByRole('button', { name: 'Gönder' })).toBeEnabled())
    first.unmount()
    renderPage({ kept })
    expect(screen.getByTestId('attachment')).toHaveTextContent('rapor.pdf')
  })

  it('finds a message by the name of its file but not by the hidden path', () => {
    renderPage({ snapshot: { messages: [message(1, { kind: 'user', text: 'bak\nEkli dosya: /Users/u/.agentshell/files/0a1b2c3d/rapor.pdf' })], members: [] } })
    const search = screen.getByLabelText('Sohbette ara')
    fireEvent.change(search, { target: { value: 'rapor' } })
    expect(screen.getAllByTestId('lounge-message')).toHaveLength(1)
    fireEvent.change(search, { target: { value: 'agentshell' } })
    expect(screen.queryByTestId('lounge-message')).toBeNull()
  })

  it('hands the files to the new agent instead of quoting their path', async () => {
    const { props } = renderPage()
    fireEvent.change(screen.getByTestId('attach-input'), { target: { files: [new File(['x'], 'rapor.pdf')] } })
    fireEvent.change(screen.getByLabelText('Meydana yaz'), { target: { value: 'hotel için yeni agent aç' } })
    await waitFor(() => expect(screen.getByRole('button', { name: 'Gönder' })).toBeEnabled())
    fireEvent.click(screen.getByRole('button', { name: 'Gönder' }))
    const dialog = await screen.findByTestId('new-chat-dialog')
    expect((within(dialog).getByTestId('new-chat-prompt') as HTMLTextAreaElement).value).not.toContain('/data/files')
    await waitFor(() => expect(within(dialog).getByTestId('new-chat-folder')).toHaveValue('/p/hotel'))
    // Pencere kutunun dosyalarını paylaşır: orada çıkarılan dosya hiçbir yoldan gitmez, eklenen gider.
    fireEvent.click(within(dialog).getByRole('button', { name: 'rapor.pdf dosyasını çıkar' }))
    expect(screen.queryByTestId('attachment')).toBeNull()
    fireEvent.change(within(dialog).getByTestId('attach-input'), { target: { files: [new File(['x'], 'tablo.csv')] } })
    await waitFor(() => expect(within(dialog).getByTestId('new-chat-submit')).toBeEnabled())
    fireEvent.click(within(dialog).getByTestId('new-chat-submit'))
    await waitFor(() => expect(props.api.startChat).toHaveBeenCalledWith(expect.objectContaining({ prompt: expect.stringMatching(/\nEkli dosya: \/data\/files\/0a1b2c3d\/tablo\.csv$/) })))
    await waitFor(() => expect(screen.queryByTestId('attachment')).toBeNull())
  })
})

describe('ReplyCard', () => {
  afterEach(cleanup)
  const show = (patch = {}) => {
    const api = { decideLoungeReply: vi.fn(async () => undefined), setReplyPriority: vi.fn(async () => undefined), uploadFile: vi.fn(async (file: File) => `/data/files/0a1b2c3d/${file.name}`) }
    const reply = { ...demoLoungeReplies()[0], ...patch }
    return { api, reply, ...render(<ReplyCard reply={reply} api={api} onOpenItem={vi.fn()} />) }
  }

  it('sends exactly the text in the box, only after the click', async () => {
    const { api, reply } = show()
    const box = screen.getByRole('textbox')
    fireEvent.change(box, { target: { value: 'Yarın 11 gibi canlıda.' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    expect(api.decideLoungeReply).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Onayla ve gönder' }))
    await waitFor(() => expect(api.decideLoungeReply).toHaveBeenCalledWith(1, 'approve', { seen: reply.updated_at, known: 0, text: 'Yarın 11 gibi canlıda.' }))
    // İkinci tık ikinci karar değildir; kart yenilenene dek düğmeler kapalıdır.
    fireEvent.click(screen.getByRole('button', { name: 'Onayla ve gönder' }))
    expect(api.decideLoungeReply).toHaveBeenCalledTimes(1)
  })

  it('closes a withdrawn card with its reason and without buttons', () => {
    show({ status: 'withdrawn', note: 'sürüm canlıya çıktı' })
    expect(screen.getByTestId('reply-state')).toHaveTextContent('Vazgeçildi, gönderilmedi: sürüm canlıya çıktı')
    expect(screen.queryByRole('button', { name: /gönder|Cevap verme|Düzelttir/i })).toBeNull()
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('shows what was already written there and sends only knowingly', async () => {
    const at = new Date(2026, 11, 24, 14, 18).toISOString()
    const { api, reply } = show({ recent: [{ id: 3, at, by: 'Ödeme', text: 'Selam' }, { id: 7, at, by: 'VCC', text: 'Yeni anahtarı girdik' }] })
    expect(screen.getByTestId('reply-recent')).toHaveTextContent('14:18, VCC: Yeni anahtarı girdik')
    expect(screen.queryByRole('button', { name: 'Onayla ve gönder' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Yine de gönder' }))
    await waitFor(() => expect(api.decideLoungeReply).toHaveBeenCalledWith(1, 'approve', { seen: reply.updated_at, known: 7, text: reply.draft }))
  })

  it('asks what to change before sending it back', async () => {
    const { api, reply } = show()
    fireEvent.click(screen.getByRole('button', { name: 'Düzelttir' }))
    expect(api.decideLoungeReply).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText('Ne değişsin?'), { target: { value: 'daha kısa' } })
    fireEvent.click(screen.getByRole('button', { name: 'Ajana yolla' }))
    await waitFor(() => expect(api.decideLoungeReply).toHaveBeenCalledWith(1, 'revise', { seen: reply.updated_at, note: 'daha kısa', text: reply.draft }))
  })

  it('sends a pasted picture along with what to change', async () => {
    const { api, reply } = show()
    fireEvent.click(screen.getByRole('button', { name: 'Düzelttir' }))
    fireEvent.paste(screen.getByLabelText('Ne değişsin?'), { clipboardData: { files: [new File(['x'], 'image.png')], getData: () => '' } })
    await screen.findByRole('button', { name: 'image.png görselini büyüt' })
    fireEvent.change(screen.getByLabelText('Ne değişsin?'), { target: { value: 'buna göre yaz' } })
    fireEvent.keyDown(screen.getByLabelText('Ne değişsin?'), { key: 'Enter' })
    await waitFor(() => expect(api.decideLoungeReply).toHaveBeenCalledWith(1, 'revise', { seen: reply.updated_at, note: 'buna göre yaz\nEkli dosya: /data/files/0a1b2c3d/image.png', text: reply.draft }))
    cleanup()
    show({ status: 'revise', note: 'buna göre yaz\nEkli dosya: /data/files/0a1b2c3d/image.png' })
    expect(screen.getByTestId('reply-state')).toHaveTextContent('Düzeltme istedin: buna göre yaz · image.png')
  })

  it('lets the user change the priority', () => {
    const { api } = show()
    const select = screen.getByLabelText('Öncelik')
    expect(select).toHaveValue('medium')
    fireEvent.change(select, { target: { value: 'high' } })
    expect(api.setReplyPriority).toHaveBeenCalledWith(1, 'high')
  })

  it('keeps an edited text when the agent writes a new draft, and offers the new one', () => {
    const { reply, api, rerender } = show()
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'benim metnim' } })
    rerender(<ReplyCard reply={{ ...reply, draft: 'ajanın yeni metni' }} api={api} onOpenItem={vi.fn()} />)
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('benim metnim')
    fireEvent.click(screen.getByText('Ajan yeni taslak yazdı, onu göster'))
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('ajanın yeni metni')
  })

  it('stays one line while the agent drafts, and opens when the user wants to write', () => {
    show({ status: 'drafting', draft: '' })
    expect(screen.queryByRole('textbox')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Kendim yazayım' }))
    expect(screen.getByRole('textbox')).toBeTruthy()
  })

  it('closes the approve button for a moment when a new draft replaces the unread one', async () => {
    const { api, reply, rerender } = show()
    rerender(<ReplyCard reply={{ ...reply, draft: 'okunmamış metin', updated_at: new Date().toISOString() }} api={api} onOpenItem={vi.fn()} />)
    const approve = screen.getByRole('button', { name: 'Yeni taslak geldi, oku' })
    expect(approve).toHaveProperty('disabled', true)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Onayla ve gönder' })).toHaveProperty('disabled', false), { timeout: 2500 })
  })

  it('warns when nobody collects an approved answer and lets the user take it back', async () => {
    const old = new Date(Date.now() - 3 * 60_000).toISOString()
    const { api } = show({ status: 'approved', updated_at: old })
    expect(screen.getByTestId('reply-state').textContent).toContain('Slack ajanı almadı')
    fireEvent.click(screen.getByRole('button', { name: 'Göndermekten vazgeç' }))
    await waitFor(() => expect(api.decideLoungeReply).toHaveBeenCalledWith(1, 'reject', { seen: old }))
  })

  it('reads the card again when the decision was refused, and opens the buttons', async () => {
    const onRefused = vi.fn()
    const reply = demoLoungeReplies()[0]
    render(<ReplyCard reply={reply} api={{ decideLoungeReply: vi.fn(async () => { throw new Error('kart bu arada değişti') }), setReplyPriority: vi.fn(), uploadFile: vi.fn() }} onRefused={onRefused} onOpenItem={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Onayla ve gönder' }))
    expect((await screen.findByRole('alert')).textContent).toContain('değişti')
    expect(onRefused).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('button', { name: 'Onayla ve gönder' })).toHaveProperty('disabled', false)
  })

  it('has no buttons while sending, and warns when the result never came', () => {
    const { reply } = show({ status: 'sending', updated_at: new Date().toISOString() })
    expect(screen.queryByRole('button', { name: /gönder/ })).toBeNull()
    expect(replyStateText({ ...reply, updated_at: new Date(Date.now() - 11 * 60_000).toISOString() })).toContain("Slack'e bak")
  })
})
