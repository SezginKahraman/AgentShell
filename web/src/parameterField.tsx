import type { CommandParameter } from './types'
import { cn, modalControl } from './ui'

// Tek bir başlatma parametresinin alanı: parametre penceresi ve worktree başlatma penceresi aynı alanı kullanır.
// turkish sabit metinleri Türkçe yazar (worktree penceresi Türkçedir).
export function ParameterField({ id, parameter, value, onChange, turkish }: { id: string; parameter: CommandParameter; value: string; onChange: (value: string) => void; turkish?: boolean }) {
  const control = parameter.type === 'choice'
    ? <select className={modalControl} id={id} value={value} onChange={event => onChange(event.target.value)} required={parameter.required}><option value="">{turkish ? 'Seçin…' : 'Select…'}</option>{parameter.options?.map(option => <option key={option} value={option}>{option}</option>)}</select>
    : parameter.type === 'boolean'
      ? <input id={id} type="checkbox" checked={value === 'true'} onChange={event => onChange(event.target.checked ? 'true' : 'false')} />
      : <input className={modalControl} id={id} type={parameter.type === 'secret' ? 'password' : parameter.type === 'number' ? 'number' : 'text'} value={value} onChange={event => onChange(event.target.value)} placeholder={parameter.placeholder} required={parameter.required} autoComplete={parameter.type === 'secret' ? 'off' : undefined} spellCheck={parameter.type === 'secret' ? false : undefined} />
  const delivery = parameter.binding === 'stdin' ? 'stdin' + (parameter.append_newline ? ' + newline' : '') : (turkish ? 'geçici env · ' : 'temporary env · ') + parameter.env_var
  return <div className={cn('grid gap-1.5', parameter.type === 'boolean' && 'grid-cols-[auto_1fr] [&_label]:col-start-2 [&_label]:row-start-1 [&_input]:col-start-1 [&_input]:row-start-1 [&_small]:col-span-full [&_em]:col-span-full')}><label className="flex items-center gap-2 text-[12px] font-semibold text-secondary" htmlFor={id}>{parameter.label}{parameter.required && <span className="rounded-full border border-amber-border bg-amber-soft px-[5px] py-0.5 text-[11px] text-amber-text uppercase">{turkish ? 'Zorunlu' : 'Required'}</span>}</label>{control}{parameter.description && <small className="text-[12px] leading-[1.45] text-faint">{parameter.description}</small>}<em className="font-mono text-[11px] text-green-strong not-italic">{delivery}</em></div>
}
