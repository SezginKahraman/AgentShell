import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DayAlarm, LoungeMember, LoungeSnapshot, WorkDay } from './types'
import { asksOf } from './waiting'
import { dayHours, placeAlarms, WorkDayView } from './workDay'

const HOUR = 3600_000
const start = new Date(2026, 11, 25).getTime()
const at = (hour: number, minute = 0, day = 25) => new Date(2026, 11, day, hour, minute).toISOString()
const now = new Date(2026, 11, 25, 10, 30).getTime()
const alarm = (patch: Partial<DayAlarm> = {}): DayAlarm => ({ id: 'a1', session_id: 's1', name: 'Freya', open: true, key: 'HOT-1', title: 'HOT-1 saatlik takip', text: 'HOT-1 saatlik takip: onaylara bak', times: [at(11, 7)], next: at(11, 7), ...patch })
const week = [21, 22, 23, 24, 25, 26, 27].map(day => ({ date: `2026-12-${day}`, alarms: day === 25 ? 3 : 0 }))
const day = (patch: Partial<WorkDay> = {}): WorkDay => ({ date: '2026-12-25', week, alarms: [alarm()], lanes: [
  { session_id: 's2', name: 'Nexo', state: 'ended', open: false, blocks: [{ key: 'HOT-2', from: at(9), to: at(9, 30) }] },
  { session_id: 's1', name: 'Freya', work_item: 'HOT-1', state: 'working', open: true, blocks: [{ key: 'HOT-1', others: ['HOT-3'], from: at(9), to: at(10, 29) }] },
], ...patch })
const member = (patch: Partial<LoungeMember> = {}): LoungeMember => ({ session_id: 's1', nickname: 'Freya', state: 'working', last_event_at: at(10), color: 0, ...patch })
const lounge = (patch: Partial<LoungeSnapshot> = {}): LoungeSnapshot => ({ messages: [], members: [member()], ...patch })
const question = { id: 7, at: at(9), kind: 'agent' as const, session_id: 's1', nickname: 'Freya', verified: true, text: 'Tag alayım mı?', color: 0, question: { options: ['Evet', 'Hayır'], status: 'open' as const } }

const show = (value: WorkDay = day(), snapshot: LoungeSnapshot = lounge()) => {
  const props = { api: { workDay: vi.fn(async (date: string) => date === value.date ? value : { ...value, date, lanes: [], alarms: [] }), answerQuestion: vi.fn(async () => undefined), actFollowUp: vi.fn(async () => undefined), addReminder: vi.fn(async (_text: string, _at: Date) => undefined), closeReminder: vi.fn(async (_id: number) => undefined), snoozeReminder: vi.fn(async (_id: number, _at: Date) => undefined) }, onShowBlocked: vi.fn(), onOpenItem: vi.fn(), onOpenChat: vi.fn(), onOpenLounge: vi.fn(), onRefresh: vi.fn() }
  const clockNow = () => now
  render(<WorkDayView {...props} lounge={snapshot} agents={[]} titleOf={key => key === 'HOT-1' ? 'Yatak tipi' : undefined} blocked={2} clockNow={clockNow} />)
  return props
}

afterEach(cleanup)

