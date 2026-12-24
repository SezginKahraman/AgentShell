package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
)

// ReadPermissionMode kullanıcının sohbette en son kullandığı izin kipidir (default, acceptEdits, plan, auto, bypassPermissions); bilinmiyorsa boş.
// Dosyanın tamamı okunur: kip yalnız kullanıcı mesajlarında yazar.
func ReadPermissionMode(transcriptPath string) string {
	if info, err := os.Stat(transcriptPath); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	mode, reader := "", bufio.NewReaderSize(f, 1<<20)
	for {
		line, readErr := reader.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"permissionMode"`)) {
			var entry struct {
				Type string `json:"type"`
				Mode string `json:"permissionMode"`
			}
			if json.Unmarshal(line, &entry) == nil && entry.Type == "user" && entry.Mode != "" {
				mode = entry.Mode
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return ""
			}
			return mode
		}
	}
}
