import { twMerge } from 'tailwind-merge'

// Çakışan Tailwind sınıflarında sonuncusu kazanır: cn(button, buttonPrimary) gerçekten yeşil olur.
export const cn = (...parts: Array<string | false | null | undefined>) => twMerge(parts.filter(Boolean).join(' '))

// Ölçek: düğme 28 (small) / 32 (varsayılan); ikon 14 / 16; yazı 12 / 13.
const control = 'inline-flex items-center justify-center gap-1.5 cursor-pointer rounded-md border border-line bg-raised text-[13px] leading-none text-strong no-underline whitespace-nowrap transition-[background,border-color,color,transform] duration-150 hover:border-line-strong hover:bg-control-hover active:translate-y-px disabled:translate-none disabled:cursor-not-allowed disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0'

export const button = `${control} min-h-8 px-3`
export const buttonSmall = 'min-h-7 px-2.5 text-xs [&_svg]:size-3.5'
export const buttonPrimary = 'border-green-border bg-green-soft text-green-strong hover:border-green-border hover:bg-green-soft hover:brightness-[.97]'
export const buttonDanger = 'border-red-border bg-red-soft text-red-text hover:border-red-border hover:bg-red-soft hover:brightness-[.97]'
export const buttonDangerSubtle = 'border-red-border bg-transparent text-red-text hover:bg-red-soft'
export const buttonCopied = 'border-green-border bg-green-soft text-green-strong'
export const iconButton = `${control} size-8 p-0`
// Kenarlıksız ikon düğmesi: satır içi ok, kopyala, kapat, favori, satır menüsü.
export const iconButtonGhost = `${control} size-7 p-0 border-transparent bg-transparent text-muted hover:border-transparent hover:bg-control-hover hover:text-strong [&_svg]:size-3.5`
export const iconButtonDangerSubtle = 'border-transparent bg-transparent text-red-text hover:border-red-border hover:bg-red-soft'
