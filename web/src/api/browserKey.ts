// Tarayıcının izin anahtarı: özel kısmı dışa aktarılamaz ve yalnız bu tarayıcının deposunda durur. Panelden verilen izin bununla imzalanır.
const DB = 'agentshell', STORE = 'keys', NAME = 'permission'
const algorithm = { name: 'ECDSA', namedCurve: 'P-256' }

const done = <T>(req: IDBRequest<T>) => new Promise<T>((resolve, reject) => { req.onsuccess = () => resolve(req.result); req.onerror = () => reject(req.error) })

async function browserKey(): Promise<CryptoKeyPair> {
  const open = indexedDB.open(DB, 1)
  open.onupgradeneeded = () => open.result.createObjectStore(STORE)
  const db = await done(open)
  try {
    const saved = await done<CryptoKeyPair | undefined>(db.transaction(STORE).objectStore(STORE).get(NAME))
    if (saved) return saved
    const made = await crypto.subtle.generateKey(algorithm, false, ['sign', 'verify'])
    await done(db.transaction(STORE, 'readwrite').objectStore(STORE).put(made, NAME))
    return made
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
