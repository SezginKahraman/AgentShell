package agents

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
)

// titleTailBytes konuşma dosyasının başlık aranan son kısmıdır; dosyalar çok büyüyebildiğinden tamamı okunmaz.
const titleTailBytes = 256 << 10

type transcriptLine struct {
	Type        string `json:"type"`
	CustomTitle string `json:"customTitle"`
	AITitle     string `json:"aiTitle"`
	Message     struct {
		Model string `json:"model"`
	} `json:"message"`
}

// ReadTranscriptFacts Claude Code konuşma dosyasının (JSONL) son 256 KiB'ından başlığı ve modeli okur.
// Başlık: kullanıcının verdiği son custom-title varsa o ("custom"), yoksa son ai-title ("ai"). Model: sondaki
// assistant satırının message.model değeri (SessionStart hook'u model taşımaz). Dosya okunamıyorsa ya da bir şey
// bulunamazsa ilgili değer boş döner.
func ReadTranscriptFacts(transcriptPath string) (title, source, model string) {
	if transcriptPath == "" {
		return "", "", ""
	}
	// Yol hook gövdesinden gelir: FIFO ya da aygıt açılırsa tek işçi takılırdı, bu yüzden açmadan önce düz dosya denetlenir.
	if info, err := os.Stat(transcriptPath); err != nil || !info.Mode().IsRegular() {
		return "", "", ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return "", "", ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", "", ""
	}
	return readFactsFrom(f, info.Size())
}

// readFactsFrom size baytlık akışın en çok son titleTailBytes baytını bir kez okuyup başlığı ve modeli çıkarır.
func readFactsFrom(r io.ReadSeeker, size int64) (title, source, model string) {
	offset := int64(0)
	if size > titleTailBytes {
		offset = size - titleTailBytes
	}
	if _, err := r.Seek(offset, io.SeekStart); err != nil {
		return "", "", ""
	}
	data, err := io.ReadAll(io.LimitReader(r, titleTailBytes))
	if err != nil {
		return "", "", ""
	}
	if offset > 0 {
		// Pencere satırın ortasında başlamış olabilir: ilk yarım satır atılır.
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return "", "", ""
		}
		data = data[i+1:]
	}
	var custom, ai string
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		isTitle := bytes.Contains(line, []byte("-title\""))
		isAssistant := bytes.Contains(line, []byte(`"type":"assistant"`)) && bytes.Contains(line, []byte(`"model"`))
		if !isTitle && !isAssistant {
			continue
		}
		var l transcriptLine
		if json.Unmarshal(line, &l) != nil {
			continue
		}
		switch {
		case l.Type == "custom-title" && l.CustomTitle != "":
			custom = l.CustomTitle
		case l.Type == "ai-title" && l.AITitle != "":
			ai = l.AITitle
		case l.Type == "assistant" && l.Message.Model != "":
			model = l.Message.Model
		}
	}
	switch {
	case custom != "":
		return custom, "custom", model
	case ai != "":
		return ai, "ai", model
	}
	return "", "", model
}
