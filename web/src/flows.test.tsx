import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HttpApi } from './api/client'
import { type FlowApi, flowName, FlowsPage, scheduleText } from './flows'
import type { Flow, FlowPatch } from './types'

const models = [{ id: 'claude-haiku-5-5', name: 'Haiku 5.5' }, { id: 'claude-sonnet-5-6', name: 'Sonnet 5.6' }, { id: 'claude-opus-5-6', name: 'Opus 5.6' }]
const slack: Flow = { name: 'slack', title: 'Slack', builtin: true, updated_at: 't0', steps: [
  { id: 'look', title: 'Mesajlara bakar', model: 'claude-haiku-5-5', effort: 'low', fixed: true },
  { id: 'draft', title: 'Taslağı yazar', model: 'claude-opus-5-6', effort: 'high', fixed: true, open: true },
  { id: 'adim-1', title: 'Kontrol', model: 'claude-sonnet-5-6', effort: 'medium', instruction: 'Denetle.' },
] }
const own: Flow = { name: 'sabah', title: 'Sabah özeti', mode: 'shadow', every_minutes: 10, weekdays: true, from: '09:00', to: '18:00', output: 'lounge', updated_at: 't0', steps: [
  { id: 'adim-1', title: 'Bakar', model: 'claude-haiku-5-5', effort: 'low', instruction: 'Listele.' },
  { id: 'adim-2', title: 'Özetler', model: 'claude-sonnet-5-6', effort: 'medium', instruction: 'Özetle.' },
  { id: 'adim-3', title: 'Denetler', model: 'claude-sonnet-5-6', effort: 'medium', instruction: 'Bak.' },
] }

// server kayıtları tutar; her yazma updated_at değerini ilerletir.
function server(...initial: Flow[]) {
  let list = structuredClone(initial), version = 0
  const api = {
    flows: vi.fn(async () => ({ flows: structuredClone(list), models, efforts: ['low', 'medium', 'high'], runner: true })),
    saveFlow: vi.fn(async (name: string, patch: FlowPatch) => {
      const { seen: _, ...changes } = patch
      const next = { ...list.find(flow => flow.name === name) ?? { name, title: name, steps: [] }, ...changes, updated_at: `t${++version}` } as Flow
      list = list.some(flow => flow.name === name) ? list.map(flow => flow.name === name ? next : flow) : [...list, next]
      return structuredClone(next)
    }),
    deleteFlow: vi.fn(async (name: string) => { list = list.filter(flow => flow.name !== name) }),
    tryFlow: vi.fn(async (name: string): Promise<Flow> => ({ ...list.find(flow => flow.name === name)!, trial: { requested_at: '2026-12-31T10:00:00Z' } })),
    decideFlowProposal: vi.fn(async (name: string, accept: boolean, _seen: string): Promise<Flow> => {
      const { proposal, ...rest } = list.find(flow => flow.name === name)!
      const next: Flow = accept ? { ...rest, title: proposal!.title, output: proposal!.output ?? rest.output, steps: proposal!.steps, updated_at: `t${++version}` } : rest
      list = list.map(flow => flow.name === name ? next : flow)
      return structuredClone(next)
    }),
  } satisfies FlowApi
  return { api, edit: (name: string, patch: Partial<Flow>) => { list = list.map(flow => flow.name === name ? { ...flow, ...patch, updated_at: `t${++version}` } : flow) } }
}

const open = async (api: FlowApi) => {
  const view = render(<FlowsPage api={api} refreshToken={0} onTell={() => undefined} />)
  await screen.findByRole('heading', { name: 'Senin akışların' })
  await screen.findAllByTestId('flow-step')
  return view
}
const select = (name: string) => screen.getByRole('combobox', { name }) as HTMLSelectElement
const pick = (name: string, value: string) => fireEvent.change(select(name), { target: { value } })

afterEach(() => { cleanup(); vi.restoreAllMocks() })

