// Tarayıcının izin anahtarı: yalnız bu tarayıcının deposunda durur ve panelden verilen izin bununla imzalanır. Tarayıcı anahtarın kendisini saklar, özel kısmı
// dışa aktarılamaz. Saklayamayan tarayıcıda anahtarın yazılı hâli (jwk) durur.
const DB = 'agentshell', STORE = 'keys', NAME = 'permission'
const algorithm = { name: 'ECDSA', namedCurve: 'P-256' }

const done = <T>(req: IDBRequest<T>) => new Promise<T>((resolve, reject) => { req.onsuccess = () => resolve(req.result); req.onerror = () => reject(req.error) })
// WebKit anahtarı saklarken Anahtar Zinciri'ndeki kendi kaydını okur; yerel imzalı Mac uygulaması her derlemeden sonra o kayda yabancı kalır, bu yüzden denenmez.
const holdsKeys = () => !navigator.userAgent.includes('AgentShellMac')
const makeKey = (extractable: boolean) => crypto.subtle.generateKey(algorithm, extractable, ['sign', 'verify'])

async function readKey(jwk: JsonWebKey): Promise<CryptoKeyPair> {
  const { kty, crv, x, y } = jwk
  return { privateKey: await crypto.subtle.importKey('jwk', jwk, algorithm, false, ['sign']), publicKey: await crypto.subtle.importKey('jwk', { kty, crv, x, y }, algorithm, true, ['verify']) }
}

async function browserKey(): Promise<CryptoKeyPair> {
  const open = indexedDB.open(DB, 1)
  open.onupgradeneeded = () => open.result.createObjectStore(STORE)
  const db = await done(open)
  try {
    const saved = await done<CryptoKeyPair | { jwk: JsonWebKey } | undefined>(db.transaction(STORE).objectStore(STORE).get(NAME))
    if (saved) return 'jwk' in saved ? await readKey(saved.jwk) : saved
    const save = async (value: CryptoKeyPair | { jwk: JsonWebKey }) => { await done(db.transaction(STORE, 'readwrite').objectStore(STORE).put(value, NAME)) }
    if (holdsKeys()) {
      const made = await makeKey(false)
      try { await save(made); return made } catch (cause) { if (!(cause instanceof DOMException) || cause.name !== 'DataCloneError') throw cause }
    }
    const written = await makeKey(true)
    await save({ jwk: await crypto.subtle.exportKey('jwk', written.privateKey) })
    return written
  } finally { db.close() }
}

const base64 = (bytes: ArrayBuffer) => btoa(String.fromCharCode(...new Uint8Array(bytes)))

// browserCode anahtarın kısa kodudur; Mac'teki tanıtma sorusunda aynısı yazar (internal/runtime/permission.go BrowserCode).
export const browserCode = async (key: string) => [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(key)))].slice(0, 3).map(byte => byte.toString(16).padStart(2, '0')).join('').toUpperCase()

// signRequest yolu ve gövdeyi imzalar; sunucu aynı metni denetler.
export async function signRequest(path: string, body: string): Promise<{ key: string; signature: string }> {
  const pair = await browserKey()
  const signature = await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, pair.privateKey, new TextEncoder().encode(`${path}\n${body}`))
  return { key: base64(await crypto.subtle.exportKey('spki', pair.publicKey)), signature: base64(signature) }
}
