import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { Markdown, safeHref } from './markdown'

afterEach(cleanup)

describe('safeHref', () => {
  it('lets only http and https addresses through', () => {
    expect(safeHref('https://jira.example.com/browse/HOT-1')).toBe('https://jira.example.com/browse/HOT-1')
    expect(safeHref(' http://a.example.com ')).toBe('http://a.example.com')
    for (const bad of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'data:text/html,<b>', 'file:///etc/passwd', '~/notes/a.md', '/Users/x/a.md', '//evil.example.com', 'ftp://x', 'https://', '']) expect(safeHref(bad)).toBeNull()
  })
})

describe('Markdown', () => {
  it('renders raw HTML as text and never creates elements from it', () => {
    const { container } = render(<Markdown text={'<script>window.hacked=1</script>\n<img src=x onerror="window.hacked=2">\n<b>kalın değil</b>'} />)
    expect(container.querySelector('script')).toBeNull()
    expect(container.querySelector('img')).toBeNull()
    expect(container.querySelector('b')).toBeNull()
    expect(container).toHaveTextContent('<script>window.hacked=1</script>')
    expect(container).toHaveTextContent('<img src=x onerror="window.hacked=2">')
    expect((window as unknown as { hacked?: number }).hacked).toBeUndefined()
  })

  it('opens http links in a new tab with noopener noreferrer and leaves other schemes as text', () => {
    render(<Markdown text={'[Jira](https://jira.example.com/browse/HOT-1) ve [kötü](javascript:alert(1)) ve [yol](~/notes/a.md) ve [[Takip Panosu]]'} />)
    const link = screen.getByRole('link', { name: 'Jira' })
    expect(link).toHaveAttribute('href', 'https://jira.example.com/browse/HOT-1')
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    expect(screen.getAllByRole('link')).toHaveLength(1)
    expect(screen.getByTestId('markdown')).toHaveTextContent('kötü ve yol ve Takip Panosu')
  })

  it('draws a task list as boxes', () => {
    render(<Markdown text={'- [ ] Platform **boş** mu?\n- [x] Yetki verildi\n- [a] değil'} />)
    expect(screen.getAllByRole('listitem').map(item => item.textContent)).toEqual(['Platform boş mu?', '✓Yetki verildi', '[a] değil'])
    expect(screen.getAllByRole('img').map(box => box.getAttribute('aria-label'))).toEqual(['Yapılacak', 'Yapıldı'])
  })
  it('renders bold, italic, code, headings, nested lists, tables and code fences', () => {
    const text = ['## Başlık', '', '**kalın** ve *italik* ve `kod`', '- bir', '  - iç', '- iki', '', '1. ilk', '2. ikinci', '', '| A | B |', '|---|---|', '| x | **y** |', '', '```', '# kod içi', '<b>ham</b>', '```', '', '> alıntı'].join('\n')
    const { container } = render(<Markdown text={text} />)
    expect(screen.getByRole('heading', { name: 'Başlık' })).toBeInTheDocument()
    expect(container.querySelector('strong')).toHaveTextContent('kalın')
    expect(container.querySelector('em')).toHaveTextContent('italik')
    expect(container.querySelector('code')).toHaveTextContent('kod')
    expect(container.querySelectorAll('ul')).toHaveLength(2)
    expect(container.querySelector('ol')?.querySelectorAll('li')).toHaveLength(2)
    expect(container.querySelectorAll('th')).toHaveLength(2)
    expect(container.querySelector('td strong')).toHaveTextContent('y')
    expect(container.querySelector('pre')).toHaveTextContent('# kod içi <b>ham</b>')
    expect(container.querySelector('pre b')).toBeNull()
    expect(container.querySelector('blockquote')).toHaveTextContent('alıntı')
  })

  it('keeps line breaks inside a paragraph', () => {
    const { container } = render(<Markdown text={'**Claude oturumu:** yok\n**Test ortamı:** stage'} />)
    expect(container.querySelectorAll('br')).toHaveLength(1)
  })
})
