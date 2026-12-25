import { useState } from 'react'
import { BellRing, X } from 'lucide-react'
import type { NoticePermission } from './notices'
import type { LoungeSnapshot } from './types'
import { banner, button, buttonSmall, cn, iconButtonGhost } from './ui'

const HIDDEN_KEY = 'agentshell.noticeBanner.hidden'
const readHidden = () => { try { return sessionStorage.getItem(HIDDEN_KEY) === '1' } catch { return false } }

// NoticeBanner bildirimi gösterecek bir Mac uygulaması ya da izinli sekme yokken çıkar: o zaman bildirime tıklamak paneli değil Script Editor'ı açar.
// Kapatınca bu sekmede bir daha çıkmaz.
export function NoticeBanner({ snapshot, permission, onAsk }: { snapshot: Pick<LoungeSnapshot, 'mac_notifications' | 'has_notifier'> | null; permission: NoticePermission; onAsk: () => void }) {
  const [hidden, setHidden] = useState(readHidden)
  if (hidden || !snapshot?.mac_notifications || snapshot.has_notifier !== false || (permission !== 'default' && permission !== 'denied')) return null
  const hide = () => { setHidden(true); try { sessionStorage.setItem(HIDDEN_KEY, '1') } catch { /* özel kip */ } }
  return <div role="status" data-testid="notice-banner" className={cn(banner, 'border-amber-border bg-amber-soft text-amber-text [&_svg]:size-4 [&_svg]:shrink-0')}>
    <BellRing /><span className="flex-1"><strong>Bildirime tıklayınca panel açılmıyor.</strong> {permission === 'default' ? 'Bu sekmeye izin ver ya da Mac uygulamasını aç.' : 'Bu sitenin bildirim izni kapalı: adres çubuğunun solundaki simgeden aç ya da Mac uygulamasını kullan.'}</span>
    {permission === 'default' && <button type="button" className={cn(button, buttonSmall)} onClick={onAsk}>İzin ver</button>}
    <button type="button" aria-label="Uyarıyı kapat" className={cn(iconButtonGhost, 'shrink-0')} onClick={hide}><X /></button>
  </div>
}
