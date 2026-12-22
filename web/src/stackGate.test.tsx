import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { isStackGateError, StackGateDialog } from './stackGate'
import type { StackGateRequest } from './stackGate'
import type { Stack } from './types'

describe('StackGateDialog', () => {
  afterEach(cleanup)
  const open = (action: 'start' | 'restart' = 'start') => {
    const request: StackGateRequest = { stack: { id: 's', name: 'Arama (minimum)' } as Stack, action, failed: [{ check_id: 'c', name: 'Vault açık mı', description: 'Aç: http://127.0.0.1:8200/ui. <b>Sonra</b> tekrar dene.', stack_name: 'Arama (minimum)', reason: 'received 503', run_id: 'r1' }], retry: vi.fn(), force: vi.fn(), openRun: vi.fn() }
    const close = vi.fn()
    render(<StackGateDialog request={request} close={close} />)
    return { request, close }
  }

  it('says what is wrong and links the address without its full stop', () => {
    open()
    const dialog = screen.getByTestId('stack-gate-dialog')
    expect(dialog.textContent).toContain('received 503')
    expect(dialog.textContent).toContain('başlatılmadı')
    expect(dialog.querySelector('a')?.getAttribute('href')).toBe('http://127.0.0.1:8200/ui')
    expect(dialog.querySelector('b')).toBeNull()
  })

  it('tells that running services were left alone on restart', () => {
    open('restart')
    expect(screen.getByTestId('stack-gate-dialog').textContent).toContain('çalışan servislere dokunulmadı')
  })

  it('retries, forces and opens the check output, closing first', () => {
    const { request, close } = open()
    fireEvent.click(screen.getByTestId('stack-gate-retry'))
    fireEvent.click(screen.getByTestId('stack-gate-force'))
    fireEvent.click(screen.getByRole('button', { name: 'Kontrolün çıktısını aç' }))
    expect(request.retry).toHaveBeenCalledTimes(1)
    expect(request.force).toHaveBeenCalledTimes(1)
    expect(request.openRun).toHaveBeenCalledWith('r1')
    expect(close).toHaveBeenCalledTimes(3)
  })

  it('recognises only errors that carry failed checks', () => {
    expect(isStackGateError(Object.assign(new Error('x'), { failed_checks: [] }))).toBe(true)
    expect(isStackGateError(new Error('x'))).toBe(false)
  })
})
