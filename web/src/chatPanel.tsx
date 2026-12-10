import { Bot, Check, Code, Copy, Cpu, Diamond, ExternalLink, Fingerprint, Folder, FolderOpen, GitBranch, ListTree, ShieldCheck, X } from 'lucide-react'
import type { ReactNode } from 'react'
import { useState } from 'react'
import { baseName, latestRepo, shortId } from './agents'
import { AgentBot, botStateOf } from './agentBot'
import { railBadge } from './chatRail'
import { CHAT_MODE_LABEL } from './chatMode'
import type { AgentSession, ChatCapabilities, ChatMode } from './types'
import { cn } from './ui'

// Sağ panel "Oturum": konuşmanın künyesi (madde, repo, klasör, model, session) ve terminalde devam etme kartı. Maliyet hiçbir yerde gösterilmez.

// tildePath ev klasörünü ~ ile kısaltır (/Users/ad/projects/x -> ~/projects/x).
export const tildePath = (path: string) => path.replace(/^\/(?:Users|home)\/[^/]+/, '~')

function PanelRow({ icon, label, children, testId }: { icon: ReactNode; label: string; children: ReactNode; testId: string }) {
  return <div className="flex items-center gap-3 border-t border-line-soft py-3 first:border-t-0" data-testid={testId}>
    <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-chip text-secondary [&_svg]:size-4" aria-hidden="true">{icon}</span>
    <div className="flex min-w-0 flex-1 flex-col gap-px"><span className="text-[11px] leading-4 text-muted">{label}</span><div className="flex min-w-0 items-center gap-1.5 text-[14px] leading-5 text-strong">{children}</div></div>
  </div>
}

const miniButton = 'inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-md border-0 bg-transparent text-muted hover:bg-hover hover:text-strong [&_svg]:size-3.5'

export interface SessionPanelProps {
  agent: AgentSession
  stateLabel: string
  // itemStatus bağlı maddenin Jira durumudur (panodan); onOpenItem maddenin sayfasını açar.
  itemStatus?: string
  onOpenItem?: () => void
  resume: string
  resumeCopied: boolean
  onCopyResume: () => void
  onDetails?: () => void
  onClose?: () => void
  overlay?: boolean
  // mode geçerli izin kipi; onOpenFolder sunucunun kayıtlı klasörünü açar (yol göndermez), capabilities hangi yerel eylemlerin gösterileceğini söyler.
  mode?: ChatMode
  capabilities?: ChatCapabilities
  onOpenFolder?: (which: 'cwd' | 'repo', withApp?: 'code') => Promise<void>
}

