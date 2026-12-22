package agents

import (
	"io"
	"os"
	"regexp"
)

const entrypointHeadBytes = 256 << 10

// entrypointPattern yalnız satırın kendi alanını yakalar: mesaj metnindeki tırnaklar JSON'da kaçışlıdır.
var entrypointPattern = regexp.MustCompile(`"entrypoint":"([A-Za-z0-9_-]+)"`)

// ReadEntrypoint konuşma dosyasının başından sohbetin nereden açıldığını okur (claude-vscode, claude-desktop, cli; tek seferlik çağrılarda sdk-...).
// Dosya henüz yoksa ya da alan yazılmamışsa boş döner.
func ReadEntrypoint(transcriptPath string) string {
	// Açmadan önce düz dosya denetlenir: FIFO ya da aygıt isteği kilitlerdi.
	if info, err := os.Stat(transcriptPath); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(f, entrypointHeadBytes))
	if err != nil {
		return ""
	}
	if m := entrypointPattern.FindSubmatch(head); m != nil {
		return string(m[1])
	}
	return ""
}
