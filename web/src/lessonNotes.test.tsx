import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { KnownErrorChip, LessonNotes } from './lessonNotes'

describe('LessonNotes', () => {
  it('shows the fix with a working link, the matched line and the lesson path', () => {
    render(<LessonNotes lessons={[{ title: 'Vault mühürlü', fix: 'http://127.0.0.1:8200/ui adresinden aç.', doc: '/Users/dev/kb/vault.md', line: 'Vault is sealed' }]} />)
    expect(screen.getByRole('link').getAttribute('href')).toBe('http://127.0.0.1:8200/ui')
    const note = screen.getByTestId('lesson-note').textContent
    expect(note).toContain('Vault is sealed')
    expect(note).toContain('~/kb/vault.md')
  })
  it('renders nothing without a known error', () => {
    const { container } = render(<><LessonNotes lessons={[]} /><LessonNotes /><KnownErrorChip /></>)
    expect(container.innerHTML).toBe('')
  })
})
