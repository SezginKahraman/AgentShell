import type { ChatMode } from './types'

// Sohbet izin kipleri: yalnız bu üçü sunulur; bypassPermissions hiçbir yerde yoktur (sunucu da 400 verir).
export const PERMISSION_MODES: ChatMode[] = ['default', 'acceptEdits', 'plan']
export const CHAT_MODE_LABEL: Record<ChatMode, string> = { default: 'Varsayılan', acceptEdits: 'Düzenlemeleri kabul et', plan: 'Plan' }
export const isChatMode = (value: unknown): value is ChatMode => typeof value === 'string' && (PERMISSION_MODES as string[]).includes(value)
