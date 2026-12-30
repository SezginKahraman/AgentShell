export function requestDeleteWarning(name: string): string {
  return `“${name}” isteği silinsin mi? Bu işlem geri alınamaz.`
}

export function collectionDeletePrompt(name: string): string {
  return `Koleksiyon ve içindeki bütün istekler kalıcı olarak silinir. Onaylamak için “${name}” yaz.`
}

export function confirmedHTTPCollectionDelete(name: string, typed: string | null): boolean {
  return (typed ?? '').trim() === name
}
