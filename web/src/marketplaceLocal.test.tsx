import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DemoApi } from './api/demo'
import { Sources } from './marketplaceRegistries'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

async function addFolder(path: string) {
  fireEvent.change(await screen.findByTestId('local-path'), { target: { value: path } })
  fireEvent.click(screen.getByTestId('local-add'))
}

describe('Kaynaklar: yerel klasörler', () => {
  it('warns what an added folder grants, adds a folder, lists it and removes it after confirmation', async () => {
    const api = new DemoApi()
    render(<Sources api={api} />)
    expect(await screen.findByTestId('local-form')).toHaveTextContent('yazım araçları')
    expect(screen.getByTestId('local-form')).toHaveTextContent('Kök dizin ve ev klasörünün kendisi eklenemez')
    expect(screen.getByTestId('local-add')).toBeDisabled()
    await addFolder('/Users/demo/paketler')
    const added = await screen.findByTestId('local-added')
    expect(within(added).getByText('/Users/demo/paketler')).toBeInTheDocument()
    // Varsayılan klasör ayrı listede kalır ve kaldırılamaz.
    expect(within(screen.getByTestId('source-roots-local')).getByText('/Users/demo/.agentshell/packages')).toBeInTheDocument()
    expect(screen.getAllByTestId('local-remove')).toHaveLength(1)
    fireEvent.click(screen.getByTestId('local-remove'))
    expect(screen.getByTestId('local-remove-dialog')).toHaveTextContent('Klasördeki dosyalara dokunulmaz')
    fireEvent.click(screen.getByTestId('local-remove-confirm'))
    await waitFor(() => expect(screen.queryByTestId('local-added')).toBeNull())
    expect((await api.marketplaceSources()).sources.find(source => source.id === 'local')?.added_roots).toEqual([])
  })

  it('shows the server refusal for the root directory, the home folder and relative paths and adds nothing', async () => {
    const api = new DemoApi()
    render(<Sources api={api} />)
    for (const [path, message] of [['/', 'Kök dizin'], ['/Users/demo', 'Ev klasörünün kendisi'], ['paketler', 'mutlak olmalı']]) {
      await addFolder(path)
      expect(await screen.findByTestId('local-add-error')).toHaveTextContent(message)
    }
    expect(screen.queryByTestId('local-added')).toBeNull()
    await addFolder('/Users/demo/paketler')
    await screen.findByTestId('local-added')
    await addFolder('/Users/demo/paketler')
    await waitFor(() => expect(screen.getByTestId('local-add-error')).toHaveTextContent('zaten bir yerel kaynak'))
  })
})
