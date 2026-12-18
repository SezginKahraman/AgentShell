import { describe, expect, it } from 'vitest'
import { createSingleFlight } from './singleFlight'

// deferred elle bitirilen bir yükleme üretir; testler bitiş sırasını kendisi belirler.
function deferred() {
  let resolve!: () => void
  const promise = new Promise<void>(done => { resolve = done })
  return { promise, resolve }
}

describe('createSingleFlight', () => {
  it('runs one load at a time and folds every call made meanwhile into a single fresh load', async () => {
    const loads: ReturnType<typeof deferred>[] = []
    const run = createSingleFlight(() => { const load = deferred(); loads.push(load); return load.promise })
    const first = run()
    const storm = Array.from({ length: 10 }, () => run())
    expect(loads).toHaveLength(1)
    loads[0].resolve()
    await first
    await Promise.resolve()
    expect(loads).toHaveLength(2)
    loads[1].resolve()
    await Promise.all(storm)
    expect(loads).toHaveLength(2)
  })

  it('applies results in start order so an older load never lands after a newer one', async () => {
    const applied: number[] = []
    let state = 1
    const loads: ReturnType<typeof deferred>[] = []
    const run = createSingleFlight(async () => {
      const seen = state
      const load = deferred()
      loads.push(load)
      await load.promise
      applied.push(seen)
    })
    const stale = run()
    state = 2
    const fresh = run()
    loads[0].resolve()
    await stale
    await Promise.resolve()
    loads[1].resolve()
    await fresh
    expect(applied).toEqual([1, 2])
  })

  it('keeps working after a load fails', async () => {
    let calls = 0
    const run = createSingleFlight(async () => { calls += 1; if (calls === 1) throw new Error('boom') })
    await expect(run()).rejects.toThrow('boom')
    await run()
    expect(calls).toBe(2)
  })
})
