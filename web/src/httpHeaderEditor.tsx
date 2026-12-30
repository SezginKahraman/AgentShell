import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Trash2 } from 'lucide-react'
import { TemplateField } from './httpTemplate'
import { headerJSONFromRows, headerNameSuggestions, headerValueSuggestions, nextHeaderID, rowsFromHeaderJSON, withTrailingHeaderRow, type HeaderRow } from './httpHeaders'
import { button, buttonSmall, cn, field, fieldSmall, iconButtonGhost } from './ui'

const btnSmall = cn(button, buttonSmall)
const nameField = cn(field, fieldSmall, 'w-full font-mono')

function SuggestBox({
  value,
  suggestions,
  open,
  active,
  onActive,
  onPick,
  onOpen,
  onClose,
  children,
}: {
  value: string
  suggestions: string[]
  open: boolean
  active: number
  onActive: (index: number) => void
  onPick: (value: string) => void
  onOpen: () => void
  onClose: () => void
  children: ReactNode
}) {
  const matches = suggestions
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (!open || !matches.length) return
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      onActive((active + 1) % matches.length)
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      onActive((active - 1 + matches.length) % matches.length)
    } else if (event.key === 'Enter') {
      event.preventDefault()
      onPick(matches[active] ?? matches[0])
    } else if (event.key === 'Escape') {
      event.preventDefault()
      onClose()
    }
  }
  return <div className="relative min-w-0" onKeyDown={onKeyDown}>
    <div onFocus={onOpen} onBlur={onClose}>{children}</div>
    {open && !!matches.length && <div className="absolute top-[calc(100%+4px)] right-0 left-0 z-[8] grid max-h-[180px] overflow-auto rounded-lg border border-line bg-surface p-1 shadow-float" role="listbox" onMouseDown={event => event.preventDefault()}>
      {matches.map((option, index) => <button
        key={option}
        type="button"
        role="option"
        aria-selected={index === active}
        className={cn('w-full cursor-pointer rounded-md border-0 bg-transparent px-2.5 py-[7px] text-left font-mono text-[13px] leading-[1.35] text-inherit hover:bg-blue-soft', index === active && 'bg-blue-soft')}
        onMouseEnter={() => onActive(index)}
        onClick={() => onPick(option)}
      >{option}</button>)}
    </div>}
    <span hidden>{value}</span>
  </div>
}

export function HeaderEditor({
  value,
  vars,
  envName,
  onDefineVar,
  onChange,
}: {
  value: string
  vars: Record<string, string>
  envName: string
  onDefineVar?: (key: string, value: string) => Promise<void>
  onChange: (value: string) => void
}) {
  const [rows, setRows] = useState<HeaderRow[]>(() => rowsFromHeaderJSON(value) ?? [{ id: nextHeaderID(), name: '', value: '' }])
  const [bulk, setBulk] = useState(() => rowsFromHeaderJSON(value) == null && value.trim() !== '')
  const [suggest, setSuggest] = useState<{ id: string; field: 'name' | 'value'; active: number } | null>(null)
  const written = useRef(value)

  useEffect(() => {
    if (value === written.current) return
    written.current = value
    const parsed = rowsFromHeaderJSON(value)
    if (!parsed) {
      setBulk(true)
      return
    }
    setRows(parsed)
    setBulk(false)
  }, [value])

  const commit = (next: HeaderRow[]) => {
    const listed = withTrailingHeaderRow(next)
    setRows(listed)
    const json = headerJSONFromRows(listed)
    written.current = json
    onChange(json)
  }

  const updateRow = (id: string, patch: Partial<HeaderRow>) => {
    commit(rows.map(row => row.id === id ? { ...row, ...patch } : row))
    setSuggest(current => current?.id === id ? { ...current, active: 0 } : current)
  }

  const removeRow = (id: string) => {
    const next = rows.filter(row => row.id !== id)
    commit(next.length ? next : [])
  }

  if (bulk) {
    return <div className="grid gap-2">
      <div className="flex items-center justify-between text-[12px] font-semibold text-muted">
        <span>JSON</span>
        <button type="button" className={btnSmall} data-testid="http-headers-rows" disabled={rowsFromHeaderJSON(value) == null} onClick={() => setBulk(false)}>Anahtar-değer</button>
      </div>
      <TemplateField multiline minHeight={72} ariaLabel="İstek başlıkları" testId="http-request-headers" value={value} vars={vars} envName={envName} onDefineVar={onDefineVar} onChange={next => { written.current = next; onChange(next) }} />
    </div>
  }

  return <div className="grid gap-2">
    <div className="flex items-center justify-between text-[12px] font-semibold text-muted">
      <span>Başlıklar</span>
      <button type="button" className={btnSmall} data-testid="http-headers-bulk" onClick={() => setBulk(true)}>Toplu düzenle</button>
    </div>
    <div className="grid gap-1.5">
      {rows.map((row, index) => {
        const nameOpen = suggest?.id === row.id && suggest.field === 'name'
        const valueOpen = suggest?.id === row.id && suggest.field === 'value'
        const names = headerNameSuggestions(row.name)
        const values = headerValueSuggestions(row.name, row.value)
        return <div className="grid grid-cols-[minmax(0,0.9fr)_minmax(0,1.3fr)_36px] items-start gap-1.5" key={row.id}>
          <SuggestBox
            value={row.name}
            suggestions={names}
            open={!!nameOpen}
            active={nameOpen ? suggest.active : 0}
            onActive={active => setSuggest({ id: row.id, field: 'name', active })}
            onOpen={() => setSuggest({ id: row.id, field: 'name', active: 0 })}
            onClose={() => setSuggest(current => current?.id === row.id && current.field === 'name' ? null : current)}
            onPick={name => {
              updateRow(row.id, { name })
              setSuggest(null)
            }}
          >
            <input className={nameField} aria-label={`${index + 1}. başlık adı`} data-testid={`http-header-name-${index}`} value={row.name} placeholder="Accept" spellCheck={false} onChange={event => updateRow(row.id, { name: event.target.value })} />
          </SuggestBox>
          <SuggestBox
            value={row.value}
            suggestions={values}
            open={!!valueOpen}
            active={valueOpen ? suggest.active : 0}
            onActive={active => setSuggest({ id: row.id, field: 'value', active })}
            onOpen={() => setSuggest({ id: row.id, field: 'value', active: 0 })}
            onClose={() => setSuggest(current => current?.id === row.id && current.field === 'value' ? null : current)}
            onPick={headerValue => {
              updateRow(row.id, { value: headerValue })
              setSuggest(null)
            }}
          >
            <TemplateField ariaLabel={`${index + 1}. başlık değeri`} testId={`http-header-value-${index}`} value={row.value} vars={vars} envName={envName} onDefineVar={onDefineVar} placeholder="application/json" onChange={headerValue => updateRow(row.id, { value: headerValue })} />
          </SuggestBox>
          <button type="button" className={cn(iconButtonGhost, 'size-9 hover:bg-red-soft hover:text-red-text')} aria-label={`${index + 1}. başlığı kaldır`} data-testid={`http-header-remove-${index}`} disabled={!row.name && !row.value} onClick={() => removeRow(row.id)}><Trash2 /></button>
        </div>
      })}
    </div>
  </div>
}
