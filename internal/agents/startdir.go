package agents

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
)

const startDirHeadBytes = 64 << 10

var startDirPattern = regexp.MustCompile(`"cwd":("(?:[^"\\]|\\.)*")`)

// ReadStartDir sohbetin başladığı klasördür. Kancaların bildirdiği klasör ajan çalıştıkça değişir; Claude Code ise sohbeti yalnız başladığı klasörden sürdürür.
func ReadStartDir(transcriptPath string) string {
	if info, err := os.Stat(transcriptPath); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, startDirHeadBytes)
	n, _ := io.ReadFull(f, head)
	dir := ""
	if m := startDirPattern.FindSubmatch(head[:n]); m != nil {
		_ = json.Unmarshal(m[1], &dir)
	}
	return dir
}
