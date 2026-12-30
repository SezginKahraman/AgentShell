import { HttpApi, type AgentShellApi } from './client'
import { demoApi } from './demo'

export interface ApiResult { api: AgentShellApi; fallbackReason?: string }

// selectDemo demo API'yi seçer ve ajan çağrısı kancasını yalnızca o zaman kurar.
function selectDemo(fallbackReason: string): ApiResult {
  demoApi.installDemoHook()
  return { api: demoApi, fallbackReason }
}

export async function resolveApi(): Promise<ApiResult> {
  if (import.meta.env.VITE_DEMO_MODE === 'true') return selectDemo('Demo modu bilerek açıldı.')
  const live = new HttpApi()
  // Sunucunun verdiği panel demo verisine hiç düşmez: yavaş bir an sahte izinler ve ajanlar göstermesin. Hata satırı ve yeniden bağlanma canlı veriyi getirir.
  if (import.meta.env.PROD) return { api: live }
  try {
    await Promise.race([live.health(), new Promise((_, reject) => setTimeout(() => reject(new Error('API zaman aşımına uğradı')), 1400))])
    return { api: live }
  } catch (error) {
    return selectDemo(error instanceof Error ? error.message : "API'ye ulaşılamıyor")
  }
}
