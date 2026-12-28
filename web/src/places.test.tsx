import { act, cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { forget, goBack, keep, namePlace, openPlace, place, recall, useKept } from './places'

beforeEach(() => { window.history.replaceState(null, '', '/lounge'); namePlace(() => window.location.pathname.slice(1)) })
afterEach(() => { cleanup(); vi.restoreAllMocks() })

const popped = () => new Promise(resolve => window.addEventListener('popstate', resolve, { once: true }))

it('returns to where the user came from, and skips the tabs in between', async () => {
  const heard = vi.fn()
  window.addEventListener('popstate', heard)
  openPlace('/work-items/HOT-1')
  expect(place()).toEqual({ at: 1, back: { at: 0, name: 'lounge' } })
  openPlace('/agents/a')
  openPlace('/agents/b', { beside: true })
  openPlace('/agents/c', { beside: true })
  expect(place()).toEqual({ at: 4, back: { at: 1, name: 'work-items/HOT-1' } })
  expect(heard).toHaveBeenCalledTimes(4)
  const back = popped()
  goBack()
  await back
  expect(window.location.pathname).toBe('/work-items/HOT-1')
  expect(place()).toEqual({ at: 1, back: { at: 0, name: 'lounge' } })
  window.removeEventListener('popstate', heard)
})

it('adds no step for the same page, and has no back for an address opened directly', () => {
  openPlace('/lounge')
  openPlace('/lounge?message=4')
  expect(window.location.search).toBe('?message=4')
  expect(place()).toEqual({ at: 0, back: undefined })
  const go = vi.spyOn(window.history, 'go')
  goBack()
  expect(go).not.toHaveBeenCalled()
})

it('keeps what was open for the return only', async () => {
  function Day() { const [day, setDay] = useKept('day', 'bugün'); return <button onClick={() => setDay('dün')}>{day}</button> }
  const first = render(<Day />)
  act(() => screen.getByRole('button').click())
  expect(screen.getByRole('button')).toHaveTextContent('dün')
  openPlace('/work-items/HOT-1')
  first.unmount()
  const next = render(<Day />)
  expect(screen.getByRole('button')).toHaveTextContent('bugün')
  keep('scroll', 40)
  next.unmount()
  const back = popped()
  goBack()
  await back
  render(<Day />)
  expect(screen.getByRole('button')).toHaveTextContent('dün')
  // Geri dönüp başka yere gidince ileride kalan yerin hâli yeni yere geçmez.
  openPlace('/runs')
  expect(recall('scroll', 0)).toBe(0)
  keep('day', 'dün')
  forget('day')
  expect(recall('day', '')).toBe('')
})

it('gives the same setter on every render: an effect that depends on it does not run again', () => {
  const setters = new Set<unknown>()
  function Day({ tick }: { tick: number }) { const [day, setDay] = useKept('day', 'bugün'); setters.add(setDay); return <p>{day} {tick}</p> }
  const view = render(<Day tick={1} />)
  view.rerender(<Day tick={2} />)
  expect(setters.size).toBe(1)
})
