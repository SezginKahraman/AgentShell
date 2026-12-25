package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
)

const (
	pendingTailBytes = 512 << 10
	runningTailBytes = 64 << 10
)

// PendingTool konuşmada sonucu henüz yazılmamış son araç çağrısıdır: izin bekleyen sohbette kullanıcıya neyin sorulduğunu söyler.
// detail aracın açıklaması, komutu ya da dosyasıdır; maskelenmemiştir. Bulunamazsa ikisi de boştur.
func PendingTool(transcriptPath string) (name, detail string) {
	return unfinishedTool(transcriptPath, pendingTailBytes)
}

// RunningTool çalışan sohbetin o an koşturduğu araçtır. Listede sık sorulduğu için dosyanın yalnız son parçası okunur; araç koşmuyorsa boştur.
func RunningTool(transcriptPath string) (name, detail string) {
	return unfinishedTool(transcriptPath, runningTailBytes)
}

func unfinishedTool(transcriptPath string, tail int64) (name, detail string) {
	info, err := os.Stat(transcriptPath)
	if err != nil || !info.Mode().IsRegular() {
		return "", ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	if info.Size() > tail {
		if _, err = f.Seek(-tail, io.SeekEnd); err != nil {
			return "", ""
		}
	}
	type block struct {
		Type      string          `json:"type"`
		ID        string          `json:"id"`
		ToolUseID string          `json:"tool_use_id"`
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
	}
	var calls []block
	done := map[string]bool{}
	reader := bufio.NewReader(io.LimitReader(f, tail))
	for {
		line, readErr := reader.ReadBytes('\n')
		var row struct {
			Sidechain bool `json:"isSidechain"`
			Message   struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		var blocks []block
		// Kesik ilk satır ve düz metin içerik çözülemez, atlanır.
		if json.Unmarshal(bytes.TrimSpace(line), &row) == nil && !row.Sidechain && json.Unmarshal(row.Message.Content, &blocks) == nil {
			for _, b := range blocks {
				switch b.Type {
				case "tool_use":
					calls = append(calls, b)
				case "tool_result":
					done[b.ToolUseID] = true
				}
			}
		}
		if readErr != nil {
			break
		}
	}
	for i := len(calls) - 1; i >= 0; i-- {
		if done[calls[i].ID] {
			continue
		}
		var input map[string]any
		_ = json.Unmarshal(calls[i].Input, &input)
		for _, key := range []string{"description", "command", "message", "file_path", "url", "query"} {
			if text, _ := input[key].(string); strings.TrimSpace(text) != "" {
				return calls[i].Name, strings.Join(strings.Fields(text), " ")
			}
		}
		return calls[i].Name, ""
	}
	return "", ""
}