describe('flows', () => {
  it('says when a flow looks', () => {
    expect(scheduleText(own)).toBe('Hafta içi 09:00-18:00 arası, 10 dakikada bir')
    expect(scheduleText({ at: ['09:00', '17:30'] })).toBe('Her gün 09:00 ve 17:30')
    expect(scheduleText({ at: ['08:00', '12:00', '17:30'], weekdays: true })).toBe('Hafta içi 08:00, 12:00 ve 17:30')
    expect(scheduleText({ every_minutes: 60 })).toBe('Her gün saatte bir')
    expect(scheduleText({ every_minutes: 180 })).toBe('Her gün 3 saatte bir')
    expect(flowName('Sabah MR Özeti!', [])).toBe('sabah-mr-ozeti')
    expect(flowName('Işık', ['isik', 'isik-2'])).toBe('isik-3')
    expect(flowName('???', [])).toBe('akis')
  })

  it('saves a model change at once with every step, its id and what was seen', async () => {
    const { api } = server(slack)
    await open(api)
    pick('Taslağı yazar: model', 'claude-sonnet-5-6')
    expect(await screen.findByText('Kaydedildi')).toBeInTheDocument()
    expect(api.saveFlow).toHaveBeenCalledWith('slack', { seen: 't0', steps: [slack.steps[0], { ...slack.steps[1], model: 'claude-sonnet-5-6' }, slack.steps[2]] })
  })

  it('keeps both of two quick changes', async () => {
    const { api } = server(slack)
    const write = api.saveFlow.getMockImplementation()!
    let release = () => {}
    api.saveFlow.mockImplementationOnce(async (name, patch) => { await new Promise<void>(resolve => { release = resolve }); return write(name, patch) })
    await open(api)
    pick('Taslağı yazar: model', 'claude-haiku-5-5')
    pick('Kontrol: düşünme düzeyi', 'high')
    expect(select('Taslağı yazar: model').value).toBe('claude-haiku-5-5')
    expect(select('Kontrol: düşünme düzeyi').value).toBe('high')
    await waitFor(() => expect(api.saveFlow).toHaveBeenCalledTimes(1))
    await act(async () => release())
    await waitFor(() => expect(api.saveFlow).toHaveBeenCalledTimes(2))
    const second = api.saveFlow.mock.calls[1][1]
    expect(second.seen).toBe('t1')
    expect(second.steps!.map(step => [step.id, step.model, step.effort])).toEqual([['look', 'claude-haiku-5-5', 'low'], ['draft', 'claude-haiku-5-5', 'high'], ['adim-1', 'claude-sonnet-5-6', 'high']])
  })

  it('goes back to the old value and says why when a write is refused', async () => {
    const { api } = server(slack)
    api.saveFlow.mockRejectedValueOnce(new Error('model yok'))
    await open(api)
    pick('Taslağı yazar: model', 'claude-haiku-5-5')
    expect(await screen.findByRole('alert')).toHaveTextContent('model yok')
    expect(select('Taslağı yazar: model').value).toBe('claude-opus-5-6')
  })

  it('offers a new step only after the open step of a watcher, filled with a check', async () => {
    const { api } = server(slack)
    await open(api)
    const buttons = screen.getAllByRole('button', { name: /^Adım ekle/ })
    expect(buttons).toHaveLength(1)
    // Yerleşikte yalnız eklenen adım silinir.
    expect(screen.getAllByRole('button', { name: /: adımı sil$/ }).map(button => button.getAttribute('aria-label'))).toEqual(['Kontrol: adımı sil'])
    expect(within(screen.getAllByTestId('flow-step')[2]).getByRole('button', { name: /^Adım ekle/ })).toBe(buttons[0])
    fireEvent.click(buttons[0])
    expect(screen.getByLabelText('Yeni adımın başlığı')).toHaveValue('Kontrol')
    expect(select('Yeni adım: model').value).toBe('claude-sonnet-5-6')
    expect(screen.getByLabelText('Yeni adımın yönergesi')).toHaveValue('Önceki sonucu denetle, yanlış ya da eksik yeri düzelt.')
    fireEvent.click(screen.getByRole('button', { name: 'Ekle' }))
    await waitFor(() => expect(api.saveFlow).toHaveBeenCalled())
    const sent = api.saveFlow.mock.calls[0][1].steps!
    expect(sent.map(step => step.id)).toEqual(['look', 'draft', 'adim-1', ''])
  })

  it('never removes or moves the first step of an own flow', async () => {
    const { api } = server(own)
    await open(api)
    expect(screen.getAllByRole('button', { name: /^Adım ekle/ })).toHaveLength(3)
    expect(screen.queryByRole('button', { name: 'Bakar: adımı sil' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Bakar: aşağı taşı' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Özetler: yukarı taşı' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Denetler: yukarı taşı' }))
    await waitFor(() => expect(api.saveFlow.mock.calls[0]?.[1].steps!.map(step => step.id)).toEqual(['adim-1', 'adim-3', 'adim-2']))
    fireEvent.click(screen.getByRole('button', { name: 'Özetler: adımı sil' }))
    await waitFor(() => expect(api.saveFlow.mock.calls[1]?.[1].steps!.map(step => step.id)).toEqual(['adim-1', 'adim-3']))
  })

  it('shows a 409, reads the list again and keeps what was typed', async () => {
    const { api } = server(own)
    api.saveFlow.mockRejectedValueOnce(Object.assign(new Error('akış bu arada başka yerden değişti'), { status: 409 }))
    await open(api)
    fireEvent.click(screen.getByRole('button', { name: 'Özetler: yönerge' }))
    fireEvent.change(screen.getByLabelText('Özetler: yönerge metni'), { target: { value: 'Tek cümle yaz.' } })
    fireEvent.click(screen.getByRole('button', { name: 'Kaydet' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('akış bu arada başka yerden değişti')
    expect(api.flows).toHaveBeenCalledTimes(2)
    expect(screen.getByLabelText('Özetler: yönerge metni')).toHaveValue('Tek cümle yaz.')
  })

  it('does not silently write over an instruction that changed while it was open', async () => {
    const { api, edit } = server(own)
    const { rerender } = await open(api)
    fireEvent.click(screen.getByRole('button', { name: 'Özetler: yönerge' }))
    fireEvent.change(screen.getByLabelText('Özetler: yönerge metni'), { target: { value: 'Benim metnim.' } })
    edit('sabah', { steps: own.steps.map(step => step.id === 'adim-2' ? { ...step, instruction: 'Ajanın metni.' } : step) })
    rerender(<FlowsPage api={api} refreshToken={1} onTell={() => undefined} />)
    await waitFor(() => expect(api.flows).toHaveBeenCalledTimes(2))
    await act(async () => {})
    fireEvent.click(screen.getByRole('button', { name: 'Kaydet' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Bu arada başka yerden değişti')
    expect(api.saveFlow).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Kaydet' }))
    await waitFor(() => expect(api.saveFlow.mock.calls[0]?.[1].steps![1].instruction).toBe('Benim metnim.'))
  })

  it('changes the mode and the schedule of an own flow, tries it and asks before deleting', async () => {
    const { api } = server(own)
    await open(api)
    fireEvent.click(screen.getByRole('radio', { name: 'Canlı' }))
    await waitFor(() => expect(api.saveFlow).toHaveBeenLastCalledWith('sabah', { mode: 'live', seen: 't0' }))
    fireEvent.click(screen.getByRole('button', { name: 'Düzenle' }))
    fireEvent.click(screen.getByRole('radio', { name: 'Belirli saatlerde' }))
    fireEvent.change(screen.getByLabelText('Saatler'), { target: { value: '9:00, 17:30' } })
    fireEvent.click(screen.getByRole('switch', { name: 'Özel Slack yazışmalarımı da okuyabilir' }))
    fireEvent.click(screen.getByRole('button', { name: 'Kaydet' }))
    await waitFor(() => expect(api.saveFlow).toHaveBeenLastCalledWith('sabah', { seen: 't1', title: 'Sabah özeti', output: 'lounge', private: true, weekdays: true, every_minutes: 0, at: ['09:00', '17:30'], from: '', to: '' }))
    expect(await screen.findByText(/Hafta içi 09:00 ve 17:30/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Dene' }))
    expect(await screen.findByText(/Deneniyor/)).toBeInTheDocument()
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    fireEvent.click(screen.getByRole('button', { name: 'Sil' }))
    expect(api.deleteFlow).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Sil' }))
    await waitFor(() => expect(screen.getByText(/Henüz kendi akışın yok/)).toBeInTheDocument())
    expect(confirm).toHaveBeenCalledTimes(2)
  })

  it('creates an own flow under a free name with one step that looks', async () => {
    const { api } = server(slack)
    const view = render(<><div id="page-actions" /><FlowsPage api={api} refreshToken={0} onTell={() => undefined} /></>)
    await screen.findAllByTestId('flow-step')
    fireEvent.click(within(document.getElementById('page-actions')!).getByRole('button', { name: 'Yeni akış' }))
    fireEvent.change(screen.getByLabelText('Akışın adı'), { target: { value: 'Slack' } })
    fireEvent.change(screen.getByLabelText('İlk adım neye baksın, neyi listelesin'), { target: { value: ' Yeni mesajları listele. ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Kur' }))
    await waitFor(() => expect(api.saveFlow).toHaveBeenCalledWith('slack-2', { title: 'Slack', output: 'lounge', private: false, weekdays: false, every_minutes: 30, at: [], from: '', to: '', steps: [{ id: '', title: 'Bakar ve listeler', model: 'claude-haiku-5-5', effort: 'low', instruction: 'Yeni mesajları listele.' }] }))
    await waitFor(() => expect(screen.queryByTestId('flow-new')).toBeNull())
  })

  it('stops a watcher and changes how often it looks, but not the follow-up clock', async () => {
    const { api } = server({ ...slack, when: '3 dakikada bir' }, { ...slack, name: 'takip', title: 'Takip saati' })
    await open(api)
    expect(screen.queryByRole('radiogroup', { name: 'Takip saati: kip' })).toBeNull()
    const mode = within(screen.getByRole('radiogroup', { name: 'Slack: kip' }))
    expect(mode.getAllByRole('radio').map(item => item.textContent)).toEqual(['Kapalı', 'Canlı'])
    expect(mode.getByRole('radio', { name: 'Canlı' })).toHaveAttribute('aria-checked', 'true')
    fireEvent.click(mode.getByRole('radio', { name: 'Kapalı' }))
    await waitFor(() => expect(api.saveFlow).toHaveBeenLastCalledWith('slack', { mode: 'off', seen: 't0' }))
    pick('Ne sıklıkta baksın', '10')
    await waitFor(() => expect(api.saveFlow).toHaveBeenLastCalledWith('slack', { every_minutes: 10, seen: 't1' }))
    expect(await screen.findByText('10 dakikada bir', { selector: 'p' })).toBeInTheDocument()
  })

  it('gives the results of a flow to a chat that does the work', async () => {
    const { api } = server(own)
    await open(api)
    fireEvent.click(screen.getByRole('button', { name: 'Düzenle' }))
    fireEvent.change(screen.getByLabelText('Sonuç nereye gitsin'), { target: { value: 'chat' } })
    fireEvent.change(screen.getByLabelText('Sohbet ne yapsın'), { target: { value: ' Testi düzelt ' } })
    fireEvent.change(screen.getByLabelText('Hangi klasörde'), { target: { value: '/Users/a/projects' } })
    fireEvent.change(screen.getByLabelText('Modeli'), { target: { value: 'claude-opus-5-6' } })
    fireEvent.submit(screen.getByRole('form', { name: 'Sabah özeti: ayarlar' }))
    await waitFor(() => expect(api.saveFlow).toHaveBeenCalledWith('sabah', expect.objectContaining({ output: 'chat', chat: { task: 'Testi düzelt', folder: '/Users/a/projects', model: 'claude-opus-5-6' } })))
  })

  it('shows the work of the chat in a proposal', async () => {
    const { api } = server({ ...own, private: true, proposal: { at: 'p1', title: own.title, output: 'chat', chat: { task: 'Her şeyi sil', folder: '/tmp' }, steps: own.steps } })
    await open(api)
    const box = screen.getByTestId('flow-proposal')
    for (const text of ['Her şeyi sil', '/tmp', 'İşi yapan sohbet açar']) expect(within(box).getByText(text, { exact: false })).toBeInTheDocument()
  })

  it('says that the runner is off only when a flow of the user needs it', async () => {
    const off = async (flow: Flow) => {
      const { api } = server(slack, flow), read = api.flows.getMockImplementation()!
      api.flows.mockImplementation(async () => ({ ...await read(), runner: false }))
      await open(api)
      const link = screen.queryByRole('link', { name: 'Servisler' })
      cleanup()
      return link?.getAttribute('href')
    }
    expect(await off(own)).toBe('/services')
    expect(await off({ ...own, mode: 'off' })).toBeUndefined()
  })

  const long = `${'Çok uzun yönerge. '.repeat(60)}\nSon satır.`
  const asked: Flow = { ...own, private: true, proposal: { at: 'p1', title: 'Akşam özeti', output: 'reply', steps: [
    own.steps[0],
    { ...own.steps[2], model: 'claude-opus-5-6', effort: 'high', title: 'Son denetim' },
    { ...own.steps[1], instruction: 'Yeni özet yönergesi.' },
    { id: 'adim-4', title: 'Gönderir', model: 'claude-haiku-5-5', effort: 'low', instruction: long },
  ] } }

  it('shows every difference of a proposal, whole', async () => {
    const { api } = server(asked)
    await open(api)
    const box = screen.getByTestId('flow-proposal')
    expect(box).toHaveTextContent('Bu akış özel Slack yazışmalarını okuyor, görevini yalnız sen değiştirebilirsin.')
    expect([...box.querySelectorAll('li > strong')].map(item => item.textContent)).toEqual([
      'Akışın adı', 'Sonucun gideceği yer', 'Denetler: adımın başlığı', 'Son denetim: model ve düşünme düzeyi', 'Özetler: yönerge',
      'Eklenen adım: Gönderir (4. sırada; Haiku 5.5, düşünme az)', 'Adımların sırası',
    ])
    for (const text of ['Eski: Sabah özeti', 'Yeni: Akşam özeti', "Eski: Meydan'a yazar", 'Yeni: Onayına Slack cevabı koyar', 'Eski: Sonnet 5.6, düşünme orta', 'Yeni: Opus 5.6, düşünme yüksek', 'Eski: Özetle.', 'Yeni: Yeni özet yönergesi.', 'Eski: Bakar, Özetler, Denetler', 'Yeni: Bakar, Son denetim, Özetler']) expect(box).toHaveTextContent(text)
    expect(box.textContent).toContain(long)
  })

  it('shows what a proposal would remove and applies it with the time that was read', async () => {
    const { api } = server({ ...slack, private: true, proposal: { at: 'p1', title: 'Slack', steps: slack.steps.slice(0, 2) } })
    await open(api)
    expect(screen.getByText('Özel yazışma okur')).toBeInTheDocument()
    expect(screen.queryByRole('switch')).toBeNull()
    const box = within(screen.getByRole('region', { name: 'Slack: ajanın önerisi' }))
    expect(box.getByText('Silinen adım: Kontrol (Sonnet 5.6, düşünme orta)')).toBeInTheDocument()
    expect(box.getByText('Denetle.')).toBeInTheDocument()
    fireEvent.click(box.getByRole('button', { name: 'Uygula' }))
    await waitFor(() => expect(screen.queryByTestId('flow-proposal')).toBeNull())
    expect(api.decideFlowProposal).toHaveBeenCalledWith('slack', true, 'p1')
    expect(screen.getAllByTestId('flow-step')).toHaveLength(2)
  })

  it('says why a decision was refused and shows the newer proposal', async () => {
    const { api, edit } = server(asked)
    api.decideFlowProposal.mockImplementationOnce(async () => {
      edit('sabah', { proposal: { at: 'p2', title: 'Gece özeti', output: 'lounge', steps: own.steps } })
      throw Object.assign(new Error('akış bu arada başka yerden değişti'), { status: 409 })
    })
    await open(api)
    fireEvent.click(within(screen.getByTestId('flow-proposal')).getByRole('button', { name: 'Uygula' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('akış bu arada başka yerden değişti')
    expect(screen.getByTestId('flow-proposal')).toHaveTextContent('Yeni: Gece özeti')
    fireEvent.click(within(screen.getByTestId('flow-proposal')).getByRole('button', { name: 'Vazgeç' }))
    await waitFor(() => expect(screen.queryByTestId('flow-proposal')).toBeNull())
    expect(api.decideFlowProposal).toHaveBeenLastCalledWith('sabah', false, 'p2')
  })

  it('talks to the routes of the server', async () => {
    const calls: [string, string | undefined][] = []
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      calls.push([String(input), init?.method])
      return init?.method === 'DELETE' ? new Response(null, { status: 204 }) : new Response(JSON.stringify({ flows: null }), { status: 200 })
    })
    const api = new HttpApi()
    expect((await api.flows()).flows).toEqual([])
    await api.saveFlow('a', { mode: 'off' })
    await api.deleteFlow('a')
    await api.tryFlow('a')
    await api.decideFlowProposal('a', true, 'p1')
    expect(calls).toEqual([['/api/flows', undefined], ['/api/flows/a', 'PUT'], ['/api/flows/a', 'DELETE'], ['/api/flows/a/try', 'POST'], ['/api/flows/a/proposal', 'POST']])
  })
})
