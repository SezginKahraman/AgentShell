import type { MCPClient } from './types'

// ClientChips bağlı MCP istemcileridir; aynı addakiler tek etikette sayısıyla durur.
export function ClientChips({ clients }: { clients: MCPClient[] }) {
  const groups = new Map<string, MCPClient[]>()
  clients.forEach(client => groups.set(client.name, [...groups.get(client.name) ?? [], client]))
  return <>{[...groups].map(([name, same]) => <span key={name} className="flex max-w-full items-baseline gap-1.5 rounded border border-green-border bg-green-soft px-1.5 py-[3px] text-[12px] text-green-strong" title={`Köprü PID ${same.map(client => client.pid ?? 'bilinmiyor').join(', ')}`}><span className="truncate">{name}</span>{same.length > 1 && <strong className="tabular-nums">+{same.length}</strong>}</span>)}</>
}
