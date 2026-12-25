import { twMerge } from 'tailwind-merge'

// Çakışan Tailwind sınıflarında sonuncusu kazanır: cn(button, buttonPrimary) gerçekten yeşil olur.
export const cn = (...parts: Array<string | false | null | undefined>) => twMerge(parts.filter(Boolean).join(' '))

// Wingie Enuygun ölçeği: düğme 44 (varsayılan) / 36 (small); ikon düğmesi 36 / 32 (ghost); radius 8px.
// Kart radius'u 12px (card), modal 12px. Yazı 14 (varsayılan) / 13 (small).
const control = 'inline-flex items-center justify-center gap-2 cursor-pointer rounded-lg border border-line bg-surface text-[14px] leading-none font-semibold text-strong no-underline whitespace-nowrap transition-[background,border-color,color,transform] duration-150 hover:border-line-strong hover:bg-control-hover active:translate-y-px disabled:translate-none disabled:cursor-not-allowed disabled:opacity-50 [&_svg]:size-[18px] [&_svg]:shrink-0'

export const button = `${control} min-h-11 px-4`
export const buttonSmall = 'min-h-9 px-3 text-[13px] [&_svg]:size-4'
// Birincil eylem: dolu Wingie yeşili (#2dc44d), beyaz metin.
export const buttonPrimary = 'border-accent bg-accent font-bold text-on-primary hover:border-accent-hover hover:bg-accent-hover'
export const buttonDanger = 'border-red-border bg-surface text-red-text hover:border-red-border hover:bg-red-soft'
export const buttonDangerSubtle = 'border-red-border bg-transparent text-red-text hover:bg-red-soft'
export const buttonCopied = 'border-green-border bg-green-soft text-green-strong'
export const iconButton = cn(control, 'size-9 p-0 [&_svg]:size-4')
// Kenarlıksız ikon düğmesi: satır içi ok, kopyala, kapat, favori, satır menüsü.
export const iconButtonGhost = cn(control, 'size-8 p-0 border-transparent bg-transparent text-muted hover:border-transparent hover:bg-control-hover hover:text-strong [&_svg]:size-4')
export const iconButtonDangerSubtle = 'border-transparent bg-transparent text-red-text hover:border-red-border hover:bg-red-soft'

// Form alanı: 44px, 8px radius, odakta mavi kenar + açık mavi halka. Yoğun formlar için fieldSmall ekle: cn(field, fieldSmall).
export const field = 'h-11 rounded-lg border border-line bg-surface px-3.5 text-[14px] text-strong outline-none placeholder:text-faint focus:border-blue focus:shadow-[0_0_0_3px_var(--blue-soft)]'
export const fieldSmall = 'h-9 px-3 text-[13px]'

// Kart: beyaz yüzey, 1px kenar, 12px radius, gölgesiz (tasarım kartları yalnız kenarla ayırır).
export const card = 'rounded-xl border border-line bg-surface'
// Kenarlı satır ayırıcısı için sabit: tablo ve liste satırları kart kenarından daha açık çizgi kullanır.
export const rowDivider = 'border-line-soft'

// Dialog kabuğu: genişliği çağıran verir, ör. cn(modalShell, 'w-[min(540px,calc(100vw-28px))]').
export const modalShell = 'fixed top-1/2 left-1/2 z-50 max-h-[86vh] w-[min(470px,calc(100vw-28px))] -translate-x-1/2 -translate-y-1/2 overflow-auto rounded-xl border border-line bg-surface p-6 shadow-float'
// banner sayfanın üstündeki uyarı satırıdır; rengi kullanan verir.
export const banner = 'mx-6 mb-4 flex items-center gap-3 rounded-lg border px-4 py-2.5 text-[14px] max-[620px]:mx-3.5'
export const modalScrim = 'modal-scrim fixed inset-0 z-[49] border-0 bg-overlay-strong'
export const modalIcon = 'flex size-11 items-center justify-center rounded-[10px] border [&_svg]:h-5 [&_svg]:w-auto'
export const modalIconDanger = 'border-red-border bg-red-soft text-red-text'
export const modalIconSafe = 'border-green-border bg-green-soft text-green-strong'
export const modalTitle = 'mt-4 mb-2 text-[20px] leading-7 font-bold'
export const modalCopy = 'm-0 text-[13px] leading-5 text-muted'
export const modalFoot = 'mt-6 flex justify-end gap-2'
export const modalLabel = 'mt-3 flex flex-col gap-1.5 text-[13px] font-semibold text-secondary'
export const modalControl = field

// Rozetler: chip yuvarlak filtre/etiket hapı; kindBadge büyük harfli tür etiketi (STACK, TASK).
export const chip = 'rounded-full border border-line bg-chip px-2.5 py-1 text-[12px] leading-[1.35] font-semibold text-secondary'
export const kindBadge = 'inline-flex items-center rounded bg-chip px-1.5 text-[11px] leading-[18px] font-bold tracking-[.04em] text-secondary uppercase'

// Tablo kabı: <div className={tableWrap}><table>…</table></div>. Başlık #f7f8f8 zemin, satır ayırıcı line-soft.
export const tableWrap = 'overflow-x-auto [&_table]:w-full [&_table]:border-collapse [&_th]:h-10 [&_th]:border-t [&_th]:border-line-soft [&_th]:bg-table [&_th]:px-3 [&_th]:text-left [&_th]:text-[12px] [&_th]:font-semibold [&_th]:whitespace-nowrap [&_th]:text-muted [&_td]:h-11 [&_td]:border-t [&_td]:border-line-soft [&_td]:px-3 [&_td]:text-[13px] [&_td]:whitespace-nowrap [&_td]:text-secondary [&_td_strong]:font-semibold [&_td_strong]:text-strong [&_tbody_tr:hover]:bg-hover'

// Segment kontrol (sekme grubu): <div className={segmented} role="tablist"><button role="tab" className={cn(segmentItem, active && segmentItemActive)}>…
export const segmented = 'inline-flex h-11 items-center rounded-[10px] bg-inset p-[3px]'
export const segmentItem = 'inline-flex h-full cursor-pointer items-center gap-2 rounded-lg border-0 bg-transparent px-4 text-[13px] font-semibold text-secondary hover:text-strong'
export const segmentItemActive = 'bg-surface font-bold text-strong shadow-[0_0_4px_0_rgba(0,0,0,.08),0_3px_1px_-2px_rgba(0,0,0,.10)]'
