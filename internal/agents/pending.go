package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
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

// UnfinishedTools konuşmada sonucu henüz yazılmamış araç çağrılarının adlarıdır; agentID doluysa o alt ajanın kendi dosyasına bakılır.
func UnfinishedTools(transcriptPath, agentID string) ([]string, error) {
	if agentID != "" {
		transcriptPath = filepath.Join(strings.TrimSuffix(transcriptPath, ".jsonl"), "subagents", "agent-"+filepath.Base(agentID)+".jsonl")
	}
	calls, err := unfinishedCalls(transcriptPath, pendingTailBytes, agentID != "")
	names := make([]string, len(calls))
	for i, c := range calls {
		names[i] = c.Name
	}
	return names, err
}

func unfinishedTool(transcriptPath string, tail int64) (name, detail string) {
	calls, err := unfinishedCalls(transcriptPath, tail, false)
	if err != nil || len(calls) == 0 {
		return "", ""
	}
	last := calls[len(calls)-1]
	var input map[string]any
	_ = json.Unmarshal(last.Input, &input)
	for _, key := range []string{"description", "command", "message", "file_path", "url", "query"} {
		if text, _ := input[key].(string); strings.TrimSpace(text) != "" {
			return last.Name, strings.Join(strings.Fields(text), " ")
		}
	}
	return last.Name, ""
}

type loggedCall struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
}

// unfinishedCalls konuşmanın son parçasında sonucu yazılmamış araç çağrılarını sırasıyla döner. sidechain alt ajanın satırlarını seçer.
func unfinishedCalls(transcriptPath string, tail int64, sidechain bool) ([]loggedCall, error) {
	info, err := os.Stat(transcriptPath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info.Size() > tail {
		if _, err = f.Seek(-tail, io.SeekEnd); err != nil {
			return nil, err
		}
	}
	var calls []loggedCall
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
		var blocks []loggedCall
		// Kesik ilk satır ve düz metin içerik çözülemez, atlanır.
		if json.Unmarshal(bytes.TrimSpace(line), &row) == nil && row.Sidechain == sidechain && json.Unmarshal(row.Message.Content, &blocks) == nil {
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
	return slices.DeleteFunc(calls, func(c loggedCall) bool { return done[c.ID] }), nil
}
