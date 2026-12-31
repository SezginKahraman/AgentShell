// Sunucunun ham değerleri (status, kind, politika…) olduğu gibi kalır; burada yalnız ekranda yazılan Türkçe adları durur.
// Listede olmayan değer olduğu gibi yazılır.
const named = (labels: Record<string, string>) => (value: string) => labels[value] ?? value.replaceAll('_', ' ')

export const stateLabel = named({
  running: 'Çalışıyor', ready: 'Hazır', listening: 'Dinliyor', completed: 'Tamamlandı', connected: 'Bağlı', external_verified: 'Dışarıda doğrulandı',
  failed: 'Hata verdi', killed: 'Sonlandırıldı', unhealthy: 'Sağlıksız', healthy: 'Sağlıklı', error: 'Hata',
  starting: 'Başlıyor', stopping: 'Durduruluyor', restarting: 'Yeniden başlıyor', waiting: 'Bekliyor', checking: 'Denetleniyor', partial: 'Kısmen çalışıyor', degraded: 'Aksıyor',
  external: 'Harici', started_unverified: 'Başlatıldı, doğrulanmadı', stopped: 'Durdu', unknown: 'Bilinmiyor', unavailable: 'Kullanılamıyor',
  created: 'Oluşturuldu', paused: 'Duraklatıldı', exited: 'Kapandı', dead: 'Çöktü', removing: 'Kaldırılıyor', removed: 'Kaldırıldı',
})

// Cümle içinde geçen durum küçük harfle yazılır.
export const stateText = (value: string) => stateLabel(value).toLocaleLowerCase('tr-TR')

export const effortName = named({ low: 'Az', medium: 'Orta', high: 'Yüksek', xhigh: 'Çok yüksek', max: 'En yüksek' })

export const kindName = named({ service: 'Servis', task: 'Görev', connector: 'Bağlayıcı' })
export const ownerKindName = named({ Stack: 'Yığın', Launcher: 'Kayıtlı komut', Run: 'Çalıştırma' })
export const lifecycleName = named({ managed: 'Yönetilen', external: 'Harici' })
export const actionName = named({ start: 'Başlatma', stop: 'Durdurma', restart: 'Yeniden başlatma', run: 'Çalıştırma' })
export const sourceName = named({ user: 'Kullanıcı', User: 'Kullanıcı', catalog: 'Katalog', check: 'Test', system: 'Sistem', cli: 'CLI', marketplace: 'Pazar yeri', agentshell: 'AgentShell', ai: 'AI' })
export const confidenceName = named({ exact: 'kesin', high: 'yüksek', inferred: 'tahmini', observed: 'gözlem', action: 'eylem sonucu', unknown: 'bilinmiyor' })
export const strategyName = named({ parallel: 'Paralel', sequential: 'Sıralı' })
export const failureName = named({ stop: 'Bağımlıları başlatma', continue: 'Bağımsız kollara devam et' })
export const concurrencyName = named({ forbid: 'Tek kopya', replace: 'Öncekinin yerine geçer', allow: 'Birden çok kopya' })
export const waitName = named({ spawn: 'başlatma', ready: 'hazır olma', exit: 'bitiş' })
export const parameterTypeName = named({ string: 'metin', text: 'metin', secret: 'gizli', number: 'sayı', int: 'sayı', boolean: 'evet/hayır', bool: 'evet/hayır', choice: 'seçim', path: 'yol' })

// İki yanıtın karşılaştırılamama sebebi sunucudan İngilizce gelir (runtime.compareBodies, domain.DiffJSONBodies).
export const diffNote = (note = '') => note.replace(/^left\b/, 'sol').replace(/^right\b/, 'sağ').replace('request failed', 'istek başarısız').replace('body was truncated', 'gövde kısaltıldı').replace(/body is not JSON/, 'gövde JSON değil')

// Sayfa dili Türkçe olduğu için CSS büyük harfi "Jira"yı "JİRA" yapar; İngilizce ad taşıyan etikete lang="en" verilir.
export const upperLang = (text: string) => /jira|git|jenkins|build|snippet|paperclip|pipeline|incident/i.test(text) ? 'en' : undefined
