import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { PAGE_ACTIONS_ID, PageActions, PageHeader, StatCard } from './pageKit'

describe('pageKit', () => {
  afterEach(cleanup)

  it('PageActions içeriğini başlıktaki eylem alanına basar', () => {
    render(<>
      <PageHeader title="Tests" subtitle="Checks" actions={<div id={PAGE_ACTIONS_ID} />} />
      <PageActions><button type="button">Run all</button></PageActions>
    </>)
    expect(screen.getByRole('heading', { level: 1, name: 'Tests' })).toBeInTheDocument()
    const slot = document.getElementById(PAGE_ACTIONS_ID)
    expect(slot).toContainElement(screen.getByRole('button', { name: 'Run all' }))
  })

  it('PageActions hedef yoksa hiçbir şey basmaz', () => {
    render(<PageActions><button type="button">Orphan</button></PageActions>)
    expect(screen.queryByRole('button', { name: 'Orphan' })).toBeNull()
  })

  it('StatCard tıklanabilirse düğme olur, değilse düz kutu kalır', () => {
    const { rerender } = render(<StatCard icon={<i />} value={4} label="Failed" tone="red" onClick={() => undefined} />)
    expect(screen.getByRole('button', { name: /Failed/ })).toBeInTheDocument()
    rerender(<StatCard icon={<i />} value={4} label="Failed" tone="red" />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText('4')).toBeInTheDocument()
  })
})
