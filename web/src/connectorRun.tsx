import { createContext, useContext } from 'react'

// Bağlayıcı süreçleri (Run.kind === 'connector') yalnız bağlayıcı yöneticisinden yönetilir: Run ekranlarında yeniden başlatma ve başlatıcıya çevirme yerine bu bağlantı gösterilir.
export const CONNECTOR_MANAGED_TEXT = 'Bağlayıcı sayfasından yönetilir'

export const isConnectorRun = (run: { kind?: string }) => run.kind === 'connector'

// ConnectorPageContext bağlayıcı sayfasını (Pazar yeri > Kurulu) açar; App sağlar.
export const ConnectorPageContext = createContext<() => void>(() => {})

export function ConnectorManaged({ testId, className = '' }: { testId?: string; className?: string }) {
  const open = useContext(ConnectorPageContext)
  return <button type="button" data-testid={testId} className={`cursor-pointer border-0 bg-transparent p-0 text-[12px] leading-[18px] text-green-strong underline ${className}`} onClick={open}>{CONNECTOR_MANAGED_TEXT}</button>
}
