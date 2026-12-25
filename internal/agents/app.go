package agents

import (
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const appTailBytes = 64 << 10

// AppOf entrypoint değerinin uygulamasıdır; panelin ve betiklerin sohbetinde (sdk-...) boştur.
func AppOf(entrypoint string) string {
	switch entrypoint {
	case "claude-vscode":
		return domain.AppVSCode
	case "claude-desktop":
		return domain.AppDesktop
	case "cli":
		return domain.AppTerminal
	}
	return ""
}

// ReadApp sohbetin en son hangi uygulamada açıldığını konuşma dosyasından okur. Sohbet sonradan başka uygulamada sürebildiği için önce dosyanın sonuna bakılır;
// AgentShell'in arka planda yazdığı satırlar (sdk-...) uygulama sayılmaz. Bilinmiyorsa boş döner.
// Listeler her olayda yeniden okunduğu için sonuç dosya değişene kadar saklanır.
func ReadApp(transcriptPath string) string {
	info, err := os.Stat(transcriptPath)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	if known, ok := knownApps.Load(transcriptPath); ok {
		if known := known.(knownApp); known.size == info.Size() && known.modified.Equal(info.ModTime()) {
			return known.app
		}
	}
	app := readApp(transcriptPath, info)
	knownApps.Store(transcriptPath, knownApp{size: info.Size(), modified: info.ModTime(), app: app})
	return app
}

type knownApp struct {
	size     int64
	modified time.Time
	app      string
}

var knownApps sync.Map

func readApp(transcriptPath string, info fs.FileInfo) string {
	f, err := os.Open(transcriptPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	if _, err = f.Seek(max(0, info.Size()-appTailBytes), io.SeekStart); err != nil {
		return ""
	}
	tail, err := io.ReadAll(io.LimitReader(f, appTailBytes))
	if err != nil {
		return ""
	}
	app := ""
	for _, m := range entrypointPattern.FindAllSubmatch(tail, -1) {
		if known := AppOf(string(m[1])); known != "" {
			app = known
		}
	}
	if app != "" {
		return app
	}
	return AppOf(ReadEntrypoint(transcriptPath))
}