describe('day calendar', () => {
  it('says who works, what waits for the user and what rings next', async () => {
    const props = show(day(), lounge({ questions: [question] }))
    expect(await screen.findByTestId('day-headline')).toHaveTextContent('1 ajan çalışıyor, 1 konu seni bekliyor. Sıradaki hatırlatma 11:07.')
    const lanes = screen.getAllByTestId(/^lane-s/)
    expect(lanes.map(lane => lane.getAttribute('aria-label'))).toEqual(['Freya', 'Nexo'])
    expect(lanes[0]).toHaveTextContent('seni bekliyor')
    expect(lanes[0]).toHaveTextContent('HOT-1 Yatak tipi')
    expect(lanes[1]).toHaveTextContent('kapalı')
    const block = within(lanes[0]).getByTestId('day-block')
    expect(block).toHaveAttribute('data-live', 'true')
    expect(block).toHaveAccessibleName('09:00-şimdi, HOT-1 Yatak tipi, Ayrıca: HOT-3')
    fireEvent.click(block)
    expect(props.onOpenItem).toHaveBeenCalledWith('HOT-1')
    fireEvent.click(screen.getByRole('button', { name: /2 madde bloklu/ }))
    expect(props.onShowBlocked).toHaveBeenCalled()
  })

  it('answers a question in place and opens the rest where it is decided', async () => {
    const props = show(day(), lounge({ members: [member({ session_id: 's3', nickname: 'Vera', state: 'needs_approval', state_since: at(10, 20) })], questions: [question],
      follow_ups: [{ id: 4, key: 'HOT-9', question: 'log?', result: 'Karar gerekiyor', next_at: at(8), status: 'needs_user', source: 'agent' }] }))
    await screen.findByTestId('day-timetable')
    const asks = within(screen.getByTestId('day-asks'))
    expect(asks.getAllByTestId(/^ask-/).map(row => row.dataset.testid)).toEqual(['ask-approval-s3', 'ask-follow-up-4', 'ask-question-7'])
    fireEvent.click(asks.getByRole('button', { name: 'Evet' }))
    expect(props.api.answerQuestion).toHaveBeenCalledWith(7, 'Evet')
    fireEvent.click(asks.getByRole('button', { name: "Meydan'da aç" }))
    expect(props.onOpenLounge).toHaveBeenCalledWith({ kind: 'message', id: 7 })
    fireEvent.click(asks.getByRole('button', { name: 'Gördüm, kapat' }))
    expect(props.api.actFollowUp).toHaveBeenCalledWith(4, 'done')
    fireEvent.click(asks.getByRole('button', { name: 'Sohbeti aç' }))
    expect(props.onOpenChat).toHaveBeenCalledWith('s3')
  })

  it('lists reminders in order, warns about a closed conversation and shows the full text', async () => {
    const props = show(day({ alarms: [alarm(), alarm({ id: 'a2', session_id: 's2', name: 'Nexo', open: false, title: 'HOT-2 kontrol', times: [], next: at(9, 23, 28) }), alarm({ id: 'a3', title: 'Slack turu', times: [], every_minutes: 5, recurring: true })] }))
    const list = within(await screen.findByTestId('day-alarms'))
    expect(list.getAllByTestId(/^alarm-/).map(row => row.dataset.testid)).toEqual(['alarm-a1', 'alarm-a2', 'alarm-a3'])
    expect(list.getByTestId('alarm-a2')).toHaveTextContent('28 Ara Pzt 09:23')
    expect(list.getByTestId('alarm-a2')).toHaveTextContent('Sohbet kapalı, çalmaz')
    expect(list.getByTestId('alarm-a3')).toHaveTextContent("5 dk'da bir")
    fireEvent.click(list.getByTestId('alarm-a1'))
    const dialog = within(screen.getByRole('dialog'))
    expect(dialog.getByText('HOT-1 saatlik takip: onaylara bak')).toBeInTheDocument()
    fireEvent.click(dialog.getByRole('button', { name: 'Sohbeti aç' }))
    expect(props.onOpenChat).toHaveBeenCalledWith('s1')
  })

  it('shows own reminders in their own row and a rung one among what waits', async () => {
    const props = show(day({ lanes: [], alarms: [alarm({ id: 'benim-2', session_id: undefined, name: 'Sen', reminder_id: 2, title: 'ekibe dön', times: [at(15)], next: at(15) })] }), lounge({ reminders: [{ id: 1, text: 'faturayı sor', at: at(10), status: 'due' }] }))
    expect(await screen.findByTestId('lane-me')).toHaveTextContent('15:00ekibe dön')
    fireEvent.click(within(screen.getByTestId('ask-reminder-1')).getByRole('button', { name: 'Tamam' }))
    await waitFor(() => expect(props.api.closeReminder).toHaveBeenCalledWith(1))
    fireEvent.click(screen.getByTestId('alarm-benim-2'))
    expect(within(screen.getByRole('dialog', { name: 'ekibe dön' })).getByRole('button', { name: 'Vazgeç' })).toBeInTheDocument()
  })

  it('moves to another day and back to today', async () => {
    const props = show()
    await screen.findByTestId('day-timetable')
    fireEvent.click(screen.getByTestId('day-2026-12-26'))
    expect(await screen.findByTestId('day-empty')).toHaveTextContent('Bu gün için kurulmuş hatırlatma yok.')
    expect(screen.queryByTestId('day-asks')).toBeNull()
    expect(screen.getByTestId('day-headline')).toHaveTextContent('26 Aralık Cumartesi')
    fireEvent.click(screen.getByRole('button', { name: 'Sonraki hafta' }))
    await waitFor(() => expect(props.api.workDay).toHaveBeenLastCalledWith('2027-01-02', undefined))
    fireEvent.click(screen.getByRole('button', { name: 'Bugün' }))
    expect(await screen.findByTestId('day-timetable')).toBeInTheDocument()
  })

  it('puts an agent with a coming reminder above the idle ones', async () => {
    const idle = (id: string, hour: number) => ({ session_id: id, name: id, state: 'your_turn' as const, open: true, blocks: [{ from: at(hour), to: at(hour, 5) }] })
    show(day({ lanes: [idle('s5', 10), idle('s6', 9), idle('s4', 8)], alarms: [alarm({ session_id: 's4' }), alarm({ id: 'old', session_id: 's6', times: [at(9)], next: undefined })] }), lounge({ members: [] }))
    expect((await screen.findAllByTestId(/^lane-s/)).map(lane => lane.getAttribute('aria-label'))).toEqual(['s4', 's5', 's6'])
  })

  it('says so when the day cannot be read', async () => {
    const props = show()
    await screen.findByTestId('day-timetable')
    props.api.workDay.mockRejectedValueOnce(new Error('bağlantı yok'))
    fireEvent.click(screen.getByTestId('day-2026-12-24'))
    expect(await screen.findByRole('alert')).toHaveTextContent('bağlantı yok')
  })

  it('keeps the night out of the timetable until asked', () => {
    const times = [start + 1 * HOUR, start + 9 * HOUR, start + 20.5 * HOUR]
    expect(dayHours(times, start, false)).toEqual({ from: 8, to: 21, hidden: true })
    expect(dayHours(times, start, true)).toEqual({ from: 0, to: 21, hidden: false })
    expect(dayHours([], start, false)).toEqual({ from: 8, to: 19, hidden: false })
  })

  it('writes only the next ring, and only where it fits', () => {
    const position = (time: number) => (time - start) / HOUR * 40
    const hourly = alarm({ recurring: true, times: [at(9, 7), at(11, 7), at(12, 7), at(14, 7)] })
    expect(placeAlarms([hourly], position, 960, now).map(mark => [new Date(mark.at).getHours(), mark.past, mark.label])).toEqual([[9, true, ''], [11, false, 'time'], [14, false, '']]) // 12:07 yazının altında kalır
    const close = alarm({ id: 'a2', times: [at(11, 30)] })
    expect(placeAlarms([alarm(), close], position, 960, now).map(mark => mark.label)).toEqual(['', 'full'])
  })

  it('counts only what is really on the user', () => {
    expect(asksOf(null, now)).toEqual([])
    expect(asksOf(lounge({ questions: [{ ...question, question: { ...question.question, status: 'answered' } }], follow_ups: [{ id: 1, key: 'HOT-1', question: 'x', next_at: at(12), status: 'waiting', source: 'user' }] }), now)).toEqual([])
  })
})
