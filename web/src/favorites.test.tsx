import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { FavoriteLinks, FavoritesProvider, StarButton, useFavorites } from './favorites'
import type { Favorite } from './types'

afterEach(cleanup)

const item: Favorite = { kind: 'item', id: 'HOT-1', title: 'Bir iş' }

function Page({ api, onError = () => {} }: { api: Parameters<typeof useFavorites>[0]; onError?: (message: string) => void }) {
  const { list, toggle } = useFavorites(api, onError)
  return <FavoritesProvider value={{ list, toggle }}><StarButton {...item} /><FavoriteLinks items={list} onOpen={() => {}} onRemove={toggle} labelClass="" /></FavoritesProvider>
}

it('yıldız ekler ve kaldırır, liste sunucudakiyle aynı kalır', async () => {
  let saved: Favorite[] = []
  const api = { favorites: async () => saved, setFavorite: vi.fn(async (favorite: Favorite, on: boolean) => { saved = on ? [favorite] : []; return saved }) }
  render(<Page api={api} />)
  await act(async () => {})
  expect(screen.queryByTestId('favorites')).toBeNull()
  fireEvent.click(screen.getByTestId('star-item-HOT-1'))
  expect(screen.getByTestId('star-item-HOT-1').getAttribute('aria-pressed')).toBe('true')
  expect(screen.getByTestId('favorites').textContent).toContain('Bir iş')
  await waitFor(() => expect(api.setFavorite).toHaveBeenCalledWith(item, true))
  await act(async () => {})
  fireEvent.click(screen.getAllByRole('button', { name: 'Bir iş: Favorilerden çıkar' }).at(-1)!)
  expect(screen.queryByTestId('favorites')).toBeNull()
  await waitFor(() => expect(api.setFavorite).toHaveBeenLastCalledWith(item, false))
})

it('kaydedilemeyen yıldız geri döner ve sebebi söylenir', async () => {
  const onError = vi.fn()
  render(<Page api={{ favorites: async () => [], setFavorite: async () => { throw new Error('dolu') } }} onError={onError} />)
  await act(async () => {})
  fireEvent.click(screen.getByTestId('star-item-HOT-1'))
  await waitFor(() => expect(onError).toHaveBeenCalledWith('dolu'))
  await waitFor(() => expect(screen.getByTestId('star-item-HOT-1').getAttribute('aria-pressed')).toBe('false'))
})

it('beşten fazlası istenince açılır', () => {
  const items = Array.from({ length: 7 }, (_, at): Favorite => ({ kind: 'chat', id: String(at), title: `Sohbet ${at}` }))
  const onOpen = vi.fn()
  render(<FavoriteLinks items={items} onOpen={onOpen} onRemove={() => {}} labelClass="" />)
  expect(screen.queryByText('Sohbet 5')).toBeNull()
  fireEvent.click(screen.getByText('Hepsi (7)'))
  fireEvent.click(screen.getByText('Sohbet 6'))
  expect(onOpen).toHaveBeenCalledWith(items[6])
})
