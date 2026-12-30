// Notice sunucunun gönderdiği bildirimdir: url tıklanınca panelde açılacak yol.
export interface Notice { title: string; text: string; url: string }
export type NoticePermission = NotificationPermission | 'unsupported'

// Mac uygulamasında bildirimi uygulamanın kendisi gösterir; penceresindeki tarayıcı izni kullanılmaz (adı mac/main.swift verir).
export const noticePermission = (): NoticePermission => typeof Notification === 'undefined' || navigator.userAgent.includes('AgentShellMac') ? 'unsupported' : Notification.permission

export async function askNoticePermission(): Promise<NoticePermission> {
  if (noticePermission() === 'default') await Notification.requestPermission()
  return noticePermission()
}

// showNotice bildirimi gösterir; tıklanınca sekmeyi öne getirip adresi açar. Aynı bildirim birden çok sekmede açıksa etiketi aynı olduğu için bir kez görünür.
export function showNotice(notice: Notice, open: (url: string) => void) {
  const shown = new Notification(notice.title, { body: notice.text, icon: '/agent_shell_logo-180.png', tag: notice.url })
  shown.onclick = () => { window.focus(); shown.close(); open(notice.url) }
}

// LoungeTarget bildirimden gelen adresin Meydan'da göstereceği karttır ya da mesajdır: /lounge?reply=34, /lounge?message=366, /lounge?page=12. MR listesinin kimliği yoktur: /lounge?reviews=1.
export interface LoungeTarget { kind: 'reply' | 'message' | 'page' | 'reviews'; id: number }

export function loungeTarget(search: string): LoungeTarget | null {
  const query = new URLSearchParams(search)
  for (const kind of ['reply', 'message', 'page', 'reviews'] as const) {
    const id = Number(query.get(kind))
    if (Number.isInteger(id) && id > 0) return { kind, id }
  }
  return null
}
