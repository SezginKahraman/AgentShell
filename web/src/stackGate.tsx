import { ShieldAlert } from 'lucide-react'
import { ModalClose } from './modalClose'
import type { FailedGate, Stack } from './types'
import { button, buttonPrimary, card, cn, modalCopy, modalFoot, modalIcon, modalIconDanger, modalScrim, modalShell, modalTitle } from './ui'

export type StackGateRequest = { stack: Stack; action: 'start' | 'restart'; failed: FailedGate[]; retry: () => void; force: () => void; openRun: (runID: string) => void }

export const isStackGateError = (error: unknown): error is Error & { failed_checks: FailedGate[] } =>
  error instanceof Error && Array.isArray((error as Error & { failed_checks?: FailedGate[] }).failed_checks)

const ADDRESS = /(https?:\/\/[^\s<>"')]+)/

// Linked düz metindeki adresleri bağlantıya çevirir; HTML yorumlanmaz.
export function Linked({ text }: { text: string }) {
  return <>{text.split(ADDRESS).map((part, index) => index % 2 ? <a key={index} href={part.replace(/[.,;:]+$/, '')} target="_blank" rel="noreferrer noopener" className="font-semibold text-blue-text underline">{part}</a> : part)}</>
}

// StackGateDialog yığın başlamadan önceki kontrol geçmeyince çıkar: neyin takıldığını ve ne yapılacağını gösterir. Hiçbir şey başlatılmamış ya da durdurulmamıştır.
export function StackGateDialog({ request, close }: { request: StackGateRequest; close: () => void }) {
  const act = (run: () => void) => { close(); run() }
  return <><button className={modalScrim} aria-label="Pencereyi kapat" onClick={close} />
    <section className={cn(modalShell, 'w-[min(560px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="stack-gate-title" data-testid="stack-gate-dialog"><ModalClose />
      <span className={cn(modalIcon, modalIconDanger)}><ShieldAlert /></span>
      <h2 className={modalTitle} id="stack-gate-title">Başlamadan önce yapman gereken bir şey var</h2>
      <p className={modalCopy}><strong>{request.stack.name}</strong> {request.action === 'restart' ? 'yeniden başlatılmadı, çalışan servislere dokunulmadı.' : 'başlatılmadı.'}</p>
      <ul className="my-4 flex list-none flex-col gap-2 p-0">{request.failed.map(gate => <li key={gate.check_id} className={cn(card, 'p-3.5 text-[13px] leading-5')} data-testid="stack-gate-item">
        <strong className="block text-[14px]">{gate.name}</strong>
        {gate.stack_name !== request.stack.name && <span className="block text-muted">{gate.stack_name}</span>}
        <span className="block text-red-text [overflow-wrap:anywhere]">{gate.reason}</span>
        {gate.description && <p className="mt-2 mb-0 whitespace-pre-wrap text-secondary [overflow-wrap:anywhere]"><Linked text={gate.description} /></p>}
        {gate.run_id && <button type="button" className="mt-2 cursor-pointer border-0 bg-transparent p-0 text-[13px] font-semibold text-blue-text hover:underline" onClick={() => act(() => request.openRun(gate.run_id!))}>Kontrolün çıktısını aç</button>}
      </li>)}</ul>
      <footer className={cn(modalFoot, 'flex-wrap')}>
        <button type="button" className={button} onClick={close}>Vazgeç</button>
        <button type="button" className={button} data-testid="stack-gate-force" onClick={() => act(request.force)}>Yine de başlat</button>
        <button type="button" className={cn(button, buttonPrimary)} data-testid="stack-gate-retry" autoFocus onClick={() => act(request.retry)}>Tekrar dene</button>
      </footer>
    </section></>
}
