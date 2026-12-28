import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPortal } from 'react-dom'
import { AttachButton, AttachmentTray, clipboardFiles, DropHint, MessageFiles, quoteText, splitFiles, takesFiles, useAttachments, withFiles } from './attachments'
import { NoticeBanner } from './noticeBanner'

const png = 'Ekli dosya: /Users/u/.agentshell/files/0a1b2c3d/ekran.png', pdf = 'Ekli dosya: /Users/u/.agentshell/files/0a1b2c3e/rapor.pdf'

describe('attachments', () => {
  afterEach(cleanup)

  it('writes files after the text and reads them back', () => {
    const message = withFiles(' bak ', [{ key: 1, name: 'Ekran.png', path: png.slice(12) }, { key: 2, name: 'yüklenmedi' }, { key: 3, name: 'rapor.pdf', path: pdf.slice(12) }])
    expect(message).toBe(`bak\n${png}\n${pdf}`)
    expect(splitFiles(message)).toEqual({ text: 'bak', files: [{ path: png.slice(12), name: 'ekran.png', href: '/api/files/0a1b2c3d/ekran.png' }, { path: pdf.slice(12), name: 'rapor.pdf', href: '/api/files/0a1b2c3e/rapor.pdf' }] })
    expect(splitFiles(png).text).toBe('')
    expect(quoteText(message)).toBe('bak · ekran.png · rapor.pdf')
  })

  it('leaves other text alone', () => {
    for (const text of ['Ekli dosya: /etc/passwd', `${png}\nsonra yazı`, 'Ekli dosya: /x/files/0a1b2c3d/../a.png', 'düz  metin\n']) expect(splitFiles(text)).toEqual({ text, files: [] })
  })

  it('takes a copied picture or file, but the text of a spreadsheet', () => {
    const copied = (name: string, text: string) => clipboardFiles({ files: [new File(['x'], name)] as unknown as FileList, getData: () => text })
    expect(copied('image.png', '')).toHaveLength(1)
    expect(copied('rapor.pdf', 'rapor.pdf')).toHaveLength(1)
    expect(copied('image.png', 'A1\tB1')).toHaveLength(0)
  })

  const Box = ({ upload }: { upload: (file: File) => Promise<string> }) => { const attachments = useAttachments(upload); return <div data-testid="zone" {...attachments.zone}><DropHint attachments={attachments} /><AttachButton attachments={attachments} /><AttachmentTray attachments={attachments} /></div> }

  it('drops files, removes one and says what could not be added', async () => {
    const upload = vi.fn(async (file: File) => { if (file.name === 'bozuk.txt') throw new Error('disk dolu'); return `/d/files/0a1b2c3d/${file.name}` })
    render(<Box upload={upload} />)
    const zone = screen.getByTestId('zone')
    fireEvent.dragOver(zone, { dataTransfer: { types: ['Files'] } })
    expect(screen.getByText('Bırakınca mesaja eklenir')).toBeTruthy()
    fireEvent.drop(zone, { dataTransfer: { files: [new File(['x'], 'a.txt'), new File(['x'], 'bozuk.txt')] } })
    expect(await screen.findByRole('alert')).toHaveTextContent('bozuk.txt eklenemedi: disk dolu')
    expect(screen.getAllByTestId('attachment')).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: 'a.txt dosyasını çıkar' }))
    expect(screen.queryByTestId('attachment')).toBeNull()
    const big = new File(['x'], 'buyuk.bin'); Object.defineProperty(big, 'size', { value: 26 << 20 })
    fireEvent.drop(zone, { dataTransfer: { files: [big] } })
    expect(screen.getByRole('alert')).toHaveTextContent('25 MB')
    fireEvent.drop(zone, { dataTransfer: { files: Array.from({ length: 11 }, (_, index) => new File(['x'], `${index}.txt`)) } })
    expect(screen.getByRole('alert')).toHaveTextContent('en çok 10')
    await act(async () => undefined)
    expect(screen.getAllByTestId('attachment')).toHaveLength(10)
  })

  it('takes a paste of its own message box, not of a search field or a window opened over it', async () => {
    const upload = vi.fn(async () => '/d/files/0a1b2c3d/image.png')
    const Area = () => <div {...useAttachments(upload).zone}><input aria-label="ara" /><textarea aria-label="mesaj" {...takesFiles} />{createPortal(<textarea aria-label="pencere" {...takesFiles} />, document.body)}</div>
    render(<Area />)
    const paste = (label: string) => fireEvent.paste(screen.getByLabelText(label), { clipboardData: { files: [new File(['x'], 'image.png')], getData: () => '' } })
    paste('ara'); paste('pencere')
    expect(upload).not.toHaveBeenCalled()
    paste('mesaj')
    await act(async () => undefined)
    expect(upload).toHaveBeenCalledTimes(1)
  })

  it('opens a picture large before it is sent', async () => {
    render(<Box upload={async file => `/d/files/0a1b2c3d/${file.name}`} />)
    fireEvent.drop(screen.getByTestId('zone'), { dataTransfer: { files: [new File(['x'], 'image.png')] } })
    fireEvent.click(await screen.findByRole('button', { name: 'image.png görselini büyüt' }))
    expect(within(screen.getByRole('dialog', { name: 'image.png' })).getByRole('img')).toHaveAttribute('src', '/api/files/0a1b2c3d/image.png')
    fireEvent.click(screen.getByRole('button', { name: 'Görseli kapat' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getAllByTestId('attachment')).toHaveLength(1)
  })

  it('opens a picture large and offers other files as a download', async () => {
    render(<MessageFiles files={splitFiles(`${png}\n${pdf}`).files} />)
    expect(screen.getByRole('link', { name: 'rapor.pdf' })).toHaveAttribute('download', 'rapor.pdf')
    fireEvent.click(screen.getByRole('button', { name: 'ekran.png görselini büyüt' }))
    expect(screen.getByRole('dialog', { name: 'ekran.png' })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Görseli kapat' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    fireEvent.error(screen.getByRole('img')) // dosya diskten silinmiş
    await waitFor(() => expect(screen.getAllByRole('link')).toHaveLength(2))
  })
})

describe('NoticeBanner', () => {
  beforeEach(() => sessionStorage.clear())
  afterEach(cleanup)
  const show = (has_notifier: boolean | undefined, permission: 'default' | 'denied' | 'granted' | 'unsupported', on = true) => { const onAsk = vi.fn(); render(<NoticeBanner snapshot={{ mac_notifications: on, has_notifier }} permission={permission} onAsk={onAsk} />); return onAsk }

  it('asks for the permission only when nobody can open the panel from a notification', () => {
    const onAsk = show(false, 'default')
    expect(onAsk).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'İzin ver' }))
    expect(onAsk).toHaveBeenCalledTimes(1)
  })

  it('stays away when it has nothing to say', () => {
    show(true, 'default'); show(false, 'granted'); show(false, 'unsupported'); show(false, 'default', false); show(undefined, 'default')
    expect(screen.queryByTestId('notice-banner')).toBeNull()
  })

  it('explains a blocked site and stays closed in this tab', () => {
    show(false, 'denied')
    expect(screen.getByTestId('notice-banner')).toHaveTextContent('adres çubuğunun solundaki')
    fireEvent.click(screen.getByRole('button', { name: 'Uyarıyı kapat' }))
    cleanup(); show(false, 'denied')
    expect(screen.queryByTestId('notice-banner')).toBeNull()
  })
})
