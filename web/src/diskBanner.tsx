import { HardDrive } from 'lucide-react'
import type { DiskInfo } from './types'
import { cn } from './ui'

// Sunucu boş alanı ondalık GB (1e9) olarak raporlar; panel de aynı birimle gösterir.
export const freeGigabytes = (disk: DiskInfo) => (disk.free_bytes / 1e9).toFixed(1)

export function diskBannerText(disk: DiskInfo): string | null {
  if (disk.level === 'critical') return `Disk is almost full: ${freeGigabytes(disk)} GB free. AgentShell will not start new runs until you free space.`
  if (disk.level === 'low') return `Disk space is low: ${freeGigabytes(disk)} GB free`
  return null
}

// DiskBanner disk yeterliyken hiçbir şey çizmez; low sarı, critical kırmızı uyarı gösterir.
export function DiskBanner({ disk }: { disk?: DiskInfo }) {
  if (!disk) return null
  const text = diskBannerText(disk)
  if (!text) return null
  const critical = disk.level === 'critical'
  return (
    <div
      role="alert"
      data-testid="disk-banner"
      data-level={disk.level}
      className={cn(
        'mx-[26px] mb-[15px] flex items-center gap-2.5 rounded-md border px-3 py-[9px] text-[12px] font-medium max-[620px]:mx-3.5 max-[620px]:mb-3 [&_svg]:size-[15px] [&_svg]:shrink-0',
        critical ? 'border-red-border bg-red-soft text-red-text' : 'border-amber-border bg-amber-soft text-amber-text',
      )}
    >
      <HardDrive aria-hidden="true" />
      <span>{text}</span>
    </div>
  )
}