export function SessionPanel({ agent, stateLabel, itemStatus, onOpenItem, resume, resumeCopied, onCopyResume, onDetails, onClose, overlay, mode, capabilities, onOpenFolder }: SessionPanelProps) {
  const repo = latestRepo(agent)
  const cwd = agent.cwd || repo?.repo_root || ''
  const [copied, setCopied] = useState<'' | 'id' | 'cwd'>('')
  const copy = async (what: 'id' | 'cwd', text: string) => {
    try { await navigator.clipboard.writeText(text) } catch { /* pano kullanılamıyorsa görünür kalan metin yeter */ }
    setCopied(what)
    window.setTimeout(() => setCopied(current => (current === what ? '' : current)), 2000)
  }
  const [openNote, setOpenNote] = useState('')
  const open = async (which: 'cwd' | 'repo', withApp?: 'code') => {
    if (!onOpenFolder) return
    try { await onOpenFolder(which, withApp); setOpenNote(withApp ? 'VS Code açılıyor' : 'Klasör açılıyor') } catch (error) { setOpenNote(error instanceof Error ? error.message : 'Klasör açılamadı') }
    window.setTimeout(() => setOpenNote(''), 3000)
  }
  const canOpen = !!onOpenFolder && capabilities?.open_folder !== false
  const canCode = !!onOpenFolder && !!capabilities?.code
  const badge = railBadge(agent.effective_state)
  const subagents = agent.effective_state === 'ended' ? [] : (agent.subagents ?? []).filter(sub => !sub.stopped_at)
  return <aside className={cn('flex w-[300px] shrink-0 flex-col gap-4 overflow-y-auto border-l border-line-soft bg-raised px-5 py-6', overlay && 'absolute top-0 right-0 bottom-0 z-20 max-w-[92vw] shadow-[-12px_0_32px_rgba(0,0,0,.14)]')} aria-label="Oturum" data-testid="chat-panel">
    <div className="flex items-center justify-between gap-2">
      <h2 className="m-0 flex items-center gap-2.5 text-[15px] leading-[22px] font-bold"><AgentBot color={agent.color} state={botStateOf(agent, new Date())} size={32} animate={agent.effective_state === 'working'} />Oturum</h2>
      <span className={cn('inline-flex items-center gap-1.5 text-[12px] font-semibold', badge.pill.split(' ').filter(token => token.startsWith('text-')).join(' '))}><span className={cn('size-[7px] rounded-full', badge.dot)} aria-hidden="true" />{stateLabel}</span>
      {overlay && onClose && <button type="button" className={miniButton} aria-label="Paneli kapat" data-testid="chat-panel-close" onClick={onClose}><X /></button>}
    </div>
    <div className="rounded-[14px] border border-line-soft bg-surface px-3.5 py-0.5">
      {agent.work_item && <PanelRow icon={<Diamond />} label="Madde" testId="panel-item">
        {onOpenItem
          ? <a className="min-w-0 truncate font-mono text-[13px] font-bold text-blue-text hover:underline" href={`/work-items/${agent.work_item}`} data-testid="chat-item-link" title="Madde sayfasını aç" onClick={event => { if (event.metaKey || event.ctrlKey || event.shiftKey || event.button !== 0) return; event.preventDefault(); onOpenItem() }}>{agent.work_item}</a>
          : <span className="min-w-0 truncate font-mono text-[13px] font-bold">{agent.work_item}</span>}
        <a className={cn(miniButton, 'ml-auto')} href={`/work-items/${agent.work_item}`} target="_blank" rel="noopener noreferrer" aria-label={`${agent.work_item} yeni sekmede aç`} title="Yeni sekmede aç" data-testid="panel-item-external"><ExternalLink /></a>
      </PanelRow>}
      {itemStatus && <PanelRow icon={<ListTree />} label="Madde durumu" testId="panel-item-status"><span className="truncate">{itemStatus}</span></PanelRow>}
      <PanelRow icon={<GitBranch />} label="Repo" testId="panel-repo">
        {repo ? <><span className="min-w-0 flex-1 truncate" title={repo.repo_root}>{baseName(repo.repo_root)}</span>{repo.branch && <span className="min-w-0 max-w-[60%] truncate rounded bg-chip px-1.5 font-mono text-[11px] leading-5 text-secondary" title={repo.branch} data-testid="panel-branch">{repo.branch}</span>}
          {canOpen && <button type="button" className={cn(miniButton, 'ml-auto')} aria-label="Repo klasörünü aç" title="Repo klasörünü aç" data-testid="panel-repo-open" onClick={() => void open('repo')}><FolderOpen /></button>}</> : <span className="text-muted">-</span>}
      </PanelRow>
      <PanelRow icon={<Folder />} label="Klasör" testId="panel-cwd">
        {cwd
          ? <><span className="min-w-0 flex-1 truncate font-mono text-[12.5px]" title={cwd} data-testid="chat-cwd">{tildePath(cwd)}</span>
            {canOpen && <button type="button" className={miniButton} aria-label="Klasörü aç" title="Klasörü aç" data-testid="panel-cwd-open" onClick={() => void open('cwd')}><FolderOpen /></button>}
            {canCode && <button type="button" className={miniButton} aria-label="Klasörü VS Code'da aç" title="VS Code'da aç" data-testid="panel-cwd-code" onClick={() => void open('cwd', 'code')}><Code /></button>}
            <button type="button" className={cn(miniButton, !canOpen && 'ml-auto')} aria-label="Klasör yolunu kopyala" title="Yolu kopyala" data-testid="panel-cwd-copy" onClick={() => void copy('cwd', cwd)}>{copied === 'cwd' ? <Check /> : <Copy />}</button></>
          : <span className="text-muted">-</span>}
      </PanelRow>
      <PanelRow icon={<ShieldCheck />} label="İzin modu" testId="panel-mode"><span className="truncate">{CHAT_MODE_LABEL[mode ?? agent.permission_mode ?? 'default']}</span></PanelRow>
      <PanelRow icon={<Cpu />} label="Model" testId="panel-model"><span className="truncate font-mono text-[12.5px]">{agent.model || '-'}</span></PanelRow>
      <PanelRow icon={<Fingerprint />} label="Session" testId="panel-session">
        <span className="min-w-0 truncate font-mono text-[12.5px]" title={agent.id}>{shortId(agent.id)}</span>
        <button type="button" className={cn(miniButton, 'ml-auto')} aria-label="Session kimliğini kopyala" title="Kimliği kopyala" data-testid="panel-session-copy" onClick={() => void copy('id', agent.id)}>{copied === 'id' ? <Check /> : <Copy />}</button>
      </PanelRow>
      {subagents.length > 0 && <PanelRow icon={<Bot />} label="Alt ajanlar" testId="panel-subagents"><span className="truncate" title={subagents.map(sub => sub.agent_type ?? sub.agent_id).join(', ')}>{subagents.length} çalışıyor</span></PanelRow>}
    </div>
    <button type="button" className="flex w-full cursor-pointer items-center gap-3 rounded-[14px] border border-line-soft bg-surface px-3.5 py-3 text-left text-inherit hover:bg-hover" data-testid="panel-resume" onClick={onCopyResume}>
      <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-terminal font-mono text-[13px] font-bold text-terminal-text" aria-hidden="true">&gt;_</span>
      <span className="flex min-w-0 flex-1 flex-col gap-px"><span className="text-[14px] leading-5 font-bold text-strong">{resumeCopied ? 'Kopyalandı' : 'Terminalde devam et'}</span><span className="truncate font-mono text-[11.5px] leading-4 text-muted" data-testid="panel-resume-command">{resume}</span></span>
    </button>
    {openNote && <div className="text-[12px] text-muted" role="status" data-testid="panel-open-note">{openNote}</div>}
    {onDetails && <button type="button" className="inline-flex h-9 cursor-pointer items-center justify-center rounded-lg border border-line bg-surface px-3 text-[13px] font-semibold text-strong hover:bg-hover" data-testid="chat-open-drawer" onClick={onDetails}>Tüm ayrıntılar ve etkinlik</button>}
  </aside>
}
