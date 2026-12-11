package marketplace

import (
	"os"
	"sync"
	"sync/atomic"
)

// inspection bir paket klasörünün doğrulama sonucudur (ayrıştırılmış bildirim, sorunlar, içerik özeti).
type inspection struct {
	pkg      *Package
	problems []Problem
	digest   string
	// digestErr özet alınamadıysa nedenidir (göreli yollu).
	digestErr string
}

// Doğrulama ve özet her arama/ayrıntı çağrısında dosyaları yeniden okumasın diye sonuç, klasörün parmak iziyle (sıralı yol+boyut+değişiklik zamanı) saklanır. Parmak izi
// değişirse paket yeniden okunur. Klasör başına tek kayıt tutulur (bellek paket sayısıyla sınırlı kalır). Kurulum onayı bu önbelleğe GÜVENMEZ: Digest her zaman diskten okur.
var (
	inspectMu    sync.Mutex
	inspectCache = map[string]cachedInspection{}
	// inspectRuns önbellek ıskaladığında tam doğrulama sayısıdır (testler önbelleğin işe yaradığını buradan görür).
	inspectRuns atomic.Int64
)

type cachedInspection struct {
	fingerprint string
	result      inspection
}

// inspect bir paket klasörünü doğrular ve özetler. Boyut sınırını (500 dosya, 20 MiB, 12 derinlik) aşan paket hiç okunmadan "paket çok büyük" sorunuyla döner.
func inspect(dir string) inspection {
	tree, real, err := scanDir(dir)
	if err != nil {
		return inspection{problems: []Problem{{Message: err.Error()}}, digestErr: err.Error()}
	}
	fingerprint := tree.fingerprint()
	inspectMu.Lock()
	if cached, ok := inspectCache[real]; ok && cached.fingerprint == fingerprint {
		inspectMu.Unlock()
		return cached.result
	}
	inspectMu.Unlock()
	inspectRuns.Add(1)
	var result inspection
	pkg, problems := LoadManifest(real)
	if pkg != nil {
		result.pkg = pkg
		problems = ValidatePackage(real, pkg)
	}
	result.problems = problems
	if digest, err := digestTree(os.DirFS(real), ".", tree); err != nil {
		result.digestErr = scrubPath(err.Error(), real)
	} else {
		result.digest = digest
	}
	inspectMu.Lock()
	inspectCache[real] = cachedInspection{fingerprint, result}
	inspectMu.Unlock()
	return result
}
