import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { RunRetentionSetting } from './runRetention'

afterEach(cleanup)

const show = async () => {
  const updateSettings = vi.fn(async (input: { run_retention_days?: number }) => ({ http_history_limit: 5, ...input }))
  render(<RunRetentionSetting api={{ getSettings: async () => ({ http_history_limit: 5, run_retention_days: 30 }), updateSettings, runStorage: async () => ({ runs: 2165, run_bytes: 386e6 }) }} />)
  const select = await waitFor(() => { const found = screen.getByLabelText<HTMLSelectElement>('Biten çalıştırmalar ne kadar saklansın'); expect(found.disabled).toBe(false); return found })
  return { updateSettings, select }
}

it('shows the space and asks before a shorter time deletes records', async () => {
  const { updateSettings, select } = await show()
  expect(await screen.findByText(/2\.165 kayıt, 386 MB/)).toBeTruthy()
  fireEvent.change(select, { target: { value: '7' } })
  expect(updateSettings).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('Vazgeç'))
  expect(select.value).toBe('30')
  fireEvent.change(select, { target: { value: '7' } })
  fireEvent.click(screen.getByText('Sil'))
  await waitFor(() => expect(updateSettings).toHaveBeenCalledWith({ run_retention_days: 7 }))
})

it('saves a longer time and "never" at once', async () => {
  const { updateSettings, select } = await show()
  fireEvent.change(select, { target: { value: '0' } })
  await waitFor(() => expect(updateSettings).toHaveBeenCalledWith({ run_retention_days: 0 }))
})
