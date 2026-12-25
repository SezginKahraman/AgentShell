import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LoungeReminders } from './reminders'
import type { DayAlarm, FollowUp, MyReminder } from './types'

const at = (hour: number, minute = 0, day = 25) => new Date(2026, 11, day, hour, minute).toISOString()
const now = Date.parse(at(10, 30))
const alarm = (patch: Partial<DayAlarm> = {}): DayAlarm => ({ id: 'a1', session_id: 's1', name: 'Freya', open: true, key: 'HOT-1', title: 'HOT-1 saatlik takip', text: 'HOT-1 saatlik takip: onaylara bak', recurring: true, times: [at(11, 7), at(12, 7), at(13, 7)], next: at(11, 7), ...patch })
const result: FollowUp = { id: 4, key: 'HOT-9', question: 'log temiz mi', result: '15 satış gitmiş, bilinçli mi?', next_at: at(8), status: 'needs_user', source: 'agent' }
const alarms = [
  alarm(),
  alarm({ id: 'takip-7', name: undefined, session_id: undefined, title: 'cron koştu mu', recurring: false, follow_up_id: 7, times: [], next: at(9, 30, 26) }),
  alarm({ id: 'a2', session_id: 's2', name: 'Nexo', open: false, title: 'HOT-2 kontrol', recurring: false, times: [], next: at(9, 23, 28) }),
  alarm({ id: 'a3', title: 'Slack turu', times: [], every_minutes: 5 }),
]

const waiting: FollowUp = { ...result, id: 7, key: 'HOT-7', question: 'cron koştu mu', result: undefined, status: 'waiting', next_at: at(9, 30, 26) }

const show = async (open: boolean, list = alarms, paused = false, mine: MyReminder[] = []) => {
  vi.useFakeTimers({ now, toFake: ['Date'] })
  const props = { api: { workDay: vi.fn(async (date: string) => ({ date, lanes: [], week: [], alarms: list })), actFollowUp: vi.fn(async () => undefined), addReminder: vi.fn(async (_text: string, _at: Date) => undefined), closeReminder: vi.fn(async (_id: number) => undefined), snoozeReminder: vi.fn(async (_id: number, _at: Date) => undefined) }, onPause: vi.fn(), onOpen: vi.fn(), calendarHref: '/work-items?view=day', onOpenCalendar: vi.fn(), onClose: vi.fn(), onOpenItem: vi.fn(), onOpenChat: vi.fn(), onChanged: vi.fn() }
  render(<LoungeReminders {...props} open={open} followUps={[result, waiting]} mine={mine} notices={false} paused={paused} />)
  await act(async () => undefined)
  return props
}

afterEach(() => { cleanup(); vi.useRealTimers() })

describe('reminder strip', () => {
  it('says what rings next and draws the rest of the day', async () => {
    const props = await show(false)
    const strip = screen.getByRole('button', { name: 'Hatırlatmaları aç' })
    expect(strip).toHaveTextContent('11:07HOT-1 saatlik takip1 bekliyor')
    expect(screen.getByTestId('rest-of-day').querySelectorAll('.bg-blue')).toHaveLength(3)
    fireEvent.click(strip)
    expect(props.onOpen).toHaveBeenCalled()
  })

  it('skips a reminder that will not ring', async () => {
    await show(false, [alarm({ open: false })], true)
    expect(screen.getByTestId('reminder-strip')).toHaveTextContent('Kurulu hatırlatma yok1 bekliyorduraklatıldı')
    expect(screen.queryByTestId('rest-of-day')).toBeNull()
  })
})

