import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { OpenInAppButton } from './chatApp'
import { openedApps } from './test/openedApps'

afterEach(() => { cleanup(); vi.restoreAllMocks() })

it('opens a chat in the app that holds it and offers nothing for a chat without a window', () => {
  const opened = openedApps()
  render(<><OpenInAppButton id="a 1" name="VCC" app="vscode" /><OpenInAppButton id="b" name="Slack" app="desktop" /><OpenInAppButton id="c" name="Kabuk" app="terminal" /><OpenInAppButton id="d" name="Panel" /></>)
  expect(screen.getAllByRole('button')).toHaveLength(2)
  fireEvent.click(screen.getByRole('button', { name: "VCC sohbetini VS Code'da aç" }))
  fireEvent.click(screen.getByRole('button', { name: "Slack sohbetini Claude Desktop'ta aç" }))
  expect(opened()).toEqual(['vscode://anthropic.claude-code/open?session=a%201', 'claude://resume?session=b'])
})
