import type { SprintOverride, WorkSprint } from './types'

// Sprintler takvim aylarıdır (yerel saat); sunucudaki workitems.Sprints ile aynı kuralı izler. Demo adaptörü ve ekran bunu kullanır.

const MONTHS = ['Ocak', 'Şubat', 'Mart', 'Nisan', 'Mayıs', 'Haziran', 'Temmuz', 'Ağustos', 'Eylül', 'Ekim', 'Kasım', 'Aralık']
const pad = (value: number) => String(value).padStart(2, '0')
// dateKey yerel günün sunucuyla konuşulan yazımıdır (2026-12-25).
export const dateKey = (date: Date) => `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`

export const monthID = (date: Date) => `${date.getFullYear()}-${pad(date.getMonth() + 1)}`

// defaultSprint kimliği "2026-12" olan takvim ayının varsayılan sprintidir.
export function defaultSprint(id: string): WorkSprint {
  const [year, month] = id.split('-').map(Number)
  const first = new Date(year, month - 1, 1)
  const last = new Date(year, month, 0)
  return { id, name: `${MONTHS[month - 1]} ${year}`, start: dateKey(first), end: dateKey(last), overridden: false, current: false }
}

// sprintsAround bugünün ayından `past` ay öncesinden `future` ay sonrasına kadar sprintleri eskiden yeniye döner; değişiklikler uygulanır.
export function sprintsAround(now: Date, overrides: Record<string, SprintOverride>, past: number, future: number): WorkSprint[] {
  const out: WorkSprint[] = []
  for (let offset = -past; offset <= future; offset++) {
    const month = new Date(now.getFullYear(), now.getMonth() + offset, 1)
    const base = defaultSprint(monthID(month))
    const override = overrides[base.id]
    out.push({
      ...base,
      ...(override ? { name: override.name?.trim() || base.name, start: override.start || base.start, end: override.end || base.end, overridden: true } : {}),
      current: offset === 0,
    })
  }
  return out
}

// sprintRange sprintin yarı açık yerel aralığıdır: Start günü 00:00'dan End gününü izleyen günün 00:00'ına.
export function sprintRange(sprint: Pick<WorkSprint, 'start' | 'end'>): { from: Date; to: Date } {
  const [sy, sm, sd] = sprint.start.split('-').map(Number)
  const [ey, em, ed] = sprint.end.split('-').map(Number)
  return { from: new Date(sy, sm - 1, sd), to: new Date(ey, em - 1, ed + 1) }
}

// formatDay "03.12" yazar; başka yıldaysa yıl da eklenir ("03.12.25").
export function formatDay(iso: string | Date, now: Date = new Date()): string {
  const date = typeof iso === 'string' ? new Date(iso) : iso
  const base = `${pad(date.getDate())}.${pad(date.getMonth() + 1)}`
  return date.getFullYear() === now.getFullYear() ? base : `${base}.${String(date.getFullYear()).slice(2)}`
}