describe('reminder agenda', () => {
  it('groups by day, warns about a closed conversation and keeps watches apart', async () => {
    await show(true)
    const agenda = screen.getByTestId('reminder-agenda')
    expect([...agenda.querySelectorAll('h3')].map(title => title.textContent)).toEqual(['Bugün', 'Yarın', '28 Aralık Pazartesi', 'Sürekli nöbet'])
    expect(screen.getByTestId('agenda-a1')).toHaveTextContent('11:07HOT-1 saatlik takipFreya, her saat')
    expect(screen.getByTestId('agenda-a2')).toHaveTextContent('Sohbet kapalı, çalmaz')
    expect(screen.getByTestId('agenda-a3')).toHaveTextContent("Freya, 5 dk'da bir")
  })

  it('says why a follow-up will not ring while the checks are paused', async () => {
    await show(true, alarms.map(item => item.follow_up_id ? { ...item, open: false } : item), true)
    expect(screen.getByTestId('agenda-takip-7')).toHaveTextContent('Takip saatleri duraklatıldı, çalmaz')
  })

  it('opens a waiting result with its actions and closes it', async () => {
    const props = await show(true)
    fireEvent.click(screen.getByTestId('agenda-result-4'))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Gördüm, kapat' }))
    await waitFor(() => expect(props.onChanged).toHaveBeenCalled())
    expect(props.api.actFollowUp).toHaveBeenCalledWith(4, 'done')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('opens a follow-up with its own actions and an agent reminder with its text', async () => {
    const props = await show(true)
    fireEvent.click(screen.getByTestId('agenda-takip-7'))
    expect(within(screen.getByRole('dialog', { name: 'HOT-7 takip saati' })).getByRole('button', { name: 'Vazgeç' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Hatırlatmayı kapat' }))
    fireEvent.click(screen.getByTestId('agenda-a1'))
    expect(screen.getByRole('dialog')).toHaveTextContent('onaylara bak')
    fireEvent.click(screen.getByRole('button', { name: 'Sohbeti aç' }))
    expect(props.onOpenChat).toHaveBeenCalledWith('s1')
  })

  it('pauses follow-ups, opens the calendar and goes back', async () => {
    const props = await show(true)
    fireEvent.click(screen.getByLabelText('Takip saatlerine kendiliğinden bak'))
    expect(props.onPause).toHaveBeenCalledWith(true)
    const link = screen.getByRole('link', { name: 'Takvimi aç' })
    expect(link).toHaveAttribute('href', '/work-items?view=day')
    fireEvent.click(link, { metaKey: true })
    expect(props.onOpenCalendar).not.toHaveBeenCalled()
    fireEvent.click(link)
    expect(props.onOpenCalendar).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole('button', { name: 'Ajan listesine dön' }))
    expect(props.onClose).toHaveBeenCalled()
  })
})

describe('own reminders', () => {
  const type = (text: string) => fireEvent.change(screen.getByLabelText('Bana hatırlat'), { target: { value: text } })

  it('reads the time from the sentence, shows it and sets the reminder', async () => {
    const props = await show(true)
    type('15:00 ekibe dön')
    expect(screen.getByRole('status')).toHaveTextContent('15:00 ekibe dön')
    expect(screen.getByText(/Bildirimler kapalı/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Hatırlatmayı kur' }))
    await waitFor(() => expect(props.api.addReminder).toHaveBeenCalledWith('ekibe dön', new Date(at(15))))
    expect(props.onChanged).toHaveBeenCalled()
    expect(screen.getByLabelText('Bana hatırlat')).toHaveValue('')
  })

  it('offers times when the sentence has none and keeps the text when saving fails', async () => {
    const props = await show(true)
    props.api.addReminder.mockRejectedValueOnce(new Error('bağlantı yok'))
    type('faturayı sor')
    expect(screen.getByRole('button', { name: 'Hatırlatmayı kur' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: '1 saat' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('bağlantı yok')
    expect(props.api.addReminder).toHaveBeenCalledWith('faturayı sor', new Date(at(11, 30)))
    expect(screen.getByLabelText('Bana hatırlat')).toHaveValue('faturayı sor')
  })

  it('keeps a rung reminder on top until it is closed or moved', async () => {
    const props = await show(true, [], false, [{ id: 3, text: 'ekibe dön', at: at(10), status: 'due' }, { id: 4, text: 'sonra', at: at(18), status: 'waiting' }])
    const card = within(screen.getByTestId('agenda-due-3'))
    fireEvent.click(card.getByRole('button', { name: '30 dk' }))
    await waitFor(() => expect(props.api.snoozeReminder).toHaveBeenCalledWith(3, new Date(at(11))))
    await waitFor(() => expect(card.getByRole('button', { name: 'Tamam' })).toBeEnabled())
    fireEvent.click(card.getByRole('button', { name: 'Tamam' }))
    await waitFor(() => expect(props.api.closeReminder).toHaveBeenCalledWith(3))
    expect(screen.queryByTestId('agenda-due-4')).toBeNull()
  })
})
