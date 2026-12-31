import { splitFiles } from './attachments'
import type { ChatFolders, LoungeMessage } from './types'

// AgentRequest "yeni ajan lazım" diyen Meydan mesajından doldurulan yeni sohbettir; kullanıcı başlatmadan önce hepsini değiştirebilir.
// model önceden seçilen modeldir. unfinished dolu mesajı kullanıcının tamamlayacağını söyler: imleç sonda açılır, klasör pencerenin kendi varsayılanıdır.
export interface AgentRequest { text: string; prompt: string; workItem?: string; repo?: string; model?: string; unfinished?: boolean }

const WANTS = /(?:^|[^\p{L}])(?:yeni|ayrı|başka)\s+(?:bir\s+)?(?:tane\s+)?(?:agent|ajan|sohbet)\p{L}*/u
const QUESTION = /\?|(?:^|\s)m[ıiuü](?:\s|$)/u
const KEY = /\b(?!(?:UTF|SHA|ISO|RFC|AES|HTTP)-)[A-Z][A-Z0-9]+-\d+\b/

// readAgentRequest metin yeni ajan istiyorsa doldurulmuş isteği döner. Ada seslenen mesaj ve "yeni ajan açıldı mı?" gibi soru istek sayılmaz.
export function readAgentRequest(text: string, replyTo?: Pick<LoungeMessage, 'nickname' | 'kind' | 'text' | 'work_item'> | null, repoOf?: (key: string) => string | undefined): AgentRequest | null {
  const lower = text.toLocaleLowerCase('tr') // büyük İ, i bayrağıyla eşleşmez
  if (!WANTS.test(lower) || QUESTION.test(lower) || text.includes('@')) return null
  const workItem = text.match(KEY)?.[0] ?? replyTo?.work_item
  const replied = splitFiles(replyTo?.text ?? '')
  const about = replyTo && `Bu mesaj üzerine söyledi (${replyTo.kind === 'user' ? 'kullanıcı' : replyTo.nickname}): "${replied.text}"${replied.files.map(file => `\nMesajındaki dosya: ${file.path}`).join('')}`
  const item = workItem && `İlgili madde ${workItem}. Kaydını AgentShell'den (get_work_item) oku.`
  return { text, workItem, repo: workItem && repoOf?.(workItem), prompt: [`Kullanıcı seni Meydan'dan şu iş için açtı: "${text}"`, about, item, 'Önce ne anladığını ve ne yapacağını kısaca yaz.'].filter(Boolean).join('\n\n') }
}

// pickFolder metinde adı geçen repoyu, yoksa maddenin reposunu, o da yoksa bütün repoların üst klasörünü seçer.
export function pickFolder(folders: ChatFolders, request: Pick<AgentRequest, 'text' | 'repo'>): string | undefined {
  const words = new Set(request.text.toLowerCase().split(/[^a-z0-9_-]+/))
  const known = [...folders.projects, ...folders.recent]
  return (known.find(item => words.has(item.name.toLowerCase())) ?? known.find(item => item.name === request.repo))?.path ?? folders.root ?? folders.recent[0]?.path
}
