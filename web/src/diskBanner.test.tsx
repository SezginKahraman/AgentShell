import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { DiskBanner } from './diskBanner'

afterEach(cleanup)

describe('DiskBanner', () => {
  it('renders nothing when the disk is fine or unknown', () => {
    const { container, rerender } = render(<DiskBanner disk={{ free_bytes: 50e9, total_bytes: 500e9, level: 'ok' }} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<DiskBanner />)
    expect(container).toBeEmptyDOMElement()
  })

  it('warns in amber when space is low', () => {
    render(<DiskBanner disk={{ free_bytes: 8.24e9, total_bytes: 500e9, level: 'low' }} />)
    const banner = screen.getByTestId('disk-banner')
    expect(banner).toHaveTextContent('Disk space is low: 8.2 GB free')
    expect(banner.className).toContain('amber')
  })

  it('states that new runs are blocked in red when critical', () => {
    render(<DiskBanner disk={{ free_bytes: 1.5e9, total_bytes: 500e9, level: 'critical' }} />)
    const banner = screen.getByTestId('disk-banner')
    expect(banner).toHaveTextContent('Disk is almost full: 1.5 GB free. AgentShell will not start new runs until you free space.')
    expect(banner.className).toContain('red')
  })
})
