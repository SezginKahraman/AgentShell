package agents

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
)

// titleTailBytes konuşma dosyasının başlık aranan son kısmıdır; dosyalar çok büyüyebildiğinden tamamı okunmaz.
const titleTailBytes = 256 << 10

type titleLine struct {
	Type        string `json:"type"`
	CustomTitle string `json:"customTitle"`
	AITitle     string `json:"aiTitle"`
}

// ReadTitle Claude Code konuşma dosyasının (JSONL) sonundan başlığı okur. Kullanıcının verdiği son
// custom-title varsa o ("custom"), yoksa son ai-title ("ai") döner. Dosya okunamıyorsa ya da başlık
// yoksa ("", "") döner.
func ReadTitle(transcriptPath string) (title, source string) {
	if transcriptPath == "" {
		return "", ""
	}
	// Yol hook gövdesinden gelir: FIFO ya da aygıt açılırsa tek işçi takılırdı, bu yüzden açmadan önce düz dosya denetlenir.
	if info, err := os.Stat(transcriptPath); err != nil || !info.Mode().IsRegular() {
		return "", ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", ""
	}
	return readTitleFrom(f, info.Size())
}

// readTitleFrom size baytlık akışın en çok son titleTailBytes baytını okuyup başlığı çıkarır.
func readTitleFrom(r io.ReadSeeker, size int64) (title, source string) {
	offset := int64(0)
	if size > titleTailBytes {
		offset = size - titleTailBytes
	}
	if _, err := r.Seek(offset, io.SeekStart); err != nil {
		return "", ""
	}
	data, err := io.ReadAll(io.LimitReader(r, titleTailBytes))
	if err != nil {
		return "", ""
	}
	if offset > 0 {
		// Pencere satırın ortasında başlamış olabilir: ilk yarım satır atılır.
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return "", ""
		}
		data = data[i+1:]
	}
	var custom, ai string
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if !bytes.Contains(line, []byte("-title\"")) {
			continue
		}
		var l titleLine
		if json.Unmarshal(line, &l) != nil {
			continue
		}
		switch {
		case l.Type == "custom-title" && l.CustomTitle != "":
			custom = l.CustomTitle
		case l.Type == "ai-title" && l.AITitle != "":
			ai = l.AITitle
		}
	}
	if custom != "" {
		return custom, "custom"
	}
	if ai != "" {
		return ai, "ai"
	}
	return "", ""
}
