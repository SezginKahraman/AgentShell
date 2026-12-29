import { act, cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { VersionBanner } from './versionBanner'

// tick önce bekleyen sunucu yanıtını işler, sonra saati ilerletir.
const tick = async (ms: number) => { await act(async () => { await vi.advanceTimersByTimeAsync(0) }); await act(async () => { await vi.advanceTimersByTimeAsync(ms) }) }

describe('VersionBanner', () => {
  let served = '/assets/index-new.js'
  beforeEach(() => {
    vi.useFakeTimers()
    sessionStorage.clear()
    served = '/assets/index-new.js'
    document.head.innerHTML = '<script src="/assets/index-old.js"></script>'
    vi.stubGlobal('fetch', vi.fn(async () => ({ text: async () => `<script src="${served}"></script>` })))
  })
  afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); document.head.innerHTML = '' })

  it('reloads by itself when the server has a newer build', async () => {
    const reload = vi.fn()
    render(<VersionBanner signal={0} reload={reload} />)
    await tick(2100)
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('stays quiet on the same build', async () => {
    served = '/assets/index-old.js'
    const reload = vi.fn()
    render(<VersionBanner signal={0} reload={reload} />)
    await tick(10_000)
    expect(reload).not.toHaveBeenCalled()
    expect(screen.queryByTestId('version-banner')).toBeNull()
  })

  it('waits while a text is half written, a dialog is open or a draft waits on another page', async () => {
    const reload = vi.fn()
    let draft = true
    const page = (dialog: boolean, file = false) => <><textarea defaultValue="yarım" />{dialog && <div role="dialog" />}{file && <ul data-unsaved />}<VersionBanner signal={0} hasDraft={() => draft} reload={reload} /></>
    const { rerender } = render(page(true))
    await tick(5000)
    expect(screen.getByTestId('version-banner')).toBeInTheDocument()
    screen.getByRole<HTMLTextAreaElement>('textbox').value = ''
    await tick(5000)
    rerender(page(false, true))
    await tick(5000)
    rerender(page(false))
    await tick(5000)
    expect(reload).not.toHaveBeenCalled()
    draft = false
    await tick(2100)
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('does not reload twice for one build, so an old cached page cannot loop', async () => {
    const reload = vi.fn()
    render(<VersionBanner signal={0} reload={reload} />).unmount()
    render(<VersionBanner signal={0} reload={reload} />)
    await tick(2100)
    render(<VersionBanner signal={0} reload={reload} />)
    await tick(5000)
    expect(reload).toHaveBeenCalledTimes(1)
  })
})
